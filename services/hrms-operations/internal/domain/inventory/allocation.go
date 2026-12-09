package inventory

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// ---- entitlements ----

func (s *Service) ListEntitlements(ctx context.Context, a domain.Actor) (out []EntitlementView, err error) {
	err = s.do(ctx, a, "entitlement", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		out, err = tx.ListEntitlements(ctx)
		return err
	})
	return nonNil(out), err
}

func (s *Service) SaveEntitlement(ctx context.Context, a domain.Actor, in EntitlementInput) error {
	return s.do(ctx, a, "entitlement", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		if err := tx.UpsertEntitlement(ctx, in); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "inventory.entitlement.save", "inv_entitlements", in.DesignationID.String(), nil, in, "")
	})
}

func (s *Service) DeleteEntitlement(ctx context.Context, a domain.Actor, id uuid.UUID) error {
	return s.do(ctx, a, "entitlement", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		ok, err := tx.DeleteEntitlement(ctx, id)
		if err != nil {
			return err
		}
		if !ok {
			return domerr.NotFound("entitlement not found")
		}
		return audit(ctx, tx, cid, "inventory.entitlement.delete", "inv_entitlements", id.String(), nil, nil, "")
	})
}

// ---- allocations ----

// Issue gives stock to an active employee through an ISSUE voucher.
func (s *Service) Issue(ctx context.Context, a domain.Actor, in IssueInput) (out AllocationView, err error) {
	err = s.do(ctx, a, "allocation", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		out, err = s.issueIn(ctx, tx, cid, a, in)
		return err
	})
	return
}

// issueIn issues stock to an employee inside the caller's unit of work.
func (s *Service) issueIn(ctx context.Context, tx Tx, cid uuid.UUID, a domain.Actor, in IssueInput) (AllocationView, error) {
	var out AllocationView
	d, err := s.date(in.IssueDate)
	if err != nil {
		return out, err
	}
	status, desig, err := tx.EmployeeIssueInfo(ctx, in.EmployeeID)
	if err != nil {
		return out, err
	}
	if status != "ACTIVE" {
		return out, domerr.Conflict("items can only be issued to active employees")
	}
	size, err := checkItemSize(ctx, tx, in.ItemID, in.Size)
	if err != nil {
		return out, err
	}
	var next *time.Time
	cycle, found, err := tx.EntitlementCycle(ctx, desig, in.ItemID)
	if err != nil {
		return out, err
	}
	if found {
		n := d.AddDate(0, 0, cycle)
		next = &n
	}
	id, err := tx.InsertAllocation(ctx, NewAllocation{EmployeeID: in.EmployeeID, ItemID: in.ItemID, StoreID: in.StoreID, Size: size, Qty: in.Qty, IssueDate: d, NextReplacement: next, IssuedBy: a.UserID, Note: in.Note})
	if err != nil {
		return out, err
	}
	party, err := ensureEmployeeParty(ctx, tx, in.EmployeeID)
	if err != nil {
		return out, err
	}
	st := in.StoreID
	if _, err := postVoucher(ctx, tx, VoucherDraft{Type: "ISSUE", Date: d, PartyID: &party, StoreID: &st, Notes: in.Note, By: a.UserID, RefType: "allocation", RefID: &id,
		Lines: []LineDraft{{ItemID: in.ItemID, Size: size, Qty: in.Qty, Sign: -1}}}); err != nil {
		return out, err
	}
	if out, err = tx.Allocation(ctx, id); err != nil {
		return out, err
	}
	return out, audit(ctx, tx, cid, "inventory.allocation.issue", "inv_allocations", id.String(), nil, out, "")
}

// returnedQty resolves how many units a return, damage or exchange covers (0 = everything
// still out) and the allocation status afterwards.
func returnedQty(st AllocationState, requested int) (n int, status string, err error) {
	held := st.Qty - st.Returned
	n = requested
	if n == 0 {
		n = held
	}
	if n <= 0 || n > held {
		return 0, "", domerr.Validation(map[string]string{"qty": "must be between 1 and the quantity still issued"})
	}
	status = "ISSUED"
	if st.Returned+n == st.Qty {
		status = "RETURNED"
	}
	return n, status, nil
}

// Return takes units back from an employee: restocked through a RETURN voucher, or scrapped
// (optionally recovering their value from salary).
func (s *Service) Return(ctx context.Context, a domain.Actor, id uuid.UUID, in ReturnInput) (out AllocationView, err error) {
	err = s.do(ctx, a, "allocation", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		st, err := tx.AllocationForUpdate(ctx, id)
		if err != nil {
			return err
		}
		n, status, err := returnedQty(st, in.Qty)
		if err != nil {
			return err
		}
		note := strings.TrimSpace(in.Action + " " + in.Note)
		if err := tx.RecordReturn(ctx, id, n, status, note); err != nil {
			return err
		}
		if in.Action == "RESTOCK" {
			d, _ := s.date("")
			party, err := ensureEmployeeParty(ctx, tx, st.EmployeeID)
			if err != nil {
				return err
			}
			store := st.StoreID
			if _, err := postVoucher(ctx, tx, VoucherDraft{Type: "RETURN", Date: d, PartyID: &party, StoreID: &store, Notes: in.Note, By: a.UserID, RefType: "allocation", RefID: &id,
				Lines: []LineDraft{{ItemID: st.ItemID, Size: st.Size, Qty: n, Sign: 1}}}); err != nil {
				return err
			}
		}
		if in.Action == "SCRAP" && in.Chargeable {
			amt := in.AmountPaise
			if amt == 0 {
				cost, err := tx.ItemUnitCost(ctx, st.ItemID)
				if err != nil {
					return err
				}
				amt = cost * int64(n)
			}
			if amt <= 0 {
				return domerr.Validation(map[string]string{"amount_paise": "the item has no cost; enter the amount to recover"})
			}
			if err := addRecovery(ctx, tx, cid, st.EmployeeID, "SCRAP_RETURN", id, amt, in.Note); err != nil {
				return err
			}
		}
		if out, err = tx.Allocation(ctx, id); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "inventory.allocation.return", "inv_allocations", id.String(), nil, out, in.Action)
	})
	return
}

// ListAllocations lists allocations; mine restricts them to the caller's own.
func (s *Service) ListAllocations(ctx context.Context, a domain.Actor, employeeID *uuid.UUID, status string, mine bool) (out []AllocationView, err error) {
	err = s.do(ctx, a, "allocation", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		if mine {
			id, err := employeeOf(ctx, tx, a)
			if err != nil {
				return err
			}
			employeeID = &id
		}
		out, err = tx.ListAllocations(ctx, employeeID, status)
		return err
	})
	return nonNil(out), err
}

// Confirm lets an employee acknowledge delivery of their own allocation.
func (s *Service) Confirm(ctx context.Context, a domain.Actor, id uuid.UUID) (out AllocationView, err error) {
	err = s.do(ctx, a, "allocation", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		emp, err := employeeOf(ctx, tx, a)
		if err != nil {
			return err
		}
		ok, err := tx.ConfirmAllocation(ctx, id, a.UserID, emp)
		if err != nil {
			return err
		}
		if !ok {
			return domerr.NotFound("allocation not found")
		}
		if out, err = tx.Allocation(ctx, id); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "inventory.allocation.confirm", "inv_allocations", id.String(), nil, out, "")
	})
	return
}

// ---- employee sizes ----

// sizeTarget is the employee whose sizes are read or written: the caller when employeeID is nil.
func sizeTarget(ctx context.Context, tx Tx, a domain.Actor, employeeID *uuid.UUID) (uuid.UUID, error) {
	if employeeID != nil {
		// Row-level security scopes this lookup to the caller's company, so another tenant's id is "not found".
		ok, err := tx.EmployeeVisible(ctx, *employeeID)
		if err != nil {
			return uuid.Nil, err
		}
		if !ok {
			return uuid.Nil, domerr.NotFound("employee not found")
		}
		return *employeeID, nil
	}
	return employeeOf(ctx, tx, a)
}

func (s *Service) Sizes(ctx context.Context, a domain.Actor, employeeID *uuid.UUID) (out []SizeView, err error) {
	err = s.do(ctx, a, "sizes", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		id, err := sizeTarget(ctx, tx, a, employeeID)
		if err != nil {
			return err
		}
		out, err = tx.ListSizes(ctx, id)
		return err
	})
	return nonNil(out), err
}

func (s *Service) SaveSizes(ctx context.Context, a domain.Actor, employeeID *uuid.UUID, in []SizeView) error {
	if len(in) == 0 || len(in) > 20 {
		return domerr.Validation(map[string]string{"sizes": "send between 1 and 20 entries"})
	}
	return s.do(ctx, a, "sizes", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		id, err := sizeTarget(ctx, tx, a, employeeID)
		if err != nil {
			return err
		}
		for _, v := range in {
			if err := tx.UpsertSize(ctx, id, norm(v.SizeKey), norm(v.Size)); err != nil {
				return err
			}
		}
		return audit(ctx, tx, cid, "inventory.sizes.save", "inv_employee_sizes", id.String(), nil, in, "")
	})
}
