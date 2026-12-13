package finance

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

func dt(s string) time.Time { v, _ := time.Parse("2006-01-02", s); return v }

func settlementFake() *fakeTx {
	tx := newFake()
	tx.fnfEmp = FnfEmployee{Status: "ACTIVE", DOJ: dt("2018-01-05"), UserID: uuid.New(), Code: "E1", Name: "Asha", DesignationName: "Engineer"}
	tx.salary = Salary{StructureID: uuid.New(), Gross: 6_000_000}
	tx.basicDA = 3_000_000
	return tx
}

func TestCalcGratuityNoticeAndRecoveries(t *testing.T) {
	tx := settlementFake()
	thirty := 30
	tx.notice = &thirty
	tx.leave = []LeaveBalance{{Code: "EL", Name: "Earned", Max: 10, Balance: 14.5}}
	tx.loanBal = []LoanBalance{{FnfLoanLine: FnfLoanLine{Head: "Loan", OutstandPaise: 400_000}}}
	tx.advRec = []RecoveryLine{{Label: "Conf", Amount: 100_000}}
	tx.uniRec = []RecoveryLine{{Label: "Uniform", Amount: 50_000}}
	served := 15
	c, err := svc(tx).calc(context.Background(), tx, domain.Actor{}, FnfInput{EmployeeID: uuid.New(), LastWorkingDay: "2026-12-31", ExitReason: "better offer", NoticeServedDays: &served}, nil)
	if err != nil {
		t.Fatal(err)
	}
	v := c.v
	// 2018-01-05 to 2026-12-31 is 8 years 11 months: the part year over six months counts
	if v.CompletedYears != 9 || !v.GratuityEligible || v.GratuityPaise != ratio(3_000_000, 15*9, 26) {
		t.Errorf("gratuity: %+v", v)
	}
	if v.NoticeShortfallDays != 15 || v.NoticeRecoveryPaise != 3_000_000 { // half a month of gross
		t.Errorf("notice: %+v", v)
	}
	if v.LeaveEncashmentDays != 10 || v.LeaveEncashmentPaise != ratio(3_000_000, 100, 260) { // capped at 10 days, basic/26
		t.Errorf("leave: %+v", v)
	}
	if v.LoanRecoveryPaise != 400_000 || v.AdvanceRecoveryPaise != 100_000 || v.UniformRecoveryPaise != 50_000 {
		t.Errorf("recoveries: %+v", v)
	}
	if v.TotalRecoveriesPaise != 3_000_000+400_000+100_000+50_000 || v.NetPayablePaise != v.TotalEarningsPaise-v.TotalRecoveriesPaise {
		t.Errorf("totals: %+v", v)
	}
}

func TestCalcGratuityNeedsFiveYearsAndIsCapped(t *testing.T) {
	tx := settlementFake()
	tx.fnfEmp.DOJ = dt("2023-01-05")
	c, err := svc(tx).calc(context.Background(), tx, domain.Actor{}, FnfInput{EmployeeID: uuid.New(), LastWorkingDay: "2026-12-31", ExitReason: "relocating"}, nil)
	if err != nil || c.v.GratuityEligible || c.v.GratuityPaise != 0 {
		t.Fatalf("under five years: %+v %v", c.v, err)
	}
	if c.v.RequiredNoticeDays != 30 || c.v.NoticeShortfallDays != 0 {
		t.Errorf("no policy means 30 days, fully served by default: %+v", c.v)
	}
	tx = settlementFake()
	tx.basicDA = 100_000_000
	if c, _ = svc(tx).calc(context.Background(), tx, domain.Actor{}, FnfInput{EmployeeID: uuid.New(), LastWorkingDay: "2026-12-31", ExitReason: "retiring"}, nil); c.v.GratuityPaise != gratuityCapPaise {
		t.Errorf("statutory ceiling: %d", c.v.GratuityPaise)
	}
}

func TestCalcValidation(t *testing.T) {
	ctx := context.Background()
	in := FnfInput{EmployeeID: uuid.New(), LastWorkingDay: "2026-12-31", ExitReason: "x reason"}
	for name, mod := range map[string]func(*fakeTx, *FnfInput){
		"bad date":                func(_ *fakeTx, i *FnfInput) { i.LastWorkingDay = "31/12/2026" },
		"adjustment needs reason": func(_ *fakeTx, i *FnfInput) { i.ManualAdjustmentPaise = 100 },
		"before joining":          func(_ *fakeTx, i *FnfInput) { i.LastWorkingDay = "2017-01-01" },
	} {
		tx := settlementFake()
		i := in
		mod(tx, &i)
		_, err := svc(tx).calc(ctx, tx, domain.Actor{}, i, nil)
		if k := kind(err); k != domerr.KindValidation && k != domerr.KindConflict {
			t.Errorf("%s: %v", name, err)
		}
	}
	tx := settlementFake()
	tx.salary = Salary{}
	if _, err := svc(tx).calc(ctx, tx, domain.Actor{}, in, nil); kind(err) != domerr.KindConflict {
		t.Errorf("no salary structure: %v", err)
	}
}

func TestCalcManualAdjustmentDirection(t *testing.T) {
	tx := settlementFake()
	ctx := context.Background()
	base := FnfInput{EmployeeID: uuid.New(), LastWorkingDay: "2026-12-31", ExitReason: "left firm"}
	plus, minus := base, base
	plus.ManualAdjustmentPaise, plus.ManualAdjustmentReason = 70_000, "ex-gratia payment"
	minus.ManualAdjustmentPaise, minus.ManualAdjustmentReason = -70_000, "damaged laptop"
	p, _ := svc(tx).calc(ctx, tx, domain.Actor{}, plus, nil)
	m, _ := svc(tx).calc(ctx, tx, domain.Actor{}, minus, nil)
	z, _ := svc(tx).calc(ctx, tx, domain.Actor{}, base, nil)
	if p.v.NetPayablePaise != z.v.NetPayablePaise+70_000 || m.v.NetPayablePaise != z.v.NetPayablePaise-70_000 {
		t.Fatalf("adjustment: +%d / base %d / -%d", p.v.NetPayablePaise, z.v.NetPayablePaise, m.v.NetPayablePaise)
	}
}

var payment = FnfPayInput{PaymentMode: "NEFT", PaymentReference: "UTR1", PaidOn: "2026-01-05"}

func TestSettlementPreconditions(t *testing.T) {
	ctx := context.Background()
	id := uuid.New()

	// without object storage nothing happens
	tx := settlementFake()
	if _, err := svc(tx).PayFnf(ctx, admin, id, payment); kind(err) != domerr.KindConflict {
		t.Errorf("no storage: %v", err)
	}

	setup := func() (*fakeTx, *Service) {
		tx := settlementFake()
		tx.fnfStatus[id], tx.fnfEmpID[id] = "LOCKED", uuid.New()
		s := svc(tx)
		s.Store = storeStub{}
		c, _ := s.calc(ctx, tx, domain.Actor{}, FnfInput{EmployeeID: tx.fnfEmpID[id], LastWorkingDay: "2026-12-31", ExitReason: "left firm"}, nil)
		stored := c.v
		stored.ID, stored.Status, stored.Breakdown = id, "LOCKED", c.write(id).Breakdown
		tx.fnf[id] = &stored
		return tx, s
	}

	tx, s := setup()
	tx.fnfStatus[id] = "DRAFT"
	if _, err := s.PayFnf(ctx, admin, id, payment); kind(err) != domerr.KindConflict {
		t.Errorf("only a locked settlement is paid: %v", err)
	}

	tx, s = setup()
	tx.fnf[id].NetPayablePaise++
	if _, err := s.PayFnf(ctx, admin, id, payment); kind(err) != domerr.KindConflict || len(tx.calls) != 0 {
		t.Errorf("changed balances must block settlement before anything is closed: %v %v", err, tx.calls)
	}

	tx, s = setup()
	tx.loanBal = []LoanBalance{{FnfLoanLine: FnfLoanLine{OutstandPaise: 1}, Held: true}}
	tx.fnf[id].LoanRecoveryPaise, tx.fnf[id].TotalRecoveriesPaise, tx.fnf[id].NetPayablePaise = 1, tx.fnf[id].TotalRecoveriesPaise+1, tx.fnf[id].NetPayablePaise-1
	if _, err := s.PayFnf(ctx, admin, id, payment); kind(err) != domerr.KindConflict || len(tx.calls) != 0 {
		t.Errorf("a deduction held by an open payroll run blocks settlement: %v %v", err, tx.calls)
	}

	tx, s = setup()
	tx.reports = 2
	if _, err := s.PayFnf(ctx, admin, id, payment); kind(err) != domerr.KindConflict {
		t.Errorf("direct reports must be reassigned first: %v", err)
	}

	tx, s = setup()
	tx.fnfEmp.UserID = admin.UserID
	if _, err := s.PayFnf(ctx, admin, id, payment); kind(err) != domerr.KindForbidden {
		t.Errorf("nobody settles their own account: %v", err)
	}
}

func TestSettlementClosesRecoveriesThenExitsThenRendersAndStores(t *testing.T) {
	ctx := context.Background()
	id := uuid.New()
	tx := settlementFake()
	tx.fnfStatus[id], tx.fnfEmpID[id] = "LOCKED", uuid.New()
	s := svc(tx)
	st := &recStore{}
	s.Store, s.Render, s.Sessions = st, stubRender{}, &recSessions{}
	c, _ := s.calc(ctx, tx, domain.Actor{}, FnfInput{EmployeeID: tx.fnfEmpID[id], LastWorkingDay: "2026-12-31", ExitReason: "left firm"}, nil)
	stored := c.v
	stored.ID, stored.Status, stored.Breakdown = id, "LOCKED", c.write(id).Breakdown
	tx.fnf[id] = &stored

	out, err := s.PayFnf(ctx, admin, id, payment)
	if err != nil || out.Status != "PAID" {
		t.Fatalf("%+v %v", out, err)
	}
	if got := tx.calls; len(got) != 4 || got[0] != "close" || got[1] != "dues" || got[2] != "exit" || got[3] != "paid" {
		t.Errorf("order of effects: %v", got)
	}
	if len(st.keys) != 1 || st.keys[0] != "fnf/"+cid.String()+"/"+id.String()+".pdf" {
		t.Errorf("statement key: %v", st.keys)
	}
	if s.Sessions.(*recSessions).dropped != 1 {
		t.Errorf("the employee's sessions are dropped")
	}
	if len(tx.audits) != 1 || tx.audits[0] != "fnf.pay" {
		t.Errorf("audit: %v", tx.audits)
	}
}

type recStore struct{ keys []string }

func (r *recStore) Put(_ context.Context, key string, _ io.Reader, _ int64, _ string) error {
	r.keys = append(r.keys, key)
	return nil
}
func (r *recStore) PresignGet(context.Context, string, string) (string, time.Time, error) {
	return "", time.Time{}, nil
}

type recSessions struct{ dropped int }

func (r *recSessions) DropSessions(_ context.Context, ids ...string) error {
	r.dropped += len(ids)
	return nil
}

type stubRender struct{}

func (stubRender) Fnf(string, FnfView, FnfBreakdown, time.Time) ([]byte, error) {
	return []byte("%PDF-stub"), nil
}
