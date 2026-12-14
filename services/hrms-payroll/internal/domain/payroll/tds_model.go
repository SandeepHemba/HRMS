package payroll

import "github.com/google/uuid"

// DeclDoc is the declaration payload (all amounts annual, paise).
type DeclDoc struct {
	Sec80C        int64  `json:"sec_80c_paise" binding:"min=0,max=10000000000"`
	Sec80D        int64  `json:"sec_80d_paise" binding:"min=0,max=10000000000"`
	NPS80CCD1B    int64  `json:"nps_80ccd1b_paise" binding:"min=0,max=10000000000"`
	HRARentAnnual int64  `json:"hra_rent_annual_paise" binding:"min=0,max=10000000000"`
	HRAMetro      bool   `json:"hra_metro"`
	Other         int64  `json:"other_paise" binding:"min=0,max=10000000000"`
	HRAExemption  int64  `json:"hra_exemption_paise"` // derived by the server; admins may override on verification
	LandlordPAN   string `json:"landlord_pan,omitempty" binding:"omitempty,len=10"`
}

type DeclInput struct {
	Regime        string  `json:"regime" binding:"required,oneof=NEW OLD"`
	FinancialYear string  `json:"financial_year"`
	Declarations  DeclDoc `json:"declarations"`
}

type RegimeProjection struct {
	Regime           string `json:"regime"`
	AnnualGrossPaise int64  `json:"annual_taxable_gross_paise"`
	TaxablePaise     int64  `json:"taxable_income_paise"`
	AnnualTaxPaise   int64  `json:"annual_tax_paise"`
	MonthlyTDSPaise  int64  `json:"monthly_tds_paise"`
}

type DeclView struct {
	ID                 uuid.UUID `json:"id"`
	EmployeeID         uuid.UUID `json:"employee_id"`
	EmpCode            string    `json:"emp_code,omitempty"`
	EmployeeName       string    `json:"employee_name,omitempty"`
	FinancialYear      string    `json:"financial_year"`
	Regime             string    `json:"regime"`
	Declarations       DeclDoc   `json:"declarations"`
	Verified           DeclDoc   `json:"verified"`
	DeclaredTotalPaise int64     `json:"declared_total_paise"`
	VerifiedTotalPaise int64     `json:"verified_total_paise"`
	Status             string    `json:"verification_status"`
	Remarks            *string   `json:"remarks"`
	UpdatedAt          string    `json:"updated_at"`
	// Lines are the reviewable sections with their files; set on single-declaration reads.
	Lines []DeclLine `json:"lines,omitempty"`
}

type MyDecl struct {
	FinancialYear string             `json:"financial_year"`
	Declaration   *DeclView          `json:"declaration"`
	Projection    []RegimeProjection `json:"projection"`
	HasStructure  bool               `json:"has_structure"`
	ProofMode     string             `json:"proof_mode"`
	ProofRequired bool               `json:"proof_required"` // pending amounts do not count this month
}

type VerifyInput struct {
	Status   string   `json:"status" binding:"required,oneof=VERIFIED REJECTED"`
	Verified *DeclDoc `json:"verified"` // defaults to the declared figures
	Remarks  string   `json:"remarks" binding:"max=300"`
}
