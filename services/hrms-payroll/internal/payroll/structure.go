package payroll

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/engine"
	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

type ComponentInput struct {
	HeadID          *uuid.UUID `json:"head_id"`
	HeadCode        string     `json:"head_code"`
	AmountPaise     int64      `json:"amount_paise" binding:"min=0,max=10000000000"`
	FormulaOverride *string    `json:"formula_override"`
}

type StructureInput struct {
	EffectiveFrom string           `json:"effective_from" binding:"required"`
	Note          string           `json:"note" binding:"max=300"`
	Components    []ComponentInput `json:"components" binding:"required,min=1,max=60"`
}

type LineView struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	Type        string `json:"type"`
	AmountPaise int64  `json:"amount_paise"`
	Note        string `json:"note,omitempty"`
}

type PreviewView struct {
	MonthlyGrossPaise int64      `json:"monthly_gross_paise"`
	MonthlyDedPaise   int64      `json:"monthly_deductions_paise"`
	MonthlyNetPaise   int64      `json:"monthly_net_paise"`
	EmployerPaise     int64      `json:"employer_contribution_paise"`
	AnnualCTCPaise    int64      `json:"annual_ctc_paise"`
	Lines             []LineView `json:"lines"`
	Warnings          []string   `json:"warnings"`
}

type ComponentView struct {
	HeadID          uuid.UUID `json:"head_id"`
	HeadCode        string    `json:"head_code"`
	HeadName        string    `json:"head_name"`
	AmountPaise     int64     `json:"amount_paise"`
	FormulaOverride *string   `json:"formula_override"`
}

type StructureView struct {
	ID                uuid.UUID       `json:"id"`
	EffectiveFrom     string          `json:"effective_from"`
	EffectiveTo       *string         `json:"effective_to"`
	AnnualCTCPaise    int64           `json:"annual_ctc_paise"`
	MonthlyGrossPaise int64           `json:"monthly_gross_paise"`
	MonthlyNetPaise   int64           `json:"monthly_net_paise"`
	Note              *string         `json:"note"`
	Components        []ComponentView `json:"components,omitempty"`
}

type StructureHistory struct {
	EmployeeID uuid.UUID       `json:"employee_id"`
	Current    *StructureView  `json:"current"`
	History    []StructureView `json:"history"`
	Preview    *PreviewView    `json:"preview,omitempty"`
}

type empFacts struct {
	ID         uuid.UUID
	Code, Name string
	Gender     string
	LocationID *uuid.UUID
	State      string
	DOJ        time.Time
}

func loadEmployee(ctx context.Context, tx pgx.Tx, cid, id uuid.UUID) (empFacts, error) {
	var e empFacts
	var g *string
	var st *string
	err := tx.QueryRow(ctx, `SELECT e.id, e.emp_code, trim(e.first_name || ' ' || e.last_name), e.gender::text, e.location_id, p.state_code::text, e.doj
		FROM employees e LEFT JOIN employee_payroll_profiles p ON p.employee_id = e.id WHERE e.id=$1 AND e.company_id=$2`, id, cid).
		Scan(&e.ID, &e.Code, &e.Name, &g, &e.LocationID, &st, &e.DOJ)
	if err != nil {
		return e, err
	}
	if g != nil {
		e.Gender = *g
	}
	if st != nil && *st != "" {
		e.State = *st
	} else if e.State, err = companyState(ctx, tx, cid); err != nil {
		return e, err
	}
	return e, nil
}

// resolveComponents maps the request onto the company's heads.
// maxComponentPaise caps one monthly component at ₹10 crore so sums can never overflow int64.
const maxComponentPaise = 1_000_000_000

func resolveComponents(in []ComponentInput, heads []HeadView) ([]engine.HeadDef, map[string]engine.Paise, map[string]HeadView, map[string]ComponentInput, error) {
	byID, byCode := map[uuid.UUID]HeadView{}, map[string]HeadView{}
	for _, h := range heads {
		byID[h.ID], byCode[h.Code] = h, h
	}
	var defs []engine.HeadDef
	fixed := map[string]engine.Paise{}
	used := map[string]HeadView{}
	comps := map[string]ComponentInput{}
	for i, c := range in {
		var h HeadView
		var ok bool
		if c.HeadID != nil {
			h, ok = byID[*c.HeadID]
		} else {
			h, ok = byCode[strings.ToUpper(c.HeadCode)]
		}
		key := fmt.Sprintf("components[%d]", i)
		if c.AmountPaise < 0 || c.AmountPaise > maxComponentPaise {
			return nil, nil, nil, nil, httpx.Validation(map[string]string{key: "amount must be between 0 and ₹10,00,00,000 per month"})
		}
		if !ok || !h.IsActive {
			return nil, nil, nil, nil, httpx.Validation(map[string]string{key: "unknown or inactive salary head"})
		}
		if h.CalcType == "STATUTORY" {
			return nil, nil, nil, nil, httpx.Validation(map[string]string{key: h.Code + " is computed by the system and cannot be part of a structure"})
		}
		if _, dup := used[h.Code]; dup {
			return nil, nil, nil, nil, httpx.Validation(map[string]string{key: h.Code + " appears twice"})
		}
		d := toDef(h)
		if c.FormulaOverride != nil && strings.TrimSpace(*c.FormulaOverride) != "" {
			d.Calc, d.Formula = engine.CalcFormula, *c.FormulaOverride
		}
		defs = append(defs, d)
		if d.Calc == engine.CalcFixed {
			fixed[h.Code] = c.AmountPaise
		}
		used[h.Code] = h
		comps[h.Code] = c
	}
	return defs, fixed, used, comps, nil
}

// previewStructure runs the engine for a full month with no LOP so the admin sees what a
// structure yields: gross, statutory deductions, employer cost and indicative net.
func (s *Service) previewStructure(ctx context.Context, tx pgx.Tx, cid uuid.UUID, e empFacts, defs []engine.HeadDef, fixed map[string]engine.Paise, heads map[string]HeadView, from time.Time) (PreviewView, map[string]engine.Paise, error) {
	pv := PreviewView{Lines: []LineView{}, Warnings: []string{}}
	all, err := loadSettings(ctx, tx, cid)
	if err != nil {
		return pv, nil, err
	}
	set := settingsFor(all, e.LocationID)
	stat, err := loadStatutory(ctx, tx, cid, e.State, from)
	if err != nil {
		return pv, nil, err
	}
	fy, _ := financialYear(from.Year(), int(from.Month()))
	regime := engine.Regime(set.DefaultTaxRegime)
	rc, err := loadRegime(ctx, tx, cid, fy, regime)
	if err != nil {
		return pv, nil, err
	}
	res, err := engine.Compute(engine.EmployeeInput{Year: from.Year(), Month: from.Month(), Gender: e.Gender, Heads: defs, Fixed: fixed,
		Settings: engineSettings(set), Statutory: stat, Regime: regime, RegimeCfg: rc})
	if err != nil {
		return pv, nil, httpx.Validation(map[string]string{"components": err.Error()})
	}
	for _, l := range res.Lines {
		name := l.Code
		if h, ok := heads[l.Code]; ok {
			name = h.Name
		} else if n, ok := systemNames[l.Code]; ok {
			name = n
		}
		pv.Lines = append(pv.Lines, LineView{Code: l.Code, Name: name, Type: string(l.Type), AmountPaise: l.Amount, Note: l.Note})
	}
	pv.MonthlyGrossPaise, pv.MonthlyDedPaise, pv.MonthlyNetPaise = res.Gross, res.Deductions, res.Net
	pv.EmployerPaise = res.EmployerCost
	pv.AnnualCTCPaise = (res.Gross + res.EmployerCost) * 12
	if res.Net <= 0 {
		pv.Warnings = append(pv.Warnings, "net pay is zero or negative")
	}
	full, err := engine.ResolveStructure(defs, fixed)
	return pv, full, err
}

var systemNames = func() map[string]string {
	m := map[string]string{}
	for _, h := range defaultHeads {
		m[h.Code] = h.Name
	}
	return m
}()

func (s *Service) PreviewStructure(ctx context.Context, p middleware.Principal, empID uuid.UUID, in StructureInput) (out PreviewView, err error) {
	from, err := parseDate("effective_from", in.EffectiveFrom)
	if err != nil {
		return out, err
	}
	err = s.tx(ctx, p, "salary structure", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		e, err := loadEmployee(ctx, tx, cid, empID)
		if err != nil {
			return err
		}
		heads, err := loadHeads(ctx, tx, cid, true)
		if err != nil {
			return err
		}
		defs, fixed, used, _, err := resolveComponents(in.Components, heads)
		if err != nil {
			return err
		}
		out, _, err = s.previewStructure(ctx, tx, cid, e, defs, fixed, used, from)
		return err
	})
	return
}

const structCols = `id, to_char(effective_from,'YYYY-MM-DD'), to_char(effective_to,'YYYY-MM-DD'), annual_ctc_paise, monthly_gross_paise, monthly_net_paise, note`

func scanStructure(r pgx.Row) (StructureView, error) {
	var v StructureView
	err := r.Scan(&v.ID, &v.EffectiveFrom, &v.EffectiveTo, &v.AnnualCTCPaise, &v.MonthlyGrossPaise, &v.MonthlyNetPaise, &v.Note)
	return v, err
}

func loadComponents(ctx context.Context, tx pgx.Tx, structID uuid.UUID) ([]ComponentView, error) {
	rows, err := tx.Query(ctx, `SELECT c.salary_head_id, h.code, h.name, c.amount_paise, c.formula_override FROM employee_salary_components c
		JOIN salary_heads h ON h.id = c.salary_head_id WHERE c.structure_id=$1 ORDER BY h.display_order, h.code`, structID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ComponentView{}
	for rows.Next() {
		var c ComponentView
		if err := rows.Scan(&c.HeadID, &c.HeadCode, &c.HeadName, &c.AmountPaise, &c.FormulaOverride); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func loadHistory(ctx context.Context, tx pgx.Tx, cid, empID uuid.UUID) (StructureHistory, error) {
	h := StructureHistory{EmployeeID: empID, History: []StructureView{}}
	rows, err := tx.Query(ctx, `SELECT `+structCols+` FROM employee_salary_structures WHERE company_id=$1 AND employee_id=$2 AND is_active ORDER BY effective_from DESC`, cid, empID)
	if err != nil {
		return h, err
	}
	for rows.Next() {
		v, err := scanStructure(rows)
		if err != nil {
			rows.Close()
			return h, err
		}
		h.History = append(h.History, v)
	}
	rows.Close()
	for i := range h.History {
		if h.History[i].EffectiveTo == nil {
			c := h.History[i]
			if c.Components, err = loadComponents(ctx, tx, c.ID); err != nil {
				return h, err
			}
			h.Current = &c
			break
		}
	}
	return h, nil
}

func (s *Service) GetStructure(ctx context.Context, p middleware.Principal, empID uuid.UUID) (out StructureHistory, err error) {
	err = s.tx(ctx, p, "salary structure", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		if _, err := loadEmployee(ctx, tx, cid, empID); err != nil {
			return err
		}
		out, err = loadHistory(ctx, tx, cid, empID)
		return err
	})
	return
}

// MyStructure is the employee self-service view of the current structure.
func (s *Service) MyStructure(ctx context.Context, p middleware.Principal) (out StructureHistory, err error) {
	err = s.tx(ctx, p, "salary structure", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		id, err := employeeOf(ctx, tx, p)
		if err != nil {
			return err
		}
		out, err = loadHistory(ctx, tx, cid, id)
		return err
	})
	return
}

// AssignStructure fixes or revises an employee's salary from an effective date. The
// previous open structure is closed the day before. A revision that reaches back into
// periods already processed queues the difference as arrears.
func (s *Service) AssignStructure(ctx context.Context, p middleware.Principal, empID uuid.UUID, in StructureInput) (out StructureHistory, err error) {
	from, err := parseDate("effective_from", in.EffectiveFrom)
	if err != nil {
		return out, err
	}
	err = s.tx(ctx, p, "salary structure", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		e, err := loadEmployee(ctx, tx, cid, empID)
		if err != nil {
			return err
		}
		if from.Before(e.DOJ) {
			return httpx.Validation(map[string]string{"effective_from": "cannot be before the date of joining (" + e.DOJ.Format("2006-01-02") + ")"})
		}
		heads, err := loadHeads(ctx, tx, cid, true)
		if err != nil {
			return err
		}
		defs, fixed, used, comps, err := resolveComponents(in.Components, heads)
		if err != nil {
			return err
		}
		pv, full, err := s.previewStructure(ctx, tx, cid, e, defs, fixed, used, from)
		if err != nil {
			return err
		}
		if pv.MonthlyGrossPaise <= 0 {
			return httpx.Validation(map[string]string{"components": "the structure must have a positive gross"})
		}
		prev, perr := scanStructure(tx.QueryRow(ctx, `SELECT `+structCols+` FROM employee_salary_structures WHERE company_id=$1 AND employee_id=$2 AND is_active AND effective_to IS NULL FOR UPDATE`, cid, empID))
		hasPrev := perr == nil
		if perr != nil && perr != pgx.ErrNoRows {
			return perr
		}
		if hasPrev {
			pf, _ := time.Parse("2006-01-02", prev.EffectiveFrom)
			if !from.After(pf) {
				return httpx.Conflict("the new structure must start after the current one (" + prev.EffectiveFrom + ")")
			}
			if _, err := tx.Exec(ctx, `UPDATE employee_salary_structures SET effective_to = $2::date - 1 WHERE id=$1`, prev.ID, from); err != nil {
				return err
			}
		}
		var sid uuid.UUID
		if err := tx.QueryRow(ctx, `INSERT INTO employee_salary_structures (company_id, employee_id, effective_from, annual_ctc_paise, monthly_gross_paise, monthly_net_paise, note, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,''),$8) RETURNING id`, cid, empID, from, pv.AnnualCTCPaise, pv.MonthlyGrossPaise, pv.MonthlyNetPaise, in.Note, p.UserID).Scan(&sid); err != nil {
			return err
		}
		for code, c := range comps {
			h := used[code]
			amt := full[code]
			if _, err := tx.Exec(ctx, `INSERT INTO employee_salary_components (company_id, structure_id, salary_head_id, amount_paise, formula_override) VALUES ($1,$2,$3,$4,$5)`,
				cid, sid, h.ID, amt, nullIfBlank(c.FormulaOverride)); err != nil {
				return err
			}
		}
		if hasPrev {
			if err := queueRevisionArrears(ctx, tx, cid, empID, from, pv.MonthlyGrossPaise-prev.MonthlyGrossPaise, p.UserID); err != nil {
				return err
			}
		}
		var pvAny any
		if hasPrev {
			pvAny = prev
		}
		if err := auditLog(ctx, q, cid, "SALARY_FIXED", "employee_salary_structures", sid.String(), pvAny,
			map[string]any{"employee_id": empID, "emp_code": e.Code, "effective_from": in.EffectiveFrom, "monthly_gross_paise": pv.MonthlyGrossPaise, "annual_ctc_paise": pv.AnnualCTCPaise, "components": in.Components}, in.Note); err != nil {
			return err
		}
		out, err = loadHistory(ctx, tx, cid, empID)
		out.Preview = &pv
		return err
	})
	return
}

func nullIfBlank(s *string) *string {
	if s == nil || strings.TrimSpace(*s) == "" {
		return nil
	}
	return s
}

// queueRevisionArrears prices a backdated revision for every already-processed period it touches.
func queueRevisionArrears(ctx context.Context, tx pgx.Tx, cid, empID uuid.UUID, from time.Time, deltaMonthly int64, by uuid.UUID) error {
	if deltaMonthly == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT r.pay_month, r.pay_year, i.paid_days, i.basis_days FROM payroll_runs r JOIN payroll_items i ON i.run_id = r.id
		WHERE r.company_id=$1 AND i.employee_id=$2 AND r.status IN ('PROCESSED','LOCKED','PAID') AND r.cutoff_end_date >= $3 ORDER BY r.pay_year, r.pay_month`, cid, empID, from)
	if err != nil {
		return err
	}
	type per struct {
		m, y, basis int
		paid        float64
	}
	var pers []per
	for rows.Next() {
		var x per
		if err := rows.Scan(&x.m, &x.y, &x.paid, &x.basis); err != nil {
			rows.Close()
			return err
		}
		pers = append(pers, x)
	}
	rows.Close()
	for _, x := range pers {
		amt := engine.Prorate(deltaMonthly, x.basis, int(x.paid*2+0.5), engine.RoundNearestRupee)
		if amt == 0 {
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO payroll_arrears (company_id, employee_id, kind, source_month, source_year, reason, delta_paise, created_by)
			VALUES ($1,$2,'REVISION',$3,$4,$5,$6,$7)`, cid, empID, x.m, x.y, "Salary revision effective "+from.Format("2006-01-02"), amt, by); err != nil {
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Payroll profile (statutory identifiers and bank details)
// ---------------------------------------------------------------------------

type ProfileInput struct {
	PAN         string `json:"pan" binding:"omitempty,len=10"`
	UAN         string `json:"uan" binding:"omitempty,len=12"`
	ESICNo      string `json:"esic_no" binding:"omitempty,min=10,max=17"`
	StateCode   string `json:"state_code" binding:"omitempty,len=2"`
	BankName    string `json:"bank_name" binding:"max=80"`
	BankAccount string `json:"bank_account" binding:"omitempty,min=6,max=20"` // write-only
	IFSC        string `json:"ifsc" binding:"omitempty,len=11"`
}

var (
	panRe  = regexp.MustCompile(`^[A-Z]{5}[0-9]{4}[A-Z]$`)
	ifscRe = regexp.MustCompile(`^[A-Z]{4}0[A-Z0-9]{6}$`)
	uanRe  = regexp.MustCompile(`^[0-9]{12}$`)
	esicRe = regexp.MustCompile(`^[0-9]{10,17}$`)
)

type ProfileView struct {
	EmployeeID      uuid.UUID `json:"employee_id"`
	PAN             *string   `json:"pan"`
	UAN             *string   `json:"uan"`
	ESICNo          *string   `json:"esic_no"`
	StateCode       *string   `json:"state_code"`
	BankName        *string   `json:"bank_name"`
	BankAccountLast *string   `json:"bank_account_last4"`
	IFSC            *string   `json:"ifsc"`
}

func (s *Service) GetProfile(ctx context.Context, p middleware.Principal, empID uuid.UUID) (out ProfileView, err error) {
	out.EmployeeID = empID
	err = s.tx(ctx, p, "payroll profile", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		if _, err := loadEmployee(ctx, tx, cid, empID); err != nil {
			return err
		}
		e := tx.QueryRow(ctx, `SELECT pan, uan, esic_no, state_code::text, bank_name, bank_account_last4, ifsc FROM employee_payroll_profiles WHERE company_id=$1 AND employee_id=$2`, cid, empID).
			Scan(&out.PAN, &out.UAN, &out.ESICNo, &out.StateCode, &out.BankName, &out.BankAccountLast, &out.IFSC)
		if e != nil && e != pgx.ErrNoRows {
			return e
		}
		return nil
	})
	return
}

func (s *Service) PutProfile(ctx context.Context, p middleware.Principal, empID uuid.UUID, in ProfileInput) (out ProfileView, err error) {
	up := strings.ToUpper
	in.PAN, in.IFSC = up(in.PAN), up(in.IFSC)
	bad := map[string]string{}
	if in.PAN != "" && !panRe.MatchString(in.PAN) {
		bad["pan"] = "use the format ABCDE1234F"
	}
	if in.IFSC != "" && !ifscRe.MatchString(in.IFSC) {
		bad["ifsc"] = "use the format HDFC0001234 (4 letters, 0, 6 letters or digits)"
	}
	if in.UAN != "" && !uanRe.MatchString(in.UAN) {
		bad["uan"] = "must be 12 digits"
	}
	if in.ESICNo != "" && !esicRe.MatchString(in.ESICNo) {
		bad["esic_no"] = "must be 10 to 17 digits"
	}
	if len(bad) > 0 {
		return out, httpx.Validation(bad)
	}
	var enc *string
	var last4 *string
	if in.BankAccount != "" {
		if s.Cipher == nil {
			return out, httpx.Unavailable("bank details cannot be stored: encryption key not configured", nil)
		}
		blob, err := s.Cipher.Encrypt([]byte(in.BankAccount), []byte("employee_payroll_profiles.bank_account:"+empID.String()))
		if err != nil {
			return out, httpx.Internal(err)
		}
		e := fmt.Sprintf("%x", blob)
		l := in.BankAccount[len(in.BankAccount)-4:]
		enc, last4 = &e, &l
	}
	err = s.tx(ctx, p, "payroll profile", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		e, err := loadEmployee(ctx, tx, cid, empID)
		if err != nil {
			return err
		}
		prev, _ := s.GetProfileTx(ctx, tx, cid, empID)
		_, err = tx.Exec(ctx, `INSERT INTO employee_payroll_profiles (company_id, employee_id, pan, uan, esic_no, state_code, bank_name, bank_account_enc, bank_account_last4, ifsc)
			VALUES ($1,$2,NULLIF($3,''),NULLIF($4,''),NULLIF($5,''),NULLIF($6,''),NULLIF($7,''),$8,$9,NULLIF($10,''))
			ON CONFLICT (company_id, employee_id) DO UPDATE SET pan=EXCLUDED.pan, uan=EXCLUDED.uan, esic_no=EXCLUDED.esic_no, state_code=EXCLUDED.state_code, bank_name=EXCLUDED.bank_name,
			  bank_account_enc=COALESCE(EXCLUDED.bank_account_enc, employee_payroll_profiles.bank_account_enc),
			  bank_account_last4=COALESCE(EXCLUDED.bank_account_last4, employee_payroll_profiles.bank_account_last4), ifsc=EXCLUDED.ifsc`,
			cid, empID, in.PAN, in.UAN, in.ESICNo, in.StateCode, in.BankName, enc, last4, in.IFSC)
		if err != nil {
			return err
		}
		out, err = s.GetProfileTx(ctx, tx, cid, empID)
		if err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "PAYROLL_PROFILE_UPDATED", "employee_payroll_profiles", empID.String(), prev, out, e.Code)
	})
	return
}

func (s *Service) GetProfileTx(ctx context.Context, tx pgx.Tx, cid, empID uuid.UUID) (out ProfileView, err error) {
	out.EmployeeID = empID
	err = tx.QueryRow(ctx, `SELECT pan, uan, esic_no, state_code::text, bank_name, bank_account_last4, ifsc FROM employee_payroll_profiles WHERE company_id=$1 AND employee_id=$2`, cid, empID).
		Scan(&out.PAN, &out.UAN, &out.ESICNo, &out.StateCode, &out.BankName, &out.BankAccountLast, &out.IFSC)
	if err == pgx.ErrNoRows {
		err = nil
	}
	return
}
