package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-operations/internal/domain/inventory"
)

// DebitStock removes n units from a balance in one statement whose predicate keeps the
// quantity non-negative; a concurrent issue that would overdraw affects no row.
func (t *invTx) DebitStock(ctx context.Context, storeID, itemID uuid.UUID, size string, n int) (bool, error) {
	ct, err := t.tx.Exec(ctx, `UPDATE inv_stock_balance SET qty = qty + $5, updated_at = now() WHERE company_id=$1 AND store_id=$2 AND item_id=$3 AND size=$4 AND qty + $5 >= 0`,
		t.cid, storeID, itemID, size, -n)
	if err != nil {
		return false, err
	}
	return ct.RowsAffected() > 0, nil
}

func (t *invTx) CreditStock(ctx context.Context, storeID, itemID uuid.UUID, size string, n int) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO inv_stock_balance (company_id, store_id, item_id, size, qty) VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (company_id, store_id, item_id, size) DO UPDATE SET qty = inv_stock_balance.qty + EXCLUDED.qty, updated_at = now()`, t.cid, storeID, itemID, size, n)
	return err
}

// AppendLedger adds one immutable row to the stock ledger.
func (t *invTx) AppendLedger(ctx context.Context, m inventory.Movement) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO inv_stock_ledger (company_id, store_id, item_id, size, txn_type, qty, unit_cost_paise, txn_date, ref_type, ref_id, supplier, invoice_no, note, created_by, voucher_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,NULLIF($9,''),$10,NULLIF($11,''),NULLIF($12,''),NULLIF($13,''),$14,$15)`,
		t.cid, m.StoreID, m.ItemID, m.Size, m.Type, m.Qty, m.UnitCost, m.Date, m.RefType, m.RefID, m.Supplier, m.Inv, m.Note, m.By, m.VoucherID)
	return err
}

func (t *invTx) Balances(ctx context.Context, storeID, itemID *uuid.UUID) ([]inventory.BalanceRow, error) {
	rows, err := t.tx.Query(ctx, `SELECT * FROM (
			SELECT b.store_id, st.name AS store_name, b.item_id, i.code AS item_code, i.name AS item_name, b.size, b.qty, SUM(b.qty) OVER (PARTITION BY b.item_id)::int AS total, i.reorder_level
			FROM inv_stock_balance b JOIN inv_items i ON i.id=b.item_id JOIN inv_stores st ON st.id=b.store_id
			WHERE b.company_id=$1) x
		WHERE ($2::uuid IS NULL OR store_id=$2) AND ($3::uuid IS NULL OR item_id=$3)
		ORDER BY item_code, size, store_name`, t.cid, storeID, itemID)
	return collect(rows, err, func(r pgx.Row) (v inventory.BalanceRow, err error) {
		err = r.Scan(&v.StoreID, &v.Store, &v.ItemID, &v.ItemCode, &v.Item, &v.Size, &v.Qty, &v.ItemTotal, &v.Reorder)
		return
	})
}

func (t *invTx) Ledger(ctx context.Context, f inventory.LedgerFilter) ([]inventory.LedgerRow, error) {
	rows, err := t.tx.Query(ctx, `SELECT l.id, to_char(l.txn_date,'YYYY-MM-DD'), st.name, i.code, i.name, l.size, l.txn_type, l.qty, l.unit_cost_paise, l.supplier, l.invoice_no, l.note, l.ref_id
		FROM inv_stock_ledger l JOIN inv_items i ON i.id=l.item_id JOIN inv_stores st ON st.id=l.store_id
		WHERE l.company_id=$1 AND ($2::uuid IS NULL OR l.store_id=$2) AND ($3::uuid IS NULL OR l.item_id=$3)
		  AND ($4::date IS NULL OR l.txn_date >= $4) AND ($5::date IS NULL OR l.txn_date <= $5)
		ORDER BY l.created_at DESC LIMIT 500`, t.cid, f.StoreID, f.ItemID, f.From, f.To)
	return collect(rows, err, func(r pgx.Row) (v inventory.LedgerRow, err error) {
		err = r.Scan(&v.ID, &v.Date, &v.Store, &v.ItemCode, &v.Item, &v.Size, &v.Type, &v.Qty, &v.UnitCostPaise, &v.Supplier, &v.InvoiceNo, &v.Note, &v.RefID)
		return
	})
}

// ---- vouchers ----

func (t *invTx) CompanyState(ctx context.Context) (state string, err error) {
	err = t.tx.QueryRow(ctx, `SELECT gst_state_code::text FROM companies WHERE id=$1`, t.cid).Scan(&state)
	return state, nr(err)
}

func (t *invTx) ItemTax(ctx context.Context, itemID uuid.UUID) (v inventory.ItemTax, err error) {
	err = t.tx.QueryRow(ctx, `SELECT i.code, i.name, COALESCE(i.hsn_code, s.hsn_code, g.hsn_code), i.unit_cost_paise, COALESCE(s.rate_bps, gs.rate_bps, 0)
		FROM inv_items i LEFT JOIN inv_gst_slabs s ON s.id = i.gst_slab_id LEFT JOIN inv_item_groups g ON g.id = i.group_id LEFT JOIN inv_gst_slabs gs ON gs.id = g.gst_slab_id
		WHERE i.id=$1 AND i.company_id=$2`, itemID, t.cid).Scan(&v.Code, &v.Name, &v.HSN, &v.UnitCost, &v.RateBP)
	return v, nr(err)
}

// NextVoucherNo takes the next gap-free number of a voucher type; the counter row lock
// serialises concurrent postings.
func (t *invTx) NextVoucherNo(ctx context.Context, voucherType string) (no int, err error) {
	err = t.tx.QueryRow(ctx, `INSERT INTO inv_voucher_counters (company_id, voucher_type, last_no) VALUES ($1,$2,1)
		ON CONFLICT (company_id, voucher_type) DO UPDATE SET last_no = inv_voucher_counters.last_no + 1 RETURNING last_no`, t.cid, voucherType).Scan(&no)
	return
}

func (t *invTx) InsertVoucher(ctx context.Context, v inventory.VoucherRecord) (id uuid.UUID, err error) {
	err = t.tx.QueryRow(ctx, `INSERT INTO inv_vouchers (company_id, voucher_type, voucher_no, voucher_date, party_id, store_id, invoice_number, tax_type, place_of_supply,
			taxable_amount_paise, cgst_paise, sgst_paise, igst_paise, total_amount_paise, payment_mode, ref_voucher_id, notes, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,''),$8,$9,$10,$11,$12,$13,$14,NULLIF($15,''),$16,NULLIF($17,''),$18) RETURNING id`,
		t.cid, v.Type, v.No, v.Date, v.PartyID, v.StoreID, v.Invoice, v.TaxType, v.Place, v.Taxable, v.CGST, v.SGST, v.IGST, v.Total, v.Mode, v.RefVoucher, v.Notes, v.CreatedBy).Scan(&id)
	return
}

func (t *invTx) InsertVoucherLine(ctx context.Context, voucherID uuid.UUID, l inventory.VoucherLine) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO inv_voucher_lines (company_id, voucher_id, item_id, size, qty, rate_paise, taxable_amount_paise, hsn_code, gst_rate_bps, cgst_paise, sgst_paise, igst_paise, total_amount_paise)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`, t.cid, voucherID, l.ItemID, l.Size, l.Qty, l.RatePaise, l.TaxablePaise, l.HSN, l.GSTRateBP, l.CGST, l.SGST, l.IGST, l.Total)
	return err
}

func (t *invTx) InsertPartyLedger(ctx context.Context, partyID, voucherID uuid.UUID, date time.Time, debit, credit int64, narration string) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO inv_party_ledger (company_id, party_id, voucher_id, entry_date, debit_paise, credit_paise, narration) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		t.cid, partyID, voucherID, date, debit, credit, narration)
	return err
}

const voucherSelect = `SELECT v.id, v.voucher_type, v.voucher_no, to_char(v.voucher_date,'YYYY-MM-DD'), v.party_id, p.name, v.store_id, v.invoice_number, v.tax_type, v.place_of_supply::text,
	v.taxable_amount_paise, v.cgst_paise, v.sgst_paise, v.igst_paise, v.total_amount_paise, v.payment_mode, v.notes FROM inv_vouchers v LEFT JOIN inv_parties p ON p.id = v.party_id`

func scanVoucher(r pgx.Row) (v inventory.VoucherView, err error) {
	err = r.Scan(&v.ID, &v.Type, &v.No, &v.Date, &v.PartyID, &v.Party, &v.StoreID, &v.Invoice, &v.TaxType, &v.Place, &v.Taxable, &v.CGST, &v.SGST, &v.IGST, &v.Total, &v.Mode, &v.Notes)
	v.Number = inventory.VoucherNumber(v.Type, v.No)
	return
}

func (t *invTx) ListVouchers(ctx context.Context, f inventory.VoucherFilter) ([]inventory.VoucherView, error) {
	rows, err := t.tx.Query(ctx, voucherSelect+` WHERE v.company_id=$1 AND ($2='' OR v.voucher_type=$2) AND ($3::uuid IS NULL OR v.party_id=$3)
		AND ($4::date IS NULL OR v.voucher_date >= $4) AND ($5::date IS NULL OR v.voucher_date <= $5) ORDER BY v.voucher_date DESC, v.created_at DESC LIMIT 500`, t.cid, f.Type, f.PartyID, f.From, f.To)
	return collect(rows, err, scanVoucher)
}

func (t *invTx) Voucher(ctx context.Context, id uuid.UUID) (inventory.VoucherView, error) {
	v, err := scanVoucher(t.tx.QueryRow(ctx, voucherSelect+` WHERE v.id=$1 AND v.company_id=$2`, id, t.cid))
	return v, nr(err)
}

func (t *invTx) VoucherLines(ctx context.Context, id uuid.UUID) ([]inventory.VoucherLine, error) {
	rows, err := t.tx.Query(ctx, `SELECT l.item_id, i.code, i.name, l.size, l.qty, l.rate_paise, l.taxable_amount_paise, l.hsn_code, l.gst_rate_bps, l.cgst_paise, l.sgst_paise, l.igst_paise, l.total_amount_paise
		FROM inv_voucher_lines l JOIN inv_items i ON i.id=l.item_id WHERE l.voucher_id=$1 AND l.company_id=$2 ORDER BY l.id`, id, t.cid)
	return collect(rows, err, func(r pgx.Row) (l inventory.VoucherLine, err error) {
		err = r.Scan(&l.ItemID, &l.ItemCode, &l.Item, &l.Size, &l.Qty, &l.RatePaise, &l.TaxablePaise, &l.HSN, &l.GSTRateBP, &l.CGST, &l.SGST, &l.IGST, &l.Total)
		return
	})
}
