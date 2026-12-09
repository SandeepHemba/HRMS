package inventory

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// move appends a ledger row and applies it to the balance. A movement that would take the
// balance below zero is rejected, so stock can never go negative.
func move(ctx context.Context, tx Tx, m Movement) error {
	active, err := tx.StoreActive(ctx, m.StoreID)
	if err != nil {
		return err
	}
	if !active {
		return domerr.Conflict("this store is inactive")
	}
	if m.Qty < 0 {
		ok, err := tx.DebitStock(ctx, m.StoreID, m.ItemID, m.Size, -m.Qty)
		if err != nil {
			return err
		}
		if !ok {
			return domerr.Conflict("not enough stock in this store")
		}
	} else if err := tx.CreditStock(ctx, m.StoreID, m.ItemID, m.Size, m.Qty); err != nil {
		return err
	}
	return tx.AppendLedger(ctx, m)
}

// Receive books stock into a store through an ADJUSTMENT voucher.
func (s *Service) Receive(ctx context.Context, a domain.Actor, in ReceiptInput) error {
	d, err := s.date(in.Date)
	if err != nil {
		return err
	}
	return s.do(ctx, a, "stock receipt", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		size, err := checkItemSize(ctx, tx, in.ItemID, in.Size)
		if err != nil {
			return err
		}
		note := strings.TrimSpace(strings.Join([]string{in.Supplier, in.Note}, " "))
		st := in.StoreID
		if _, err := postVoucher(ctx, tx, VoucherDraft{Type: "ADJUSTMENT", Date: d, StoreID: &st, Invoice: in.InvoiceNo, Notes: note, By: a.UserID,
			Lines: []LineDraft{{ItemID: in.ItemID, Size: size, Qty: in.Qty, Rate: in.UnitCostPaise, Sign: 1}}}); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "inventory.stock.receive", "inv_stock_ledger", in.ItemID.String(), nil, in, "")
	})
}

// Adjust books a signed correction; a negative one cannot take the balance below zero.
func (s *Service) Adjust(ctx context.Context, a domain.Actor, in AdjustInput) error {
	if in.Qty == 0 {
		return domerr.Validation(map[string]string{"qty": "must not be zero"})
	}
	d, err := s.date(in.Date)
	if err != nil {
		return err
	}
	return s.do(ctx, a, "stock adjustment", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		size, err := checkItemSize(ctx, tx, in.ItemID, in.Size)
		if err != nil {
			return err
		}
		sign, qty := 1, in.Qty
		if qty < 0 {
			sign, qty = -1, -qty
		}
		st := in.StoreID
		if _, err := postVoucher(ctx, tx, VoucherDraft{Type: "ADJUSTMENT", Date: d, StoreID: &st, Notes: in.Reason, By: a.UserID,
			Lines: []LineDraft{{ItemID: in.ItemID, Size: size, Qty: qty, Sign: sign}}}); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "inventory.stock.adjust", "inv_stock_ledger", in.ItemID.String(), nil, in, in.Reason)
	})
}

// Balances lists stock per store, item and size and flags items at or below their reorder level.
func (s *Service) Balances(ctx context.Context, a domain.Actor, storeID, itemID *uuid.UUID) (out []BalanceRow, err error) {
	err = s.do(ctx, a, "stock", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		out, err = tx.Balances(ctx, storeID, itemID)
		return err
	})
	out = nonNil(out)
	for i := range out {
		out[i].Low = out[i].Reorder > 0 && out[i].ItemTotal <= out[i].Reorder
	}
	return out, err
}

func (s *Service) Ledger(ctx context.Context, a domain.Actor, storeID, itemID *uuid.UUID, from, to string) (out []LedgerRow, err error) {
	var f, t *time.Time
	for _, x := range []struct {
		v string
		d **time.Time
		n string
	}{{from, &f, "from"}, {to, &t, "to"}} {
		if x.v != "" {
			d, e := parseDate(x.n, x.v)
			if e != nil {
				return []LedgerRow{}, e
			}
			*x.d = &d
		}
	}
	err = s.do(ctx, a, "stock ledger", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		out, err = tx.Ledger(ctx, LedgerFilter{StoreID: storeID, ItemID: itemID, From: f, To: t})
		return err
	})
	return nonNil(out), err
}
