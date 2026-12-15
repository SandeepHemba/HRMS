package finance

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// ClaimTx is the persistence the expense head and claim use cases need.
type ClaimTx interface {
	ExpenseHeads(ctx context.Context) ([]ExpenseHead, error)
	ExpenseHead(ctx context.Context, id uuid.UUID) (ExpenseHead, error)
	ExpenseHeadForUpdate(ctx context.Context, id uuid.UUID) (ExpenseHead, error)
	InsertExpenseHead(ctx context.Context, in ExpenseHeadInput) (ExpenseHead, error)
	UpdateExpenseHead(ctx context.Context, id uuid.UUID, in ExpenseHeadInput, active bool) (ExpenseHead, error)

	// NextClaimNo serialises claim numbering per company and returns the next number.
	NextClaimNo(ctx context.Context) (int, error)
	InsertClaim(ctx context.Context, emp uuid.UUID, no int, title string, advance *uuid.UUID, total int64) (uuid.UUID, error)
	InsertClaimLine(ctx context.Context, claim, head uuid.UUID, date time.Time, description string, km *float64, claimed int64) error
	Claim(ctx context.Context, id uuid.UUID) (ClaimView, error)
	ClaimForUpdate(ctx context.Context, id uuid.UUID) (ClaimView, error)
	Claims(ctx context.Context, sc Scope, status string, includeDrafts bool) ([]ClaimView, error)
	ClaimLines(ctx context.Context, claim uuid.UUID) ([]ClaimLine, error)

	LineExists(ctx context.Context, claim, line uuid.UUID) (bool, error)
	SetReceipt(ctx context.Context, claim, line uuid.UUID, key, filename string) error
	ReceiptOf(ctx context.Context, line uuid.UUID) (ReceiptRef, error)
	MissingReceipts(ctx context.Context, claim uuid.UUID) (int, error)
	SubmitClaimRow(ctx context.Context, id uuid.UUID, next string) error

	// ApproveLine sets a line's approved amount; false when the amount exceeds the claim or the
	// line is not part of the claim.
	ApproveLine(ctx context.Context, claim, line uuid.UUID, approved int64) (bool, error)
	DefaultApprovals(ctx context.Context, claim uuid.UUID, except []uuid.UUID) error
	ApprovedTotal(ctx context.Context, claim uuid.UUID) (int64, error)
	SetClaimSupervisorReview(ctx context.Context, id uuid.UUID, next string, total int64, by uuid.UUID, notes string) error
	RejectClaim(ctx context.Context, id uuid.UUID, by uuid.UUID, notes string) error
	ApproveClaim(ctx context.Context, id uuid.UUID, status string, total, adjusted, net int64, by uuid.UUID, notes string) error
	MarkClaimReimbursed(ctx context.Context, id uuid.UUID, paymentRef string) error
}

func (s *Service) ListExpenseHeads(ctx context.Context, a domain.Actor) (out []ExpenseHead, err error) {
	out = []ExpenseHead{}
	err = s.do(ctx, a, "expense head", func(ctx context.Context, tx Tx, _ uuid.UUID) (err error) {
		out, err = tx.ExpenseHeads(ctx)
		return
	})
	return
}

func (s *Service) SaveExpenseHead(ctx context.Context, a domain.Actor, id *uuid.UUID, in ExpenseHeadInput) (out ExpenseHead, err error) {
	errs := map[string]string{}
	if in.Type == "TRAVEL_PER_KM" && in.RatePerKm <= 0 {
		errs["rate_per_km_paise"] = "required for per-km travel"
	}
	if in.Type == "TRAVEL_FIXED_ALLOWANCE" && in.Fixed <= 0 {
		errs["fixed_allowance_paise"] = "required for a fixed allowance"
	}
	if len(errs) > 0 {
		return out, domerr.Validation(errs)
	}
	err = s.do(ctx, a, "expense head", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		if id == nil {
			if in.Code == "" {
				return domerr.Validation(map[string]string{"code": "is required"})
			}
			if out, err = tx.InsertExpenseHead(ctx, in); err != nil {
				return err
			}
			return audit(ctx, tx, cid, "EXPENSE_HEAD_CREATED", "expense_heads", out.ID.String(), nil, out, "")
		}
		prev, err := tx.ExpenseHeadForUpdate(ctx, *id)
		if noRows(err) {
			return domerr.NotFound("expense head not found")
		} else if err != nil {
			return err
		}
		active := prev.IsActive
		if in.IsActive != nil {
			active = *in.IsActive
		}
		if out, err = tx.UpdateExpenseHead(ctx, *id, in, active); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "EXPENSE_HEAD_UPDATED", "expense_heads", out.ID.String(), prev, out, "")
	})
	return
}

func lockClaim(ctx context.Context, tx Tx, id uuid.UUID) (ClaimView, error) {
	v, err := tx.ClaimForUpdate(ctx, id)
	if noRows(err) {
		return v, domerr.NotFound("claim not found")
	}
	return v, err
}

// priceLine is the amount a claim line is worth: per-km and fixed-allowance lines are priced
// from the expense head, the client's amount is only used for the other types.
func priceLine(h ExpenseHead, l ClaimLineInput, key string) (int64, error) {
	var amt int64
	switch h.Type {
	case "TRAVEL_PER_KM":
		if l.DistanceKm <= 0 {
			return 0, domerr.Validation(map[string]string{key + ".distance_km": "required for per-km travel"})
		}
		amt = (h.RatePerKm*int64(math.Round(l.DistanceKm*100)) + 50) / 100
	case "TRAVEL_FIXED_ALLOWANCE":
		amt = h.Fixed
	default:
		amt = l.AmountPaise
	}
	if amt <= 0 {
		return 0, domerr.Validation(map[string]string{key + ".amount_paise": "enter the amount"})
	}
	if h.MaxLimit > 0 && amt > h.MaxLimit {
		return 0, domerr.Validation(map[string]string{key + ".amount_paise": "exceeds the limit for this expense type"})
	}
	return amt, nil
}

// CreateClaim stores a draft. Per-km and fixed-allowance lines are priced here from the head.
func (s *Service) CreateClaim(ctx context.Context, a domain.Actor, in ClaimInput) (out ClaimView, err error) {
	err = s.do(ctx, a, "expense claim", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		emp, err := me(ctx, tx, a)
		if err != nil {
			return err
		}
		if in.AdvanceID != nil {
			st, err := tx.AdvanceStatusOf(ctx, *in.AdvanceID, emp)
			if noRows(err) {
				return domerr.Validation(map[string]string{"program_advance_id": "not one of your advances"})
			} else if err != nil {
				return err
			}
			if st != "DISBURSED" && st != "PARTIALLY_ADJUSTED" {
				return domerr.Validation(map[string]string{"program_advance_id": "this advance is not open"})
			}
		}
		type priced struct {
			in      ClaimLineInput
			date    time.Time
			claimed int64
		}
		var lines []priced
		var total int64
		for i, l := range in.Lines {
			key := fmt.Sprintf("lines[%d]", i)
			d, err := time.Parse("2006-01-02", l.Date)
			if err != nil || d.After(s.now().AddDate(0, 0, 1)) {
				return domerr.Validation(map[string]string{key + ".expense_date": "use a past or current date (YYYY-MM-DD)"})
			}
			h, err := tx.ExpenseHead(ctx, l.HeadID)
			if noRows(err) || (err == nil && !h.IsActive) {
				return domerr.Validation(map[string]string{key + ".expense_head_id": "choose an active expense type"})
			} else if err != nil {
				return err
			}
			amt, err := priceLine(h, l, key)
			if err != nil {
				return err
			}
			lines = append(lines, priced{l, d, amt})
			total += amt
		}
		no, err := tx.NextClaimNo(ctx)
		if err != nil {
			return err
		}
		id, err := tx.InsertClaim(ctx, emp, no, in.Title, in.AdvanceID, total)
		if err != nil {
			return err
		}
		for _, l := range lines {
			var km *float64
			if l.in.DistanceKm > 0 {
				v := l.in.DistanceKm
				km = &v
			}
			if err := tx.InsertClaimLine(ctx, id, l.in.HeadID, l.date, l.in.Description, km, l.claimed); err != nil {
				return err
			}
		}
		if out, err = tx.Claim(ctx, id); err != nil {
			return err
		}
		if out.Lines, err = tx.ClaimLines(ctx, id); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "EXPENSE_CLAIM_CREATED", "expense_claims", id.String(), nil, out, "")
	})
	return
}

func (s *Service) ListClaims(ctx context.Context, a domain.Actor, mode, status string, project *uuid.UUID) (out []ClaimView, err error) {
	out = []ClaimView{}
	err = s.do(ctx, a, "expense claim", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		sc, err := scopeOf(ctx, tx, a, mode)
		if err != nil {
			return err
		}
		sc.Project = project
		out, err = tx.Claims(ctx, sc, status, mode == "mine")
		return err
	})
	return
}

func (s *Service) GetClaim(ctx context.Context, a domain.Actor, id uuid.UUID) (out ClaimView, err error) {
	err = s.do(ctx, a, "expense claim", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		out, err = tx.Claim(ctx, id)
		if noRows(err) {
			return domerr.NotFound("claim not found")
		} else if err != nil {
			return err
		}
		ok, _, err := canSee(ctx, tx, a, out.EmployeeID)
		if err != nil {
			return err
		}
		if !ok {
			return domerr.NotFound("claim not found")
		}
		out.Lines, err = tx.ClaimLines(ctx, id)
		return err
	})
	return
}

var receiptTypes = map[string]string{".pdf": "application/pdf", ".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg"}

// MaxReceiptBytes is the largest accepted receipt.
const MaxReceiptBytes = 5 << 20

// UploadReceipt stores a receipt in object storage against one line of the caller's draft claim.
func (s *Service) UploadReceipt(ctx context.Context, a domain.Actor, claim, line uuid.UUID, filename string, r io.Reader, size int64) (out ClaimLine, err error) {
	ext := strings.ToLower(path.Ext(filename))
	want, ok := receiptTypes[ext]
	if !ok {
		return out, domerr.BadRequest("only PDF, PNG or JPG receipts are accepted")
	}
	if size <= 0 || size > MaxReceiptBytes {
		return out, domerr.BadRequest("receipt must be under 5 MB")
	}
	// Trust the bytes, not the file name: sniff the first 512 bytes and require them to match the extension.
	br := bufio.NewReader(r)
	head, _ := br.Peek(512)
	ct := http.DetectContentType(head)
	if ct != want {
		return out, domerr.BadRequest("the file content does not match a PDF, PNG or JPG receipt")
	}
	if s.Store == nil {
		return out, domerr.Conflict("file storage is not configured")
	}
	err = s.do(ctx, a, "expense claim", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		c, err := lockClaim(ctx, tx, claim)
		if err != nil {
			return err
		}
		emp, err := me(ctx, tx, a)
		if err != nil {
			return err
		}
		if c.EmployeeID != emp {
			return domerr.NotFound("claim not found")
		}
		if c.Status != "DRAFT" {
			return domerr.Conflict("receipts can only be added to a draft claim")
		}
		key := fmt.Sprintf("expenses/%s/%s/%s%s", cid, claim, line, ext)
		exists, err := tx.LineExists(ctx, claim, line)
		if err != nil {
			return err
		}
		if !exists {
			return domerr.NotFound("claim line not found")
		}
		if err := s.Store.Put(ctx, key, br, size, ct); err != nil {
			return err
		}
		if err := tx.SetReceipt(ctx, claim, line, key, path.Base(filename)); err != nil {
			return err
		}
		ls, err := tx.ClaimLines(ctx, claim)
		if err != nil {
			return err
		}
		for _, l := range ls {
			if l.ID == line {
				out = l
			}
		}
		return audit(ctx, tx, cid, "EXPENSE_RECEIPT_UPLOADED", "expense_claims", claim.String(), nil, map[string]any{"line_id": line, "file": path.Base(filename)}, "")
	})
	return
}

// ReceiptURL returns a short-lived download link for a line's receipt to the owner, their supervisor or an admin.
func (s *Service) ReceiptURL(ctx context.Context, a domain.Actor, line uuid.UUID) (out ReceiptLink, err error) {
	err = s.do(ctx, a, "expense claim", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		ref, err := tx.ReceiptOf(ctx, line)
		if noRows(err) {
			return domerr.NotFound("receipt not found")
		} else if err != nil {
			return err
		}
		if ok, _, err := canSee(ctx, tx, a, ref.Employee); err != nil {
			return err
		} else if !ok || ref.Key == nil {
			return domerr.NotFound("receipt not found")
		}
		out.URL, out.ExpiresAt, err = s.Store.PresignGet(ctx, *ref.Key, *ref.Name)
		out.Filename = *ref.Name
		return err
	})
	return
}

// SubmitClaim sends a draft for approval after checking that every line that needs a receipt has one.
func (s *Service) SubmitClaim(ctx context.Context, a domain.Actor, id uuid.UUID) (out ClaimView, err error) {
	err = s.do(ctx, a, "expense claim", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		c, err := lockClaim(ctx, tx, id)
		if err != nil {
			return err
		}
		emp, err := me(ctx, tx, a)
		if err != nil {
			return err
		}
		if c.EmployeeID != emp {
			return domerr.NotFound("claim not found")
		}
		if c.Status != "DRAFT" {
			return domerr.Conflict("this claim has already been submitted")
		}
		missing, err := tx.MissingReceipts(ctx, id)
		if err != nil {
			return err
		}
		if missing > 0 {
			return domerr.Validation(map[string]string{"lines": fmt.Sprintf("%d line(s) need a receipt", missing)})
		}
		e, err := employee(ctx, tx, emp)
		if err != nil {
			return err
		}
		next := "PENDING_ADMIN"
		if e.Supervisor != nil {
			next = "PENDING_SUPERVISOR"
		}
		if err := tx.SubmitClaimRow(ctx, id, next); err != nil {
			return err
		}
		if out, err = tx.Claim(ctx, id); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "EXPENSE_CLAIM_SUBMITTED", "expense_claims", id.String(), map[string]any{"status": "DRAFT"}, map[string]any{"status": next}, "")
	})
	return
}

// setApprovals writes per-line approved amounts (never above the claim) and returns the total;
// lines not mentioned keep their current approved amount, or the claimed amount if none was set.
func setApprovals(ctx context.Context, tx Tx, claim uuid.UUID, ls []LineApproval) (int64, error) {
	ids := make([]uuid.UUID, 0, len(ls))
	for _, l := range ls {
		ok, err := tx.ApproveLine(ctx, claim, l.ID, l.Approved)
		if err != nil {
			return 0, err
		}
		if !ok {
			return 0, domerr.Validation(map[string]string{"lines": "approved amount is above the claimed amount, or the line is not part of this claim"})
		}
		ids = append(ids, l.ID)
	}
	if err := tx.DefaultApprovals(ctx, claim, ids); err != nil {
		return 0, err
	}
	return tx.ApprovedTotal(ctx, claim)
}

func (s *Service) SupervisorReviewClaim(ctx context.Context, a domain.Actor, id uuid.UUID, in ClaimReview) (out ClaimView, err error) {
	err = s.do(ctx, a, "expense claim", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		prev, err := lockClaim(ctx, tx, id)
		if err != nil {
			return err
		}
		if _, sup, err := canSee(ctx, tx, a, prev.EmployeeID); err != nil {
			return err
		} else if !sup {
			return domerr.NotFound("claim not found")
		}
		if prev.Status != "PENDING_SUPERVISOR" {
			return domerr.Conflict("this claim is not waiting for supervisor review")
		}
		if !in.Approve && in.Notes == "" {
			return domerr.Validation(map[string]string{"notes": "required when rejecting"})
		}
		next := "PENDING_ADMIN"
		var total int64
		if in.Approve {
			if total, err = setApprovals(ctx, tx, id, in.Lines); err != nil {
				return err
			}
			if total == 0 {
				return domerr.Validation(map[string]string{"lines": "approve at least one amount, or reject the claim"})
			}
		} else {
			next = "REJECTED"
		}
		if err := tx.SetClaimSupervisorReview(ctx, id, next, total, a.UserID, in.Notes); err != nil {
			return err
		}
		if out, err = tx.Claim(ctx, id); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "EXPENSE_CLAIM_SUPERVISOR_REVIEWED", "expense_claims", id.String(), prev, out, in.Notes)
	})
	return
}

// AdminDecideClaim gives the final approval. With a linked program advance the approved total is
// first set against the advance balance; only the rest is payable to the employee.
func (s *Service) AdminDecideClaim(ctx context.Context, a domain.Actor, id uuid.UUID, in ClaimReview) (out ClaimView, err error) {
	err = s.do(ctx, a, "expense claim", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		prev, err := lockClaim(ctx, tx, id)
		if err != nil {
			return err
		}
		if prev.Status != "PENDING_ADMIN" && !(prev.Status == "PENDING_SUPERVISOR" && !in.Approve) {
			return domerr.Conflict("this claim is not waiting for admin review")
		}
		if !in.Approve && in.Notes == "" {
			return domerr.Validation(map[string]string{"notes": "required when rejecting"})
		}
		if !in.Approve {
			if err := tx.RejectClaim(ctx, id, a.UserID, in.Notes); err != nil {
				return err
			}
		} else {
			total, err := setApprovals(ctx, tx, id, in.Lines)
			if err != nil {
				return err
			}
			if total == 0 {
				return domerr.Validation(map[string]string{"lines": "approve at least one amount, or reject the claim"})
			}
			var adj int64
			if prev.AdvanceID != nil {
				adv, err := lockAdvance(ctx, tx, *prev.AdvanceID)
				if err != nil {
					return err
				}
				adj = total
				if adj > adv.Balance {
					adj = adv.Balance
				}
				bal, st := adv.Balance-adj, "PARTIALLY_ADJUSTED"
				if bal == 0 {
					st = "SETTLED"
				}
				if err := tx.AdjustAdvance(ctx, adv.ID, adj, bal, st); err != nil {
					return err
				}
			}
			net, st := total-adj, "APPROVED"
			if net == 0 {
				st = "SETTLED"
			}
			if err := tx.ApproveClaim(ctx, id, st, total, adj, net, a.UserID, in.Notes); err != nil {
				return err
			}
		}
		if out, err = tx.Claim(ctx, id); err != nil {
			return err
		}
		if out.Lines, err = tx.ClaimLines(ctx, id); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "EXPENSE_CLAIM_ADMIN_DECIDED", "expense_claims", id.String(), prev, out, in.Notes)
	})
	return
}

func (s *Service) MarkReimbursed(ctx context.Context, a domain.Actor, id uuid.UUID, in ReimburseInput) (out ClaimView, err error) {
	err = s.do(ctx, a, "expense claim", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		prev, err := lockClaim(ctx, tx, id)
		if err != nil {
			return err
		}
		if prev.Status != "APPROVED" {
			return domerr.Conflict("only an approved claim with an amount payable can be marked reimbursed")
		}
		if err := tx.MarkClaimReimbursed(ctx, id, in.PaymentRef); err != nil {
			return err
		}
		if out, err = tx.Claim(ctx, id); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "EXPENSE_CLAIM_REIMBURSED", "expense_claims", id.String(), prev, out, "")
	})
	return
}
