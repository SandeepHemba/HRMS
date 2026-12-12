package payroll

import (
	"context"
	"encoding/json"
	"math"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/engine"
	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// RetroTx is the persistence of the missed-salary (retroactive attendance) pricing.
type RetroTx interface {
	// RetroForUpdate locks and returns an adjustment (domain.ErrNoRows when it does not exist).
	RetroForUpdate(ctx context.Context, id uuid.UUID) (RetroRecord, error)
	// StaleRetroIDs lists open adjustments whose pricing is missing or older than their last attendance edit.
	StaleRetroIDs(ctx context.Context, limit int) ([]uuid.UUID, error)
	// RetroSource loads the source run, its frozen settings and the employee's payslip in it.
	RetroSource(ctx context.Context, runID, employeeID uuid.UUID) (RetroSource, error)
	// RetroRecovered reports whether another adjustment of the same payslip already recovers days.
	RetroRecovered(ctx context.Context, runID, employeeID, except uuid.UUID) (bool, error)
	// RetroEmployee returns the employee row regardless of the pay window.
	RetroEmployee(ctx context.Context, id uuid.UUID) (EmpRow, error)
	// SaveRetroPricing stores the pricing of an OPEN adjustment; it reports false when the
	// adjustment is no longer open (queued, paid or cancelled), in which case nothing is changed.
	SaveRetroPricing(ctx context.Context, id uuid.UUID, p RetroPricing) (bool, error)
	ListRetro(ctx context.Context, status string, id *uuid.UUID) ([]RetroView, error)
	RetroDays(ctx context.Context, id uuid.UUID) ([]RetroDayView, error)

	// ---- disbursement ----
	// QueuedRetro lists queued adjustments not yet included in a run, plus those reserved by the run being built.
	QueuedRetro(ctx context.Context, reserve *uuid.UUID) ([]RetroApply, error)
	ReserveRetro(ctx context.Context, id, run uuid.UUID) error
	// RetroIncluded lists the adjustments a run has reserved.
	RetroIncluded(ctx context.Context, run uuid.UUID) ([]RetroApply, error)
	// SetRetroQueued moves a PENDING adjustment to QUEUED_NEXT_RUN; false when it is not PENDING any more.
	SetRetroQueued(ctx context.Context, id, by uuid.UUID) (bool, error)
	// SetRetroUnqueued returns a queued adjustment to PENDING unless a run past DRAFT holds it. holder is
	// the DRAFT run that had reserved it (nil when none had); ok is false when nothing was changed.
	SetRetroUnqueued(ctx context.Context, id uuid.UUID) (holder *uuid.UUID, ok bool, err error)
	// SetRetroDismissed cancels a PENDING adjustment; false when it is not PENDING any more.
	SetRetroDismissed(ctx context.Context, id uuid.UUID, reason string) (bool, error)
	// PayRetroOffCycle writes the permanent payment record and moves the adjustment PENDING -> PAID atomically.
	PayRetroOffCycle(ctx context.Context, p RetroPayout) (payment uuid.UUID, err error)
	// RecordRunPayments writes one PAID REGULAR_RUN record per payslip with a positive net.
	RecordRunPayments(ctx context.Context, run, by uuid.UUID, mode, reference string, paidOn time.Time, note string) (int, error)
	// SettleRetroForRun marks the adjustments a run included as PAID, linked to the payslip's payment record.
	SettleRetroForRun(ctx context.Context, run, by uuid.UUID) ([]RetroSettled, error)
}

func ptr(v int64) *int64 { return &v }

// RepriceRetro prices (or re-prices) one open adjustment from the source month as it was paid. Adjustments
// that are queued for the next run, paid or cancelled are settled and are refused.
func (s *Service) RepriceRetro(ctx context.Context, a domain.Actor, id uuid.UUID) (out RetroView, err error) {
	err = s.do(ctx, a, "retro adjustment", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		if _, err := s.priceRetro(ctx, tx, cid, id, true); err != nil {
			return err
		}
		v, err := tx.ListRetro(ctx, "", &id)
		if err != nil || len(v) == 0 {
			return domain.ErrNoRows
		}
		out = v[0]
		out.Days, err = tx.RetroDays(ctx, id)
		return err
	})
	return
}

// ListRetro returns the adjustments (optionally of one status). Open adjustments whose pricing is stale are
// re-priced first, so what is listed always reflects the latest attendance edits.
func (s *Service) ListRetro(ctx context.Context, a domain.Actor, status string) (out []RetroView, err error) {
	err = s.do(ctx, a, "retro adjustments", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		if err := s.priceStale(ctx, tx, cid); err != nil {
			return err
		}
		out, err = tx.ListRetro(ctx, status, nil)
		return err
	})
	return
}

// GetRetro returns one adjustment with its dates, re-pricing it first when it is stale.
func (s *Service) GetRetro(ctx context.Context, a domain.Actor, id uuid.UUID) (out RetroView, err error) {
	err = s.do(ctx, a, "retro adjustment", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		if err := s.priceStale(ctx, tx, cid); err != nil {
			return err
		}
		v, err := tx.ListRetro(ctx, "", &id)
		if err != nil {
			return err
		}
		if len(v) == 0 {
			return domain.ErrNoRows
		}
		out = v[0]
		out.Days, err = tx.RetroDays(ctx, id)
		return err
	})
	return
}

// RepriceStaleRetro re-prices every open adjustment that attendance edits have changed since it was
// priced, and returns how many were priced.
func (s *Service) RepriceStaleRetro(ctx context.Context, a domain.Actor) (n int, err error) {
	err = s.do(ctx, a, "retro adjustments", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		ids, err := tx.StaleRetroIDs(ctx, 500)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if _, err := s.priceRetro(ctx, tx, cid, id, false); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	return
}

func (s *Service) priceStale(ctx context.Context, tx Tx, cid uuid.UUID) error {
	ids, err := tx.StaleRetroIDs(ctx, 500)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := s.priceRetro(ctx, tx, cid, id, false); err != nil {
			return err
		}
	}
	return nil
}

// priceRetro is the transactional core. explicit means the caller asked for this very adjustment, so a
// settled one is an error; a stale sweep never sees settled adjustments (they are never "stale").
func (s *Service) priceRetro(ctx context.Context, tx Tx, cid, id uuid.UUID, explicit bool) (RetroPricing, error) {
	rec, err := tx.RetroForUpdate(ctx, id)
	if err != nil {
		return RetroPricing{}, err
	}
	if rec.Status != RetroPending && rec.Status != RetroVoid {
		return RetroPricing{}, domerr.Conflict("this adjustment is " + rec.Status + " and can no longer be re-priced")
	}
	p, err := s.retroPricing(ctx, tx, rec)
	if err != nil {
		return RetroPricing{}, err
	}
	ok, err := tx.SaveRetroPricing(ctx, id, p)
	if err != nil {
		return RetroPricing{}, err
	}
	if !ok {
		return RetroPricing{}, domerr.Conflict("this adjustment was queued, paid or cancelled meanwhile and can no longer be re-priced")
	}
	var net int64
	if p.Net != nil {
		net = *p.Net
	}
	return p, audit(ctx, tx, cid, "PAYROLL_RETRO_PRICED", "payroll_retro_adjustments", id.String(), nil,
		map[string]any{"status": p.Status, "payable_days_delta": rec.DaysDelta, "net_paise": net}, "")
}

// retroPricing computes the pricing of an open adjustment without storing it.
func (s *Service) retroPricing(ctx context.Context, tx Tx, rec RetroRecord) (RetroPricing, error) {
	zero := func() RetroPricing {
		return RetroPricing{Status: RetroVoid, Gross: ptr(0), Statutory: ptr(0), TDS: ptr(0), Net: ptr(0), Taxable: ptr(0), EmployerCost: ptr(0),
			Detail: map[string]any{"note": "attendance edits net to zero; nothing to pay"}}
	}
	if rec.DaysDelta == 0 {
		return zero(), nil
	}
	src, err := tx.RetroSource(ctx, rec.RunID, rec.EmployeeID)
	if err != nil {
		return RetroPricing{}, err
	}
	failed := func(msg string) RetroPricing {
		return RetroPricing{Status: RetroPending, Detail: map[string]any{"error": msg}}
	}
	if src.Item == nil {
		return failed("the employee has no payslip in the source payroll run, so the missed salary cannot be priced"), nil
	}
	emp, err := tx.RetroEmployee(ctx, rec.EmployeeID)
	if err != nil {
		return RetroPricing{}, err
	}

	// the run's frozen settings (days basis, rounding, overtime multiplier) for the employee's location
	set := settingsFor(src.Settings, emp.LocationID)
	if set.DaysBasis == "" {
		all, err := tx.Settings(ctx)
		if err != nil {
			return RetroPricing{}, err
		}
		set = settingsFor(all, emp.LocationID)
	}
	es := engineSettings(set)

	// the salary structure in force at the end of the source month, never a later revision
	heads, err := tx.Heads(ctx, false)
	if err != nil {
		return RetroPricing{}, err
	}
	headBy := map[string]HeadView{}
	for _, h := range heads {
		headBy[h.Code] = h
	}
	structs, err := tx.StructuresInForce(ctx, src.CutoffEnd)
	if err != nil {
		return RetroPricing{}, err
	}
	var st *StructRow
	for i := range structs {
		if structs[i].EmployeeID == rec.EmployeeID {
			st = &structs[i]
		}
	}
	if st == nil {
		return failed("no salary structure was in force for the source month"), nil
	}
	var defs []engine.HeadDef
	fixed := map[string]engine.Paise{}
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

	// statutory configuration effective at the end of the source month
	snap := src.Item.Snapshot
	state := snapStr(snap, "state_code")
	if state == "" {
		if state, err = tx.CompanyState(ctx); err != nil {
			return RetroPricing{}, err
		}
	}
	sc, err := loadStatutory(ctx, tx, state, src.CutoffEnd)
	if err != nil {
		return RetroPricing{}, err
	}

	// the income-tax position the month was paid under
	fy, _ := FinancialYear(src.Year, src.Month)
	regime := engine.Regime(snapStr(snap, "regime"))
	if regime == "" {
		regime = engine.Regime(set.DefaultTaxRegime)
	}
	rc, err := loadRegime(ctx, tx, fy, regime)
	if err != nil {
		return RetroPricing{}, err
	}
	var decl engine.Declaration
	if regime == engine.OldRegime {
		docs, err := tx.DeclarationDocs(ctx, fy)
		if err != nil {
			return RetroPricing{}, err
		}
		for _, d := range docs {
			if d.Emp != rec.EmployeeID {
				continue
			}
			var doc DeclDoc
			switch d.Status {
			case "VERIFIED":
				_ = json.Unmarshal(d.Proven, &doc)
			case "PENDING":
				_ = json.Unmarshal(d.Declared, &doc)
			}
			decl = doc.engine()
		}
	}
	gender := snapStr(snap, "gender")
	if gender == "" {
		gender = emp.Gender
	}
	li := src.Item.LineAmounts
	var retro []engine.RetroPay // missed pay the source run itself had included
	if g, st := li["MISSED_ATT_PAY"]-li["MISSED_ATT_REC"], li["MISSED_ATT_STAT"]-li["MISSED_ATT_STAT_REF"]; g != 0 || st != 0 {
		retro = []engine.RetroPay{{Label: "earlier", Gross: g, Statutory: st}}
	}
	manualRows, err := tx.ManualLines(ctx, src.Month, src.Year)
	if err != nil {
		return RetroPricing{}, err
	}
	var manual []ManualRecord
	for _, r := range manualRows {
		if r.Emp == rec.EmployeeID {
			manual = append(manual, r)
		}
	}
	paid := engine.EmployeeInput{Year: src.Year, Month: time.Month(src.Month), Gender: gender, Heads: defs, Fixed: fixed,
		LOPHalfDays: int(math.Round(src.Item.LOPDays * 2)), OTMinutes: src.Item.OTMinutes,
		ArrearsPaise: li["ARREARS"], ArrearsRecovery: li["ARREARS_REC"], Loan: li["LOAN_DED"], Advance: li["ADVANCE_DED"], Uniform: li["UNIFORM_DED"], Insurance: li["INSURANCE_DED"], Retro: retro, Manual: manualInputs(manual, headBy),
		Settings: es, Statutory: sc, Regime: regime, RegimeCfg: rc, Declaration: decl,
		YTDGross: snapNum(snap, "ytd_gross_paise"), YTDTDS: snapNum(snap, "ytd_tds_paise")}

	delta := int(math.Round(rec.DaysDelta * 2))
	// Someone paid nothing for never being at work lost the weekly offs and holidays too; the first days
	// recovered for that month bring those back with them.
	if rest := int(snapNum(snap, "unworked_rest_half")); rest > 0 && delta > 0 {
		done, err := tx.RetroRecovered(ctx, rec.RunID, rec.EmployeeID, rec.ID)
		if err != nil {
			return RetroPricing{}, err
		}
		if !done {
			delta += rest
		}
	}
	in := engine.RetroInput{Paid: paid, DeltaHalfDays: delta}
	if err := splitLikePaid(ctx, tx, &in, src, rec, headBy, es.DaysBasis); err != nil {
		return RetroPricing{}, err
	}
	res, err := engine.PriceRetro(in)
	if err != nil {
		return failed("calculation failed: " + err.Error()), nil
	}
	if res.AppliedDeltaHalf == 0 {
		z := zero()
		z.Detail = map[string]any{"note": "the recovered days cannot change pay: the month had no loss of pay left to recover (or no days to take away)", "clamped": res.Clamped}
		return z, nil
	}
	lines := make([]map[string]any, 0, len(res.Lines))
	for _, l := range res.Lines {
		lines = append(lines, map[string]any{"code": l.Code, "type": string(l.Type), "amount_paise": l.Amount, "note": l.Note})
	}
	detail := map[string]any{
		"basis": string(es.DaysBasis), "rounding": string(es.Rounding), "basis_days": res.BasisDays,
		"structure_id": st.ID, "structure_monthly_gross_paise": st.Gross, "statutory_state": state, "regime": string(regime), "financial_year": fy,
		"paid_lop_days": float64(res.PaidLOPHalfDays) / 2, "requested_delta_days": rec.DaysDelta, "applied_delta_days": float64(res.AppliedDeltaHalf) / 2,
		"clamped": res.Clamped, "pf_ee_paise": res.PFEE, "esi_ee_paise": res.ESIEE, "pt_paise": res.PT,
		"source_payslip_net_paise": src.Item.Net, "reconstructed_net_paise": res.PaidNet,
		"reconstruction_drift_paise": res.PaidNet - src.Item.Net,
		"tds_basis":                  "marginal tax on a one-time payout; a regular run taxes taxable_paise inside that month's own projection instead",
		"lines":                      lines,
	}
	return RetroPricing{Status: RetroPending, OriginalNet: ptr(src.Item.Net), Gross: ptr(res.Gross), Statutory: ptr(res.Statutory), TDS: ptr(res.TDS),
		Net: ptr(res.Net), Taxable: ptr(res.Taxable), EmployerCost: ptr(res.EmployerCost), Detail: detail}, nil
}

func snapStr(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}

func snapNum(m map[string]any, k string) int64 {
	switch v := m[k].(type) {
	case float64:
		return int64(v)
	case int64:
		return v
	case json.Number:
		n, _ := v.Int64()
		return n
	}
	return 0
}

// splitLikePaid rebuilds the mid-month salary split of the source payslip, and puts each recovered day in
// the part of the month it belongs to, so it is priced at the salary of that date.
func splitLikePaid(ctx context.Context, tx Tx, in *engine.RetroInput, src RetroSource, rec RetroRecord, headBy map[string]HeadView, kind engine.DaysBasis) error {
	segs := snapSegments(src.Item.Snapshot)
	if len(segs) < 2 {
		return nil
	}
	rows, err := tx.StructuresOverlapping(ctx, src.CutoffStart, src.CutoffEnd)
	if err != nil {
		return err
	}
	byID := map[uuid.UUID]StructRow{}
	for _, r := range rows {
		if r.EmployeeID == rec.EmployeeID {
			byID[r.ID] = r
		}
	}
	structs := make([]StructRow, len(segs))
	starts := make([]time.Time, len(segs))
	for i, g := range segs {
		st, ok := byID[g.StructureID]
		if !ok {
			return nil // that salary no longer covers the month: price it at the salary in force at its end
		}
		structs[i] = st
		if starts[i], err = time.Parse("2006-01-02", g.From); err != nil {
			return err
		}
	}
	base := segmentBase(kind, engine.BasisDays(kind, src.Year, time.Month(src.Month)), starts, src.CutoffStart, src.CutoffEnd)
	last := len(segs) - 1
	in.Paid.Heads, in.Paid.Fixed = structureHeads(structs[last], headBy)
	for i := 0; i < last; i++ {
		defs, fixed := structureHeads(structs[i], headBy)
		in.Paid.Earlier = append(in.Paid.Earlier, engine.Segment{Heads: defs, Fixed: fixed, BaseHalf: base[i], LOPHalf: int(math.Round(segs[i].LOPDays * 2))})
	}
	breakdown, _, err := tx.RetroBreakdownOf(ctx, rec.ID, nil)
	if err != nil {
		return err
	}
	in.EarlierDelta = make([]int, last)
	for _, day := range breakdown.Days {
		d, err := time.Parse("2006-01-02", day.Date)
		if err != nil {
			return err
		}
		if i := segmentOf(starts, d); i < last {
			in.EarlierDelta[i] += int(math.Round(day.PayableDelta * 2))
		}
	}
	return nil
}
