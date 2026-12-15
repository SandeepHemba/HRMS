package payroll

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/engine"
	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"

	"github.com/SandeepHemba/HRMS/shared/timeutil"
)

// StructureTx is the persistence behind salary fixation and the payroll profile.
type StructureTx interface {
	Employee(ctx context.Context, id uuid.UUID) (EmpFacts, error)
	// EmployeeByUser resolves the employee profile of a signed-in user.
	EmployeeByUser(ctx context.Context, userID uuid.UUID) (uuid.UUID, error)
	// Structures are an employee's active structures, newest first, without components.
	Structures(ctx context.Context, emp uuid.UUID) ([]StructureView, error)
	StructureComponents(ctx context.Context, structID uuid.UUID) ([]ComponentView, error)
	// OpenStructureForUpdate locks and returns the structure with no end date; nil when none.
	OpenStructureForUpdate(ctx context.Context, emp uuid.UUID) (*StructureView, error)
	CloseStructure(ctx context.Context, id uuid.UUID, from time.Time) error
	InsertStructure(ctx context.Context, emp uuid.UUID, from time.Time, ctc, gross, net int64, note string, by uuid.UUID) (uuid.UUID, error)
	InsertComponent(ctx context.Context, structID, headID uuid.UUID, amount int64, override *string) error
	// SetStructureTemplate records the group template a structure was created from.
	SetStructureTemplate(ctx context.Context, structID, template uuid.UUID) error
	ProcessedPeriods(ctx context.Context, emp uuid.UUID, from time.Time) ([]ProcessedPeriod, error)
	InsertRevisionArrears(ctx context.Context, emp uuid.UUID, month, year int, reason string, delta int64, by uuid.UUID) error

	// Profile returns the stored profile, or an empty one for the employee when none exists.
	Profile(ctx context.Context, emp uuid.UUID) (ProfileView, error)
	UpsertProfile(ctx context.Context, emp uuid.UUID, in ProfileInput, enc, last4 *string) error
}

// employeeOf resolves the employee row of the signed-in user.
func employeeOf(ctx context.Context, tx interface {
	EmployeeByUser(context.Context, uuid.UUID) (uuid.UUID, error)
}, a domain.Actor) (uuid.UUID, error) {
	id, err := tx.EmployeeByUser(ctx, a.UserID)
	if errors.Is(err, domain.ErrNoRows) {
		return uuid.Nil, domerr.Forbidden("no employee profile is linked to this account")
	}
	return id, err
}

// maxComponentPaise caps one monthly component at ₹10 crore so sums can never overflow int64.
const maxComponentPaise = 1_000_000_000

// resolveComponents maps the request onto the company's heads.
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
			return nil, nil, nil, nil, domerr.Validation(map[string]string{key: "amount must be between 0 and ₹10,00,00,000 per month"})
		}
		if !ok || !h.IsActive {
			return nil, nil, nil, nil, domerr.Validation(map[string]string{key: "unknown or inactive salary head"})
		}
		if h.CalcType == "STATUTORY" {
			return nil, nil, nil, nil, domerr.Validation(map[string]string{key: h.Code + " is computed by the system and cannot be part of a structure"})
		}
		if _, dup := used[h.Code]; dup {
			return nil, nil, nil, nil, domerr.Validation(map[string]string{key: h.Code + " appears twice"})
		}
		d := ToDef(h)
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

var systemNames = func() map[string]string {
	m := map[string]string{}
	for _, h := range DefaultHeads {
		m[h.Code] = h.Name
	}
	return m
}()

// previewStructure runs the engine for a full month with no LOP so the admin sees what a
// structure yields: gross, statutory deductions, employer cost and indicative net.
func previewStructure(ctx context.Context, tx Tx, e EmpFacts, defs []engine.HeadDef, fixed map[string]engine.Paise, heads map[string]HeadView, from time.Time) (PreviewView, map[string]engine.Paise, error) {
	pv := PreviewView{Lines: []LineView{}, Warnings: []string{}}
	all, err := tx.Settings(ctx)
	if err != nil {
		return pv, nil, err
	}
	set := settingsFor(all, e.LocationID)
	stat, err := loadStatutory(ctx, tx, e.State, from)
	if err != nil {
		return pv, nil, err
	}
	fy, _ := FinancialYear(from.Year(), int(from.Month()))
	regime := engine.Regime(set.DefaultTaxRegime)
	rc, err := loadRegime(ctx, tx, fy, regime)
	if err != nil {
		return pv, nil, err
	}
	res, err := engine.Compute(engine.EmployeeInput{Year: from.Year(), Month: from.Month(), Gender: e.Gender, Heads: defs, Fixed: fixed,
		Settings: engineSettings(set), Statutory: stat, Regime: regime, RegimeCfg: rc})
	if err != nil {
		return pv, nil, domerr.Validation(map[string]string{"components": err.Error()})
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

func (s *Service) PreviewStructure(ctx context.Context, a domain.Actor, empID uuid.UUID, in StructureInput) (out PreviewView, err error) {
	from, err := parseDate("effective_from", in.EffectiveFrom)
	if err != nil {
		return out, err
	}
	err = s.do(ctx, a, "salary structure", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		e, err := tx.Employee(ctx, empID)
		if err != nil {
			return err
		}
		heads, err := tx.Heads(ctx, true)
		if err != nil {
			return err
		}
		defs, fixed, used, _, err := resolveComponents(in.Components, heads)
		if err != nil {
			return err
		}
		out, _, err = previewStructure(ctx, tx, e, defs, fixed, used, from)
		return err
	})
	return
}

func loadHistory(ctx context.Context, tx Tx, empID uuid.UUID) (StructureHistory, error) {
	h := StructureHistory{EmployeeID: empID, History: []StructureView{}}
	hist, err := tx.Structures(ctx, empID)
	if err != nil {
		return h, err
	}
	h.History = hist
	for i := range h.History {
		if h.History[i].EffectiveTo == nil {
			c := h.History[i]
			if c.Components, err = tx.StructureComponents(ctx, c.ID); err != nil {
				return h, err
			}
			h.Current = &c
			break
		}
	}
	return h, nil
}

func (s *Service) GetStructure(ctx context.Context, a domain.Actor, empID uuid.UUID) (out StructureHistory, err error) {
	err = s.do(ctx, a, "salary structure", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		if _, err := tx.Employee(ctx, empID); err != nil {
			return err
		}
		out, err = loadHistory(ctx, tx, empID)
		return err
	})
	return
}

// MyStructure is the employee self-service view of the current structure.
func (s *Service) MyStructure(ctx context.Context, a domain.Actor) (out StructureHistory, err error) {
	err = s.do(ctx, a, "salary structure", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		id, err := employeeOf(ctx, tx, a)
		if err != nil {
			return err
		}
		out, err = loadHistory(ctx, tx, id)
		return err
	})
	return
}

// AssignStructure fixes or revises an employee's salary from an effective date. The
// previous open structure is closed the day before. A revision that reaches back into
// periods already processed queues the difference as arrears.
func (s *Service) AssignStructure(ctx context.Context, a domain.Actor, empID uuid.UUID, in StructureInput) (out StructureHistory, err error) {
	from, err := parseDate("effective_from", in.EffectiveFrom)
	if err != nil {
		return out, err
	}
	err = s.do(ctx, a, "salary structure", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		e, err := tx.Employee(ctx, empID)
		if err != nil {
			return err
		}
		heads, err := tx.Heads(ctx, true)
		if err != nil {
			return err
		}
		pv, err := fixSalary(ctx, tx, cid, a, e, from, in, heads, nil)
		if err != nil {
			return err
		}
		out, err = loadHistory(ctx, tx, empID)
		out.Preview = &pv
		return err
	})
	return
}

// fixSalary fixes or revises one employee's salary from `from`: it validates the structure, closes the open one the day
// before, stores the new structure with its components, queues arrears for a backdated revision and audits it.
// tmpl is the group template the structure comes from (nil for an individual fixation).
func fixSalary(ctx context.Context, tx Tx, cid uuid.UUID, a domain.Actor, e EmpFacts, from time.Time, in StructureInput, heads []HeadView, tmpl *uuid.UUID) (PreviewView, error) {
	var zero PreviewView
	if from.Before(e.DOJ) {
		return zero, domerr.Validation(map[string]string{"effective_from": "cannot be before the date of joining (" + timeutil.DisplayDate(e.DOJ) + ")"})
	}
	defs, fixed, used, comps, err := resolveComponents(in.Components, heads)
	if err != nil {
		return zero, err
	}
	pv, full, err := previewStructure(ctx, tx, e, defs, fixed, used, from)
	if err != nil {
		return zero, err
	}
	if pv.MonthlyGrossPaise <= 0 {
		return zero, domerr.Validation(map[string]string{"components": "the structure must have a positive gross"})
	}
	prev, err := tx.OpenStructureForUpdate(ctx, e.ID)
	if err != nil {
		return zero, err
	}
	if prev != nil {
		pf, _ := time.Parse("2006-01-02", prev.EffectiveFrom)
		if !from.After(pf) {
			return zero, domerr.Conflict("the new structure must start after the current one (" + prev.EffectiveFrom + ")")
		}
		if err := tx.CloseStructure(ctx, prev.ID, from); err != nil {
			return zero, err
		}
	}
	sid, err := tx.InsertStructure(ctx, e.ID, from, pv.AnnualCTCPaise, pv.MonthlyGrossPaise, pv.MonthlyNetPaise, in.Note, a.UserID)
	if err != nil {
		return zero, err
	}
	for code, c := range comps {
		h := used[code]
		if err := tx.InsertComponent(ctx, sid, h.ID, full[code], nullIfBlank(c.FormulaOverride)); err != nil {
			return zero, err
		}
	}
	if tmpl != nil {
		if err := tx.SetStructureTemplate(ctx, sid, *tmpl); err != nil {
			return zero, err
		}
	}
	if prev != nil {
		if err := queueRevisionArrears(ctx, tx, e.ID, from, pv.MonthlyGrossPaise-prev.MonthlyGrossPaise, a.UserID); err != nil {
			return zero, err
		}
	}
	var pvAny any
	if prev != nil {
		pvAny = *prev
	}
	next := map[string]any{"employee_id": e.ID, "emp_code": e.Code, "effective_from": from.Format("2006-01-02"), "monthly_gross_paise": pv.MonthlyGrossPaise, "annual_ctc_paise": pv.AnnualCTCPaise, "components": in.Components}
	if tmpl != nil {
		next["template_id"] = *tmpl
	}
	return pv, audit(ctx, tx, cid, "SALARY_FIXED", "employee_salary_structures", sid.String(), pvAny, next, in.Note)
}

func nullIfBlank(s *string) *string {
	if s == nil || strings.TrimSpace(*s) == "" {
		return nil
	}
	return s
}

// queueRevisionArrears prices a backdated revision for every already-processed period it touches.
func queueRevisionArrears(ctx context.Context, tx Tx, empID uuid.UUID, from time.Time, deltaMonthly int64, by uuid.UUID) error {
	if deltaMonthly == 0 {
		return nil
	}
	pers, err := tx.ProcessedPeriods(ctx, empID, from)
	if err != nil {
		return err
	}
	for _, x := range pers {
		amt := engine.Prorate(deltaMonthly, x.Basis, int(x.Paid*2+0.5), engine.RoundNearestRupee)
		// the month the revision starts in only owes the days from that date, shared as a regular run does
		if from.After(x.Start) && !from.After(x.End) {
			kind := engine.CalendarDays
			if x.Basis == 26 {
				kind = engine.Fixed26
			}
			share := segmentBase(kind, x.Basis, []time.Time{x.Start, from}, x.Start, x.End)[1]
			amt = engine.Pct(amt, int64(share), int64(x.Basis*2), engine.RoundNearestRupee)
		}
		if amt == 0 {
			continue
		}
		if err := tx.InsertRevisionArrears(ctx, empID, x.Month, x.Year, "Salary revision effective "+timeutil.DisplayDate(from), amt, by); err != nil {
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Payroll profile (statutory identifiers and bank details)
// ---------------------------------------------------------------------------

var (
	panRe  = regexp.MustCompile(`^[A-Z]{5}[0-9]{4}[A-Z]$`)
	ifscRe = regexp.MustCompile(`^[A-Z]{4}0[A-Z0-9]{6}$`)
	uanRe  = regexp.MustCompile(`^[0-9]{12}$`)
	esicRe = regexp.MustCompile(`^[0-9]{10,17}$`)
)

func (s *Service) GetProfile(ctx context.Context, a domain.Actor, empID uuid.UUID) (out ProfileView, err error) {
	out.EmployeeID = empID
	err = s.do(ctx, a, "payroll profile", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		if _, err := tx.Employee(ctx, empID); err != nil {
			return err
		}
		out, err = tx.Profile(ctx, empID)
		return err
	})
	return
}

// MyProfile is the signed-in employee's own statutory and bank details with the identifiers masked.
func (s *Service) MyProfile(ctx context.Context, a domain.Actor) (out ProfileView, err error) {
	err = s.do(ctx, a, "payroll profile", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		id, err := employeeOf(ctx, tx, a)
		if err != nil {
			return err
		}
		out, err = tx.Profile(ctx, id)
		return err
	})
	if err != nil {
		return
	}
	out.PAN, out.UAN, out.ESICNo, out.BankAccountLast = masked(out.PAN), masked(out.UAN), masked(out.ESICNo), prefixed(out.BankAccountLast)
	return
}

// masked keeps the last four characters of an identifier.
func masked(v *string) *string {
	if v == nil || *v == "" {
		return nil
	}
	s := *v
	keep := min(4, len(s)/2)
	m := strings.Repeat("X", len(s)-keep) + s[len(s)-keep:]
	return &m
}

// prefixed marks an already truncated account number as such.
func prefixed(last *string) *string {
	if last == nil || *last == "" {
		return nil
	}
	m := "XXXX" + *last
	return &m
}

func (s *Service) PutProfile(ctx context.Context, a domain.Actor, empID uuid.UUID, in ProfileInput) (out ProfileView, err error) {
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
		return out, domerr.Validation(bad)
	}
	var enc, last4 *string
	if in.BankAccount != "" {
		if s.Cipher == nil {
			return out, domerr.Unavailable("bank details cannot be stored: encryption key not configured", nil)
		}
		blob, err := s.Cipher.Encrypt([]byte(in.BankAccount), []byte("employee_payroll_profiles.bank_account:"+empID.String()))
		if err != nil {
			return out, domerr.Internal(err)
		}
		e := fmt.Sprintf("%x", blob)
		l := in.BankAccount[len(in.BankAccount)-4:]
		enc, last4 = &e, &l
	}
	err = s.do(ctx, a, "payroll profile", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		e, err := tx.Employee(ctx, empID)
		if err != nil {
			return err
		}
		prev, _ := tx.Profile(ctx, empID)
		if err := tx.UpsertProfile(ctx, empID, in, enc, last4); err != nil {
			return err
		}
		if out, err = tx.Profile(ctx, empID); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "PAYROLL_PROFILE_UPDATED", "employee_payroll_profiles", empID.String(), prev, out, e.Code)
	})
	return
}
