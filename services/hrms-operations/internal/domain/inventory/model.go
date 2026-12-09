package inventory

import (
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/tabular"
)

// ---- masters ----

type GroupView struct {
	ID       uuid.UUID  `json:"id"`
	Code     string     `json:"code"`
	Name     string     `json:"name"`
	GSTSlab  *uuid.UUID `json:"gst_slab_id"`
	HSNCode  *string    `json:"hsn_code"`
	IsActive bool       `json:"is_active"`
}

type GroupInput struct {
	Code     string     `json:"code" binding:"max=20"` // required on create only
	Name     string     `json:"name" binding:"required,max=80"`
	GSTSlab  *uuid.UUID `json:"gst_slab_id"`
	HSNCode  string     `json:"hsn_code" binding:"omitempty,min=4,max=8"`
	IsActive *bool      `json:"is_active"`
}

// GroupWrite is a normalised group ready to persist.
type GroupWrite struct {
	Code, Name string
	Active     bool
	Slab       *uuid.UUID
	HSN        string
}

type ItemView struct {
	ID             uuid.UUID  `json:"id"`
	GroupID        *uuid.UUID `json:"group_id"`
	Code           string     `json:"code"`
	Name           string     `json:"name"`
	ItemType       string     `json:"item_type"`
	UOM            string     `json:"uom"`
	HSNCode        *string    `json:"hsn_code"`
	GSTSlab        *uuid.UUID `json:"gst_slab_id"`
	SizeApplicable bool       `json:"size_applicable"`
	Sizes          []string   `json:"sizes"`
	UnitCostPaise  int64      `json:"unit_cost_paise"`
	ReorderLevel   int        `json:"reorder_level"`
	IsActive       bool       `json:"is_active"`
}

type ItemInput struct {
	Code           string     `json:"code" binding:"max=30"`
	Name           string     `json:"name" binding:"required,max=120"`
	GroupID        *uuid.UUID `json:"group_id"`
	ItemType       string     `json:"item_type" binding:"required,oneof=UNIFORM ACCESSORY PPE OTHER"`
	UOM            string     `json:"uom" binding:"omitempty,max=10"`
	HSNCode        *string    `json:"hsn_code"`
	GSTSlab        *uuid.UUID `json:"gst_slab_id"`
	SizeApplicable bool       `json:"size_applicable"`
	Sizes          []string   `json:"sizes"`
	UnitCostPaise  int64      `json:"unit_cost_paise" binding:"min=0,max=10000000000"`
	ReorderLevel   int        `json:"reorder_level" binding:"min=0"`
	IsActive       *bool      `json:"is_active"`
}

// ItemWrite is a normalised item ready to persist.
type ItemWrite struct {
	GroupID        *uuid.UUID
	Code, Name     string
	ItemType, UOM  string
	HSNCode        *string
	GSTSlab        *uuid.UUID
	SizeApplicable bool
	Sizes          []string
	UnitCostPaise  int64
	ReorderLevel   int
	Active         bool
}

// ItemSizing is the part of an item master that governs which sizes may move.
type ItemSizing struct {
	Applicable bool
	Sizes      []string
	Active     bool
}

type StoreView struct {
	ID         uuid.UUID  `json:"id"`
	Code       string     `json:"code"`
	Name       string     `json:"name"`
	LocationID *uuid.UUID `json:"location_id"`
	IsActive   bool       `json:"is_active"`
}

type StoreInput struct {
	Code       string     `json:"code" binding:"max=20"`
	Name       string     `json:"name" binding:"required,max=80"`
	LocationID *uuid.UUID `json:"location_id"`
	IsActive   *bool      `json:"is_active"`
}

type StoreWrite struct {
	Code, Name string
	LocationID *uuid.UUID
	Active     bool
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

type SlabWrite struct {
	Name, HSN string
	RateBP    int
	Active    bool
}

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

type PartyWrite struct {
	Name, GSTIN, State, Phone, Email, Address string
	Active                                    bool
}

// ---- stock ----

// Movement is one signed stock-ledger row.
type Movement struct {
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

// ---- entitlements, allocations, sizes ----

type EntitlementView struct {
	ID          uuid.UUID `json:"id"`
	Designation string    `json:"designation"`
	DesignID    uuid.UUID `json:"designation_id"`
	ItemID      uuid.UUID `json:"item_id"`
	ItemCode    string    `json:"item_code"`
	Item        string    `json:"item"`
	Qty         int       `json:"qty"`
	CycleDays   int       `json:"cycle_days"`
}

type EntitlementInput struct {
	DesignationID uuid.UUID `json:"designation_id" binding:"required"`
	ItemID        uuid.UUID `json:"item_id" binding:"required"`
	Qty           int       `json:"qty" binding:"required,min=1,max=100"`
	CycleDays     int       `json:"cycle_days" binding:"required,min=1,max=3650"`
}

type AllocationView struct {
	ID           uuid.UUID `json:"id"`
	EmployeeID   uuid.UUID `json:"employee_id"`
	EmpCode      string    `json:"emp_code"`
	EmployeeName string    `json:"employee_name"`
	ItemID       uuid.UUID `json:"item_id"`
	ItemCode     string    `json:"item_code"`
	Item         string    `json:"item"`
	Size         string    `json:"size"`
	Qty          int       `json:"qty"`
	ReturnedQty  int       `json:"returned_qty"`
	IssueDate    string    `json:"issue_date"`
	NextDue      *string   `json:"next_replacement_date"`
	Status       string    `json:"status"`
	Note         *string   `json:"note"`
	ConfirmedAt  *string   `json:"confirmed_at"`
	ItemSizes    []string  `json:"item_sizes"`
}

// AllocationState is the locked row an allocation change starts from.
type AllocationState struct {
	Qty, Returned int
	ItemID        uuid.UUID
	StoreID       uuid.UUID
	Size          string
	EmployeeID    uuid.UUID
}

// NewAllocation is an allocation to insert.
type NewAllocation struct {
	EmployeeID, ItemID, StoreID uuid.UUID
	Size                        string
	Qty                         int
	IssueDate                   time.Time
	NextReplacement             *time.Time
	IssuedBy                    uuid.UUID
	Note                        string
}

type IssueInput struct {
	EmployeeID uuid.UUID `json:"employee_id" binding:"required"`
	ItemID     uuid.UUID `json:"item_id" binding:"required"`
	StoreID    uuid.UUID `json:"store_id" binding:"required"`
	Size       string    `json:"size"`
	Qty        int       `json:"qty" binding:"required,min=1,max=100"`
	IssueDate  string    `json:"issue_date"`
	Note       string    `json:"note" binding:"max=200"`
}

type ReturnInput struct {
	Qty    int    `json:"qty" binding:"min=0"` // 0 = everything still out
	Action string `json:"action" binding:"required,oneof=RESTOCK SCRAP"`
	Note   string `json:"note" binding:"max=200"`
	// Chargeable (SCRAP only) recovers the value from the employee's salary; AmountPaise
	// overrides the default of unit cost x quantity.
	Chargeable  bool  `json:"chargeable"`
	AmountPaise int64 `json:"amount_paise" binding:"min=0,max=10000000000"`
}

type SizeView struct {
	SizeKey string `json:"size_key"`
	Size    string `json:"size"`
}

// DamageLossInput reports issued stock as damaged or lost. The units leave the employee's
// holding without coming back to the store; a chargeable report recovers their value from salary.
type DamageLossInput struct {
	Kind        string `json:"kind" binding:"required,oneof=DAMAGED LOST"`
	Qty         int    `json:"qty" binding:"min=0"` // 0 = everything still out
	Chargeable  bool   `json:"chargeable"`
	AmountPaise int64  `json:"amount_paise" binding:"min=0,max=10000000000"`
	Note        string `json:"note" binding:"max=200"`
}

// WriteOffInput removes damaged or lost units from a store's own stock.
type WriteOffInput struct {
	StoreID uuid.UUID `json:"store_id" binding:"required"`
	ItemID  uuid.UUID `json:"item_id" binding:"required"`
	Size    string    `json:"size"`
	Qty     int       `json:"qty" binding:"required,min=1,max=100000"`
	Reason  string    `json:"reason" binding:"required,max=200"`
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

// ---- replacement requests and recoveries ----

type RequestView struct {
	ID            uuid.UUID `json:"id"`
	EmployeeID    uuid.UUID `json:"employee_id"`
	EmpCode       string    `json:"emp_code"`
	EmployeeName  string    `json:"employee_name"`
	AllocationID  uuid.UUID `json:"allocation_id"`
	ItemID        uuid.UUID `json:"item_id"`
	ItemCode      string    `json:"item_code"`
	Item          string    `json:"item"`
	Qty           int       `json:"qty"`
	RequestedSize string    `json:"requested_size"`
	Reason        string    `json:"reason"`
	EmployeeNote  *string   `json:"employee_note"`
	IsChargeable  bool      `json:"is_chargeable"`
	ChargePaise   int64     `json:"charge_amount_paise"`
	Status        string    `json:"status"`
	ReviewedAt    *string   `json:"reviewed_at"`
	ReviewNotes   *string   `json:"review_notes"`
	CreatedAt     string    `json:"created_at"`
}

type RequestInput struct {
	AllocationID  uuid.UUID `json:"allocation_id" binding:"required"`
	Qty           int       `json:"qty" binding:"omitempty,min=1,max=100"`
	Reason        string    `json:"reason" binding:"required,oneof=WORN_OUT DAMAGED LOST SIZE_CHANGE"`
	RequestedSize string    `json:"requested_size"`
	Note          string    `json:"note" binding:"max=300"`
}

// HeldAllocation is what an employee still holds on one allocation.
type HeldAllocation struct {
	ItemID        uuid.UUID
	Size          string
	Qty, Returned int
}

// NewRequest is a replacement request to insert.
type NewRequest struct {
	EmployeeID, AllocationID, ItemID uuid.UUID
	Qty                              int
	Size, Reason, Note               string
	Chargeable                       bool
}

type ReviewInput struct {
	IsChargeable      *bool      `json:"is_chargeable"`
	ChargeAmountPaise *int64     `json:"charge_amount_paise" binding:"omitempty,min=0,max=10000000000"`
	IssueReplacement  bool       `json:"issue_replacement"`
	StoreID           *uuid.UUID `json:"store_id"`
	ReviewNotes       string     `json:"review_notes" binding:"max=300"`
}

type RecoveryView struct {
	ID           uuid.UUID `json:"id"`
	EmployeeID   uuid.UUID `json:"employee_id"`
	EmpCode      string    `json:"emp_code"`
	EmployeeName string    `json:"employee_name"`
	SourceType   string    `json:"source_type"`
	SourceID     uuid.UUID `json:"source_id"`
	AmountPaise  int64     `json:"amount_paise"`
	Recovered    int64     `json:"recovered_paise"`
	Status       string    `json:"status"`
	Note         *string   `json:"note"`
	CreatedAt    string    `json:"created_at"`
}

// ---- vouchers ----

// LineDraft is one stock line of a voucher before pricing.
type LineDraft struct {
	ItemID uuid.UUID
	Size   string
	Qty    int // always positive
	Rate   int64
	Sign   int // stock direction: +1 into the store, -1 out of it, 0 no movement
}

// VoucherDraft is everything postVoucher needs. Stock lines move stock; RECEIPT and PAYMENT
// carry only an amount.
type VoucherDraft struct {
	Type, Invoice, PlaceOfSupply, Mode, Notes string
	Date                                      time.Time
	PartyID, StoreID, RefVoucher              *uuid.UUID
	Lines                                     []LineDraft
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

// PartyRef is the party facts a voucher needs.
type PartyRef struct {
	Name, State, Type string
}

// ItemTax is the item master's pricing and GST facts for one voucher line.
type ItemTax struct {
	Code, Name string
	HSN        *string
	UnitCost   int64
	RateBP     int
}

// VoucherRecord is a priced voucher header to insert.
type VoucherRecord struct {
	Type        string
	No          int
	Date        time.Time
	PartyID     *uuid.UUID
	StoreID     *uuid.UUID
	Invoice     string
	TaxType     string
	Place       *string
	Taxable     int64
	CGST, SGST  int64
	IGST, Total int64
	Mode        string
	RefVoucher  *uuid.UUID
	Notes       string
	CreatedBy   uuid.UUID
}

// VoucherFilter narrows the voucher list.
type VoucherFilter struct {
	Type     string
	PartyID  *uuid.UUID
	From, To *time.Time
}

// LedgerFilter narrows the stock ledger.
type LedgerFilter struct {
	StoreID, ItemID *uuid.UUID
	From, To        *time.Time
}

// ---- statements ----

// Statement is a renderable report: one or more tables.
type Statement struct {
	Title  string
	Tables []tabular.Table
}

type PartyLedgerRow struct {
	Date, VoucherType string
	VoucherNo         int
	Narration         string
	Debit, Credit     int64
}

type CashRow struct {
	Date        string
	No          int
	Party, Mode string
	Reference   string
	Amount      int64
}

type StockRow struct {
	Store, Code, Name, Size string
	Opening, In, Out, Close int
	Rate                    int64
}

type GSTRow struct {
	Keys                      []string
	Taxable, CGST, SGST, IGST int64
	Total, Vouchers           int64
}
