package payroll

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/engine"
)

// period returns the attendance window and pay-date bounds of a pay month.
func period(set SettingsView, year, month int) (start, end time.Time) {
	dim := func(y int, m time.Month) int { return time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Day() }
	cut := set.AttendanceCutoffDay
	if cut <= 0 {
		cut = 31
	}
	end = time.Date(year, time.Month(month), min(cut, dim(year, time.Month(month))), 0, 0, 0, 0, time.UTC)
	py, pm := year, month-1
	if pm == 0 {
		py, pm = year-1, 12
	}
	start = time.Date(py, time.Month(pm), min(cut, dim(py, time.Month(pm))), 0, 0, 0, 0, time.UTC).AddDate(0, 0, 1)
	return
}

type skipped struct {
	EmployeeID uuid.UUID `json:"employee_id"`
	EmpCode    string    `json:"emp_code"`
	Name       string    `json:"employee_name"`
	Reason     string    `json:"reason"`
}

type calcLine struct {
	Code, Name, Type, Note string
	Amount                 int64
	Order                  int
}

type calcItem struct {
	Emp                    empRow
	PaidDays, LOPDays      float64
	OTMinutes, Basis       int
	Gross, Taxable, Deduct int64
	Net, TDS, EmployerCost int64
	Lines                  []calcLine
	Snapshot               map[string]any
	ArrearsIDs             []uuid.UUID
	ArrearsNet             int64
	Warnings               []string
}

type empRow struct {
	ID                                    uuid.UUID
	Code, Name, Gender, State             string
	LocationID                            *uuid.UUID
	DOJ                                   time.Time
	ExitDate                              *time.Time
	Designation, Department, Email        string
	PAN, UAN, ESIC, BankName, Last4, IFSC string
	WeeklyOff                             []int16
	FullDayMin                            int
}

type structRow struct {
	ID    uuid.UUID
	Gross int64
	Comps []structComp
}
type structComp struct {
	Code     string
	Amount   int64
	Override *string
}

type declRow struct {
	Regime, Status string
	Doc            DeclDoc
}

type computed struct {
	Start, End time.Time
	Settings   []SettingsView
	Items      []calcItem
	Skipped    []skipped
}

// compute runs the pay-period pipeline for every employee. When reserve is a run id the
// pending arrears it consumes are tagged with that run; otherwise nothing is written.
func (s *Service) compute(ctx context.Context, tx pgx.Tx, cid uuid.UUID, month, year int, reserve *uuid.UUID) (*computed, error) {
	all, err := loadSettings(ctx, tx, cid)
	if err != nil {
		return nil, err
	}
	def := settingsFor(all, nil)
	start, end := period(def, year, month)
	out := &computed{Start: start, End: end, Settings: all}
	fy, fyStart := financialYear(year, month)
	today := s.now().UTC()

	// ---- employees -------------------------------------------------------
	rows, err := tx.Query(ctx, `SELECT e.id, e.emp_code, trim(e.first_name || ' ' || e.last_name), COALESCE(e.gender::text,''), e.location_id, COALESCE(p.state_code::text,''),
			e.doj, e.exit_date, COALESCE(dg.name,''), COALESCE(dp.name,''), COALESCE(e.email::text,''),
			COALESCE(p.pan,''), COALESCE(p.uan,''), COALESCE(p.esic_no,''), COALESCE(p.bank_name,''), COALESCE(p.bank_account_last4,''), COALESCE(p.ifsc,''),
			COALESCE(sh.weekly_off, '{0}'::smallint[]), COALESCE(sh.full_day_min, 480)
		FROM employees e
		LEFT JOIN employee_payroll_profiles p ON p.employee_id = e.id
		LEFT JOIN designations dg ON dg.id = e.designation_id
		LEFT JOIN departments dp ON dp.id = e.department_id
		LEFT JOIN shifts sh ON sh.id = e.shift_id
		WHERE e.company_id=$1 AND e.doj <= $3 AND (e.exit_date IS NULL OR e.exit_date >= $2)
		ORDER BY e.emp_code`, cid, start, end)
	if err != nil {
		return nil, err
	}
	var emps []empRow
	for rows.Next() {
		var e empRow
		if err := rows.Scan(&e.ID, &e.Code, &e.Name, &e.Gender, &e.LocationID, &e.State, &e.DOJ, &e.ExitDate, &e.Designation, &e.Department, &e.Email,
			&e.PAN, &e.UAN, &e.ESIC, &e.BankName, &e.Last4, &e.IFSC, &e.WeeklyOff, &e.FullDayMin); err != nil {
			rows.Close()
			return nil, err
		}
		emps = append(emps, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	compState, err := companyState(ctx, tx, cid)
	if err != nil {
		return nil, err
	}
	heads, err := loadHeads(ctx, tx, cid, false)
	if err != nil {
		return nil, err
	}
	headBy := map[string]HeadView{}
	for _, h := range heads {
		headBy[h.Code] = h
	}

	// ---- structures in force at the end of the window ---------------------
	structs := map[uuid.UUID]*structRow{}
	sr, err := tx.Query(ctx, `SELECT s.employee_id, s.id, s.monthly_gross_paise FROM employee_salary_structures s
		WHERE s.company_id=$1 AND s.is_active AND s.effective_from <= $2 AND (s.effective_to IS NULL OR s.effective_to >= $2)`, cid, end)
	if err != nil {
		return nil, err
	}
	byStruct := map[uuid.UUID]*structRow{}
	for sr.Next() {
		var eid uuid.UUID
		var r structRow
		if err := sr.Scan(&eid, &r.ID, &r.Gross); err != nil {
			sr.Close()
			return nil, err
		}
		structs[eid] = &r
		byStruct[r.ID] = &r
	}
	sr.Close()
	cr, err := tx.Query(ctx, `SELECT c.structure_id, h.code, c.amount_paise, c.formula_override FROM employee_salary_components c JOIN salary_heads h ON h.id=c.salary_head_id
		JOIN employee_salary_structures s ON s.id=c.structure_id WHERE c.company_id=$1 AND s.is_active AND s.effective_from <= $2 AND (s.effective_to IS NULL OR s.effective_to >= $2)`, cid, end)
	if err != nil {
		return nil, err
	}
	for cr.Next() {
		var sid uuid.UUID
		var c structComp
		if err := cr.Scan(&sid, &c.Code, &c.Amount, &c.Override); err != nil {
			cr.Close()
			return nil, err
		}
		if st := byStruct[sid]; st != nil {
			st.Comps = append(st.Comps, c)
		}
	}
	cr.Close()

	// ---- attendance, leave, holidays -------------------------------------
	type att struct {
		status string
		worked int
	}
	attBy := map[uuid.UUID]map[string]att{}
	ar, err := tx.Query(ctx, `SELECT employee_id, to_char(business_date,'YYYY-MM-DD'), status::text, worked_min FROM att_daily WHERE company_id=$1 AND business_date BETWEEN $2 AND $3`, cid, start, end)
	if err != nil {
		return nil, err
	}
	for ar.Next() {
		var id uuid.UUID
		var d, st string
		var w int
		if err := ar.Scan(&id, &d, &st, &w); err != nil {
			ar.Close()
			return nil, err
		}
		if attBy[id] == nil {
			attBy[id] = map[string]att{}
		}
		attBy[id][d] = att{st, w}
	}
	ar.Close()
	type slot struct{ paid, unpaid int }
	leaveBy := map[uuid.UUID]map[string]*slot{}
	lr, err := tx.Query(ctx, `SELECT d.employee_id, to_char(d.day,'YYYY-MM-DD'), t.paid FROM leave_days d JOIN leave_applications a ON a.id=d.application_id AND a.status='APPROVED'
		JOIN leave_types t ON t.id=a.leave_type_id WHERE d.company_id=$1 AND d.active AND d.day BETWEEN $2 AND $3`, cid, start, end)
	if err != nil {
		return nil, err
	}
	for lr.Next() {
		var id uuid.UUID
		var d string
		var paid bool
		if err := lr.Scan(&id, &d, &paid); err != nil {
			lr.Close()
			return nil, err
		}
		if leaveBy[id] == nil {
			leaveBy[id] = map[string]*slot{}
		}
		if leaveBy[id][d] == nil {
			leaveBy[id][d] = &slot{}
		}
		if paid {
			leaveBy[id][d].paid++
		} else {
			leaveBy[id][d].unpaid++
		}
	}
	lr.Close()
	holAll := map[string]bool{}
	holLoc := map[uuid.UUID]map[string]bool{}
	hr, err := tx.Query(ctx, `SELECT to_char(holiday_date,'YYYY-MM-DD'), location_id FROM holidays WHERE company_id=$1 AND kind='PUBLIC' AND holiday_date BETWEEN $2 AND $3`, cid, start, end)
	if err != nil {
		return nil, err
	}
	for hr.Next() {
		var d string
		var loc *uuid.UUID
		if err := hr.Scan(&d, &loc); err != nil {
			hr.Close()
			return nil, err
		}
		if loc == nil {
			holAll[d] = true
		} else {
			if holLoc[*loc] == nil {
				holLoc[*loc] = map[string]bool{}
			}
			holLoc[*loc][d] = true
		}
	}
	hr.Close()

	// ---- YTD, declarations, arrears --------------------------------------
	type ytd struct{ gross, tds int64 }
	ytdBy := map[uuid.UUID]ytd{}
	yr, err := tx.Query(ctx, `SELECT i.employee_id, COALESCE(sum(i.taxable_gross_paise),0)::bigint, COALESCE(sum(i.tds_paise),0)::bigint FROM payroll_items i JOIN payroll_runs r ON r.id=i.run_id
		WHERE i.company_id=$1 AND r.status IN ('LOCKED','PAID') AND (r.pay_year*12 + r.pay_month) >= $2 AND (r.pay_year*12 + r.pay_month) < $3 GROUP BY i.employee_id`,
		cid, fyStart.Year()*12+int(fyStart.Month()), year*12+month)
	if err != nil {
		return nil, err
	}
	for yr.Next() {
		var id uuid.UUID
		var y ytd
		if err := yr.Scan(&id, &y.gross, &y.tds); err != nil {
			yr.Close()
			return nil, err
		}
		ytdBy[id] = y
	}
	yr.Close()
	declBy := map[uuid.UUID]declRow{}
	dr, err := tx.Query(ctx, `SELECT employee_id, regime, verification_status, declarations_json, verified_json FROM employee_tax_declarations WHERE company_id=$1 AND financial_year=$2`, cid, fy)
	if err != nil {
		return nil, err
	}
	for dr.Next() {
		var id uuid.UUID
		var d declRow
		var dj, vj []byte
		if err := dr.Scan(&id, &d.Regime, &d.Status, &dj, &vj); err != nil {
			dr.Close()
			return nil, err
		}
		switch d.Status {
		case "VERIFIED":
			_ = json.Unmarshal(vj, &d.Doc)
		case "PENDING":
			_ = json.Unmarshal(dj, &d.Doc)
		}
		declBy[id] = d
	}
	dr.Close()
	type arr struct {
		id    uuid.UUID
		kind  string
		lop   float64
		delta int64
	}
	arrBy := map[uuid.UUID][]arr{}
	rr, err := tx.Query(ctx, `SELECT id, employee_id, kind, lop_delta::float8, delta_paise FROM payroll_arrears WHERE company_id=$1 AND status='PENDING' AND (applied_run_id IS NULL OR applied_run_id IS NOT DISTINCT FROM $2) ORDER BY created_at`, cid, reserve)
	if err != nil {
		return nil, err
	}
	for rr.Next() {
		var a arr
		var eid uuid.UUID
		if err := rr.Scan(&a.id, &eid, &a.kind, &a.lop, &a.delta); err != nil {
			rr.Close()
			return nil, err
		}
		arrBy[eid] = append(arrBy[eid], a)
	}
	rr.Close()

	// Uniform recoveries (owned by hrms-operations): pending balances, FIFO per employee.
	type rec struct {
		id      uuid.UUID
		balance int64
	}
	recBy := map[uuid.UUID][]rec{}
	ur, err := tx.Query(ctx, `SELECT id, employee_id, amount_paise - recovered_paise FROM inv_salary_recoveries
		WHERE company_id=$1 AND status='PENDING' AND amount_paise > recovered_paise AND (payroll_run_id IS NULL OR payroll_run_id IS NOT DISTINCT FROM $2) ORDER BY created_at`, cid, reserve)
	if err != nil {
		return nil, err
	}
	for ur.Next() {
		var r rec
		var eid uuid.UUID
		if err := ur.Scan(&r.id, &eid, &r.balance); err != nil {
			ur.Close()
			return nil, err
		}
		recBy[eid] = append(recBy[eid], r)
	}
	ur.Close()

	// Group-insurance premiums (owned by hrms-operations): the employee share of every active enrollment
	// whose policy is active and in force during the pay period. Recurring, so nothing is reserved.
	insBy := map[uuid.UUID]int64{}
	ir, err := tx.Query(ctx, `SELECT n.employee_id, sum(p.employee_premium_paise)::bigint
		FROM employee_insurance_enrollments n JOIN insurance_policies p ON p.company_id=n.company_id AND p.id=n.policy_id
		WHERE n.company_id=$1 AND n.status='ACTIVE' AND p.is_active AND p.employee_premium_paise > 0 AND p.valid_from <= $3 AND p.valid_to >= $2
		GROUP BY n.employee_id`, cid, start, end)
	if err != nil {
		return nil, err
	}
	for ir.Next() {
		var eid uuid.UUID
		var amt int64
		if err := ir.Scan(&eid, &amt); err != nil {
			ir.Close()
			return nil, err
		}
		insBy[eid] = amt
	}
	ir.Close()

	// Loan instalments and program-advance recoveries feed LOAN_DED: due or overdue instalments of
	// running loans first, then recoveries, oldest first. Whole rows are reserved FIFO up to what the
	// engine actually deducts.
	type lrow struct {
		table   string
		id      uuid.UUID
		balance int64
	}
	loanBy := map[uuid.UUID][]lrow{}
	lr, err = tx.Query(ctx, `SELECT s.id, s.employee_id, s.emi_paise - s.paid_paise FROM loan_repayment_schedule s JOIN employee_loans l ON l.id = s.loan_id
		WHERE s.company_id=$1 AND s.status='PENDING' AND l.status='DISBURSED' AND s.emi_paise > s.paid_paise AND (s.due_year*12 + s.due_month) <= ($3::int*12 + $4::int)
		AND (s.payroll_run_id IS NULL OR s.payroll_run_id IS NOT DISTINCT FROM $2) ORDER BY s.due_year, s.due_month, s.installment_no`, cid, reserve, year, month)
	if err != nil {
		return nil, err
	}
	for lr.Next() {
		var r lrow
		var eid uuid.UUID
		r.table = "loan_repayment_schedule"
		if err := lr.Scan(&r.id, &eid, &r.balance); err != nil {
			lr.Close()
			return nil, err
		}
		loanBy[eid] = append(loanBy[eid], r)
	}
	lr.Close()
	fr, err := tx.Query(ctx, `SELECT id, employee_id, amount_paise - recovered_paise FROM finance_recoveries
		WHERE company_id=$1 AND status='PENDING' AND amount_paise > recovered_paise AND (payroll_run_id IS NULL OR payroll_run_id IS NOT DISTINCT FROM $2) ORDER BY created_at`, cid, reserve)
	if err != nil {
		return nil, err
	}
	for fr.Next() {
		var r lrow
		var eid uuid.UUID
		r.table = "finance_recoveries"
		if err := fr.Scan(&r.id, &eid, &r.balance); err != nil {
			fr.Close()
			return nil, err
		}
		loanBy[eid] = append(loanBy[eid], r)
	}
	fr.Close()

	statCache := map[string]engine.Statutory{}
	regimeCache := map[string]engine.RegimeConfig{}

	for _, e := range emps {
		st := structs[e.ID]
		if st == nil {
			out.Skipped = append(out.Skipped, skipped{e.ID, e.Code, e.Name, "no salary structure in force for this period"})
			continue
		}
		set := settingsFor(all, e.LocationID)
		es := engineSettings(set)
		basis := engine.BasisDays(es.DaysBasis, year, time.Month(month))
		state := e.State
		if state == "" {
			state = compState
		}
		sc, ok := statCache[state]
		if !ok {
			if sc, err = loadStatutory(ctx, tx, cid, state, end); err != nil {
				return nil, err
			}
			statCache[state] = sc
		}

		// loss of pay in half-days, over the attendance window
		lopHalf, otMin := 0, 0
		isOff := func(d time.Time) bool {
			for _, w := range e.WeeklyOff {
				if int(w) == int(d.Weekday()) {
					return true
				}
			}
			return false
		}
		for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
			ds := d.Format("2006-01-02")
			if d.Before(e.DOJ) || (e.ExitDate != nil && d.After(*e.ExitDate)) {
				lopHalf += 2
				continue
			}
			a, hasAtt := attBy[e.ID][ds]
			lv := leaveBy[e.ID][ds]
			unpaidLeave := 0
			if lv != nil {
				unpaidLeave = lv.unpaid
			}
			switch {
			case hasAtt && (a.status == "ABSENT" || a.status == "AUTO_ABSENT"):
				lopHalf += 2
			case hasAtt && a.status == "HALF_DAY":
				lopHalf++
				lopHalf += min(unpaidLeave, 1)
			case hasAtt && a.status == "LEAVE":
				lopHalf += min(unpaidLeave, 2)
			case hasAtt: // PRESENT
				if a.worked > e.FullDayMin {
					otMin += a.worked - e.FullDayMin
				}
			case lv != nil:
				lopHalf += min(unpaidLeave, 2)
			case isOff(d) || holAll[ds] || (e.LocationID != nil && holLoc[*e.LocationID][ds]):
			case d.After(today):
			default:
				lopHalf += 2 // working day with no record
			}
		}
		lopHalf = min(lopHalf, basis*2)

		// structure -> heads
		var defs []engine.HeadDef
		fixed := map[string]engine.Paise{}
		for _, c := range st.Comps {
			h, ok := headBy[c.Code]
			if !ok || !h.IsActive {
				continue
			}
			d := toDef(h)
			if c.Override != nil && *c.Override != "" {
				d.Calc, d.Formula = engine.CalcFormula, *c.Override
			}
			defs = append(defs, d)
			if d.Calc == engine.CalcFixed {
				fixed[c.Code] = c.Amount
			}
		}

		// arrears
		var posArrears, negArrears int64
		var ids []uuid.UUID
		for _, a := range arrBy[e.ID] {
			amt := a.delta
			if a.kind == "ATTENDANCE" {
				half := int(math.Round(a.lop * 2))
				amt = -engine.Pct(st.Gross, int64(half), int64(basis*2), engine.Rounding(set.RoundingMode))
			}
			ids = append(ids, a.id)
			if amt >= 0 {
				posArrears += amt
			} else {
				negArrears += -amt
			}
			if reserve != nil {
				if _, err := tx.Exec(ctx, `UPDATE payroll_arrears SET applied_run_id=$2, delta_paise=$3 WHERE id=$1`, a.id, *reserve, amt); err != nil {
					return nil, err
				}
			}
		}
		net := posArrears - negArrears
		in := engine.EmployeeInput{Year: year, Month: time.Month(month), Gender: e.Gender, Heads: defs, Fixed: fixed, LOPHalfDays: lopHalf, OTMinutes: otMin,
			Settings: es, Statutory: sc}
		in.Insurance = insBy[e.ID]
		for _, r := range recBy[e.ID] {
			in.Uniform += r.balance
		}
		for _, r := range loanBy[e.ID] {
			in.Loan += r.balance
		}
		if net >= 0 {
			in.ArrearsPaise = net
		} else {
			in.ArrearsRecovery = -net
		}
		regime := engine.Regime(set.DefaultTaxRegime)
		d := declBy[e.ID]
		if d.Regime != "" && d.Status != "REJECTED" {
			regime = engine.Regime(d.Regime)
		}
		rk := fy + string(regime)
		rc, ok := regimeCache[rk]
		if !ok {
			if rc, err = loadRegime(ctx, tx, cid, fy, regime); err != nil {
				return nil, err
			}
			regimeCache[rk] = rc
		}
		in.Regime, in.RegimeCfg = regime, rc
		if regime == engine.OldRegime {
			in.Declaration = d.Doc.engine()
		}
		y := ytdBy[e.ID]
		in.YTDGross, in.YTDTDS = y.gross, y.tds

		res, err := engine.Compute(in)
		if err != nil {
			out.Skipped = append(out.Skipped, skipped{e.ID, e.Code, e.Name, "calculation failed: " + err.Error()})
			continue
		}
		if reserve != nil {
			// The engine caps the deduction at what is left of the pay; reserve only that much, oldest first.
			var left int64
			for _, l := range res.Lines {
				if l.Code == "UNIFORM_DED" {
					left = l.Amount
				}
			}
			for _, r := range recBy[e.ID] {
				take := r.balance
				if take > left {
					take = left
				}
				left -= take
				if _, err := tx.Exec(ctx, `UPDATE inv_salary_recoveries SET reserved_paise=$2::bigint, payroll_run_id=CASE WHEN $2::bigint > 0 THEN $3::uuid ELSE NULL END WHERE id=$1`, r.id, take, *reserve); err != nil {
					return nil, err
				}
			}
		}
		if reserve != nil {
			var left int64
			for _, l := range res.Lines {
				if l.Code == "LOAN_DED" {
					left = l.Amount
				}
			}
			for _, r := range loanBy[e.ID] {
				take := r.balance
				if take > left {
					take = left
				}
				left -= take
				if _, err := tx.Exec(ctx, `UPDATE `+r.table+` SET reserved_paise=$2::bigint, payroll_run_id=CASE WHEN $2::bigint > 0 THEN $3::uuid ELSE NULL END WHERE id=$1`, r.id, take, *reserve); err != nil {
					return nil, err
				}
			}
		}
		it := calcItem{Emp: e, LOPDays: float64(lopHalf) / 2, PaidDays: float64(res.PayableHalfDays) / 2, OTMinutes: otMin, Basis: res.BasisDays,
			Gross: res.Gross, Taxable: res.TaxableGross, Deduct: res.Deductions, Net: res.Net, EmployerCost: res.EmployerCost, ArrearsIDs: ids, ArrearsNet: net}
		order := map[string]int{}
		for _, h := range heads {
			order[h.Code] = h.DisplayOrder
		}
		for _, l := range res.Lines {
			name := systemNames[l.Code]
			if h, ok := headBy[l.Code]; ok {
				name = h.Name
			}
			if name == "" {
				name = l.Code
			}
			it.Lines = append(it.Lines, calcLine{Code: l.Code, Name: name, Type: string(l.Type), Amount: l.Amount, Note: l.Note, Order: order[l.Code]})
			if l.Code == "TDS" {
				it.TDS = l.Amount
			}
		}
		if res.Net <= 0 {
			it.Warnings = append(it.Warnings, "net pay is zero")
		}
		if e.PAN == "" && it.TDS > 0 {
			it.Warnings = append(it.Warnings, "TDS deducted but PAN is missing")
		}
		if e.UAN == "" && res.EPF.Wage > 0 {
			it.Warnings = append(it.Warnings, "UAN missing for PF member")
		}
		it.Snapshot = map[string]any{
			"emp_code": e.Code, "employee_name": e.Name, "designation": e.Designation, "department": e.Department, "doj": e.DOJ.Format("2006-01-02"),
			"pan": e.PAN, "uan": e.UAN, "esic_no": e.ESIC, "bank_name": e.BankName, "bank_last4": e.Last4, "ifsc": e.IFSC, "state_code": state, "gender": e.Gender,
			"regime": string(regime), "financial_year": fy, "ytd_gross_paise": y.gross, "ytd_tds_paise": y.tds,
			"pf_wage_paise": res.PFWage, "esi_wage_paise": res.ESIWage, "taxable_gross_paise": res.TaxableGross,
			"epf":       map[string]int64{"ee": res.EPF.EE, "er": res.EPF.ER, "eps": res.EPF.EPS, "epf_er": res.EPF.EPFER, "admin": res.EPF.Admin, "edli": res.EPF.EDLI, "wage": res.EPF.Wage},
			"tds":       map[string]int64{"projected_gross_paise": res.TDS.ProjectedGross, "taxable_paise": res.TDS.Taxable, "annual_tax_paise": res.TDS.AnnualTax},
			"pay_month": month, "pay_year": year, "email": e.Email,
		}
		out.Items = append(out.Items, it)
	}
	if len(out.Items) == 0 && len(emps) == 0 {
		return out, fmt.Errorf("%w", errNoEmployees)
	}
	return out, nil
}

var errNoEmployees = fmt.Errorf("no employees in this pay period")
