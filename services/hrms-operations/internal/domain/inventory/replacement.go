package inventory

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// CreateRequest lets an employee ask to replace an item they hold. Damaged or lost items
// are chargeable by default; only one request per allocation may be open at a time.
func (s *Service) CreateRequest(ctx context.Context, a domain.Actor, in RequestInput) (out RequestView, err error) {
	if in.Qty == 0 {
		in.Qty = 1
	}
	err = s.do(ctx, a, "replacement request", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		emp, err := employeeOf(ctx, tx, a)
		if err != nil {
			return err
		}
		held, err := tx.HeldAllocation(ctx, in.AllocationID, emp)
		if err != nil {
			return err
		}
		if held.Qty-held.Returned <= 0 {
			return domerr.Conflict("this uniform has already been returned")
		}
		if in.Qty > held.Qty-held.Returned {
			return domerr.Validation(map[string]string{"qty": "you only hold " + itoa(held.Qty-held.Returned) + " of this item"})
		}
		want := in.RequestedSize
		if want == "" {
			want = held.Size
		}
		want, err = checkItemSize(ctx, tx, held.ItemID, want)
		if err != nil {
			return err
		}
		open, err := tx.OpenRequestCount(ctx, in.AllocationID)
		if err != nil {
			return err
		}
		if open > 0 {
			return domerr.Conflict("a request for this uniform is already open")
		}
		chargeable := in.Reason == "DAMAGED" || in.Reason == "LOST"
		id, err := tx.InsertRequest(ctx, NewRequest{EmployeeID: emp, AllocationID: in.AllocationID, ItemID: held.ItemID, Qty: in.Qty, Size: want, Reason: in.Reason, Note: in.Note, Chargeable: chargeable})
		if err != nil {
			return err
		}
		if out, err = tx.Request(ctx, id); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "inventory.request.create", "inv_replacement_requests", id.String(), nil, out, "")
	})
	return
}

// ListRequests lists replacement requests; mine restricts them to the caller's own.
func (s *Service) ListRequests(ctx context.Context, a domain.Actor, status string, mine bool) (out []RequestView, err error) {
	err = s.do(ctx, a, "replacement request", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		var emp *uuid.UUID
		if mine {
			id, err := employeeOf(ctx, tx, a)
			if err != nil {
				return err
			}
			emp = &id
		}
		out, err = tx.ListRequests(ctx, status, emp)
		return err
	})
	return nonNil(out), err
}

// Review approves or rejects a pending request. Approval may charge the employee (recorded
// as a salary recovery) and may issue the replacement from a store in the same unit of work.
func (s *Service) Review(ctx context.Context, a domain.Actor, id uuid.UUID, approve bool, in ReviewInput) (out RequestView, err error) {
	if !approve && strings.TrimSpace(in.ReviewNotes) == "" {
		return out, domerr.Validation(map[string]string{"review_notes": "give a reason for rejecting"})
	}
	err = s.do(ctx, a, "replacement request", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		cur, err := tx.RequestForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if cur.Status != "PENDING" {
			return domerr.Conflict("this request has already been " + strings.ToLower(cur.Status))
		}
		if !approve {
			if err := tx.RejectRequest(ctx, id, a.UserID, in.ReviewNotes); err != nil {
				return err
			}
		} else {
			chargeable := cur.IsChargeable
			if in.IsChargeable != nil {
				chargeable = *in.IsChargeable
			}
			var charge int64
			if chargeable {
				if in.ChargeAmountPaise != nil {
					charge = *in.ChargeAmountPaise
				} else {
					cost, err := tx.ItemUnitCost(ctx, cur.ItemID)
					if err != nil {
						return err
					}
					charge = cost * int64(cur.Qty)
				}
				if charge <= 0 {
					return domerr.Validation(map[string]string{"charge_amount_paise": "the item has no cost; enter the amount to charge"})
				}
			}
			status := "APPROVED"
			if in.IssueReplacement {
				if in.StoreID == nil {
					return domerr.Validation(map[string]string{"store_id": "choose the store to issue from"})
				}
				if _, err := s.issueIn(ctx, tx, cid, a, IssueInput{EmployeeID: cur.EmployeeID, ItemID: cur.ItemID, StoreID: *in.StoreID, Size: cur.RequestedSize, Qty: cur.Qty, Note: "replacement " + cur.Reason}); err != nil {
					return err
				}
				status = "FULFILLED"
			}
			if err := tx.ResolveRequest(ctx, id, status, chargeable, charge, a.UserID, in.ReviewNotes); err != nil {
				return err
			}
			if chargeable {
				if err := addRecovery(ctx, tx, cid, cur.EmployeeID, "CHARGEABLE_REPLACEMENT", id, charge, cur.Reason); err != nil {
					return err
				}
			}
		}
		if out, err = tx.Request(ctx, id); err != nil {
			return err
		}
		action := "inventory.request.reject"
		if approve {
			action = "inventory.request.approve"
		}
		return audit(ctx, tx, cid, action, "inv_replacement_requests", id.String(), cur, out, in.ReviewNotes)
	})
	return
}

// ---- salary recoveries ----

// ListRecoveries lists salary recoveries; mine restricts them to the caller's own.
func (s *Service) ListRecoveries(ctx context.Context, a domain.Actor, status string, employeeID *uuid.UUID, mine bool) (out []RecoveryView, err error) {
	err = s.do(ctx, a, "recovery", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		if mine {
			id, err := employeeOf(ctx, tx, a)
			if err != nil {
				return err
			}
			employeeID = &id
		}
		out, err = tx.ListRecoveries(ctx, status, employeeID)
		return err
	})
	return nonNil(out), err
}

// Waive cancels a pending recovery that no open payroll run has reserved.
func (s *Service) Waive(ctx context.Context, a domain.Actor, id uuid.UUID, reason string) error {
	if strings.TrimSpace(reason) == "" {
		return domerr.Validation(map[string]string{"reason": "required"})
	}
	return s.do(ctx, a, "recovery", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		status, reserved, err := tx.RecoveryForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if status != "PENDING" {
			return domerr.Conflict("only pending recoveries can be waived")
		}
		if reserved > 0 {
			return domerr.Conflict("this recovery is part of an open payroll run; regenerate or lock the run first")
		}
		if err := tx.WaiveRecovery(ctx, id, reason); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "inventory.recovery.waive", "inv_salary_recoveries", id.String(), nil, nil, reason)
	})
}
