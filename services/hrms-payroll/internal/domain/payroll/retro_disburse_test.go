package payroll

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// disburseFake adds the disbursement side of the retro persistence to retroFake.
type disburseFake struct {
	*retroFake
	published []string
	payouts   []RetroPayout
	queuedBy  uuid.UUID
	reserved  map[uuid.UUID]uuid.UUID
}

func (f *disburseFake) Publish(_ context.Context, _ uuid.UUID, subject string, _ any) error {
	f.published = append(f.published, subject)
	return nil
}
func (f *disburseFake) SetRetroQueued(_ context.Context, _, by uuid.UUID) (bool, error) {
	if f.rec.Status != RetroPending {
		return false, nil
	}
	f.rec.Status, f.queuedBy = RetroQueued, by
	return true, nil
}
func (f *disburseFake) SetRetroUnqueued(_ context.Context, id uuid.UUID) (*uuid.UUID, bool, error) {
	if f.rec.Status != RetroQueued || f.reserved[id] != uuid.Nil {
		return nil, false, nil
	}
	f.rec.Status = RetroPending
	return nil, true, nil
}
func (f *disburseFake) SetRetroDismissed(context.Context, uuid.UUID, string) (bool, error) {
	if f.rec.Status != RetroPending {
		return false, nil
	}
	f.rec.Status = RetroCancel
	return true, nil
}
func (f *disburseFake) PayRetroOffCycle(_ context.Context, p RetroPayout) (uuid.UUID, error) {
	if f.rec.Status != RetroPending {
		return uuid.Nil, domerr.Conflict("no longer pending")
	}
	f.rec.Status = RetroPaid
	f.payouts = append(f.payouts, p)
	return uuid.New(), nil
}
func (f *disburseFake) ListRetro(_ context.Context, _ string, id *uuid.UUID) ([]RetroView, error) {
	return []RetroView{{ID: f.rec.ID, Status: f.rec.Status}}, nil
}

func newDisburse() *disburseFake {
	rf := newRetroFake()
	rf.rec.DaysDelta = 1
	return &disburseFake{retroFake: rf, reserved: map[uuid.UUID]uuid.UUID{}}
}

func (f *disburseFake) svc() *Service {
	return &Service{UoW: fakeUoW{f}, Clock: func() time.Time { return time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC) }}
}

func one(f *disburseFake) RetroIDs { return RetroIDs{IDs: []uuid.UUID{f.rec.ID}} }

func TestQueueRetroPricesFreshThenQueuesOnce(t *testing.T) {
	f := newDisburse()
	f.rec.DaysDelta = 2 // edits arrived since it was last priced
	if _, err := f.svc().QueueRetro(context.Background(), actor, one(f)); err != nil {
		t.Fatal(err)
	}
	if f.rec.Status != RetroQueued || f.saves != 1 || *f.saved.Gross != rup(3333) {
		t.Fatalf("must be re-priced at today's attendance before queueing: status=%s saves=%d", f.rec.Status, f.saves)
	}
	if len(f.published) != 1 || f.published[0] != "hrms.retropay.queued" {
		t.Errorf("outbox: %v", f.published)
	}
	for _, a := range f.audits {
		if a == "PAYROLL_RETRO_QUEUED" {
			goto audited
		}
	}
	t.Error("queueing must be audited")
audited:
	// queued again, or after queueing off-cycle: conflict, and nothing re-priced
	before := f.saves
	if _, err := f.svc().QueueRetro(context.Background(), actor, one(f)); kindOf(err) != domerr.KindConflict {
		t.Errorf("double queue: %v", err)
	}
	if f.saves != before {
		t.Error("a queued adjustment must never be re-priced")
	}
}

func TestQueueRetroRejectsVoidSettledAndUnpriceable(t *testing.T) {
	for _, st := range []string{RetroVoid, RetroPaid, RetroCancel, RetroQueued} {
		f := newDisburse()
		f.rec.Status = st
		if _, err := f.svc().QueueRetro(context.Background(), actor, one(f)); kindOf(err) != domerr.KindConflict {
			t.Errorf("%s: %v", st, err)
		}
	}
	f := newDisburse()
	f.rec.DaysDelta = 0 // reverted to nothing: prices to VOID
	if _, err := f.svc().QueueRetro(context.Background(), actor, one(f)); kindOf(err) != domerr.KindConflict || f.rec.Status == RetroQueued {
		t.Errorf("a zero adjustment must not be queued: %v", err)
	}
	f = newDisburse()
	f.src.Item = nil // no payslip to price from
	if _, err := f.svc().QueueRetro(context.Background(), actor, one(f)); kindOf(err) != domerr.KindConflict {
		t.Errorf("unpriceable: %v", err)
	}
	if _, err := newDisburse().svc().QueueRetro(context.Background(), actor, RetroIDs{}); kindOf(err) != domerr.KindValidation {
		t.Errorf("empty selection: %v", err)
	}
}

func TestUnqueueOnlyBeforeARunConsumesIt(t *testing.T) {
	f := newDisburse()
	f.rec.Status = RetroQueued
	if _, err := f.svc().UnqueueRetro(context.Background(), actor, f.rec.ID); err != nil || f.rec.Status != RetroPending {
		t.Fatalf("unqueue: %v %s", err, f.rec.Status)
	}
	f.rec.Status = RetroQueued
	f.reserved[f.rec.ID] = uuid.New() // a draft or processed run holds it
	if _, err := f.svc().UnqueueRetro(context.Background(), actor, f.rec.ID); kindOf(err) != domerr.KindConflict {
		t.Errorf("held by a run: %v", err)
	}
	f.rec.Status = RetroPending
	if _, err := f.svc().UnqueueRetro(context.Background(), actor, f.rec.ID); kindOf(err) != domerr.KindConflict {
		t.Errorf("not queued: %v", err)
	}
}

func TestDismissOnlyAnUnpriceablePendingAdjustment(t *testing.T) {
	f := newDisburse()
	if _, err := f.svc().DismissRetro(context.Background(), actor, f.rec.ID, "not ours"); kindOf(err) != domerr.KindConflict {
		t.Errorf("a priceable adjustment must not be dismissed: %v", err)
	}
	f.src.Item = nil // no payslip to price from
	if _, err := f.svc().DismissRetro(context.Background(), actor, f.rec.ID, " x "); kindOf(err) != domerr.KindValidation {
		t.Errorf("reason required: %v", err)
	}
	if _, err := f.svc().DismissRetro(context.Background(), actor, f.rec.ID, "joined after that run"); err != nil || f.rec.Status != RetroCancel {
		t.Fatalf("dismiss: %v %s", err, f.rec.Status)
	}
	if _, err := f.svc().DismissRetro(context.Background(), actor, f.rec.ID, "again"); kindOf(err) != domerr.KindConflict {
		t.Errorf("already dismissed: %v", err)
	}
}

func offCycle(f *disburseFake, in OffCycleInput) error {
	_, err := f.svc().PayOffCycle(context.Background(), actor, OffCycleBatchInput{RetroIDs: one(f), OffCycleInput: in})
	return err
}

func TestOffCyclePayoutValidatesAndPaysOnce(t *testing.T) {
	good := OffCycleInput{PaymentMode: "NEFT", PaymentReference: "UTR123456", PaidOn: "2026-12-10"}
	for name, in := range map[string]OffCycleInput{
		"no mode":        {PaymentReference: "UTR1", PaidOn: "2026-12-10"},
		"unknown mode":   {PaymentMode: "BARTER", PaymentReference: "UTR1", PaidOn: "2026-12-10"},
		"no reference":   {PaymentMode: "NEFT", PaidOn: "2026-12-10"},
		"blank ref":      {PaymentMode: "NEFT", PaymentReference: "   ", PaidOn: "2026-12-10"},
		"long reference": {PaymentMode: "NEFT", PaymentReference: string(make([]byte, 101)), PaidOn: "2026-12-10"},
		"no date":        {PaymentMode: "NEFT", PaymentReference: "UTR1"},
		"bad date":       {PaymentMode: "NEFT", PaymentReference: "UTR1", PaidOn: "10/12/2026"},
		"future date":    {PaymentMode: "NEFT", PaymentReference: "UTR1", PaidOn: "2026-12-12"},
	} {
		f := newDisburse()
		if err := offCycle(f, in); kindOf(err) != domerr.KindValidation || f.saves != 0 || len(f.payouts) != 0 {
			t.Errorf("%s: %v (nothing may be priced or paid)", name, err)
		}
	}
	f := newDisburse()
	f.rec.DaysDelta = 3
	if err := offCycle(f, good); err != nil {
		t.Fatal(err)
	}
	if f.rec.Status != RetroPaid || len(f.payouts) != 1 {
		t.Fatalf("paid: %s %d", f.rec.Status, len(f.payouts))
	}
	p := f.payouts[0]
	if p.Amount != rup(5000) || p.Mode != "NEFT" || p.Reference != "UTR123456" || p.PaidOn.Format("2006-01-02") != "2026-12-10" || p.By != actor.UserID || p.Employee != f.rec.EmployeeID {
		t.Errorf("payment record: %+v (the fresh price at 3 days is 5,000)", p)
	}
	if len(f.published) != 1 || f.published[0] != "hrms.retropay.paid" {
		t.Errorf("outbox: %v", f.published)
	}
	// a duplicate payout is a conflict and pays nothing more
	if err := offCycle(f, good); kindOf(err) != domerr.KindConflict || len(f.payouts) != 1 {
		t.Errorf("duplicate payout: %v %d", err, len(f.payouts))
	}
}

func TestOffCycleRejectsVoidQueuedAndRecoveries(t *testing.T) {
	good := OffCycleInput{PaymentMode: "UPI", PaymentReference: "REF1", PaidOn: "2026-12-11"}
	for _, st := range []string{RetroVoid, RetroQueued, RetroPaid, RetroCancel} {
		f := newDisburse()
		f.rec.Status = st
		if err := offCycle(f, good); kindOf(err) != domerr.KindConflict || len(f.payouts) != 0 {
			t.Errorf("%s: %v", st, err)
		}
	}
	f := newDisburse()
	f.rec.DaysDelta = -1 // a day that was paid is now absent: money to take back, not to pay out
	if err := offCycle(f, good); kindOf(err) != domerr.KindConflict || len(f.payouts) != 0 {
		t.Errorf("recovery cannot be paid out: %v", err)
	}
}

func TestMarkPaidDefaultsPaymentDetail(t *testing.T) {
	tx := newFake()
	id := uuid.New()
	tx.runs[id] = &RunView{ID: id, Status: "LOCKED", PayMonth: 11, PayYear: 2026}
	rec := &recordingRun{fakeTx: tx}
	s := &Service{UoW: fakeUoW{rec}, Clock: func() time.Time { return time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC) }}
	if _, err := s.MarkPaid(context.Background(), actor, id); err != nil {
		t.Fatal(err)
	}
	if rec.mode != "BANK_TRANSFER" || rec.ref != "PAYROLL-2026-11" || rec.paidOn.Format("2006-01-02") != "2026-12-11" {
		t.Errorf("defaults: %s %s %s", rec.mode, rec.ref, rec.paidOn)
	}
	tx.runs[id].Status = "LOCKED"
	if _, err := s.MarkPaidWith(context.Background(), actor, id, PaidInput{PaymentMode: "RTGS", PaymentReference: "BATCH-77", PaidOn: "2026-12-09"}); err != nil {
		t.Fatal(err)
	}
	if rec.mode != "RTGS" || rec.ref != "BATCH-77" || rec.paidOn.Format("2006-01-02") != "2026-12-09" {
		t.Errorf("given: %s %s %s", rec.mode, rec.ref, rec.paidOn)
	}
	tx.runs[id].Status = "LOCKED"
	if _, err := s.MarkPaidWith(context.Background(), actor, id, PaidInput{PaymentMode: "BARTER"}); kindOf(err) != domerr.KindValidation {
		t.Errorf("bad mode must be rejected: %v", err)
	}
}

type recordingRun struct {
	*fakeTx
	mode, ref string
	paidOn    time.Time
}

func (r *recordingRun) RecordRunPayments(_ context.Context, _, _ uuid.UUID, mode, ref string, paidOn time.Time, _ string) (int, error) {
	r.mode, r.ref, r.paidOn = mode, ref, paidOn
	return 1, nil
}
