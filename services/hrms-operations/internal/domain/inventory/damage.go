package inventory

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// lockedAllocation loads an allocation row for update; a missing row is a 404 for this resource.
func lockedAllocation(ctx context.Context, tx Tx, id uuid.UUID) (AllocationState, error) {
	st, err := tx.AllocationForUpdate(ctx, id)
	if noRows(err) {
		return st, domerr.NotFound("allocation not found")
	}
	return st, err
}

// DamageLoss posts a DAMAGE_LOSS voucher against an employee's allocation. The units leave
// the employee's holding without returning to the store; a chargeable report recovers their
// value from salary.
func (s *Service) DamageLoss(ctx context.Context, a domain.Actor, id uuid.UUID, in DamageLossInput) (out AllocationView, err error) {
	err = s.do(ctx, a, "allocation", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		st, err := lockedAllocation(ctx, tx, id)
		if err != nil {
			return err
		}
		n, status, err := returnedQty(st, in.Qty)
		if err != nil {
			return err
		}
		if err := tx.RecordReturn(ctx, id, n, status, strings.TrimSpace(in.Kind+" "+in.Note)); err != nil {
			return err
		}
		cost, err := tx.ItemUnitCost(ctx, st.ItemID)
		if err != nil {
			return err
		}
		amt := in.AmountPaise
		if in.Chargeable && amt == 0 {
			amt = cost * int64(n)
		}
		if in.Chargeable && amt <= 0 {
			return domerr.Validation(map[string]string{"amount_paise": "the item has no cost; enter the amount to recover"})
		}
		party, err := ensureEmployeeParty(ctx, tx, st.EmployeeID)
		if err != nil {
			return err
		}
		d, _ := s.date("")
		store := st.StoreID
		note := strings.TrimSpace(in.Kind + " " + in.Note)
		// Sign 0: the stock already left the store when it was issued, so nothing moves again.
		if _, err := postVoucher(ctx, tx, VoucherDraft{Type: "DAMAGE_LOSS", Date: d, PartyID: &party, StoreID: &store, Notes: note, By: a.UserID, RefType: "allocation", RefID: &id,
			Lines: []LineDraft{{ItemID: st.ItemID, Size: st.Size, Qty: n, Rate: cost, Sign: 0}}}); err != nil {
			return err
		}
		if in.Chargeable {
			if err := addRecovery(ctx, tx, cid, st.EmployeeID, "DAMAGE_LOSS", id, amt, note); err != nil {
				return err
			}
		}
		if out, err = tx.Allocation(ctx, id); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "inventory.allocation.damage_loss", "inv_allocations", id.String(), nil, out, in.Kind)
	})
	return
}

// WriteOff posts a party-less DAMAGE_LOSS voucher that takes the units out of stock.
func (s *Service) WriteOff(ctx context.Context, a domain.Actor, in WriteOffInput) (out VoucherView, err error) {
	err = s.do(ctx, a, "voucher", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		size, err := checkItemSize(ctx, tx, in.ItemID, in.Size)
		if err != nil {
			return err
		}
		d, _ := s.date("")
		store := in.StoreID
		if out, err = postVoucher(ctx, tx, VoucherDraft{Type: "DAMAGE_LOSS", Date: d, StoreID: &store, Notes: in.Reason, By: a.UserID,
			Lines: []LineDraft{{ItemID: in.ItemID, Size: size, Qty: in.Qty, Sign: -1}}}); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "inventory.stock.write_off", "inv_vouchers", out.ID.String(), nil, out, in.Reason)
	})
	return
}

// Exchange returns units and issues the same item in a new size through one EXCHANGE voucher.
func (s *Service) Exchange(ctx context.Context, a domain.Actor, id uuid.UUID, in ExchangeInput) (out AllocationView, err error) {
	err = s.do(ctx, a, "allocation", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		st, err := lockedAllocation(ctx, tx, id)
		if err != nil {
			return err
		}
		n, status, err := returnedQty(st, in.Qty)
		if err != nil {
			return err
		}
		newSize, err := checkItemSize(ctx, tx, st.ItemID, in.NewSize)
		if err != nil {
			return err
		}
		if newSize == st.Size {
			return domerr.Validation(map[string]string{"new_size": "choose a different size"})
		}
		if err := tx.RecordReturn(ctx, id, n, status, strings.TrimSpace("EXCHANGE "+st.Size+"->"+newSize+" "+in.Note)); err != nil {
			return err
		}
		cost, err := tx.ItemUnitCost(ctx, st.ItemID)
		if err != nil {
			return err
		}
		desig, err := tx.EmployeeDesignation(ctx, st.EmployeeID)
		if err != nil {
			return err
		}
		d, _ := s.date("")
		var next *time.Time
		cycle, found, err := tx.EntitlementCycle(ctx, desig, st.ItemID)
		if err != nil {
			return err
		}
		if found {
			t := d.AddDate(0, 0, cycle)
			next = &t
		}
		newID, err := tx.InsertAllocation(ctx, NewAllocation{EmployeeID: st.EmployeeID, ItemID: st.ItemID, StoreID: st.StoreID, Size: newSize, Qty: n, IssueDate: d, NextReplacement: next,
			IssuedBy: a.UserID, Note: strings.TrimSpace("EXCHANGE of " + st.Size + " " + in.Note)})
		if err != nil {
			return err
		}
		party, err := ensureEmployeeParty(ctx, tx, st.EmployeeID)
		if err != nil {
			return err
		}
		store := st.StoreID
		back := LineDraft{ItemID: st.ItemID, Size: st.Size, Qty: n, Sign: 0} // scrapped: recorded, no stock back
		if in.Condition == "RESTOCK" {
			back.Sign = 1
		}
		lines := []LineDraft{back, {ItemID: st.ItemID, Size: newSize, Qty: n, Sign: -1}}
		if _, err := postVoucher(ctx, tx, VoucherDraft{Type: "EXCHANGE", Date: d, PartyID: &party, StoreID: &store, Notes: in.Note, By: a.UserID, RefType: "allocation", RefID: &newID, Lines: lines}); err != nil {
			return err
		}
		if in.Condition == "SCRAP" && in.Chargeable {
			amt := in.AmountPaise
			if amt == 0 {
				amt = cost * int64(n)
			}
			if amt <= 0 {
				return domerr.Validation(map[string]string{"amount_paise": "the item has no cost; enter the amount to recover"})
			}
			if err := addRecovery(ctx, tx, cid, st.EmployeeID, "EXCHANGE", id, amt, in.Note); err != nil {
				return err
			}
		}
		if out, err = tx.Allocation(ctx, newID); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "inventory.allocation.exchange", "inv_allocations", id.String(), nil, map[string]any{"from": id, "to": newID, "qty": n, "old_size": st.Size, "new_size": newSize}, in.Condition)
	})
	return
}
