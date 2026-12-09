package finance

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

var (
	cid   = uuid.New()
	admin = domain.Actor{UserID: uuid.New(), CompanyID: &cid, Role: "COMPANY_ADMIN"}
	boss  = domain.Actor{UserID: uuid.New(), CompanyID: &cid, Role: "SUPERVISOR"}
	clock = time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
)

func svc(tx Tx) *Service { return &Service{UoW: fakeUoW{tx}, Clock: func() time.Time { return clock }} }

func kind(err error) domerr.Kind {
	if e, ok := domerr.As(err); ok {
		return e.Kind
	}
	return 0
}

func TestCompanyContextIsRequired(t *testing.T) {
	_, err := svc(newFake()).ListLoanHeads(context.Background(), domain.Actor{UserID: uuid.New()})
	if kind(err) != domerr.KindForbidden {
		t.Fatalf("want forbidden, got %v", err)
	}
}

// ---- who can see and act on whose records ------------------------------------------------------

func TestSupervisorOnlyReviewsTheirDirectReports(t *testing.T) {
	tx := newFake()
	emp, other := uuid.New(), uuid.New()
	tx.emps[emp] = EmpInfo{ID: emp, Supervisor: &tx.me}
	tx.emps[other] = EmpInfo{ID: other, Supervisor: &emp} // reports to someone else
	mine, theirs := uuid.New(), uuid.New()
	tx.loans[mine] = &LoanView{ID: mine, EmployeeID: emp, Status: "PENDING_SUPERVISOR"}
	tx.loans[theirs] = &LoanView{ID: theirs, EmployeeID: other, Status: "PENDING_SUPERVISOR"}
	s := svc(tx)
	ctx := context.Background()

	if _, err := s.SupervisorReviewLoan(ctx, boss, theirs, ReviewIn{Approve: true}); kind(err) != domerr.KindNotFound {
		t.Errorf("a non-report must look like a missing record: %v", err)
	}
	if _, err := s.SupervisorReviewLoan(ctx, admin, mine, ReviewIn{Approve: true}); kind(err) != domerr.KindNotFound {
		t.Errorf("admins decide through the admin queue, not the supervisor review: %v", err)
	}
	out, err := s.SupervisorReviewLoan(ctx, boss, mine, ReviewIn{Approve: true})
	if err != nil || out.Status != "PENDING_ADMIN" {
		t.Fatalf("a direct report's application moves to the admin queue: %+v %v", out, err)
	}
	if _, err := s.SupervisorReviewLoan(ctx, boss, mine, ReviewIn{Approve: true}); kind(err) != domerr.KindConflict {
		t.Errorf("an already forwarded application cannot be reviewed again: %v", err)
	}
}

func TestRejectionNeedsNotes(t *testing.T) {
	tx := newFake()
	emp, id := uuid.New(), uuid.New()
	tx.emps[emp] = EmpInfo{ID: emp, Supervisor: &tx.me}
	tx.loans[id] = &LoanView{ID: id, EmployeeID: emp, Status: "PENDING_SUPERVISOR"}
	if _, err := svc(tx).SupervisorReviewLoan(context.Background(), boss, id, ReviewIn{Approve: false}); kind(err) != domerr.KindValidation {
		t.Fatalf("rejecting without a reason: %v", err)
	}
}

func TestAdminDecisionRespectsTheHeadLimits(t *testing.T) {
	tx := newFake()
	id := uuid.New()
	tx.loans[id] = &LoanView{ID: id, Status: "PENDING_ADMIN", Principal: 1_000_000, Tenure: 12, InterestMeth: "REDUCING"}
	s := svc(tx)
	ctx := context.Background()

	over := int64(9_000_000)
	if _, err := s.AdminDecideLoan(ctx, admin, id, AdminLoanDecision{Approve: true, Principal: &over}); kind(err) != domerr.KindValidation {
		t.Errorf("more than the type allows: %v", err)
	}
	lower := int64(600_000)
	out, err := s.AdminDecideLoan(ctx, admin, id, AdminLoanDecision{Approve: true, Principal: &lower})
	if err != nil || out.Status != "APPROVED" || out.Principal != 600_000 || out.EMI == 0 {
		t.Fatalf("an admin may approve a lower amount: %+v %v", out, err)
	}
	if _, err := s.AdminDecideLoan(ctx, admin, id, AdminLoanDecision{Approve: true}); kind(err) != domerr.KindConflict {
		t.Errorf("decided twice: %v", err)
	}
}

// ---- expense claims ---------------------------------------------------------------------------------

func TestPriceLine(t *testing.T) {
	perKm := ExpenseHead{Type: "TRAVEL_PER_KM", RatePerKm: 1250}
	if got, err := priceLine(perKm, ClaimLineInput{DistanceKm: 12.345}, "l"); err != nil || got != 15438 { // 1250 * 12.35 km = 15437.5, half up
		t.Errorf("per km: %d %v", got, err)
	}
	if _, err := priceLine(perKm, ClaimLineInput{}, "l"); kind(err) != domerr.KindValidation {
		t.Errorf("per-km travel needs a distance: %v", err)
	}
	if got, _ := priceLine(ExpenseHead{Type: "TRAVEL_FIXED_ALLOWANCE", Fixed: 50000}, ClaimLineInput{AmountPaise: 1}, "l"); got != 50000 {
		t.Errorf("a fixed allowance ignores the client's amount: %d", got)
	}
	if _, err := priceLine(ExpenseHead{Type: "FOOD", MaxLimit: 100000}, ClaimLineInput{AmountPaise: 100001}, "l"); kind(err) != domerr.KindValidation {
		t.Errorf("above the type's limit: %v", err)
	}
	if _, err := priceLine(ExpenseHead{Type: "FOOD"}, ClaimLineInput{}, "l"); kind(err) != domerr.KindValidation {
		t.Errorf("an empty amount: %v", err)
	}
}

func claimWithLines(tx *fakeTx, status string, advance *uuid.UUID, lines ...int64) (uuid.UUID, []uuid.UUID) {
	id := uuid.New()
	tx.claims[id] = &ClaimView{ID: id, Status: status, AdvanceID: advance}
	var ids []uuid.UUID
	for _, v := range lines {
		l := uuid.New()
		tx.claimed[l] = v
		ids = append(ids, l)
	}
	return id, ids
}

func TestClaimApprovalNeverExceedsTheClaim(t *testing.T) {
	tx := newFake()
	id, lines := claimWithLines(tx, "PENDING_ADMIN", nil, 50000, 30000)
	_, err := svc(tx).AdminDecideClaim(context.Background(), admin, id, ClaimReview{Approve: true, Lines: []LineApproval{{ID: lines[0], Approved: 50001}}})
	if kind(err) != domerr.KindValidation {
		t.Fatalf("approving more than claimed: %v", err)
	}
}

func TestClaimApprovalSettlesAgainstTheLinkedAdvance(t *testing.T) {
	tx := newFake()
	adv := uuid.New()
	tx.advances[adv] = &AdvanceView{ID: adv, Status: "DISBURSED", Balance: 60000}
	id, lines := claimWithLines(tx, "PENDING_ADMIN", &adv, 50000, 30000)
	s := svc(tx)

	// approve line 1 in full, line 2 left to default to its claimed amount: total 80000
	out, err := s.AdminDecideClaim(context.Background(), admin, id, ClaimReview{Approve: true, Lines: []LineApproval{{ID: lines[0], Approved: 50000}}})
	if err != nil {
		t.Fatal(err)
	}
	if out.Approved != 80000 || out.Adjusted != 60000 || out.NetPayable != 20000 || out.Status != "APPROVED" {
		t.Fatalf("80000 approved, 60000 absorbed by the advance, 20000 payable: %+v", out)
	}
	if a := tx.advances[adv]; a.Balance != 0 || a.Status != "SETTLED" || a.Adjusted != 60000 {
		t.Fatalf("the advance is fully used: %+v", a)
	}
}

func TestClaimFullyCoveredByAdvanceIsSettledNotPayable(t *testing.T) {
	tx := newFake()
	adv := uuid.New()
	tx.advances[adv] = &AdvanceView{ID: adv, Status: "DISBURSED", Balance: 500000}
	id, _ := claimWithLines(tx, "PENDING_ADMIN", &adv, 50000)
	out, err := svc(tx).AdminDecideClaim(context.Background(), admin, id, ClaimReview{Approve: true})
	if err != nil || out.Status != "SETTLED" || out.NetPayable != 0 {
		t.Fatalf("%+v %v", out, err)
	}
	if a := tx.advances[adv]; a.Balance != 450000 || a.Status != "PARTIALLY_ADJUSTED" {
		t.Fatalf("a partly used advance stays open: %+v", a)
	}
	if _, err := svc(tx).MarkReimbursed(context.Background(), admin, id, ReimburseInput{PaymentRef: "X"}); kind(err) != domerr.KindConflict {
		t.Errorf("nothing is payable on a settled claim: %v", err)
	}
}

func TestOnlyTheOwnerCanSubmitADraftClaim(t *testing.T) {
	tx := newFake()
	id, _ := claimWithLines(tx, "DRAFT", nil, 1000)
	tx.claims[id].EmployeeID = uuid.New() // somebody else's claim
	if _, err := svc(tx).SubmitClaim(context.Background(), admin, id); kind(err) != domerr.KindNotFound {
		t.Fatalf("submitting another employee's claim: %v", err)
	}
}

func stringsReader(s string) io.Reader { return strings.NewReader(s) }

func TestReceiptUploadRejectsMismatchedContent(t *testing.T) {
	s := svc(newFake())
	s.Store = storeStub{}
	ctx := context.Background()
	png := "not really a png at all"
	if _, err := s.UploadReceipt(ctx, admin, uuid.New(), uuid.New(), "r.png", stringsReader(png), int64(len(png))); kind(err) != domerr.KindBadRequest {
		t.Errorf("bytes must match the extension: %v", err)
	}
	if _, err := s.UploadReceipt(ctx, admin, uuid.New(), uuid.New(), "r.exe", stringsReader("x"), 1); kind(err) != domerr.KindBadRequest {
		t.Errorf("extension allow-list: %v", err)
	}
	if _, err := s.UploadReceipt(ctx, admin, uuid.New(), uuid.New(), "r.pdf", stringsReader("%PDF-1.4"), MaxReceiptBytes+1); kind(err) != domerr.KindBadRequest {
		t.Errorf("size cap: %v", err)
	}
}

type storeStub struct{}

func (storeStub) Put(context.Context, string, io.Reader, int64, string) error { return nil }
func (storeStub) PresignGet(context.Context, string, string) (string, time.Time, error) {
	return "", time.Time{}, nil
}
