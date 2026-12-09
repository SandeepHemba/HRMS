package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-operations/internal/domain/inventory"
)

func (t *invTx) PartyIdentity(ctx context.Context, id uuid.UUID) (name, partyType string, err error) {
	err = t.tx.QueryRow(ctx, `SELECT name, party_type FROM inv_parties WHERE id=$1 AND company_id=$2`, id, t.cid).Scan(&name, &partyType)
	return name, partyType, nr(err)
}

func (t *invTx) PartyOpeningBalance(ctx context.Context, partyID uuid.UUID, before time.Time) (bal int64, err error) {
	err = t.tx.QueryRow(ctx, `SELECT COALESCE(SUM(debit_paise - credit_paise),0) FROM inv_party_ledger WHERE company_id=$1 AND party_id=$2 AND entry_date < $3`, t.cid, partyID, before).Scan(&bal)
	return
}

func (t *invTx) PartyLedgerEntries(ctx context.Context, partyID uuid.UUID, from, to time.Time) ([]inventory.PartyLedgerRow, error) {
	rows, err := t.tx.Query(ctx, `SELECT to_char(l.entry_date,'YYYY-MM-DD'), v.voucher_type, v.voucher_no, COALESCE(l.narration,''), l.debit_paise, l.credit_paise
		FROM inv_party_ledger l JOIN inv_vouchers v ON v.id=l.voucher_id WHERE l.company_id=$1 AND l.party_id=$2 AND l.entry_date BETWEEN $3 AND $4 ORDER BY l.entry_date, l.created_at`, t.cid, partyID, from, to)
	return collect(rows, err, func(r pgx.Row) (v inventory.PartyLedgerRow, err error) {
		err = r.Scan(&v.Date, &v.VoucherType, &v.VoucherNo, &v.Narration, &v.Debit, &v.Credit)
		return
	})
}

func (t *invTx) CashVouchers(ctx context.Context, voucherType string, from, to time.Time) ([]inventory.CashRow, error) {
	rows, err := t.tx.Query(ctx, `SELECT to_char(v.voucher_date,'YYYY-MM-DD'), v.voucher_no, COALESCE(p.name,''), COALESCE(v.payment_mode,''), COALESCE(r.voucher_type || '-' || lpad(r.voucher_no::text,5,'0'),''), v.total_amount_paise
		FROM inv_vouchers v LEFT JOIN inv_parties p ON p.id=v.party_id LEFT JOIN inv_vouchers r ON r.id=v.ref_voucher_id
		WHERE v.company_id=$1 AND v.voucher_type=$2 AND v.voucher_date BETWEEN $3 AND $4 ORDER BY v.voucher_date, v.voucher_no`, t.cid, voucherType, from, to)
	return collect(rows, err, func(r pgx.Row) (v inventory.CashRow, err error) {
		err = r.Scan(&v.Date, &v.No, &v.Party, &v.Mode, &v.Reference, &v.Amount)
		return
	})
}

func (t *invTx) StockMovement(ctx context.Context, storeID *uuid.UUID, from, to time.Time) ([]inventory.StockRow, error) {
	rows, err := t.tx.Query(ctx, `SELECT st.name, i.code, i.name, l.size,
			COALESCE(SUM(l.qty) FILTER (WHERE l.txn_date < $3),0)::int,
			COALESCE(SUM(l.qty) FILTER (WHERE l.txn_date BETWEEN $3 AND $4 AND l.qty > 0),0)::int,
			COALESCE(-SUM(l.qty) FILTER (WHERE l.txn_date BETWEEN $3 AND $4 AND l.qty < 0),0)::int,
			COALESCE(SUM(l.qty) FILTER (WHERE l.txn_date <= $4),0)::int,
			COALESCE((SUM(l.qty * l.unit_cost_paise) FILTER (WHERE l.qty > 0 AND l.unit_cost_paise > 0 AND l.txn_date <= $4)
				/ NULLIF(SUM(l.qty) FILTER (WHERE l.qty > 0 AND l.unit_cost_paise > 0 AND l.txn_date <= $4),0)), i.unit_cost_paise)::bigint
		FROM inv_stock_ledger l JOIN inv_items i ON i.id=l.item_id JOIN inv_stores st ON st.id=l.store_id
		WHERE l.company_id=$1 AND ($2::uuid IS NULL OR l.store_id=$2) AND l.txn_date <= $4
		GROUP BY st.name, i.code, i.name, l.size, i.unit_cost_paise ORDER BY st.name, i.code, l.size`, t.cid, storeID, from, to)
	return collect(rows, err, func(r pgx.Row) (v inventory.StockRow, err error) {
		err = r.Scan(&v.Store, &v.Code, &v.Name, &v.Size, &v.Opening, &v.In, &v.Out, &v.Close, &v.Rate)
		return
	})
}

// GSTSummary totals voucher lines of one voucher type by HSN and rate, or by rate alone.
func (t *invTx) GSTSummary(ctx context.Context, voucherType string, byHSN bool, from, to time.Time) ([]inventory.GSTRow, error) {
	groupCols, selectCols, nKeys := "l.gst_rate_bps", "to_char(l.gst_rate_bps/100.0,'FM990.00') || '%'", 1
	if byHSN {
		groupCols, selectCols, nKeys = "l.hsn_code, l.gst_rate_bps", "COALESCE(l.hsn_code,'-'), to_char(l.gst_rate_bps/100.0,'FM990.00') || '%'", 2
	}
	rows, err := t.tx.Query(ctx, `SELECT `+selectCols+`, SUM(l.taxable_amount_paise), SUM(l.cgst_paise), SUM(l.sgst_paise), SUM(l.igst_paise), SUM(l.total_amount_paise), COUNT(DISTINCT v.id)
		FROM inv_voucher_lines l JOIN inv_vouchers v ON v.id=l.voucher_id
		WHERE l.company_id=$1 AND v.voucher_type=$2 AND v.voucher_date BETWEEN $3 AND $4 GROUP BY `+groupCols+` ORDER BY `+groupCols, t.cid, voucherType, from, to)
	return collect(rows, err, func(r pgx.Row) (v inventory.GSTRow, err error) {
		v.Keys = make([]string, nKeys)
		dest := make([]any, 0, nKeys+6)
		for i := range v.Keys {
			dest = append(dest, &v.Keys[i])
		}
		dest = append(dest, &v.Taxable, &v.CGST, &v.SGST, &v.IGST, &v.Total, &v.Vouchers)
		err = r.Scan(dest...)
		return
	})
}
