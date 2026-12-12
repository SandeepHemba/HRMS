package inventory

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/tabular"

	"github.com/SandeepHemba/HRMS/shared/timeutil"
)

func nr(p int64) tabular.Cell  { return tabular.NR(p) }
func tc(s string) tabular.Cell { return tabular.T(s) }
func ni(n int64) tabular.Cell  { return tabular.N(fmt.Sprintf("%d", n)) }

// drcr renders a signed balance (debits minus credits) as "x Dr" or "x Cr".
func drcr(bal int64) string {
	if bal < 0 {
		return tabular.Rupees(-bal) + " Cr"
	}
	return tabular.Rupees(bal) + " Dr"
}

func requiredRange(from, to string) (time.Time, time.Time, error) {
	if from == "" || to == "" {
		return time.Time{}, time.Time{}, domerr.Validation(map[string]string{"from_date": "from_date and to_date are required"})
	}
	f, t, err := dateRange(from, to)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	return *f, *t, nil
}

// partyLedgerTable lays out a party's entries between an opening and a closing balance
// (debits minus credits).
func partyLedgerTable(opening int64, entries []PartyLedgerRow) tabular.Table {
	tb := tabular.Table{Name: "Party Ledger", Header: []string{"Date", "Voucher", "Narration", "Debit", "Credit", "Balance"}}
	tb.Rows = append(tb.Rows, []tabular.Cell{tc(""), tc(""), tc("Opening balance"), {}, {}, tc(drcr(opening))})
	bal, dr, cr := opening, int64(0), int64(0)
	for _, e := range entries {
		bal += e.Debit - e.Credit
		dr += e.Debit
		cr += e.Credit
		tb.Rows = append(tb.Rows, []tabular.Cell{tc(timeutil.DisplayISODate(e.Date)), tc(VoucherNumber(e.VoucherType, e.VoucherNo)), tc(e.Narration), nr(e.Debit), nr(e.Credit), tc(drcr(bal))})
	}
	tb.Rows = append(tb.Rows, []tabular.Cell{tc(""), tc(""), tc("Closing balance"), nr(dr), nr(cr), tc(drcr(bal))})
	return tb
}

// PartyLedger lists a party's entries with opening and closing balances (debits - credits).
func (s *Service) PartyLedger(ctx context.Context, a domain.Actor, partyID uuid.UUID, from, to string) (st Statement, err error) {
	f, t, err := requiredRange(from, to)
	if err != nil {
		return st, err
	}
	err = s.do(ctx, a, "party ledger", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		name, _, err := tx.PartyIdentity(ctx, partyID)
		if err != nil {
			return err
		}
		opening, err := tx.PartyOpeningBalance(ctx, partyID, f)
		if err != nil {
			return err
		}
		entries, err := tx.PartyLedgerEntries(ctx, partyID, f, t)
		if err != nil {
			return err
		}
		st = Statement{Title: fmt.Sprintf("party-ledger-%s", name), Tables: []tabular.Table{partyLedgerTable(opening, entries)}}
		return nil
	})
	return
}

// CashStatement lists RECEIPT or PAYMENT vouchers in the date range.
func (s *Service) CashStatement(ctx context.Context, a domain.Actor, typ, from, to string) (st Statement, err error) {
	f, t, err := requiredRange(from, to)
	if err != nil {
		return st, err
	}
	err = s.do(ctx, a, "statement", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		rows, err := tx.CashVouchers(ctx, typ, f, t)
		if err != nil {
			return err
		}
		tb := tabular.Table{Name: map[string]string{"RECEIPT": "Receipts Statement", "PAYMENT": "Payments Statement"}[typ], Header: []string{"Date", "Voucher", "Party", "Mode", "Reference", "Amount"}}
		var total int64
		for _, r := range rows {
			total += r.Amount
			tb.Rows = append(tb.Rows, []tabular.Cell{tc(timeutil.DisplayISODate(r.Date)), tc(VoucherNumber(typ, r.No)), tc(r.Party), tc(r.Mode), tc(r.Reference), nr(r.Amount)})
		}
		tb.Rows = append(tb.Rows, []tabular.Cell{tc(""), tc(""), tc("TOTAL"), {}, {}, nr(total)})
		st = Statement{Title: map[string]string{"RECEIPT": "receipts", "PAYMENT": "payments"}[typ], Tables: []tabular.Table{tb}}
		return nil
	})
	return
}

// StockStatement is opening, receipts, issues, closing and valuation per store, item and size.
// Valuation uses the weighted average cost of receipts up to the end date (the item's cost
// when there are none).
func (s *Service) StockStatement(ctx context.Context, a domain.Actor, storeID *uuid.UUID, from, to string) (st Statement, err error) {
	f, t, err := requiredRange(from, to)
	if err != nil {
		return st, err
	}
	err = s.do(ctx, a, "statement", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		rows, err := tx.StockMovement(ctx, storeID, f, t)
		if err != nil {
			return err
		}
		tb := tabular.Table{Name: "Stock Valuation and Movement", Header: []string{"Store", "Item Code", "Item", "Size", "Opening", "Received", "Issued", "Closing", "Rate", "Value"}}
		var tin, tout, tclose, tval int64
		for _, r := range rows {
			val := int64(r.Close) * r.Rate
			tin += int64(r.In)
			tout += int64(r.Out)
			tclose += int64(r.Close)
			tval += val
			tb.Rows = append(tb.Rows, []tabular.Cell{tc(r.Store), tc(r.Code), tc(r.Name), tc(r.Size), ni(int64(r.Opening)), ni(int64(r.In)), ni(int64(r.Out)), ni(int64(r.Close)), nr(r.Rate), nr(val)})
		}
		tb.Rows = append(tb.Rows, []tabular.Cell{tc(""), tc(""), tc("TOTAL"), {}, {}, ni(tin), ni(tout), ni(tclose), {}, nr(tval)})
		st = Statement{Title: "stock", Tables: []tabular.Table{tb}}
		return nil
	})
	return
}

// gstTable summarises voucher lines grouped by one or more keys, with a total row.
func gstTable(name string, header []string, nKeys int, rows []GSTRow) tabular.Table {
	tb := tabular.Table{Name: name, Header: header}
	var tt, tcg, ts, ti, tv int64
	for _, r := range rows {
		row := []tabular.Cell{}
		for _, k := range r.Keys {
			row = append(row, tc(k))
		}
		row = append(row, nr(r.Taxable), nr(r.CGST), nr(r.SGST), nr(r.IGST), nr(r.CGST+r.SGST+r.IGST), nr(r.Total), ni(r.Vouchers))
		tb.Rows = append(tb.Rows, row)
		tt, tcg, ts, ti, tv = tt+r.Taxable, tcg+r.CGST, ts+r.SGST, ti+r.IGST, tv+r.Total
	}
	tot := []tabular.Cell{}
	for i := 0; i < nKeys; i++ {
		if i == 0 {
			tot = append(tot, tc("TOTAL"))
		} else {
			tot = append(tot, tc(""))
		}
	}
	tot = append(tot, nr(tt), nr(tcg), nr(ts), nr(ti), nr(tcg+ts+ti), nr(tv), tabular.Cell{})
	tb.Rows = append(tb.Rows, tot)
	return tb
}

// GSTRegister summarises PURCHASE or SALE vouchers by HSN and by tax rate. It is a working
// register for the accountant; nothing is filed with the GST portal.
func (s *Service) GSTRegister(ctx context.Context, a domain.Actor, typ, from, to string) (st Statement, err error) {
	f, t, err := requiredRange(from, to)
	if err != nil {
		return st, err
	}
	err = s.do(ctx, a, "GST register", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		tail := []string{"Taxable Value", "CGST", "SGST", "IGST", "Total Tax", "Invoice Value", "Vouchers"}
		byHSN, err := tx.GSTSummary(ctx, typ, true, f, t)
		if err != nil {
			return err
		}
		bySlab, err := tx.GSTSummary(ctx, typ, false, f, t)
		if err != nil {
			return err
		}
		st = Statement{Title: map[string]string{"PURCHASE": "gst-purchase-register", "SALE": "gst-sales-register"}[typ], Tables: []tabular.Table{
			gstTable("HSN-wise Summary", append([]string{"HSN", "GST Rate"}, tail...), 2, byHSN),
			gstTable("Tax-slab-wise Summary", append([]string{"GST Rate"}, tail...), 1, bySlab),
		}}
		return nil
	})
	return
}
