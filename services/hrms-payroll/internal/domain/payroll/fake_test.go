package payroll

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
)

// fakeTx is an in-memory Tx. Only the methods a test exercises are implemented; any other
// call panics on the embedded nil interface, which keeps tests honest about their inputs.
type fakeTx struct {
	Tx

	settings  []SettingsView
	heads     []HeadView
	openRuns  int
	otherOpen int
	runs      map[uuid.UUID]*RunView
	employee  EmpFacts
	open      *StructureView

	// calculation inputs
	emps     []EmpRow
	structs  []StructRow
	att      []AttRecord
	arrears  []ArrearRecord
	uniform  []Balance
	insts    []Instalment
	reserved map[string]int64 // "kind:id" -> amount reserved
	audits   []string
	inserted []string
}

func newFake() *fakeTx {
	return &fakeTx{
		settings: []SettingsView{{ID: uuid.New(), DaysBasis: "CALENDAR_DAYS", RoundingMode: "NEAREST_RUPEE", AttendanceCutoffDay: 31, DefaultTaxRegime: "NEW", OTMultiplierBP: 20000}},
		runs:     map[uuid.UUID]*RunView{}, reserved: map[string]int64{},
	}
}

func (f *fakeTx) Audit(_ context.Context, e domain.AuditEntry) error {
	f.audits = append(f.audits, e.Action)
	return nil
}
func (f *fakeTx) Settings(context.Context) ([]SettingsView, error) { return f.settings, nil }
func (f *fakeTx) OpenRuns(context.Context) (int, error)            { return f.openRuns, nil }
func (f *fakeTx) OtherOpenRuns(context.Context, int, int) (int, error) {
	return f.otherOpen, nil
}
func (f *fakeTx) Heads(_ context.Context, activeOnly bool) ([]HeadView, error) {
	var out []HeadView
	for _, h := range f.heads {
		if !activeOnly || h.IsActive {
			out = append(out, h)
		}
	}
	return out, nil
}
func (f *fakeTx) HeadForUpdate(_ context.Context, id uuid.UUID) (HeadView, error) {
	for _, h := range f.heads {
		if h.ID == id {
			return h, nil
		}
	}
	return HeadView{}, domain.ErrNoRows
}
func (f *fakeTx) HeadUsage(context.Context, uuid.UUID) (int, error) { return 0, nil }
func (f *fakeTx) DeactivateHead(context.Context, uuid.UUID) error {
	f.inserted = append(f.inserted, "deactivate")
	return nil
}
func (f *fakeTx) DeleteHead(context.Context, uuid.UUID) error {
	f.inserted = append(f.inserted, "delete")
	return nil
}
func (f *fakeTx) InsertSlab(context.Context, SlabInput) (SlabView, error) { return SlabView{}, nil }
func (f *fakeTx) UpsertParams(_ context.Context, in ParamsView) (ParamsView, error) {
	return in, nil
}
func (f *fakeTx) ParamsAt(context.Context, string, string) (*ParamsView, error) { return nil, nil }
func (f *fakeTx) TaxSlabs(context.Context, string) ([]SlabView, error)          { return nil, nil }
func (f *fakeTx) StatutoryRows(context.Context, string, time.Time) ([]StatRow, error) {
	return nil, nil
}
func (f *fakeTx) CompanyState(context.Context) (string, error) { return "29", nil }

func (f *fakeTx) Employee(context.Context, uuid.UUID) (EmpFacts, error) { return f.employee, nil }
func (f *fakeTx) OpenStructureForUpdate(context.Context, uuid.UUID) (*StructureView, error) {
	return f.open, nil
}

func (f *fakeTx) RunForPeriodUpdate(_ context.Context, m, y int) (*RunKey, error) {
	for _, r := range f.runs {
		if r.PayMonth == m && r.PayYear == y {
			return &RunKey{ID: r.ID, Status: r.Status}, nil
		}
	}
	return nil, nil
}
func (f *fakeTx) RunForUpdate(_ context.Context, id uuid.UUID) (RunView, error) {
	if r, ok := f.runs[id]; ok {
		return *r, nil
	}
	return RunView{}, domain.ErrNoRows
}
func (f *fakeTx) Run(ctx context.Context, id uuid.UUID) (RunView, error) {
	return f.RunForUpdate(ctx, id)
}
func (f *fakeTx) RunPeriod(_ context.Context, id uuid.UUID) (string, int, int, error) {
	r, ok := f.runs[id]
	if !ok {
		return "", 0, 0, domain.ErrNoRows
	}
	return r.Status, r.PayMonth, r.PayYear, nil
}
func (f *fakeTx) MarkPaid(_ context.Context, id uuid.UUID) (RunView, error) {
	f.runs[id].Status = "PAID"
	return *f.runs[id], nil
}

// ---- calculation inputs ----------------------------------------------------

func (f *fakeTx) Employees(context.Context, time.Time, time.Time) ([]EmpRow, error) {
	return f.emps, nil
}
func (f *fakeTx) StructuresInForce(context.Context, time.Time) ([]StructRow, error) {
	return f.structs, nil
}
func (f *fakeTx) Attendance(context.Context, time.Time, time.Time) ([]AttRecord, error) {
	return f.att, nil
}
func (f *fakeTx) LeaveDays(context.Context, time.Time, time.Time) ([]LeaveRecord, error) {
	return nil, nil
}
func (f *fakeTx) PublicHolidays(context.Context, time.Time, time.Time) ([]HolidayRecord, error) {
	return nil, nil
}
func (f *fakeTx) YearToDate(context.Context, int, int) ([]YTDRecord, error)     { return nil, nil }
func (f *fakeTx) DeclarationDocs(context.Context, string) ([]DeclRecord, error) { return nil, nil }
func (f *fakeTx) PendingArrears(context.Context, *uuid.UUID) ([]ArrearRecord, error) {
	return f.arrears, nil
}
func (f *fakeTx) PendingUniform(context.Context, *uuid.UUID) ([]Balance, error) {
	return f.uniform, nil
}
func (f *fakeTx) InsurancePremiums(context.Context, time.Time, time.Time) ([]Premium, error) {
	return nil, nil
}
func (f *fakeTx) DueInstalments(context.Context, *uuid.UUID, int, int) ([]Instalment, error) {
	return f.insts, nil
}
func (f *fakeTx) ReserveArrear(_ context.Context, id, _ uuid.UUID, delta int64) error {
	f.reserved["arrear:"+id.String()] = delta
	return nil
}
func (f *fakeTx) ReserveUniform(_ context.Context, id uuid.UUID, take int64, _ uuid.UUID) error {
	f.reserved["uniform:"+id.String()] = take
	return nil
}
func (f *fakeTx) ReserveInstalment(_ context.Context, kind string, id uuid.UUID, take int64, _ uuid.UUID) error {
	f.reserved[kind+":"+id.String()] = take
	return nil
}

type fakeUoW struct{ tx Tx }

func (u fakeUoW) Do(ctx context.Context, _ domain.Actor, _ string, fn func(context.Context, Tx) error) error {
	return fn(ctx, u.tx)
}

// ---- missed-attendance disbursement (nothing queued unless a test says so) ----

func (f *fakeTx) QueuedRetro(context.Context, *uuid.UUID) ([]RetroApply, error) { return nil, nil }
func (f *fakeTx) ReserveRetro(context.Context, uuid.UUID, uuid.UUID) error      { return nil }
func (f *fakeTx) ManualLines(context.Context, int, int) ([]ManualRecord, error) { return nil, nil }
func (f *fakeTx) ApprovedOT(context.Context, time.Time, time.Time) (map[uuid.UUID]int, error) {
	return nil, nil
}
func (f *fakeTx) RetroIncluded(context.Context, uuid.UUID) ([]RetroApply, error) { return nil, nil }
func (f *fakeTx) RecordRunPayments(context.Context, uuid.UUID, uuid.UUID, string, string, time.Time, string) (int, error) {
	return 0, nil
}
func (f *fakeTx) SettleRetroForRun(context.Context, uuid.UUID, uuid.UUID) ([]RetroSettled, error) {
	return nil, nil
}
func (f *fakeTx) ReleasedHolds(context.Context, int, int) ([]ReleasedHold, error) { return nil, nil }
func (f *fakeTx) ReserveHold(context.Context, uuid.UUID, uuid.UUID) error         { return nil }
func (f *fakeTx) ApplyHolds(context.Context, uuid.UUID) error                     { return nil }
func (f *fakeTx) SettleHolds(context.Context, uuid.UUID) error                    { return nil }
func (f *fakeTx) StructuresOverlapping(context.Context, time.Time, time.Time) ([]StructRow, error) {
	return f.structs, nil
}
func (f *fakeTx) ProofMode(context.Context, string) (string, error)                { return ProofModeOff, nil }
func (f *fakeTx) FnfStatus(context.Context, uuid.UUID) (string, error)             { return "", nil }
func (f *fakeTx) FnfEmployees(context.Context) (map[uuid.UUID]int, error)          { return nil, nil }
func (f *fakeTx) DispatchItems(context.Context, uuid.UUID) ([]DispatchItem, error) { return nil, nil }
func (f *fakeTx) ClaimDispatch(context.Context, uuid.UUID, uuid.UUID, []uuid.UUID) ([]uuid.UUID, error) {
	return nil, nil
}
func (f *fakeTx) HoldClaim(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (bool, error) {
	return false, nil
}
func (f *fakeTx) FinishDispatch(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, string, string, string) error {
	return nil
}
