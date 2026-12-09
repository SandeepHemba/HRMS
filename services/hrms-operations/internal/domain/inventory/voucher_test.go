package inventory

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domerr"
)

func TestSplitTax(t *testing.T) {
	cases := []struct {
		name          string
		taxable       int64
		bps           int
		intra         bool
		cgst, sgst, i int64
	}{
		{"odd paisa goes to SGST", 33333, 500, true, 833, 834, 0}, // 16.6665 -> 16.67
		{"even split", 100000, 1800, true, 9000, 9000, 0},
		{"inter-state is IGST only", 400000, 500, false, 0, 0, 20000},
		{"half-up rounding", 10, 500, false, 0, 0, 1}, // 0.5 paise -> 1
		{"below half rounds down", 9, 500, false, 0, 0, 0},
		{"exempt", 123456, 0, true, 0, 0, 0},
	}
	for _, c := range cases {
		cg, sg, ig := splitTax(c.taxable, c.bps, c.intra)
		if cg != c.cgst || sg != c.sgst || ig != c.i {
			t.Errorf("%s: got %d/%d/%d want %d/%d/%d", c.name, cg, sg, ig, c.cgst, c.sgst, c.i)
		}
		if c.intra && cg+sg != (c.taxable*int64(c.bps)+5000)/10000 {
			t.Errorf("%s: halves must sum to the tax", c.name)
		}
	}
}

func TestPriceLineIntraVsInter(t *testing.T) {
	info := ItemTax{Code: "SH", Name: "Shirt", UnitCost: 50000, RateBP: 1200}
	l := LineDraft{ItemID: uuid.New(), Qty: 3}

	intra := priceLine(l, info, true, true)
	if intra.RatePaise != 50000 || intra.TaxablePaise != 150000 {
		t.Fatalf("rate defaults to the item cost: %+v", intra)
	}
	if intra.CGST != 9000 || intra.SGST != 9000 || intra.IGST != 0 || intra.Total != 168000 {
		t.Fatalf("intra-state: %+v", intra)
	}
	inter := priceLine(l, info, true, false)
	if inter.CGST != 0 || inter.SGST != 0 || inter.IGST != 18000 || inter.Total != 168000 {
		t.Fatalf("inter-state: %+v", inter)
	}
	if exempt := priceLine(l, info, false, false); exempt.GSTRateBP != 0 || exempt.Total != exempt.TaxablePaise {
		t.Fatalf("untaxed vouchers carry no GST: %+v", exempt)
	}
	l.Rate = 60000
	if p := priceLine(l, info, true, true); p.RatePaise != 60000 || p.TaxablePaise != 180000 {
		t.Fatalf("an explicit rate wins over the item cost: %+v", p)
	}
}

func TestPartySides(t *testing.T) {
	for typ, want := range map[string][2]int64{"PURCHASE": {0, 100}, "RECEIPT": {0, 100}, "SALE": {100, 0}, "PAYMENT": {100, 0}, "ISSUE": {0, 0}, "EXCHANGE": {0, 0}} {
		d, c := partySides(typ, 100)
		if d != want[0] || c != want[1] {
			t.Errorf("%s: got debit %d credit %d", typ, d, c)
		}
	}
}

func voucherFixture() (f *fakeTx, supplier, customer, store, item uuid.UUID) {
	f = newFake()
	supplier, customer, store, item = uuid.New(), uuid.New(), uuid.New(), uuid.New()
	f.parties[supplier] = PartyRef{Name: "Acme Textiles", State: "29", Type: "SUPPLIER"}
	f.parties[customer] = PartyRef{Name: "Ravi", State: "27", Type: "EMPLOYEE"}
	f.items[item] = ItemTax{Code: "SH", Name: "Shirt", UnitCost: 50000, RateBP: 500}
	f.storeActive[store] = true
	return
}

// A posted voucher reconciles: the header equals the sum of its lines, the party ledger
// carries the header total on the right side, and stock moves by the line quantities.
func TestPostVoucherReconciles(t *testing.T) {
	ctx := context.Background()
	d := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)

	t.Run("purchase intra-state", func(t *testing.T) {
		f, supplier, _, store, item := voucherFixture()
		f.balance[key(store, item, "M")] = 0
		v, err := postVoucher(ctx, f, VoucherDraft{Type: "PURCHASE", Date: d, PartyID: &supplier, StoreID: &store, Invoice: "INV-9", By: uuid.New(),
			Lines: []LineDraft{{ItemID: item, Size: "M", Qty: 10, Rate: 40000, Sign: 1}, {ItemID: item, Size: "L", Qty: 5, Sign: 1}}})
		if err != nil {
			t.Fatal(err)
		}
		var taxable, cg, sg, ig, total int64
		for _, l := range v.Lines {
			taxable += l.TaxablePaise
			cg += l.CGST
			sg += l.SGST
			ig += l.IGST
			total += l.Total
		}
		if v.Taxable != taxable || v.CGST != cg || v.SGST != sg || v.IGST != ig || v.Total != total {
			t.Fatalf("header %+v does not equal its lines (%d %d %d %d %d)", v, taxable, cg, sg, ig, total)
		}
		if v.TaxType != "INTRA" || v.IGST != 0 || v.Number != "PUR-00001" {
			t.Fatalf("intra-state purchase: %+v", v)
		}
		if len(f.partyLedger) != 1 || f.partyLedger[0].Credit != v.Total || f.partyLedger[0].Debit != 0 {
			t.Fatalf("a purchase credits the supplier with the total: %+v", f.partyLedger)
		}
		if f.balance[key(store, item, "M")] != 10 || f.balance[key(store, item, "L")] != 5 || len(f.ledger) != 2 {
			t.Fatalf("stock in: %v / %d ledger rows", f.balance, len(f.ledger))
		}
		if f.ledger[0].Supplier != "Acme Textiles" || f.ledger[0].Type != "RECEIPT" {
			t.Fatalf("purchase movements are RECEIPTs from the supplier: %+v", f.ledger[0])
		}
	})

	t.Run("sale inter-state debits the customer and takes stock out", func(t *testing.T) {
		f, _, customer, store, item := voucherFixture()
		f.balance[key(store, item, "")] = 4
		v, err := postVoucher(ctx, f, VoucherDraft{Type: "SALE", Date: d, PartyID: &customer, StoreID: &store, By: uuid.New(), Lines: []LineDraft{{ItemID: item, Qty: 4, Sign: -1}}})
		if err != nil {
			t.Fatal(err)
		}
		if v.TaxType != "INTER" || v.CGST != 0 || v.SGST != 0 || v.IGST != 10000 || v.Total != 210000 {
			t.Fatalf("inter-state sale: %+v", v)
		}
		if f.partyLedger[0].Debit != v.Total || f.partyLedger[0].Credit != 0 {
			t.Fatalf("a sale debits the customer: %+v", f.partyLedger)
		}
		if f.balance[key(store, item, "")] != 0 {
			t.Fatalf("stock must drop by the sold quantity: %v", f.balance)
		}
	})

	t.Run("place of supply overrides the party state", func(t *testing.T) {
		f, _, customer, store, item := voucherFixture()
		f.balance[key(store, item, "")] = 1
		v, err := postVoucher(ctx, f, VoucherDraft{Type: "SALE", Date: d, PartyID: &customer, StoreID: &store, PlaceOfSupply: "29", Lines: []LineDraft{{ItemID: item, Qty: 1, Sign: -1}}})
		if err != nil || v.TaxType != "INTRA" {
			t.Fatalf("supply inside the company's state is intra-state: %+v %v", v, err)
		}
	})

	t.Run("overselling is refused after pricing", func(t *testing.T) {
		f, _, customer, store, item := voucherFixture()
		f.balance[key(store, item, "")] = 1
		_, err := postVoucher(ctx, f, VoucherDraft{Type: "SALE", Date: d, PartyID: &customer, StoreID: &store, Lines: []LineDraft{{ItemID: item, Qty: 2, Sign: -1}}})
		if kindOf(err) != domerr.KindConflict || f.balance[key(store, item, "")] != 1 {
			t.Fatalf("want conflict and untouched stock, got %v %v", err, f.balance)
		}
	})

	t.Run("receipt carries only an amount", func(t *testing.T) {
		f, _, customer, _, _ := voucherFixture()
		v, err := postVoucher(ctx, f, VoucherDraft{Type: "RECEIPT", Date: d, PartyID: &customer, Amount: 75000})
		if err != nil || v.Total != 75000 || v.TaxType != "NONE" || v.Number != "REC-00001" {
			t.Fatalf("receipt: %+v %v", v, err)
		}
		if len(f.ledger) != 0 || f.partyLedger[0].Credit != 75000 {
			t.Fatalf("a receipt moves no stock and credits the party: %+v %+v", f.ledger, f.partyLedger)
		}
	})

	t.Run("voucher numbers count per type", func(t *testing.T) {
		f, _, customer, _, _ := voucherFixture()
		for i, want := range []string{"PAY-00001", "PAY-00002"} {
			v, err := postVoucher(ctx, f, VoucherDraft{Type: "PAYMENT", Date: d, PartyID: &customer, Amount: 100})
			if err != nil || v.Number != want {
				t.Fatalf("#%d: %+v %v", i, v, err)
			}
		}
	})
}

func TestPostVoucherPartyRules(t *testing.T) {
	ctx := context.Background()
	f, supplier, customer, store, item := voucherFixture()
	line := []LineDraft{{ItemID: item, Qty: 1, Sign: 1}}
	for name, d := range map[string]VoucherDraft{
		"purchase from a non-supplier": {Type: "PURCHASE", PartyID: &customer, StoreID: &store, Lines: line},
		"purchase without a party":     {Type: "PURCHASE", StoreID: &store, Lines: line},
		"sale without a party":         {Type: "SALE", StoreID: &store, Lines: line},
		"payment without a party":      {Type: "PAYMENT", Amount: 5},
		"unknown party":                {Type: "RECEIPT", PartyID: ptr(uuid.New()), Amount: 5},
	} {
		if _, err := postVoucher(ctx, f, d); kindOf(err) != domerr.KindValidation {
			t.Errorf("%s: want validation, got %v", name, err)
		}
	}
	if _, err := postVoucher(ctx, f, VoucherDraft{Type: "PURCHASE", PartyID: &supplier, StoreID: &store, Lines: line, Date: time.Now()}); err != nil {
		t.Fatalf("a supplier purchase is fine: %v", err)
	}
}

func ptr[T any](v T) *T { return &v }

func TestPostVoucherInputRules(t *testing.T) {
	svc := &Service{UoW: fakeUoW{newFake()}}
	a := actor()
	ctx := context.Background()
	store := uuid.New()
	for name, in := range map[string]VoucherInput{
		"sale needs lines and a store": {VoucherType: "SALE", PartyID: uuid.New()},
		"sale without a store": {VoucherType: "SALE", PartyID: uuid.New(), Lines: make([]struct {
			ItemID    uuid.UUID `json:"item_id" binding:"required"`
			Size      string    `json:"size"`
			Qty       int       `json:"qty" binding:"required,min=1,max=100000"`
			RatePaise int64     `json:"rate_paise" binding:"min=0,max=10000000000"`
		}, 1)},
		"receipt needs an amount": {VoucherType: "RECEIPT", PartyID: uuid.New()},
		"sale rejects an amount":  {VoucherType: "SALE", PartyID: uuid.New(), StoreID: &store, AmountPaise: 10},
		"bad voucher date":        {VoucherType: "RECEIPT", PartyID: uuid.New(), AmountPaise: 10, Date: "yesterday"},
	} {
		if _, err := svc.PostVoucher(ctx, a, in); kindOf(err) != domerr.KindValidation {
			t.Errorf("%s: want validation, got %v", name, err)
		}
	}
}

func TestVoucherNumber(t *testing.T) {
	if got := VoucherNumber("DAMAGE_LOSS", 42); got != "DML-00042" {
		t.Fatalf("got %q", got)
	}
}

func TestStockTxnType(t *testing.T) {
	for _, c := range []struct {
		typ  string
		sign int
		want string
	}{{"PURCHASE", 1, "RECEIPT"}, {"SALE", -1, "ISSUE"}, {"ADJUSTMENT", 1, "ADJUSTMENT"}, {"DAMAGE_LOSS", -1, "DAMAGE"}, {"EXCHANGE", 1, "RETURN"}, {"EXCHANGE", -1, "ISSUE"}, {"RETURN", 1, "RETURN"}} {
		if got := stockTxnType(c.typ, c.sign); got != c.want {
			t.Errorf("%s/%d: got %s want %s", c.typ, c.sign, got, c.want)
		}
	}
}
