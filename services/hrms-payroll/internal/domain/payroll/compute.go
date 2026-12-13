package payroll

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/engine"
)

// ComputeTx loads the inputs of the pay-period pipeline and records the reservations it
// makes against pending arrears, uniform recoveries, loan instalments and program-advance
// recoveries. The loaders read tables owned by sibling services (attendance, leave,
// inventory, insurance) in the same tenant transaction.
type ComputeTx interface {
	Employees(ctx context.Context, start, end time.Time) ([]EmpRow, error)
	StructuresInForce(ctx context.Context, on time.Time) ([]StructRow, error)
	// StructuresOverlapping are the structures in force on any day of the window, oldest first.
	StructuresOverlapping(ctx context.Context, start, end time.Time) ([]StructRow, error)
	Attendance(ctx context.Context, start, end time.Time) ([]AttRecord, error)
	LeaveDays(ctx context.Context, start, end time.Time) ([]LeaveRecord, error)
	PublicHolidays(ctx context.Context, start, end time.Time) ([]HolidayRecord, error)
	YearToDate(ctx context.Context, fromKey, toKey int) ([]YTDRecord, error)
	DeclarationDocs(ctx context.Context, fy string) ([]DeclRecord, error)
	PendingArrears(ctx context.Context, reserve *uuid.UUID) ([]ArrearRecord, error)
	// ManualLines are the one-off lines added to the draft run of a period.
	ManualLines(ctx context.Context, month, year int) ([]ManualRecord, error)
	// ApprovedOT is each employee's payable overtime minutes in the window: only time worked inside a
	// pre-approved slot, on days they were in service.
	ApprovedOT(ctx context.Context, start, end time.Time) (map[uuid.UUID]int, error)
	PendingUniform(ctx context.Context, reserve *uuid.UUID) ([]Balance, error)
	InsurancePremiums(ctx context.Context, start, end time.Time) ([]Premium, error)
	DueInstalments(ctx context.Context, reserve *uuid.UUID, year, month int) ([]Instalment, error)

	// FnfEmployees lists the employees with a full-and-final settlement, and for those whose final salary it
	// pays the first pay period (year*12+month) a payroll run must leave to it.
	FnfEmployees(ctx context.Context) (map[uuid.UUID]int, error)
	// FnfStatus is the state of the employee's settlement, "" when there is none.
	FnfStatus(ctx context.Context, emp uuid.UUID) (string, error)

	ReserveArrear(ctx context.Context, id, run uuid.UUID, delta int64) error
	ReserveUniform(ctx context.Context, id uuid.UUID, take int64, run uuid.UUID) error
	ReserveInstalment(ctx context.Context, kind string, id uuid.UUID, take int64, run uuid.UUID) error
}

// period returns the attendance window of a pay month.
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

type declRow struct {
	Regime, Status string
	Doc            DeclDoc
}

// Computed is the outcome of the pipeline for one pay period.
type Computed struct {
	Start, End time.Time
	Settings   []SettingsView
	Items      []CalcItem
	Skipped    []Skipped
}

var errNoEmployees = fmt.Errorf("no employees in this pay period")

// compute runs the pay-period pipeline for every employee. When reserve is a run id the
// pending arrears it consumes are tagged with that run; otherwise nothing is written.
func (s *Service) compute(ctx context.Context, tx Tx, month, year int, reserve *uuid.UUID) (*Computed, error) {
	return s.computeFor(ctx, tx, month, year, reserve, nil)
}

// finalPay narrows the pipeline to the last salary of one leaving employee: recoveries, held salaries and
// missed-salary adjustments are left out, because the settlement lists them on their own.
type finalPay struct {
	emp          uuid.UUID
	lastDay      time.Time
	otherTaxable int64
}

func (s *Service) computeFor(ctx context.Context, tx Tx, month, year int, reserve *uuid.UUID, final *finalPay) (*Computed, error) {
	all, err := tx.Settings(ctx)
	if err != nil {
		return nil, err
	}
	def := settingsFor(all, nil)
	start, end := period(def, year, month)
	out := &Computed{Start: start, End: end, Settings: all}
	fy, fyStart := FinancialYear(year, month)
	today := s.now().UTC()

	// ---- employees -------------------------------------------------------
	emps, err := tx.Employees(ctx, start, end)
	if err != nil {
		return nil, err
	}
	leaving, err := tx.FnfEmployees(ctx)
	if err != nil {
		return nil, err
	}
	if final != nil {
		var only []EmpRow
		for _, e := range emps {
			if e.ID == final.emp {
				last := final.lastDay
				e.ExitDate = &last
				only = append(only, e)
			}
		}
		emps = only
	}
	compState, err := tx.CompanyState(ctx)
	if err != nil {
		return nil, err
	}
	heads, err := tx.Heads(ctx, false)
	if err != nil {
		return nil, err
	}
	headBy := map[string]HeadView{}
	for _, h := range heads {
		headBy[h.Code] = h
	}

	// ---- structures in force at the end of the window ---------------------
	structs := map[uuid.UUID]*StructRow{}
	srows, err := tx.StructuresInForce(ctx, end)
	if err != nil {
		return nil, err
	}
	for i := range srows {
		structs[srows[i].EmployeeID] = &srows[i]
	}

	windowRows, err := tx.StructuresOverlapping(ctx, start, end)
	if err != nil {
		return nil, err
	}
	windowBy := map[uuid.UUID][]StructRow{}
	for _, r := range windowRows {
		windowBy[r.EmployeeID] = append(windowBy[r.EmployeeID], r)
	}

	// ---- attendance, leave, holidays -------------------------------------
	type att struct {
		status string
		worked int
	}
	attBy := map[uuid.UUID]map[string]att{}
	attRows, err := tx.Attendance(ctx, start, end)
	if err != nil {
		return nil, err
	}
	for _, r := range attRows {
		if attBy[r.Emp] == nil {
			attBy[r.Emp] = map[string]att{}
		}
		attBy[r.Emp][r.Date] = att{r.Status, r.Worked}
	}
	type slot struct{ paid, unpaid int }
	leaveBy := map[uuid.UUID]map[string]*slot{}
	leaveRows, err := tx.LeaveDays(ctx, start, end)
	if err != nil {
		return nil, err
	}
	for _, r := range leaveRows {
		if leaveBy[r.Emp] == nil {
			leaveBy[r.Emp] = map[string]*slot{}
		}
		if leaveBy[r.Emp][r.Date] == nil {
			leaveBy[r.Emp][r.Date] = &slot{}
		}
		if r.Paid {
			leaveBy[r.Emp][r.Date].paid++
		} else {
			leaveBy[r.Emp][r.Date].unpaid++
		}
	}
	holAll := map[string]bool{}
	holLoc := map[uuid.UUID]map[string]bool{}
	holRows, err := tx.PublicHolidays(ctx, start, end)
	if err != nil {
		return nil, err
	}
	for _, h := range holRows {
		if h.Location == nil {
			holAll[h.Date] = true
		} else {
			if holLoc[*h.Location] == nil {
				holLoc[*h.Location] = map[string]bool{}
			}
			holLoc[*h.Location][h.Date] = true
		}
	}

	// ---- YTD, declarations, arrears --------------------------------------
	ytdBy := map[uuid.UUID]YTDRecord{}
	ytdRows, err := tx.YearToDate(ctx, fyStart.Year()*12+int(fyStart.Month()), year*12+month)
	if err != nil {
		return nil, err
	}
	for _, y := range ytdRows {
		ytdBy[y.Emp] = y
	}
	declBy := map[uuid.UUID]declRow{}
	proofMode, err := tx.ProofMode(ctx, fy)
	if err != nil {
		return nil, err
	}
	declRows, err := tx.DeclarationDocs(ctx, fy)
	if err != nil {
		return nil, err
	}
	for _, r := range declRows {
		declBy[r.Emp] = declRow{Regime: r.Regime, Status: r.Status, Doc: r.taxDoc(ProofRequired(proofMode, month))}
	}
	arrBy := map[uuid.UUID][]ArrearRecord{}
	arrRows, err := tx.PendingArrears(ctx, reserve)
	if err != nil {
		return nil, err
	}
	for _, a := range arrRows {
		arrBy[a.Emp] = append(arrBy[a.Emp], a)
	}
	// missed-attendance pay queued for the next regular run: only adjustments of an earlier month, priced when queued
	retroBy := map[uuid.UUID][]RetroApply{}
	retroRows, err := tx.QueuedRetro(ctx, reserve)
	if err != nil {
		return nil, err
	}
	for _, r := range retroRows {
		if r.SourceYear*12+r.SourceMonth < year*12+month {
			retroBy[r.Emp] = append(retroBy[r.Emp], r)
		}
	}

	// Uniform recoveries (owned by hrms-operations): pending balances, FIFO per employee.
	recBy := map[uuid.UUID][]Balance{}
	uniRows, err := tx.PendingUniform(ctx, reserve)
	if err != nil {
		return nil, err
	}
	for _, r := range uniRows {
		recBy[r.Emp] = append(recBy[r.Emp], r)
	}

	// Group-insurance premiums (owned by hrms-operations): the employee share of every active enrollment
	// whose policy is active and in force during the pay period. Recurring, so nothing is reserved.
	insBy := map[uuid.UUID]int64{}
	premRows, err := tx.InsurancePremiums(ctx, start, end)
	if err != nil {
		return nil, err
	}
	for _, p := range premRows {
		insBy[p.Emp] = p.Amount
	}

	// Loan instalments feed LOAN_DED; salary-advance instalments and program-advance recoveries feed
	// ADVANCE_DED. Due or overdue instalments come first, then recoveries, oldest first. Whole rows are reserved FIFO up to what the
	// engine actually deducts.
	loanBy := map[uuid.UUID][]Instalment{}
	loanRows, err := tx.DueInstalments(ctx, reserve, year, month)
	if err != nil {
		return nil, err
	}
	for _, r := range loanRows {
		loanBy[r.Emp] = append(loanBy[r.Emp], r)
	}

	manualBy := map[uuid.UUID][]ManualRecord{}
	manualRows, err := tx.ManualLines(ctx, month, year)
	if err != nil {
		return nil, err
	}
	for _, r := range manualRows {
		manualBy[r.Emp] = append(manualBy[r.Emp], r)
	}

	releasedBy := map[uuid.UUID][]ReleasedHold{}
	released, err := tx.ReleasedHolds(ctx, month, year)
	if err != nil {
		return nil, err
	}
	for _, r := range released {
		releasedBy[r.Emp] = append(releasedBy[r.Emp], r)
	}

	otBy, err := tx.ApprovedOT(ctx, start, end)
	if err != nil {
		return nil, err
	}

	statCache := map[string]engine.Statutory{}
	regimeCache := map[string]engine.RegimeConfig{}

	for _, e := range emps {
		from, inFnf := leaving[e.ID]
		if final == nil && inFnf && from > 0 && year*12+month >= from {
			out.Skipped = append(out.Skipped, Skipped{e.ID, e.Code, e.Name, "the final salary is paid in the full and final settlement"})
			continue
		}
		if inFnf || final != nil { // the settlement pays these
			delete(retroBy, e.ID)
			delete(releasedBy, e.ID)
		}
		if final != nil {
			delete(recBy, e.ID)
			delete(loanBy, e.ID)
		}
		st := structs[e.ID]
		if st == nil {
			out.Skipped = append(out.Skipped, Skipped{e.ID, e.Code, e.Name, "no salary structure in force for this period"})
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
			if sc, err = loadStatutory(ctx, tx, state, end); err != nil {
				return nil, err
			}
			statCache[state] = sc
		}

		// loss of pay in half-days, over the attendance window
		lopHalf, otMin := 0, otBy[e.ID]
		present, lostWorkingDay := false, false
		isOff := func(d time.Time) bool {
			for _, w := range e.WeeklyOff {
				if int(w) == int(d.Weekday()) {
					return true
				}
			}
			return false
		}
		split := revisedStructures(windowBy[e.ID], start, end)
		starts := segmentStarts(split, start)
		segLOP := make([]int, len(split))
		for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
			ds := d.Format("2006-01-02")
			if d.Before(e.DOJ) || (e.ExitDate != nil && d.After(*e.ExitDate)) {
				lopHalf += 2
				if split != nil {
					segLOP[segmentOf(starts, d)] += 2
				}
				continue
			}
			a, hasAtt := attBy[e.ID][ds]
			in := dayInput{Rest: isOff(d) || holAll[ds] || (e.LocationID != nil && holLoc[*e.LocationID][ds]), Future: d.After(today)}
			if hasAtt {
				in.Status = a.status
			}
			if lv := leaveBy[e.ID][ds]; lv != nil {
				in.Paid, in.Unpaid = lv.paid, lv.unpaid
			}
			lop, here := dayLOP(in)
			lopHalf += lop
			if split != nil {
				segLOP[segmentOf(starts, d)] += lop
			}
			present = present || here
			lostWorkingDay = lostWorkingDay || (lop > 0 && !in.Rest)
		}
		ownLOP := min(lopHalf, basis*2)
		lopHalf = monthLOP(lopHalf, basis, present, lostWorkingDay)
		unworkedRest := lopHalf - ownLOP // weekly offs and holidays forfeited because no day was worked

		// structure -> heads
		defs, fixed := structureHeads(*st, headBy)

		// arrears
		var posArrears, negArrears int64
		var ids []uuid.UUID
		for _, a := range arrBy[e.ID] {
			amt := a.Delta
			if a.Kind == "ATTENDANCE" {
				// per day of the month the attendance belongs to, not of the month that settles it
				half := int(math.Round(a.LOP * 2))
				amt = -engine.Pct(st.Gross, int64(half), int64(engine.BasisDays(es.DaysBasis, a.SourceYear, time.Month(a.SourceMonth))*2), engine.Rounding(set.RoundingMode))
			}
			ids = append(ids, a.ID)
			if amt >= 0 {
				posArrears += amt
			} else {
				negArrears += -amt
			}
			if reserve != nil {
				if err := tx.ReserveArrear(ctx, a.ID, *reserve, amt); err != nil {
					return nil, err
				}
			}
		}
		net := posArrears - negArrears
		in := engine.EmployeeInput{Year: year, Month: time.Month(month), Gender: e.Gender, Heads: defs, Fixed: fixed, LOPHalfDays: lopHalf, OTMinutes: otMin,
			Settings: es, Statutory: sc}
		in.Insurance = insBy[e.ID]
		var base []int
		if split != nil {
			base = segmentBase(es.DaysBasis, engine.BasisDays(es.DaysBasis, year, time.Month(month)), starts, start, end)
			last := split[len(split)-1]
			in.Heads, in.Fixed = structureHeads(last, headBy)
			for i, s := range split[:len(split)-1] {
				d, f := structureHeads(s, headBy)
				in.Earlier = append(in.Earlier, engine.Segment{Heads: d, Fixed: f, BaseHalf: base[i], LOPHalf: segLOP[i]})
			}
		}
		in.Manual = manualInputs(manualBy[e.ID], headBy)
		for i, h := range releasedBy[e.ID] {
			code := releasedHoldCode
			if i > 0 {
				code += "_" + strconv.Itoa(i+1)
			}
			in.Manual = append(in.Manual, engine.ManualLine{Code: code, Name: releaseLabel(h), Type: engine.Earning, Amount: h.Net, Note: "net salary that was on hold"})
		}
		for _, r := range recBy[e.ID] {
			in.Uniform += r.Amount
		}
		for _, r := range loanBy[e.ID] {
			if r.Advance {
				in.Advance += r.Balance
			} else {
				in.Loan += r.Balance
			}
		}
		for _, r := range retroBy[e.ID] {
			in.Retro = append(in.Retro, engine.RetroPay{Label: time.Month(r.SourceMonth).String()[:3] + " " + strconv.Itoa(r.SourceYear), Gross: r.Gross, Statutory: r.Statutory})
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
			if rc, err = loadRegime(ctx, tx, fy, regime); err != nil {
				return nil, err
			}
			regimeCache[rk] = rc
		}
		in.Regime, in.RegimeCfg = regime, rc
		if regime == engine.OldRegime {
			in.Declaration = d.Doc.engine()
		}
		y := ytdBy[e.ID]
		in.YTDGross, in.YTDTDS = y.Gross, y.TDS
		if final != nil {
			in.Final, in.OtherTaxable = true, final.otherTaxable
		}

		res, err := engine.Compute(in)
		if err != nil {
			out.Skipped = append(out.Skipped, Skipped{e.ID, e.Code, e.Name, "calculation failed: " + err.Error()})
			continue
		}
		if reserve != nil {
			for _, h := range releasedBy[e.ID] {
				if err := tx.ReserveHold(ctx, h.ID, *reserve); err != nil {
					return nil, err
				}
			}
			for _, r := range retroBy[e.ID] {
				if err := tx.ReserveRetro(ctx, r.ID, *reserve); err != nil {
					return nil, err
				}
			}
			// The engine caps the deduction at what is left of the pay; reserve only that much, oldest first.
			var left int64
			for _, l := range res.Lines {
				if l.Code == "UNIFORM_DED" {
					left = l.Amount
				}
			}
			for _, r := range recBy[e.ID] {
				take := min(r.Amount, left)
				left -= take
				if err := tx.ReserveUniform(ctx, r.ID, take, *reserve); err != nil {
					return nil, err
				}
			}
			var loanLeft, advanceLeft int64
			for _, l := range res.Lines {
				switch l.Code {
				case "LOAN_DED":
					loanLeft = l.Amount
				case "ADVANCE_DED":
					advanceLeft = l.Amount
				}
			}
			for _, r := range loanBy[e.ID] {
				pool := &loanLeft
				if r.Advance {
					pool = &advanceLeft
				}
				take := min(r.Balance, *pool)
				*pool -= take
				if err := tx.ReserveInstalment(ctx, r.Kind, r.ID, take, *reserve); err != nil {
					return nil, err
				}
			}
		}
		it := CalcItem{Emp: e, LOPDays: float64(lopHalf) / 2, PaidDays: float64(res.PayableHalfDays) / 2, OTMinutes: otMin, Basis: res.BasisDays,
			Gross: res.Gross, Taxable: res.TaxableGross, Deduct: res.Deductions, Net: res.Net, EmployerCost: res.EmployerCost, ArrearsIDs: ids, ArrearsNet: net}
		for i, half := range res.SegmentHalfDays {
			to := end
			if i+1 < len(starts) {
				to = starts[i+1].AddDate(0, 0, -1)
			}
			it.Segments = append(it.Segments, PaySegment{StructureID: split[i].ID, EffectiveFrom: split[i].From.Format("2006-01-02"),
				From: starts[i].Format("2006-01-02"), To: to.Format("2006-01-02"), PaidDays: float64(half) / 2,
				LOPDays: float64(min(segLOP[i], base[i])) / 2, MonthlyGross: split[i].Gross})
		}
		order := map[string]int{}
		for _, h := range heads {
			order[h.Code] = h.DisplayOrder
		}
		for _, l := range res.Lines {
			name := systemNames[l.Code]
			if h, ok := headBy[l.Code]; ok {
				name = h.Name
			}
			if l.Name != "" {
				name = l.Name
			}
			if name == "" {
				name = l.Code
			}
			it.Lines = append(it.Lines, CalcLine{Code: l.Code, Name: name, Type: string(l.Type), Amount: l.Amount, Note: l.Note, Order: order[l.Code]})
			if l.Code == "TDS" {
				it.TDS = l.Amount
			}
		}
		if res.Net <= 0 {
			it.Warnings = append(it.Warnings, "net pay is zero")
		}
		var unrecovered int64 // over-payments still owed: carried to the next run as arrears when this run is locked
		for _, l := range res.Shortfall {
			name := l.Name
			if h, ok := headBy[l.Code]; ok {
				name = h.Name
			} else if name == "" {
				name = systemNames[l.Code]
			}
			outcome := "it has not been deducted"
			switch l.Code {
			case "ARREARS_REC", "MISSED_ATT_REC":
				unrecovered += l.Amount
				outcome = "it is carried to the next payroll run"
			case "LOAN_DED", "ADVANCE_DED", "UNIFORM_DED":
				outcome = "it stays outstanding"
			}
			it.Warnings = append(it.Warnings, fmt.Sprintf("Rs %d.%02d of %s is more than the pay covers: %s", l.Amount/100, l.Amount%100, name, outcome))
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
			"regime": string(regime), "financial_year": fy, "ytd_gross_paise": y.Gross, "ytd_tds_paise": y.TDS,
			"segments":      it.Segments,
			"pf_wage_paise": res.PFWage, "esi_wage_paise": res.ESIWage, "taxable_gross_paise": res.TaxableGross,
			"epf":       map[string]int64{"ee": res.EPF.EE, "er": res.EPF.ER, "eps": res.EPF.EPS, "epf_er": res.EPF.EPFER, "admin": res.EPF.Admin, "edli": res.EPF.EDLI, "wage": res.EPF.Wage},
			"tds":       map[string]int64{"projected_gross_paise": res.TDS.ProjectedGross, "taxable_paise": res.TDS.Taxable, "annual_tax_paise": res.TDS.AnnualTax},
			"pay_month": month, "pay_year": year, "email": e.Email,
		}
		if len(it.Warnings) > 0 {
			it.Snapshot["warnings"] = it.Warnings
		}
		if unrecovered > 0 {
			it.Snapshot["unrecovered_paise"] = unrecovered
		}
		if unworkedRest > 0 {
			it.Snapshot["unworked_rest_half"] = unworkedRest
		}
		if len(retroBy[e.ID]) > 0 {
			ids := make([]uuid.UUID, 0, len(retroBy[e.ID]))
			for _, r := range retroBy[e.ID] {
				ids = append(ids, r.ID)
			}
			it.Snapshot["retro_adjustment_ids"] = ids
		}
		out.Items = append(out.Items, it)
	}
	if len(out.Items) == 0 && len(emps) == 0 {
		return out, fmt.Errorf("%w", errNoEmployees)
	}
	return out, nil
}

// IsNoEmployees reports whether err means the pay period had nobody on the roll.
func IsNoEmployees(err error) bool { return errors.Is(err, errNoEmployees) }

// structureHeads turns a stored structure into the engine's head definitions and fixed amounts. A head
// deactivated after the structure was fixed still pays: deactivation only stops new use.
func structureHeads(st StructRow, headBy map[string]HeadView) (defs []engine.HeadDef, fixed map[string]engine.Paise) {
	fixed = map[string]engine.Paise{}
	for _, c := range st.Comps {
		h, ok := headBy[c.Code]
		if !ok {
			continue
		}
		d := ToDef(h)
		if c.Override != nil && *c.Override != "" {
			d.Calc, d.Formula = engine.CalcFormula, *c.Override
		}
		defs = append(defs, d)
		if d.Calc == engine.CalcFixed {
			fixed[c.Code] = c.Amount
		}
	}
	return
}
