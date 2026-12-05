package inventory

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
	"github.com/SandeepHemba/HRMS/shared/tabular"
)

type Statement struct {
	Title  string
	Tables []tabular.Table
}

func nr(p int64) tabular.Cell  { return tabular.NR(p) }
func tc(s string) tabular.Cell { return tabular.T(s) }
func ni(n int64) tabular.Cell  { return tabular.N(fmt.Sprintf("%d", n)) }

func drcr(bal int64) string {
	if bal < 0 {
		return tabular.Rupees(-bal) + " Cr"
	}
	return tabular.Rupees(bal) + " Dr"
}

func (s *Service) required(from, to string) (time.Time, time.Time, error) {
	if from == "" || to == "" {
		return time.Time{}, time.Time{}, httpx.Validation(map[string]string{"from_date": "from_date and to_date are required"})
	}
	f, t, err := dateRange(from, to)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	return *f, *t, nil
}

// PartyLedger lists a party's entries with opening and closing balances (debits - credits).
func (s *Service) PartyLedger(ctx context.Context, p middleware.Principal, partyID uuid.UUID, from, to string) (st Statement, err error) {
	f, t, err := s.required(from, to)
	if err != nil {
		return st, err
	}
	err = s.tx(ctx, p, "party ledger", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		var name, ptype string
		if err := tx.QueryRow(ctx, `SELECT name, party_type FROM inv_parties WHERE id=$1 AND company_id=$2`, partyID, cid).Scan(&name, &ptype); err != nil {
			return err
		}
		var opening int64
		if err := tx.QueryRow(ctx, `SELECT COALESCE(SUM(debit_paise - credit_paise),0) FROM inv_party_ledger WHERE company_id=$1 AND party_id=$2 AND entry_date < $3`, cid, partyID, f).Scan(&opening); err != nil {
			return err
		}
		tb := tabular.Table{Name: "Party Ledger", Header: []string{"Date", "Voucher", "Narration", "Debit", "Credit", "Balance"}}
		tb.Rows = append(tb.Rows, []tabular.Cell{tc(""), tc(""), tc("Opening balance"), {}, {}, tc(drcr(opening))})
		rows, err := tx.Query(ctx, `SELECT to_char(l.entry_date,'YYYY-MM-DD'), v.voucher_type, v.voucher_no, COALESCE(l.narration,''), l.debit_paise, l.credit_paise
			FROM inv_party_ledger l JOIN inv_vouchers v ON v.id=l.voucher_id WHERE l.company_id=$1 AND l.party_id=$2 AND l.entry_date BETWEEN $3 AND $4 ORDER BY l.entry_date, l.created_at`, cid, partyID, f, t)
		if err != nil {
			return err
		}
		defer rows.Close()
		bal, dr, cr := opening, int64(0), int64(0)
		for rows.Next() {
			var d, vt, nar string
			var no int
			var debit, credit int64
			if err := rows.Scan(&d, &vt, &no, &nar, &debit, &credit); err != nil {
				return err
			}
			bal += debit - credit
			dr += debit
			cr += credit
			tb.Rows = append(tb.Rows, []tabular.Cell{tc(d), tc(fmt.Sprintf("%s-%05d", voucherPrefix[vt], no)), tc(nar), nr(debit), nr(credit), tc(drcr(bal))})
		}
		if err := rows.Err(); err != nil {
			return err
		}
		tb.Rows = append(tb.Rows, []tabular.Cell{tc(""), tc(""), tc("Closing balance"), nr(dr), nr(cr), tc(drcr(bal))})
		st = Statement{Title: fmt.Sprintf("party-ledger-%s", name), Tables: []tabular.Table{tb}}
		return nil
	})
	return
}

// Payments lists RECEIPT or PAYMENT vouchers in the date range.
func (s *Service) CashStatement(ctx context.Context, p middleware.Principal, typ, from, to string) (st Statement, err error) {
	f, t, err := s.required(from, to)
	if err != nil {
		return st, err
	}
	err = s.tx(ctx, p, "statement", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		title := map[string]string{"RECEIPT": "Receipts Statement", "PAYMENT": "Payments Statement"}[typ]
		tb := tabular.Table{Name: title, Header: []string{"Date", "Voucher", "Party", "Mode", "Reference", "Amount"}}
		rows, err := tx.Query(ctx, `SELECT to_char(v.voucher_date,'YYYY-MM-DD'), v.voucher_no, COALESCE(p.name,''), COALESCE(v.payment_mode,''), COALESCE(r.voucher_type || '-' || lpad(r.voucher_no::text,5,'0'),''), v.total_amount_paise
			FROM inv_vouchers v LEFT JOIN inv_parties p ON p.id=v.party_id LEFT JOIN inv_vouchers r ON r.id=v.ref_voucher_id
			WHERE v.company_id=$1 AND v.voucher_type=$2 AND v.voucher_date BETWEEN $3 AND $4 ORDER BY v.voucher_date, v.voucher_no`, cid, typ, f, t)
		if err != nil {
			return err
		}
		defer rows.Close()
		var total int64
		for rows.Next() {
			var d, party, mode, ref string
			var no int
			var amt int64
			if err := rows.Scan(&d, &no, &party, &mode, &ref, &amt); err != nil {
				return err
			}
			total += amt
			tb.Rows = append(tb.Rows, []tabular.Cell{tc(d), tc(fmt.Sprintf("%s-%05d", voucherPrefix[typ], no)), tc(party), tc(mode), tc(ref), nr(amt)})
		}
		tb.Rows = append(tb.Rows, []tabular.Cell{tc(""), tc(""), tc("TOTAL"), {}, {}, nr(total)})
		st = Statement{Title: map[string]string{"RECEIPT": "receipts", "PAYMENT": "payments"}[typ], Tables: []tabular.Table{tb}}
		return rows.Err()
	})
	return
}

// StockStatement is opening, receipts, issues, closing and valuation per store, item and size.
// Valuation uses the weighted average cost of receipts up to the end date (the item's cost when there are none).
func (s *Service) StockStatement(ctx context.Context, p middleware.Principal, storeID *uuid.UUID, from, to string) (st Statement, err error) {
	f, t, err := s.required(from, to)
	if err != nil {
		return st, err
	}
	err = s.tx(ctx, p, "statement", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		tb := tabular.Table{Name: "Stock Valuation and Movement", Header: []string{"Store", "Item Code", "Item", "Size", "Opening", "Received", "Issued", "Closing", "Rate", "Value"}}
		rows, err := tx.Query(ctx, `SELECT st.name, i.code, i.name, l.size,
				COALESCE(SUM(l.qty) FILTER (WHERE l.txn_date < $3),0)::int,
				COALESCE(SUM(l.qty) FILTER (WHERE l.txn_date BETWEEN $3 AND $4 AND l.qty > 0),0)::int,
				COALESCE(-SUM(l.qty) FILTER (WHERE l.txn_date BETWEEN $3 AND $4 AND l.qty < 0),0)::int,
				COALESCE(SUM(l.qty) FILTER (WHERE l.txn_date <= $4),0)::int,
				COALESCE((SUM(l.qty * l.unit_cost_paise) FILTER (WHERE l.qty > 0 AND l.unit_cost_paise > 0 AND l.txn_date <= $4)
					/ NULLIF(SUM(l.qty) FILTER (WHERE l.qty > 0 AND l.unit_cost_paise > 0 AND l.txn_date <= $4),0)), i.unit_cost_paise)::bigint
			FROM inv_stock_ledger l JOIN inv_items i ON i.id=l.item_id JOIN inv_stores st ON st.id=l.store_id
			WHERE l.company_id=$1 AND ($2::uuid IS NULL OR l.store_id=$2) AND l.txn_date <= $4
			GROUP BY st.name, i.code, i.name, l.size, i.unit_cost_paise ORDER BY st.name, i.code, l.size`, cid, storeID, f, t)
		if err != nil {
			return err
		}
		defer rows.Close()
		var tin, tout, tclose int64
		var tval int64
		for rows.Next() {
			var store, code, name, size string
			var open, in, out, closing int
			var rate int64
			if err := rows.Scan(&store, &code, &name, &size, &open, &in, &out, &closing, &rate); err != nil {
				return err
			}
			val := int64(closing) * rate
			tin += int64(in)
			tout += int64(out)
			tclose += int64(closing)
			tval += val
			tb.Rows = append(tb.Rows, []tabular.Cell{tc(store), tc(code), tc(name), tc(size), ni(int64(open)), ni(int64(in)), ni(int64(out)), ni(int64(closing)), nr(rate), nr(val)})
		}
		tb.Rows = append(tb.Rows, []tabular.Cell{tc(""), tc(""), tc("TOTAL"), {}, {}, ni(tin), ni(tout), ni(tclose), {}, nr(tval)})
		st = Statement{Title: "stock", Tables: []tabular.Table{tb}}
		return rows.Err()
	})
	return
}

// GSTRegister summarises PURCHASE or SALE vouchers by HSN and by tax rate. It is a working
// register for the accountant; nothing is filed with the GST portal.
func (s *Service) GSTRegister(ctx context.Context, p middleware.Principal, typ, from, to string) (st Statement, err error) {
	f, t, err := s.required(from, to)
	if err != nil {
		return st, err
	}
	err = s.tx(ctx, p, "GST register", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		build := func(name, groupCols, selectCols string, header []string, nKeys int) (tabular.Table, error) {
			tb := tabular.Table{Name: name, Header: header}
			rows, err := tx.Query(ctx, `SELECT `+selectCols+`, SUM(l.taxable_amount_paise), SUM(l.cgst_paise), SUM(l.sgst_paise), SUM(l.igst_paise), SUM(l.total_amount_paise), COUNT(DISTINCT v.id)
				FROM inv_voucher_lines l JOIN inv_vouchers v ON v.id=l.voucher_id
				WHERE l.company_id=$1 AND v.voucher_type=$2 AND v.voucher_date BETWEEN $3 AND $4 GROUP BY `+groupCols+` ORDER BY `+groupCols, cid, typ, f, t)
			if err != nil {
				return tb, err
			}
			defer rows.Close()
			var tt, tc1, ts, ti, tv int64
			for rows.Next() {
				keys := make([]string, nKeys)
				var taxable, cg, sg, ig, total, n int64
				dest := []any{}
				for i := range keys {
					dest = append(dest, &keys[i])
				}
				dest = append(dest, &taxable, &cg, &sg, &ig, &total, &n)
				if err := rows.Scan(dest...); err != nil {
					return tb, err
				}
				row := []tabular.Cell{}
				for _, k := range keys {
					row = append(row, tc(k))
				}
				row = append(row, nr(taxable), nr(cg), nr(sg), nr(ig), nr(cg+sg+ig), nr(total), ni(n))
				tb.Rows = append(tb.Rows, row)
				tt, tc1, ts, ti, tv = tt+taxable, tc1+cg, ts+sg, ti+ig, tv+total
			}
			tot := []tabular.Cell{}
			for i := 0; i < nKeys; i++ {
				if i == 0 {
					tot = append(tot, tc("TOTAL"))
				} else {
					tot = append(tot, tc(""))
				}
			}
			tot = append(tot, nr(tt), nr(tc1), nr(ts), nr(ti), nr(tc1+ts+ti), nr(tv), tabular.Cell{})
			tb.Rows = append(tb.Rows, tot)
			return tb, rows.Err()
		}
		tail := []string{"Taxable Value", "CGST", "SGST", "IGST", "Total Tax", "Invoice Value", "Vouchers"}
		hsn, err := build("HSN-wise Summary", "l.hsn_code, l.gst_rate_bps", "COALESCE(l.hsn_code,'-'), to_char(l.gst_rate_bps/100.0,'FM990.00') || '%'", append([]string{"HSN", "GST Rate"}, tail...), 2)
		if err != nil {
			return err
		}
		slab, err := build("Tax-slab-wise Summary", "l.gst_rate_bps", "to_char(l.gst_rate_bps/100.0,'FM990.00') || '%'", append([]string{"GST Rate"}, tail...), 1)
		if err != nil {
			return err
		}
		st = Statement{Title: map[string]string{"PURCHASE": "gst-purchase-register", "SALE": "gst-sales-register"}[typ], Tables: []tabular.Table{hsn, slab}}
		return nil
	})
	return
}
