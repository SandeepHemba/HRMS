package payroll

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

func keysOf(t *testing.T, v any) []string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	var k []string
	for key := range m {
		k = append(k, key)
	}
	sort.Strings(k)
	return k
}

func TestPayslipJSONIsAdditive(t *testing.T) {
	// a payslip with no payments and no missed attendance serialises exactly as it did before this change
	plain := PayslipSummary{ID: uuid.New(), PayMonth: 11, PayYear: 2026, Lines: []LineView{{Code: "BASIC"}}}
	want := []string{"gross_paise", "has_pdf", "id", "lines", "lop_days", "net_paise", "paid_days", "pay_month", "pay_year", "total_deductions_paise"}
	if got := keysOf(t, plain); !reflect.DeepEqual(got, want) {
		t.Fatalf("keys changed:\n got %v\nwant %v", got, want)
	}
	// and with them it only gains keys
	rich := plain
	rich.Payments = []PaymentView{{ID: uuid.New(), Kind: "REGULAR_RUN"}}
	rich.RetroAdjustments = []RetroBreakdown{{AdjustmentID: uuid.New(), Days: []RetroDayView{}}}
	got := keysOf(t, rich)
	if len(got) != len(want)+2 {
		t.Fatalf("only payments and retro_adjustments may be added: %v", got)
	}
	// the admin item view too
	if k := keysOf(t, ItemView{}); contains(k, "payments") || contains(k, "retro_adjustments") {
		t.Errorf("an item without any adds nothing: %v", k)
	}
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// receiptFake serves one adjustment owned by one employee.
type receiptFake struct {
	*fakeTx
	owner    uuid.UUID
	b        RetroBreakdown
	retro    []RetroBreakdown
	pays     []PaymentView
	puts     int
	rendered int
}

func (f *receiptFake) RetroBreakdownOf(_ context.Context, id uuid.UUID, emp *uuid.UUID) (RetroBreakdown, uuid.UUID, error) {
	if id != f.b.AdjustmentID || (emp != nil && *emp != f.owner) {
		return RetroBreakdown{}, uuid.Nil, domain.ErrNoRows
	}
	return f.b, f.owner, nil
}
func (f *receiptFake) EmployeeByUser(context.Context, uuid.UUID) (uuid.UUID, error) {
	return f.owner, nil
}
func (f *receiptFake) Company(context.Context) (CompanyInfo, error) {
	return CompanyInfo{Name: "Acme"}, nil
}
func (f *receiptFake) ListRetro(context.Context, string, *uuid.UUID) ([]RetroView, error) {
	return []RetroView{{ID: f.b.AdjustmentID, EmpCode: "E1", EmployeeName: "Ravi"}}, nil
}
func (f *receiptFake) PayslipPayments(context.Context, uuid.UUID) ([]PaymentView, error) {
	return f.pays, nil
}
func (f *receiptFake) PayslipRetro(context.Context, uuid.UUID) ([]RetroBreakdown, error) {
	return f.retro, nil
}
func (f *receiptFake) PayslipSource(context.Context, uuid.UUID, uuid.UUID) (LockItem, int, int, string, error) {
	return LockItem{ID: uuid.New(), Code: "E1", Snapshot: []byte(`{"employee_name":"Ravi"}`)}, 11, 2026, "k/payslip.pdf", nil
}
func (f *receiptFake) ItemLines(context.Context, uuid.UUID) ([]LineView, error) { return nil, nil }

type pdfRenderer struct {
	slips, receipts int
	last            PayslipData
}

func (r *pdfRenderer) Payslip(d PayslipData) ([]byte, error) {
	r.slips++
	r.last = d
	return []byte("%PDF-slip"), nil
}
func (r *pdfRenderer) RetroReceipt(RetroReceipt) ([]byte, error) {
	r.receipts++
	return []byte("%PDF-receipt"), nil
}
func (r *pdfRenderer) AnnualStatement(AnnualStatement) ([]byte, error) { return nil, nil }

type memStore struct{ puts map[string][]byte }

func (m *memStore) Put(_ context.Context, key string, r io.Reader, _ int64, _ string) error {
	b, _ := io.ReadAll(r)
	m.puts[key] = b
	return nil
}
func (m *memStore) PresignGet(context.Context, string, string) (string, time.Time, error) {
	return "", time.Time{}, nil
}

func newReceipt(kind string) (*receiptFake, *Service, *pdfRenderer, *memStore) {
	f := &receiptFake{fakeTx: newFake(), owner: uuid.New()}
	pay := &PaymentView{ID: uuid.New(), Kind: kind, AmountPaise: 333300, PaymentMode: "NEFT", PaymentReference: "UTR1", PaidOn: "2026-12-04", Status: "PAID"}
	f.b = RetroBreakdown{AdjustmentID: uuid.New(), SourceMonth: 11, SourceYear: 2026, SourcePeriod: "Nov 2026", Status: RetroPaid, Settlement: kind, Payment: pay}
	r, st := &pdfRenderer{}, &memStore{puts: map[string][]byte{}}
	return f, &Service{UoW: fakeUoW{f}, Render: r, Store: st, Clock: func() time.Time { return time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC) }}, r, st
}

func TestReceiptOnlyForTheOwnerAndOnlyForOffCycle(t *testing.T) {
	f, s, r, _ := newReceipt("OFF_CYCLE_RETRO")
	ctx := context.Background()
	pdf, name, err := s.MyRetroReceiptPDF(ctx, actor, f.b.AdjustmentID)
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF")) || name != "missed-salary-receipt-E1-2026-11.pdf" || r.receipts != 1 {
		t.Fatalf("owner: %v %q %d", err, name, r.receipts)
	}
	// the breakdown belongs to the original owner; the caller resolves to a different employee
	owned := &receiptFake{fakeTx: f.fakeTx, owner: f.owner, b: f.b}
	asOther := &otherCaller{receiptFake: owned, caller: uuid.New()}
	s.UoW = fakeUoW{asOther}
	if _, _, err := s.MyRetroReceiptPDF(ctx, actor, f.b.AdjustmentID); !isNoRows(err) {
		t.Errorf("another employee's receipt must not be found: %v", err)
	}
	// HR can fetch it
	s.UoW = fakeUoW{owned}
	if _, _, err := s.RetroReceiptPDF(ctx, actor, f.b.AdjustmentID); err != nil {
		t.Errorf("admin: %v", err)
	}
	// unpaid or in-run settlements are not off-cycle receipts
	owned.b.Status = RetroQueued
	if _, _, err := s.RetroReceiptPDF(ctx, actor, f.b.AdjustmentID); !isNoRows(err) {
		t.Errorf("unpaid: %v", err)
	}
	owned.b.Status, owned.b.Settlement = RetroPaid, "REGULAR_RUN"
	if _, _, err := s.RetroReceiptPDF(ctx, actor, f.b.AdjustmentID); kindOf(err) != domerr.KindConflict {
		t.Errorf("paid with a payslip: %v", err)
	}
}

type otherCaller struct {
	*receiptFake
	caller uuid.UUID
}

func (o *otherCaller) EmployeeByUser(context.Context, uuid.UUID) (uuid.UUID, error) {
	return o.caller, nil
}

func isNoRows(err error) bool { return err == domain.ErrNoRows || kindOf(err) == domerr.KindNotFound }

func TestPayslipPDFRedrawnOnlyWhenItHasSomethingToShow(t *testing.T) {
	f, s, r, st := newReceipt("REGULAR_RUN")
	ctx := context.Background()
	cid := uuid.New()
	if err := s.refreshPayslipPDF(ctx, f, cid, uuid.New(), f.owner); err != nil {
		t.Fatal(err)
	}
	if r.slips != 0 || len(st.puts) != 0 {
		t.Fatalf("a payslip with no payments or missed attendance is left exactly as stored: %d %d", r.slips, len(st.puts))
	}
	f.retro = []RetroBreakdown{f.b}
	f.pays = []PaymentView{*f.b.Payment}
	if err := s.refreshPayslipPDF(ctx, f, cid, uuid.New(), f.owner); err != nil {
		t.Fatal(err)
	}
	if r.slips != 1 || string(st.puts["k/payslip.pdf"]) != "%PDF-slip" || r.last.Disbursement == nil || len(r.last.Disbursement.Retro) != 1 || len(r.last.Disbursement.Payments) != 1 {
		t.Fatalf("redrawn with its detail: %d %+v", r.slips, r.last.Disbursement)
	}
}
