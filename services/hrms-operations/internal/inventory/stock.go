package inventory

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

type movement struct {
	StoreID, ItemID uuid.UUID
	Size, Type      string
	Qty             int // signed
	UnitCost        int64
	Date            time.Time
	RefType         string
	RefID           *uuid.UUID
	Supplier, Inv   string
	Note            string
	By              uuid.UUID
	VoucherID       *uuid.UUID
}

// checkItemSize validates the size against the item master and returns the normalised size
// (” for items without sizes).
func checkItemSize(ctx context.Context, tx pgx.Tx, cid, itemID uuid.UUID, size string) (string, error) {
	var applicable, active bool
	var sizes []string
	if err := tx.QueryRow(ctx, `SELECT size_applicable, sizes, is_active FROM inv_items WHERE id=$1 AND company_id=$2`, itemID, cid).Scan(&applicable, &sizes, &active); err != nil {
		return "", err
	}
	if !active {
		return "", httpx.Conflict("this item is inactive")
	}
	size = strings.ToUpper(strings.TrimSpace(size))
	if !applicable {
		if size != "" {
			return "", httpx.Validation(map[string]string{"size": "this item has no sizes"})
		}
		return "", nil
	}
	for _, z := range sizes {
		if z == size {
			return size, nil
		}
	}
	return "", httpx.Validation(map[string]string{"size": "choose one of: " + strings.Join(sizes, ", ")})
}

// move appends a ledger row and applies it to the balance. A movement that would take
// the balance below zero is rejected, so stock can never go negative.
func move(ctx context.Context, tx pgx.Tx, cid uuid.UUID, m movement) error {
	var storeActive bool
	if err := tx.QueryRow(ctx, `SELECT is_active FROM inv_stores WHERE id=$1 AND company_id=$2`, m.StoreID, cid).Scan(&storeActive); err != nil {
		return err
	}
	if !storeActive {
		return httpx.Conflict("this store is inactive")
	}
	if m.Qty < 0 {
		ct, err := tx.Exec(ctx, `UPDATE inv_stock_balance SET qty = qty + $5, updated_at = now() WHERE company_id=$1 AND store_id=$2 AND item_id=$3 AND size=$4 AND qty + $5 >= 0`,
			cid, m.StoreID, m.ItemID, m.Size, m.Qty)
		if err != nil {
			return err
		}
		if ct.RowsAffected() == 0 {
			return httpx.Conflict("not enough stock in this store")
		}
	} else if _, err := tx.Exec(ctx, `INSERT INTO inv_stock_balance (company_id, store_id, item_id, size, qty) VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (company_id, store_id, item_id, size) DO UPDATE SET qty = inv_stock_balance.qty + EXCLUDED.qty, updated_at = now()`, cid, m.StoreID, m.ItemID, m.Size, m.Qty); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO inv_stock_ledger (company_id, store_id, item_id, size, txn_type, qty, unit_cost_paise, txn_date, ref_type, ref_id, supplier, invoice_no, note, created_by, voucher_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,NULLIF($9,''),$10,NULLIF($11,''),NULLIF($12,''),NULLIF($13,''),$14,$15)`,
		cid, m.StoreID, m.ItemID, m.Size, m.Type, m.Qty, m.UnitCost, m.Date, m.RefType, m.RefID, m.Supplier, m.Inv, m.Note, m.By, m.VoucherID)
	return err
}

type ReceiptInput struct {
	StoreID       uuid.UUID `json:"store_id" binding:"required"`
	ItemID        uuid.UUID `json:"item_id" binding:"required"`
	Size          string    `json:"size"`
	Qty           int       `json:"qty" binding:"required,min=1,max=100000"`
	UnitCostPaise int64     `json:"unit_cost_paise" binding:"min=0,max=10000000000"`
	Supplier      string    `json:"supplier" binding:"max=120"`
	InvoiceNo     string    `json:"invoice_no" binding:"max=40"`
	Date          string    `json:"date"`
	Note          string    `json:"note" binding:"max=200"`
}

type AdjustInput struct {
	StoreID uuid.UUID `json:"store_id" binding:"required"`
	ItemID  uuid.UUID `json:"item_id" binding:"required"`
	Size    string    `json:"size"`
	Qty     int       `json:"qty" binding:"required"` // signed
	Reason  string    `json:"reason" binding:"required,min=3,max=200"`
	Date    string    `json:"date"`
}

func (s *Service) date(v string) (time.Time, error) {
	if v == "" {
		n := s.now()
		return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC), nil
	}
	return parseDate("date", v)
}

func (s *Service) Receive(ctx context.Context, p middleware.Principal, in ReceiptInput) error {
	d, err := s.date(in.Date)
	if err != nil {
		return err
	}
	return s.tx(ctx, p, "stock receipt", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		size, err := checkItemSize(ctx, tx, cid, in.ItemID, in.Size)
		if err != nil {
			return err
		}
		note := strings.TrimSpace(strings.Join([]string{in.Supplier, in.Note}, " "))
		st := in.StoreID
		if _, err := postVoucher(ctx, tx, cid, voucherDraft{Type: "ADJUSTMENT", Date: d, StoreID: &st, Invoice: in.InvoiceNo, Notes: note, By: p.UserID,
			Lines: []lineDraft{{ItemID: in.ItemID, Size: size, Qty: in.Qty, Rate: in.UnitCostPaise, Sign: 1}}}); err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "inventory.stock.receive", "inv_stock_ledger", in.ItemID.String(), nil, in, "")
	})
}

func (s *Service) Adjust(ctx context.Context, p middleware.Principal, in AdjustInput) error {
	if in.Qty == 0 {
		return httpx.Validation(map[string]string{"qty": "must not be zero"})
	}
	d, err := s.date(in.Date)
	if err != nil {
		return err
	}
	return s.tx(ctx, p, "stock adjustment", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		size, err := checkItemSize(ctx, tx, cid, in.ItemID, in.Size)
		if err != nil {
			return err
		}
		sign, qty := 1, in.Qty
		if qty < 0 {
			sign, qty = -1, -qty
		}
		st := in.StoreID
		if _, err := postVoucher(ctx, tx, cid, voucherDraft{Type: "ADJUSTMENT", Date: d, StoreID: &st, Notes: in.Reason, By: p.UserID,
			Lines: []lineDraft{{ItemID: in.ItemID, Size: size, Qty: qty, Sign: sign}}}); err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "inventory.stock.adjust", "inv_stock_ledger", in.ItemID.String(), nil, in, in.Reason)
	})
}

type BalanceRow struct {
	StoreID   uuid.UUID `json:"store_id"`
	Store     string    `json:"store"`
	ItemID    uuid.UUID `json:"item_id"`
	ItemCode  string    `json:"item_code"`
	Item      string    `json:"item"`
	Size      string    `json:"size"`
	Qty       int       `json:"qty"`
	ItemTotal int       `json:"item_total"`
	Reorder   int       `json:"reorder_level"`
	Low       bool      `json:"low"`
}

func (s *Service) Balances(ctx context.Context, p middleware.Principal, storeID, itemID *uuid.UUID) (out []BalanceRow, err error) {
	out = []BalanceRow{}
	err = s.tx(ctx, p, "stock", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		rows, err := tx.Query(ctx, `SELECT * FROM (
				SELECT b.store_id, st.name AS store_name, b.item_id, i.code AS item_code, i.name AS item_name, b.size, b.qty, SUM(b.qty) OVER (PARTITION BY b.item_id)::int AS total, i.reorder_level
				FROM inv_stock_balance b JOIN inv_items i ON i.id=b.item_id JOIN inv_stores st ON st.id=b.store_id
				WHERE b.company_id=$1) x
			WHERE ($2::uuid IS NULL OR store_id=$2) AND ($3::uuid IS NULL OR item_id=$3)
			ORDER BY item_code, size, store_name`, cid, storeID, itemID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r BalanceRow
			if err := rows.Scan(&r.StoreID, &r.Store, &r.ItemID, &r.ItemCode, &r.Item, &r.Size, &r.Qty, &r.ItemTotal, &r.Reorder); err != nil {
				return err
			}
			r.Low = r.Reorder > 0 && r.ItemTotal <= r.Reorder
			out = append(out, r)
		}
		return rows.Err()
	})
	return
}

type LedgerRow struct {
	ID            uuid.UUID  `json:"id"`
	Date          string     `json:"txn_date"`
	Store         string     `json:"store"`
	ItemCode      string     `json:"item_code"`
	Item          string     `json:"item"`
	Size          string     `json:"size"`
	Type          string     `json:"txn_type"`
	Qty           int        `json:"qty"`
	UnitCostPaise int64      `json:"unit_cost_paise"`
	Supplier      *string    `json:"supplier"`
	InvoiceNo     *string    `json:"invoice_no"`
	Note          *string    `json:"note"`
	RefID         *uuid.UUID `json:"ref_id"`
}

func (s *Service) Ledger(ctx context.Context, p middleware.Principal, storeID, itemID *uuid.UUID, from, to string) (out []LedgerRow, err error) {
	out = []LedgerRow{}
	var f, t *time.Time
	for _, x := range []struct {
		v string
		d **time.Time
		n string
	}{{from, &f, "from"}, {to, &t, "to"}} {
		if x.v != "" {
			d, e := parseDate(x.n, x.v)
			if e != nil {
				return out, e
			}
			*x.d = &d
		}
	}
	err = s.tx(ctx, p, "stock ledger", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		rows, err := tx.Query(ctx, `SELECT l.id, to_char(l.txn_date,'YYYY-MM-DD'), st.name, i.code, i.name, l.size, l.txn_type, l.qty, l.unit_cost_paise, l.supplier, l.invoice_no, l.note, l.ref_id
			FROM inv_stock_ledger l JOIN inv_items i ON i.id=l.item_id JOIN inv_stores st ON st.id=l.store_id
			WHERE l.company_id=$1 AND ($2::uuid IS NULL OR l.store_id=$2) AND ($3::uuid IS NULL OR l.item_id=$3)
			  AND ($4::date IS NULL OR l.txn_date >= $4) AND ($5::date IS NULL OR l.txn_date <= $5)
			ORDER BY l.created_at DESC LIMIT 500`, cid, storeID, itemID, f, t)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r LedgerRow
			if err := rows.Scan(&r.ID, &r.Date, &r.Store, &r.ItemCode, &r.Item, &r.Size, &r.Type, &r.Qty, &r.UnitCostPaise, &r.Supplier, &r.InvoiceNo, &r.Note, &r.RefID); err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	return
}
