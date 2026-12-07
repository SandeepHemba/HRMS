package inventory

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

// DamageLossInput reports issued stock as damaged or lost. The units leave the employee's
// holding without coming back to the store; a chargeable report recovers their value from salary.
type DamageLossInput struct {
	Kind        string `json:"kind" binding:"required,oneof=DAMAGED LOST"`
	Qty         int    `json:"qty" binding:"min=0"` // 0 = everything still out
	Chargeable  bool   `json:"chargeable"`
	AmountPaise int64  `json:"amount_paise" binding:"min=0,max=10000000000"`
	Note        string `json:"note" binding:"max=200"`
}

// DamageLoss posts a DAMAGE_LOSS voucher against an employee's allocation.
func (s *Service) DamageLoss(ctx context.Context, p middleware.Principal, id uuid.UUID, in DamageLossInput) (out AllocationView, err error) {
	err = s.tx(ctx, p, "allocation", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		var qty, ret int
		var itemID, storeID, empID uuid.UUID
		var size string
		if err := tx.QueryRow(ctx, `SELECT qty, returned_qty, item_id, store_id, size, employee_id FROM inv_allocations WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, cid).Scan(&qty, &ret, &itemID, &storeID, &size, &empID); err != nil {
			if err == pgx.ErrNoRows {
				return httpx.NotFound("allocation not found")
			}
			return err
		}
		n := in.Qty
		if n == 0 {
			n = qty - ret
		}
		if n <= 0 || n > qty-ret {
			return httpx.Validation(map[string]string{"qty": "must be between 1 and the quantity still issued"})
		}
		status := "ISSUED"
		if ret+n == qty {
			status = "RETURNED"
		}
		if _, err := tx.Exec(ctx, `UPDATE inv_allocations SET returned_qty=returned_qty+$3, status=$4, note=COALESCE(NULLIF($5,''), note) WHERE id=$1 AND company_id=$2`,
			id, cid, n, status, strings.TrimSpace(in.Kind+" "+in.Note)); err != nil {
			return err
		}
		var cost int64
		if err := tx.QueryRow(ctx, `SELECT unit_cost_paise FROM inv_items WHERE id=$1 AND company_id=$2`, itemID, cid).Scan(&cost); err != nil {
			return err
		}
		amt := in.AmountPaise
		if in.Chargeable && amt == 0 {
			amt = cost * int64(n)
		}
		if in.Chargeable && amt <= 0 {
			return httpx.Validation(map[string]string{"amount_paise": "the item has no cost; enter the amount to recover"})
		}
		party, err := ensureEmployeeParty(ctx, tx, cid, empID)
		if err != nil {
			return err
		}
		d, _ := s.date("")
		st := storeID
		note := strings.TrimSpace(in.Kind + " " + in.Note)
		// Sign 0: the stock already left the store when it was issued, so nothing moves again.
		if _, err := postVoucher(ctx, tx, cid, voucherDraft{Type: "DAMAGE_LOSS", Date: d, PartyID: &party, StoreID: &st, Notes: note, By: p.UserID, RefType: "allocation", RefID: &id,
			Lines: []lineDraft{{ItemID: itemID, Size: size, Qty: n, Rate: cost, Sign: 0}}}); err != nil {
			return err
		}
		if in.Chargeable {
			if err := addRecovery(ctx, tx, q, cid, empID, "DAMAGE_LOSS", id, amt, note); err != nil {
				return err
			}
		}
		if out, err = scanAlloc(tx.QueryRow(ctx, allocSelect+` WHERE a.id=$1`, id)); err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "inventory.allocation.damage_loss", "inv_allocations", id.String(), nil, out, in.Kind)
	})
	return
}

// WriteOffInput removes damaged or lost units from a store's own stock.
type WriteOffInput struct {
	StoreID uuid.UUID `json:"store_id" binding:"required"`
	ItemID  uuid.UUID `json:"item_id" binding:"required"`
	Size    string    `json:"size"`
	Qty     int       `json:"qty" binding:"required,min=1,max=100000"`
	Reason  string    `json:"reason" binding:"required,max=200"`
}

// WriteOff posts a party-less DAMAGE_LOSS voucher that takes the units out of stock.
func (s *Service) WriteOff(ctx context.Context, p middleware.Principal, in WriteOffInput) (out VoucherView, err error) {
	err = s.tx(ctx, p, "voucher", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		size, err := checkItemSize(ctx, tx, cid, in.ItemID, in.Size)
		if err != nil {
			return err
		}
		d, _ := s.date("")
		st := in.StoreID
		if out, err = postVoucher(ctx, tx, cid, voucherDraft{Type: "DAMAGE_LOSS", Date: d, StoreID: &st, Notes: in.Reason, By: p.UserID,
			Lines: []lineDraft{{ItemID: in.ItemID, Size: size, Qty: in.Qty, Sign: -1}}}); err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "inventory.stock.write_off", "inv_vouchers", out.ID.String(), nil, out, in.Reason)
	})
	return
}

// ExchangeInput swaps issued units for another size of the same item.
type ExchangeInput struct {
	Qty         int    `json:"qty" binding:"min=0"` // 0 = everything still out
	NewSize     string `json:"new_size" binding:"required,max=20"`
	Condition   string `json:"return_condition" binding:"required,oneof=RESTOCK SCRAP"`
	Chargeable  bool   `json:"chargeable"` // recover the value of scrapped returns from salary
	AmountPaise int64  `json:"amount_paise" binding:"min=0,max=10000000000"`
	Note        string `json:"note" binding:"max=200"`
}

// Exchange returns units and issues the same item in a new size through one EXCHANGE voucher.
func (s *Service) Exchange(ctx context.Context, p middleware.Principal, id uuid.UUID, in ExchangeInput) (out AllocationView, err error) {
	err = s.tx(ctx, p, "allocation", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		var qty, ret int
		var itemID, storeID, empID uuid.UUID
		var size string
		if err := tx.QueryRow(ctx, `SELECT qty, returned_qty, item_id, store_id, size, employee_id FROM inv_allocations WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, cid).Scan(&qty, &ret, &itemID, &storeID, &size, &empID); err != nil {
			if err == pgx.ErrNoRows {
				return httpx.NotFound("allocation not found")
			}
			return err
		}
		n := in.Qty
		if n == 0 {
			n = qty - ret
		}
		if n <= 0 || n > qty-ret {
			return httpx.Validation(map[string]string{"qty": "must be between 1 and the quantity still issued"})
		}
		newSize, err := checkItemSize(ctx, tx, cid, itemID, in.NewSize)
		if err != nil {
			return err
		}
		if newSize == size {
			return httpx.Validation(map[string]string{"new_size": "choose a different size"})
		}
		status := "ISSUED"
		if ret+n == qty {
			status = "RETURNED"
		}
		if _, err := tx.Exec(ctx, `UPDATE inv_allocations SET returned_qty=returned_qty+$3, status=$4, note=COALESCE(NULLIF($5,''), note) WHERE id=$1 AND company_id=$2`,
			id, cid, n, status, strings.TrimSpace("EXCHANGE "+size+"->"+newSize+" "+in.Note)); err != nil {
			return err
		}
		var cost int64
		var cycle *int
		var desig uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT unit_cost_paise FROM inv_items WHERE id=$1 AND company_id=$2`, itemID, cid).Scan(&cost); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT designation_id FROM employees WHERE id=$1 AND company_id=$2`, empID, cid).Scan(&desig); err != nil {
			return err
		}
		d, _ := s.date("")
		var next any
		var c int
		if err := tx.QueryRow(ctx, `SELECT cycle_days FROM inv_entitlements WHERE company_id=$1 AND designation_id=$2 AND item_id=$3`, cid, desig, itemID).Scan(&c); err == nil {
			cycle = &c
			next = d.AddDate(0, 0, *cycle)
		} else if err != pgx.ErrNoRows {
			return err
		}
		var newID uuid.UUID
		if err := tx.QueryRow(ctx, `INSERT INTO inv_allocations (company_id, employee_id, item_id, store_id, size, qty, issue_date, next_replacement_date, issued_by, note)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,NULLIF($10,'')) RETURNING id`, cid, empID, itemID, storeID, newSize, n, d, next, p.UserID, strings.TrimSpace("EXCHANGE of "+size+" "+in.Note)).Scan(&newID); err != nil {
			return err
		}
		party, err := ensureEmployeeParty(ctx, tx, cid, empID)
		if err != nil {
			return err
		}
		st := storeID
		lines := []lineDraft{}
		if in.Condition == "RESTOCK" {
			lines = append(lines, lineDraft{ItemID: itemID, Size: size, Qty: n, Sign: 1})
		} else {
			lines = append(lines, lineDraft{ItemID: itemID, Size: size, Qty: n, Sign: 0}) // scrapped: recorded, no stock back
		}
		lines = append(lines, lineDraft{ItemID: itemID, Size: newSize, Qty: n, Sign: -1})
		if _, err := postVoucher(ctx, tx, cid, voucherDraft{Type: "EXCHANGE", Date: d, PartyID: &party, StoreID: &st, Notes: in.Note, By: p.UserID, RefType: "allocation", RefID: &newID, Lines: lines}); err != nil {
			return err
		}
		if in.Condition == "SCRAP" && in.Chargeable {
			amt := in.AmountPaise
			if amt == 0 {
				amt = cost * int64(n)
			}
			if amt <= 0 {
				return httpx.Validation(map[string]string{"amount_paise": "the item has no cost; enter the amount to recover"})
			}
			if err := addRecovery(ctx, tx, q, cid, empID, "EXCHANGE", id, amt, in.Note); err != nil {
				return err
			}
		}
		if out, err = scanAlloc(tx.QueryRow(ctx, allocSelect+` WHERE a.id=$1`, newID)); err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "inventory.allocation.exchange", "inv_allocations", id.String(), nil, map[string]any{"from": id, "to": newID, "qty": n, "old_size": size, "new_size": newSize}, in.Condition)
	})
	return
}
