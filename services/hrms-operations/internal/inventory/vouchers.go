package inventory

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

var voucherPrefix = map[string]string{"PURCHASE": "PUR", "SALE": "SAL", "ISSUE": "ISS", "RETURN": "RET", "RECEIPT": "REC", "PAYMENT": "PAY", "ADJUSTMENT": "ADJ", "EXCHANGE": "EXC", "DAMAGE_LOSS": "DML"}

type lineDraft struct {
	ItemID uuid.UUID
	Size   string
	Qty    int // always positive
	Rate   int64
	Sign   int // stock direction: +1 into the store, -1 out of it
}

// voucherDraft is everything postVoucher needs. Stock lines move stock; RECEIPT and PAYMENT
// carry only an amount.
type voucherDraft struct {
	Type, Invoice, PlaceOfSupply, Mode, Notes string
	Date                                      time.Time
	PartyID, StoreID, RefVoucher              *uuid.UUID
	Lines                                     []lineDraft
	Amount                                    int64
	RefType                                   string
	RefID                                     *uuid.UUID
	By                                        uuid.UUID
}

type VoucherLine struct {
	ItemID       uuid.UUID `json:"item_id"`
	ItemCode     string    `json:"item_code"`
	Item         string    `json:"item"`
	Size         string    `json:"size"`
	Qty          int       `json:"qty"`
	RatePaise    int64     `json:"rate_paise"`
	TaxablePaise int64     `json:"taxable_amount_paise"`
	HSN          *string   `json:"hsn_code"`
	GSTRateBP    int       `json:"gst_rate_bps"`
	CGST         int64     `json:"cgst_paise"`
	SGST         int64     `json:"sgst_paise"`
	IGST         int64     `json:"igst_paise"`
	Total        int64     `json:"total_amount_paise"`
}

type VoucherView struct {
	ID      uuid.UUID     `json:"id"`
	Type    string        `json:"voucher_type"`
	No      int           `json:"voucher_no"`
	Number  string        `json:"voucher_number"`
	Date    string        `json:"voucher_date"`
	PartyID *uuid.UUID    `json:"party_id"`
	Party   *string       `json:"party"`
	StoreID *uuid.UUID    `json:"store_id"`
	Invoice *string       `json:"invoice_number"`
	TaxType string        `json:"tax_type"`
	Place   *string       `json:"place_of_supply"`
	Taxable int64         `json:"taxable_amount_paise"`
	CGST    int64         `json:"cgst_paise"`
	SGST    int64         `json:"sgst_paise"`
	IGST    int64         `json:"igst_paise"`
	Total   int64         `json:"total_amount_paise"`
	Mode    *string       `json:"payment_mode"`
	Notes   *string       `json:"notes"`
	Lines   []VoucherLine `json:"lines,omitempty"`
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

func ensureEmployeeParty(ctx context.Context, tx pgxTx, cid, empID uuid.UUID) (uuid.UUID, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM inv_parties WHERE company_id=$1 AND employee_id=$2`, cid, empID).Scan(&id)
	if err == nil {
		return id, nil
	}
	if err != pgx.ErrNoRows {
		return id, err
	}
	err = tx.QueryRow(ctx, `INSERT INTO inv_parties (company_id, party_type, employee_id, name, state_code, contact_email, contact_phone)
		SELECT e.company_id, 'EMPLOYEE', e.id, trim(e.first_name||' '||e.last_name||' ('||e.emp_code||')'), c.gst_state_code, e.email::text, e.mobile
		FROM employees e JOIN companies c ON c.id = e.company_id WHERE e.id=$2 AND e.company_id=$1 RETURNING id`, cid, empID).Scan(&id)
	return id, err
}

type pgxTx = pgx.Tx

func postVoucher(ctx context.Context, tx pgx.Tx, cid uuid.UUID, d voucherDraft) (VoucherView, error) {
	var v VoucherView
	var companyState string
	if err := tx.QueryRow(ctx, `SELECT gst_state_code::text FROM companies WHERE id=$1`, cid).Scan(&companyState); err != nil {
		return v, err
	}
	var partyName *string
	var partyState, partyType string
	if d.PartyID != nil {
		var n string
		if err := tx.QueryRow(ctx, `SELECT name, state_code::text, party_type FROM inv_parties WHERE id=$1 AND company_id=$2 AND is_active`, *d.PartyID, cid).Scan(&n, &partyState, &partyType); err != nil {
			if err == pgx.ErrNoRows {
				return v, httpx.Validation(map[string]string{"party_id": "choose an active party"})
			}
			return v, err
		}
		partyName = &n
	}
	taxed := d.Type == "PURCHASE" || d.Type == "SALE"
	switch d.Type {
	case "PURCHASE":
		if d.PartyID == nil || partyType != "SUPPLIER" {
			return v, httpx.Validation(map[string]string{"party_id": "a purchase needs a supplier"})
		}
	case "SALE", "RECEIPT", "PAYMENT":
		if d.PartyID == nil {
			return v, httpx.Validation(map[string]string{"party_id": "required"})
		}
	}
	place := partyState
	if d.PlaceOfSupply != "" {
		place = d.PlaceOfSupply
	}
	taxType := "NONE"
	intra := false
	if taxed {
		intra = place == companyState
		taxType = map[bool]string{true: "INTRA", false: "INTER"}[intra]
	}

	var lines []VoucherLine
	for _, l := range d.Lines {
		var code, name string
		var hsn *string
		var cost int64
		var bps int
		if err := tx.QueryRow(ctx, `SELECT i.code, i.name, COALESCE(i.hsn_code, s.hsn_code, g.hsn_code), i.unit_cost_paise, COALESCE(s.rate_bps, gs.rate_bps, 0)
			FROM inv_items i LEFT JOIN inv_gst_slabs s ON s.id = i.gst_slab_id LEFT JOIN inv_item_groups g ON g.id = i.group_id LEFT JOIN inv_gst_slabs gs ON gs.id = g.gst_slab_id
			WHERE i.id=$1 AND i.company_id=$2`, l.ItemID, cid).Scan(&code, &name, &hsn, &cost, &bps); err != nil {
			return v, err
		}
		rate := l.Rate
		if rate == 0 {
			rate = cost
		}
		taxable := rate * int64(l.Qty)
		vl := VoucherLine{ItemID: l.ItemID, ItemCode: code, Item: name, Size: l.Size, Qty: l.Qty, RatePaise: rate, TaxablePaise: taxable, HSN: hsn}
		if taxed {
			vl.GSTRateBP = bps
			vl.CGST, vl.SGST, vl.IGST = splitTax(taxable, bps, intra)
		}
		vl.Total = taxable + vl.CGST + vl.SGST + vl.IGST
		lines = append(lines, vl)
		v.Taxable += taxable
		v.CGST += vl.CGST
		v.SGST += vl.SGST
		v.IGST += vl.IGST
	}
	v.Total = v.Taxable + v.CGST + v.SGST + v.IGST
	if d.Type == "RECEIPT" || d.Type == "PAYMENT" {
		v.Total = d.Amount
	}

	var no int
	if err := tx.QueryRow(ctx, `INSERT INTO inv_voucher_counters (company_id, voucher_type, last_no) VALUES ($1,$2,1)
		ON CONFLICT (company_id, voucher_type) DO UPDATE SET last_no = inv_voucher_counters.last_no + 1 RETURNING last_no`, cid, d.Type).Scan(&no); err != nil {
		return v, err
	}
	var pos *string
	if taxed {
		pos = &place
	}
	if err := tx.QueryRow(ctx, `INSERT INTO inv_vouchers (company_id, voucher_type, voucher_no, voucher_date, party_id, store_id, invoice_number, tax_type, place_of_supply,
			taxable_amount_paise, cgst_paise, sgst_paise, igst_paise, total_amount_paise, payment_mode, ref_voucher_id, notes, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,''),$8,$9,$10,$11,$12,$13,$14,NULLIF($15,''),$16,NULLIF($17,''),$18) RETURNING id`,
		cid, d.Type, no, d.Date, d.PartyID, d.StoreID, d.Invoice, taxType, pos, v.Taxable, v.CGST, v.SGST, v.IGST, v.Total, d.Mode, d.RefVoucher, d.Notes, d.By).Scan(&v.ID); err != nil {
		return v, err
	}
	v.Type, v.No, v.Number, v.Date = d.Type, no, fmt.Sprintf("%s-%05d", voucherPrefix[d.Type], no), d.Date.Format("2006-01-02")
	v.PartyID, v.Party, v.StoreID, v.TaxType, v.Place = d.PartyID, partyName, d.StoreID, taxType, pos
	for i, vl := range lines {
		if _, err := tx.Exec(ctx, `INSERT INTO inv_voucher_lines (company_id, voucher_id, item_id, size, qty, rate_paise, taxable_amount_paise, hsn_code, gst_rate_bps, cgst_paise, sgst_paise, igst_paise, total_amount_paise)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`, cid, v.ID, vl.ItemID, vl.Size, vl.Qty, vl.RatePaise, vl.TaxablePaise, vl.HSN, vl.GSTRateBP, vl.CGST, vl.SGST, vl.IGST, vl.Total); err != nil {
			return v, err
		}
		if d.StoreID != nil && d.Lines[i].Sign != 0 {
			txn := map[string]string{"PURCHASE": "RECEIPT", "SALE": "ISSUE", "ISSUE": "ISSUE", "RETURN": "RETURN", "ADJUSTMENT": "ADJUSTMENT", "DAMAGE_LOSS": "DAMAGE"}[d.Type]
			if d.Type == "EXCHANGE" { // one voucher moves stock both ways: the returned unit in, the new unit out
				txn = "ISSUE"
				if d.Lines[i].Sign > 0 {
					txn = "RETURN"
				}
			}
			sup := ""
			if d.Type == "PURCHASE" && partyName != nil {
				sup = *partyName
			}
			vid := v.ID
			rt, rid := d.RefType, d.RefID
			if rt == "" {
				rt, rid = "voucher", &vid
			}
			if err := move(ctx, tx, cid, movement{StoreID: *d.StoreID, ItemID: vl.ItemID, Size: vl.Size, Type: txn, Qty: d.Lines[i].Sign * vl.Qty, UnitCost: vl.RatePaise,
				Date: d.Date, RefType: rt, RefID: rid, Supplier: sup, Inv: d.Invoice, Note: d.Notes, By: d.By, VoucherID: &vid}); err != nil {
				return v, err
			}
		}
	}
	v.Lines = lines
	// party ledger
	var debit, credit int64
	switch d.Type {
	case "PURCHASE", "RECEIPT":
		credit = v.Total
	case "SALE", "PAYMENT":
		debit = v.Total
	}
	if d.PartyID != nil && (debit > 0 || credit > 0) {
		if _, err := tx.Exec(ctx, `INSERT INTO inv_party_ledger (company_id, party_id, voucher_id, entry_date, debit_paise, credit_paise, narration) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			cid, *d.PartyID, v.ID, d.Date, debit, credit, strings.TrimSpace(v.Number+" "+d.Invoice)); err != nil {
			return v, err
		}
	}
	return v, nil
}

// ---- API ----

type VoucherInput struct {
	VoucherType   string     `json:"voucher_type" binding:"required,oneof=PURCHASE SALE RECEIPT PAYMENT"`
	Date          string     `json:"voucher_date"`
	PartyID       uuid.UUID  `json:"party_id" binding:"required"`
	StoreID       *uuid.UUID `json:"store_id"`
	InvoiceNumber string     `json:"invoice_number" binding:"max=40"`
	PlaceOfSupply string     `json:"place_of_supply" binding:"omitempty,len=2"`
	Lines         []struct {
		ItemID    uuid.UUID `json:"item_id" binding:"required"`
		Size      string    `json:"size"`
		Qty       int       `json:"qty" binding:"required,min=1,max=100000"`
		RatePaise int64     `json:"rate_paise" binding:"min=0,max=10000000000"`
	} `json:"lines" binding:"dive"`
	AmountPaise  int64      `json:"amount_paise" binding:"min=0,max=10000000000"`
	PaymentMode  string     `json:"payment_mode" binding:"max=20"`
	RefVoucherID *uuid.UUID `json:"ref_voucher_id"`
	Notes        string     `json:"notes" binding:"max=300"`
}

func (s *Service) PostVoucher(ctx context.Context, p middleware.Principal, in VoucherInput) (out VoucherView, err error) {
	d, err := s.date(in.Date)
	if err != nil {
		return out, err
	}
	stock := in.VoucherType == "PURCHASE" || in.VoucherType == "SALE"
	if stock {
		if len(in.Lines) == 0 || in.StoreID == nil {
			return out, httpx.Validation(map[string]string{"lines": "add at least one line and choose a store"})
		}
		if in.AmountPaise != 0 {
			return out, httpx.Validation(map[string]string{"amount_paise": "not used for " + in.VoucherType})
		}
	} else if in.AmountPaise <= 0 || len(in.Lines) > 0 {
		return out, httpx.Validation(map[string]string{"amount_paise": "enter the amount; payments and receipts carry no item lines"})
	}
	err = s.tx(ctx, p, "voucher", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		dr := voucherDraft{Type: in.VoucherType, Date: d, PartyID: &in.PartyID, StoreID: in.StoreID, Invoice: in.InvoiceNumber, PlaceOfSupply: in.PlaceOfSupply,
			Amount: in.AmountPaise, Mode: in.PaymentMode, RefVoucher: in.RefVoucherID, Notes: in.Notes, By: p.UserID}
		sign := 1
		if in.VoucherType == "SALE" {
			sign = -1
		}
		for _, l := range in.Lines {
			size, err := checkItemSize(ctx, tx, cid, l.ItemID, l.Size)
			if err != nil {
				return err
			}
			dr.Lines = append(dr.Lines, lineDraft{ItemID: l.ItemID, Size: size, Qty: l.Qty, Rate: l.RatePaise, Sign: sign})
		}
		if out, err = postVoucher(ctx, tx, cid, dr); err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "inventory.voucher.post", "inv_vouchers", out.ID.String(), nil, out, "")
	})
	return
}

const voucherSelect = `SELECT v.id, v.voucher_type, v.voucher_no, to_char(v.voucher_date,'YYYY-MM-DD'), v.party_id, p.name, v.store_id, v.invoice_number, v.tax_type, v.place_of_supply::text,
	v.taxable_amount_paise, v.cgst_paise, v.sgst_paise, v.igst_paise, v.total_amount_paise, v.payment_mode, v.notes FROM inv_vouchers v LEFT JOIN inv_parties p ON p.id = v.party_id`

func scanVoucher(r pgx.Row) (v VoucherView, err error) {
	err = r.Scan(&v.ID, &v.Type, &v.No, &v.Date, &v.PartyID, &v.Party, &v.StoreID, &v.Invoice, &v.TaxType, &v.Place, &v.Taxable, &v.CGST, &v.SGST, &v.IGST, &v.Total, &v.Mode, &v.Notes)
	v.Number = fmt.Sprintf("%s-%05d", voucherPrefix[v.Type], v.No)
	return
}

func (s *Service) ListVouchers(ctx context.Context, p middleware.Principal, typ string, partyID *uuid.UUID, from, to string) (out []VoucherView, err error) {
	out = []VoucherView{}
	f, t, err := dateRange(from, to)
	if err != nil {
		return out, err
	}
	err = s.tx(ctx, p, "voucher", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		rows, err := tx.Query(ctx, voucherSelect+` WHERE v.company_id=$1 AND ($2='' OR v.voucher_type=$2) AND ($3::uuid IS NULL OR v.party_id=$3)
			AND ($4::date IS NULL OR v.voucher_date >= $4) AND ($5::date IS NULL OR v.voucher_date <= $5) ORDER BY v.voucher_date DESC, v.created_at DESC LIMIT 500`, cid, typ, partyID, f, t)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			v, err := scanVoucher(rows)
			if err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return
}

func (s *Service) GetVoucher(ctx context.Context, p middleware.Principal, id uuid.UUID) (out VoucherView, err error) {
	err = s.tx(ctx, p, "voucher", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		if out, err = scanVoucher(tx.QueryRow(ctx, voucherSelect+` WHERE v.id=$1 AND v.company_id=$2`, id, cid)); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT l.item_id, i.code, i.name, l.size, l.qty, l.rate_paise, l.taxable_amount_paise, l.hsn_code, l.gst_rate_bps, l.cgst_paise, l.sgst_paise, l.igst_paise, l.total_amount_paise
			FROM inv_voucher_lines l JOIN inv_items i ON i.id=l.item_id WHERE l.voucher_id=$1 AND l.company_id=$2 ORDER BY l.id`, id, cid)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var l VoucherLine
			if err := rows.Scan(&l.ItemID, &l.ItemCode, &l.Item, &l.Size, &l.Qty, &l.RatePaise, &l.TaxablePaise, &l.HSN, &l.GSTRateBP, &l.CGST, &l.SGST, &l.IGST, &l.Total); err != nil {
				return err
			}
			out.Lines = append(out.Lines, l)
		}
		return rows.Err()
	})
	return
}

func dateRange(from, to string) (f, t *time.Time, err error) {
	if from != "" {
		d, e := parseDate("from_date", from)
		if e != nil {
			return nil, nil, e
		}
		f = &d
	}
	if to != "" {
		d, e := parseDate("to_date", to)
		if e != nil {
			return nil, nil, e
		}
		t = &d
	}
	if f != nil && t != nil && t.Before(*f) {
		return nil, nil, httpx.Validation(map[string]string{"to_date": "must not be before from_date"})
	}
	return
}

// ---- parties and GST slabs ----

type PartyView struct {
	ID         uuid.UUID  `json:"id"`
	PartyType  string     `json:"party_type"`
	EmployeeID *uuid.UUID `json:"employee_id"`
	Name       string     `json:"name"`
	GSTIN      *string    `json:"gstin"`
	StateCode  string     `json:"state_code"`
	Phone      *string    `json:"contact_phone"`
	Email      *string    `json:"contact_email"`
	Address    *string    `json:"address"`
	IsActive   bool       `json:"is_active"`
}
type PartyInput struct {
	Name      string `json:"name" binding:"required,max=120"`
	GSTIN     string `json:"gstin" binding:"omitempty,len=15"`
	StateCode string `json:"state_code" binding:"omitempty,len=2"`
	Phone     string `json:"contact_phone" binding:"max=20"`
	Email     string `json:"contact_email" binding:"max=120"`
	Address   string `json:"address" binding:"max=300"`
	IsActive  *bool  `json:"is_active"`
}

const partyCols = `id, party_type, employee_id, name, gstin, state_code::text, contact_phone, contact_email, address, is_active`

func scanParty(r pgx.Row) (v PartyView, err error) {
	err = r.Scan(&v.ID, &v.PartyType, &v.EmployeeID, &v.Name, &v.GSTIN, &v.StateCode, &v.Phone, &v.Email, &v.Address, &v.IsActive)
	return
}

func (s *Service) ListParties(ctx context.Context, p middleware.Principal, typ string) (out []PartyView, err error) {
	out = []PartyView{}
	err = s.tx(ctx, p, "party", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		rows, err := tx.Query(ctx, `SELECT `+partyCols+` FROM inv_parties WHERE company_id=$1 AND ($2='' OR party_type=$2) ORDER BY name`, cid, typ)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			v, err := scanParty(rows)
			if err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return
}

// SaveParty creates or updates a supplier. Employee parties are created automatically.
func (s *Service) SaveParty(ctx context.Context, p middleware.Principal, id *uuid.UUID, in PartyInput) (out PartyView, err error) {
	gstin := strings.ToUpper(strings.TrimSpace(in.GSTIN))
	state := strings.TrimSpace(in.StateCode)
	if gstin != "" {
		if state != "" && state != gstin[:2] {
			return out, httpx.Validation(map[string]string{"state_code": "does not match the GSTIN"})
		}
		state = gstin[:2]
	}
	if state == "" {
		return out, httpx.Validation(map[string]string{"state_code": "enter the GSTIN or the 2-digit state code"})
	}
	err = s.tx(ctx, p, "party", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		active := in.IsActive == nil || *in.IsActive
		if id == nil {
			if out, err = scanParty(tx.QueryRow(ctx, `INSERT INTO inv_parties (company_id, party_type, name, gstin, state_code, contact_phone, contact_email, address, is_active)
				VALUES ($1,'SUPPLIER',$2,NULLIF($3,''),$4,NULLIF($5,''),NULLIF($6,''),NULLIF($7,''),$8) RETURNING `+partyCols, cid, strings.TrimSpace(in.Name), gstin, state, in.Phone, in.Email, in.Address, active)); err != nil {
				return err
			}
			return auditLog(ctx, q, cid, "inventory.party.create", "inv_parties", out.ID.String(), nil, out, "")
		}
		prev, err := scanParty(tx.QueryRow(ctx, `SELECT `+partyCols+` FROM inv_parties WHERE id=$1 AND company_id=$2 FOR UPDATE`, *id, cid))
		if err != nil {
			return err
		}
		if prev.PartyType != "SUPPLIER" {
			return httpx.Conflict("employee parties are managed automatically")
		}
		if out, err = scanParty(tx.QueryRow(ctx, `UPDATE inv_parties SET name=$3, gstin=NULLIF($4,''), state_code=$5, contact_phone=NULLIF($6,''), contact_email=NULLIF($7,''), address=NULLIF($8,''), is_active=$9
			WHERE id=$1 AND company_id=$2 RETURNING `+partyCols, *id, cid, strings.TrimSpace(in.Name), gstin, state, in.Phone, in.Email, in.Address, active)); err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "inventory.party.update", "inv_parties", id.String(), prev, out, "")
	})
	return
}

type SlabView struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	HSN      *string   `json:"hsn_code"`
	RateBP   int       `json:"rate_bps"`
	IsActive bool      `json:"is_active"`
}
type SlabInput struct {
	Name     string `json:"name" binding:"required,max=60"`
	HSN      string `json:"hsn_code" binding:"omitempty,min=4,max=8"`
	RateBP   int    `json:"rate_bps" binding:"min=0,max=4000"`
	IsActive *bool  `json:"is_active"`
}

func (s *Service) ListSlabs(ctx context.Context, p middleware.Principal) (out []SlabView, err error) {
	out = []SlabView{}
	err = s.tx(ctx, p, "GST slab", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		rows, err := tx.Query(ctx, `SELECT id, name, hsn_code, rate_bps, is_active FROM inv_gst_slabs WHERE company_id=$1 ORDER BY rate_bps, name`, cid)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v SlabView
			if err := rows.Scan(&v.ID, &v.Name, &v.HSN, &v.RateBP, &v.IsActive); err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return
}

func (s *Service) SaveSlab(ctx context.Context, p middleware.Principal, id *uuid.UUID, in SlabInput) (out SlabView, err error) {
	err = s.tx(ctx, p, "GST slab", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		active := in.IsActive == nil || *in.IsActive
		if id == nil {
			if err := tx.QueryRow(ctx, `INSERT INTO inv_gst_slabs (company_id, name, hsn_code, rate_bps, is_active) VALUES ($1,$2,NULLIF($3,''),$4,$5) RETURNING id, name, hsn_code, rate_bps, is_active`,
				cid, strings.TrimSpace(in.Name), in.HSN, in.RateBP, active).Scan(&out.ID, &out.Name, &out.HSN, &out.RateBP, &out.IsActive); err != nil {
				return err
			}
			return auditLog(ctx, q, cid, "inventory.gst_slab.create", "inv_gst_slabs", out.ID.String(), nil, out, "")
		}
		var prev SlabView
		if err := tx.QueryRow(ctx, `SELECT id, name, hsn_code, rate_bps, is_active FROM inv_gst_slabs WHERE id=$1 AND company_id=$2 FOR UPDATE`, *id, cid).Scan(&prev.ID, &prev.Name, &prev.HSN, &prev.RateBP, &prev.IsActive); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `UPDATE inv_gst_slabs SET name=$3, hsn_code=NULLIF($4,''), rate_bps=$5, is_active=$6 WHERE id=$1 AND company_id=$2 RETURNING id, name, hsn_code, rate_bps, is_active`,
			*id, cid, strings.TrimSpace(in.Name), in.HSN, in.RateBP, active).Scan(&out.ID, &out.Name, &out.HSN, &out.RateBP, &out.IsActive); err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "inventory.gst_slab.update", "inv_gst_slabs", id.String(), prev, out, "")
	})
	return
}
