package inventory

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

var voucherPrefix = map[string]string{"PURCHASE": "PUR", "SALE": "SAL", "ISSUE": "ISS", "RETURN": "RET", "RECEIPT": "REC", "PAYMENT": "PAY", "ADJUSTMENT": "ADJ", "EXCHANGE": "EXC", "DAMAGE_LOSS": "DML"}

// VoucherNumber renders a voucher's display number, for example SAL-00042.
func VoucherNumber(voucherType string, no int) string {
	return fmt.Sprintf("%s-%05d", voucherPrefix[voucherType], no)
}

// splitTax returns the GST on a taxable amount at rate bps (half-up to the paisa) as
// CGST+SGST for intra-state supplies or IGST for inter-state. CGST and SGST always sum to
// the whole tax.
func splitTax(taxable int64, bps int, intra bool) (cgst, sgst, igst int64) {
	tax := (taxable*int64(bps) + 5000) / 10000
	if intra {
		cgst = tax / 2
		return cgst, tax - cgst, 0
	}
	return 0, 0, tax
}

// priceLine prices one stock line: the draft rate (or the item's cost when none was given),
// its taxable value and, for taxed vouchers, the GST split.
func priceLine(l LineDraft, info ItemTax, taxed, intra bool) VoucherLine {
	rate := l.Rate
	if rate == 0 {
		rate = info.UnitCost
	}
	taxable := rate * int64(l.Qty)
	vl := VoucherLine{ItemID: l.ItemID, ItemCode: info.Code, Item: info.Name, Size: l.Size, Qty: l.Qty, RatePaise: rate, TaxablePaise: taxable, HSN: info.HSN}
	if taxed {
		vl.GSTRateBP = info.RateBP
		vl.CGST, vl.SGST, vl.IGST = splitTax(taxable, info.RateBP, intra)
	}
	vl.Total = taxable + vl.CGST + vl.SGST + vl.IGST
	return vl
}

// partySides returns the party-ledger side a voucher posts to: purchases and receipts
// credit the party, sales and payments debit it.
func partySides(voucherType string, total int64) (debit, credit int64) {
	switch voucherType {
	case "PURCHASE", "RECEIPT":
		credit = total
	case "SALE", "PAYMENT":
		debit = total
	}
	return
}

// stockTxnType maps a voucher type to the stock-ledger transaction type of its movements.
func stockTxnType(voucherType string, sign int) string {
	if voucherType == "EXCHANGE" { // one voucher moves stock both ways: the returned unit in, the new unit out
		if sign > 0 {
			return "RETURN"
		}
		return "ISSUE"
	}
	return map[string]string{"PURCHASE": "RECEIPT", "SALE": "ISSUE", "ISSUE": "ISSUE", "RETURN": "RETURN", "ADJUSTMENT": "ADJUSTMENT", "DAMAGE_LOSS": "DAMAGE"}[voucherType]
}

// postVoucher prices a voucher, numbers and stores it, moves its stock and posts the party
// ledger, all inside the caller's unit of work.
func postVoucher(ctx context.Context, tx Tx, d VoucherDraft) (VoucherView, error) {
	var v VoucherView
	companyState, err := tx.CompanyState(ctx)
	if err != nil {
		return v, err
	}
	var partyName *string
	var party PartyRef
	if d.PartyID != nil {
		party, err = tx.PartyRef(ctx, *d.PartyID)
		if err != nil {
			if noRows(err) {
				return v, domerr.Validation(map[string]string{"party_id": "choose an active party"})
			}
			return v, err
		}
		n := party.Name
		partyName = &n
	}
	taxed := d.Type == "PURCHASE" || d.Type == "SALE"
	switch d.Type {
	case "PURCHASE":
		if d.PartyID == nil || party.Type != "SUPPLIER" {
			return v, domerr.Validation(map[string]string{"party_id": "a purchase needs a supplier"})
		}
	case "SALE", "RECEIPT", "PAYMENT":
		if d.PartyID == nil {
			return v, domerr.Validation(map[string]string{"party_id": "required"})
		}
	}
	place := party.State
	if d.PlaceOfSupply != "" {
		place = d.PlaceOfSupply
	}
	taxType, intra := "NONE", false
	if taxed {
		intra = place == companyState
		taxType = "INTER"
		if intra {
			taxType = "INTRA"
		}
	}

	var lines []VoucherLine
	for _, l := range d.Lines {
		info, err := tx.ItemTax(ctx, l.ItemID)
		if err != nil {
			return v, err
		}
		vl := priceLine(l, info, taxed, intra)
		lines = append(lines, vl)
		v.Taxable += vl.TaxablePaise
		v.CGST += vl.CGST
		v.SGST += vl.SGST
		v.IGST += vl.IGST
	}
	v.Total = v.Taxable + v.CGST + v.SGST + v.IGST
	if d.Type == "RECEIPT" || d.Type == "PAYMENT" {
		v.Total = d.Amount
	}

	no, err := tx.NextVoucherNo(ctx, d.Type)
	if err != nil {
		return v, err
	}
	var pos *string
	if taxed {
		pos = &place
	}
	if v.ID, err = tx.InsertVoucher(ctx, VoucherRecord{Type: d.Type, No: no, Date: d.Date, PartyID: d.PartyID, StoreID: d.StoreID, Invoice: d.Invoice, TaxType: taxType, Place: pos,
		Taxable: v.Taxable, CGST: v.CGST, SGST: v.SGST, IGST: v.IGST, Total: v.Total, Mode: d.Mode, RefVoucher: d.RefVoucher, Notes: d.Notes, CreatedBy: d.By}); err != nil {
		return v, err
	}
	v.Type, v.No, v.Number, v.Date = d.Type, no, VoucherNumber(d.Type, no), d.Date.Format("2006-01-02")
	v.PartyID, v.Party, v.StoreID, v.TaxType, v.Place = d.PartyID, partyName, d.StoreID, taxType, pos
	for i, vl := range lines {
		if err := tx.InsertVoucherLine(ctx, v.ID, vl); err != nil {
			return v, err
		}
		if d.StoreID != nil && d.Lines[i].Sign != 0 {
			sup := ""
			if d.Type == "PURCHASE" && partyName != nil {
				sup = *partyName
			}
			vid := v.ID
			rt, rid := d.RefType, d.RefID
			if rt == "" {
				rt, rid = "voucher", &vid
			}
			if err := move(ctx, tx, Movement{StoreID: *d.StoreID, ItemID: vl.ItemID, Size: vl.Size, Type: stockTxnType(d.Type, d.Lines[i].Sign), Qty: d.Lines[i].Sign * vl.Qty, UnitCost: vl.RatePaise,
				Date: d.Date, RefType: rt, RefID: rid, Supplier: sup, Inv: d.Invoice, Note: d.Notes, By: d.By, VoucherID: &vid}); err != nil {
				return v, err
			}
		}
	}
	v.Lines = lines
	debit, credit := partySides(d.Type, v.Total)
	if d.PartyID != nil && (debit > 0 || credit > 0) {
		if err := tx.InsertPartyLedger(ctx, *d.PartyID, v.ID, d.Date, debit, credit, strings.TrimSpace(v.Number+" "+d.Invoice)); err != nil {
			return v, err
		}
	}
	return v, nil
}

// PostVoucher records a purchase, sale, receipt or payment.
func (s *Service) PostVoucher(ctx context.Context, a domain.Actor, in VoucherInput) (out VoucherView, err error) {
	d, err := s.date(in.Date)
	if err != nil {
		return out, err
	}
	stock := in.VoucherType == "PURCHASE" || in.VoucherType == "SALE"
	if stock {
		if len(in.Lines) == 0 || in.StoreID == nil {
			return out, domerr.Validation(map[string]string{"lines": "add at least one line and choose a store"})
		}
		if in.AmountPaise != 0 {
			return out, domerr.Validation(map[string]string{"amount_paise": "not used for " + in.VoucherType})
		}
	} else if in.AmountPaise <= 0 || len(in.Lines) > 0 {
		return out, domerr.Validation(map[string]string{"amount_paise": "enter the amount; payments and receipts carry no item lines"})
	}
	err = s.do(ctx, a, "voucher", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		dr := VoucherDraft{Type: in.VoucherType, Date: d, PartyID: &in.PartyID, StoreID: in.StoreID, Invoice: in.InvoiceNumber, PlaceOfSupply: in.PlaceOfSupply,
			Amount: in.AmountPaise, Mode: in.PaymentMode, RefVoucher: in.RefVoucherID, Notes: in.Notes, By: a.UserID}
		sign := 1
		if in.VoucherType == "SALE" {
			sign = -1
		}
		for _, l := range in.Lines {
			size, err := checkItemSize(ctx, tx, l.ItemID, l.Size)
			if err != nil {
				return err
			}
			dr.Lines = append(dr.Lines, LineDraft{ItemID: l.ItemID, Size: size, Qty: l.Qty, Rate: l.RatePaise, Sign: sign})
		}
		if out, err = postVoucher(ctx, tx, dr); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "inventory.voucher.post", "inv_vouchers", out.ID.String(), nil, out, "")
	})
	return
}

func (s *Service) ListVouchers(ctx context.Context, a domain.Actor, typ string, partyID *uuid.UUID, from, to string) (out []VoucherView, err error) {
	f, t, err := dateRange(from, to)
	if err != nil {
		return []VoucherView{}, err
	}
	err = s.do(ctx, a, "voucher", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		out, err = tx.ListVouchers(ctx, VoucherFilter{Type: typ, PartyID: partyID, From: f, To: t})
		return err
	})
	return nonNil(out), err
}

func (s *Service) GetVoucher(ctx context.Context, a domain.Actor, id uuid.UUID) (out VoucherView, err error) {
	err = s.do(ctx, a, "voucher", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		if out, err = tx.Voucher(ctx, id); err != nil {
			return err
		}
		out.Lines, err = tx.VoucherLines(ctx, id)
		return err
	})
	return
}
