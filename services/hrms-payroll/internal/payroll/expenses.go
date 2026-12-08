package payroll

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

// ---- expense heads ----

type ExpenseHead struct {
	ID        uuid.UUID `json:"id"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	Type      string    `json:"expense_type"`
	RatePerKm int64     `json:"rate_per_km_paise"`
	Fixed     int64     `json:"fixed_allowance_paise"`
	MaxLimit  int64     `json:"max_limit_paise"`
	NeedsRcpt bool      `json:"requires_receipt"`
	IsActive  bool      `json:"is_active"`
}
type ExpenseHeadInput struct {
	Code      string `json:"code" binding:"omitempty,max=20"`
	Name      string `json:"name" binding:"required,max=80"`
	Type      string `json:"expense_type" binding:"required,oneof=GENERAL_REIMBURSEMENT TRAVEL_ACTUAL TRAVEL_PER_KM TRAVEL_FIXED_ALLOWANCE FOOD MATERIAL_PURCHASE"`
	RatePerKm int64  `json:"rate_per_km_paise" binding:"min=0,max=10000000000"`
	Fixed     int64  `json:"fixed_allowance_paise" binding:"min=0,max=10000000000"`
	MaxLimit  int64  `json:"max_limit_paise" binding:"min=0,max=10000000000"`
	NeedsRcpt bool   `json:"requires_receipt"`
	IsActive  *bool  `json:"is_active"`
}

const exHeadCols = `id, code, name, expense_type, rate_per_km_paise, fixed_allowance_paise, max_limit_paise, requires_receipt, is_active`

func scanExHead(r pgx.Row) (h ExpenseHead, err error) {
	err = r.Scan(&h.ID, &h.Code, &h.Name, &h.Type, &h.RatePerKm, &h.Fixed, &h.MaxLimit, &h.NeedsRcpt, &h.IsActive)
	return
}

func (s *Service) ListExpenseHeads(ctx context.Context, p middleware.Principal) (out []ExpenseHead, err error) {
	out = []ExpenseHead{}
	err = s.tx(ctx, p, "expense head", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		rows, err := tx.Query(ctx, `SELECT `+exHeadCols+` FROM expense_heads WHERE company_id=$1 ORDER BY expense_type, code`, cid)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			h, err := scanExHead(rows)
			if err != nil {
				return err
			}
			out = append(out, h)
		}
		return rows.Err()
	})
	return
}

func (s *Service) SaveExpenseHead(ctx context.Context, p middleware.Principal, id *uuid.UUID, in ExpenseHeadInput) (out ExpenseHead, err error) {
	errs := map[string]string{}
	if in.Type == "TRAVEL_PER_KM" && in.RatePerKm <= 0 {
		errs["rate_per_km_paise"] = "required for per-km travel"
	}
	if in.Type == "TRAVEL_FIXED_ALLOWANCE" && in.Fixed <= 0 {
		errs["fixed_allowance_paise"] = "required for a fixed allowance"
	}
	if len(errs) > 0 {
		return out, httpx.Validation(errs)
	}
	err = s.tx(ctx, p, "expense head", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		if id == nil {
			if in.Code == "" {
				return httpx.Validation(map[string]string{"code": "is required"})
			}
			out, err = scanExHead(tx.QueryRow(ctx, `INSERT INTO expense_heads (company_id, code, name, expense_type, rate_per_km_paise, fixed_allowance_paise, max_limit_paise, requires_receipt)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING `+exHeadCols, cid, in.Code, in.Name, in.Type, in.RatePerKm, in.Fixed, in.MaxLimit, in.NeedsRcpt))
			if err != nil {
				return err
			}
			return auditLog(ctx, q, cid, "EXPENSE_HEAD_CREATED", "expense_heads", out.ID.String(), nil, out, "")
		}
		prev, err := scanExHead(tx.QueryRow(ctx, `SELECT `+exHeadCols+` FROM expense_heads WHERE id=$1 AND company_id=$2 FOR UPDATE`, *id, cid))
		if err == pgx.ErrNoRows {
			return httpx.NotFound("expense head not found")
		} else if err != nil {
			return err
		}
		active := prev.IsActive
		if in.IsActive != nil {
			active = *in.IsActive
		}
		out, err = scanExHead(tx.QueryRow(ctx, `UPDATE expense_heads SET name=$3, expense_type=$4, rate_per_km_paise=$5, fixed_allowance_paise=$6, max_limit_paise=$7, requires_receipt=$8, is_active=$9
			WHERE id=$1 AND company_id=$2 RETURNING `+exHeadCols, *id, cid, in.Name, in.Type, in.RatePerKm, in.Fixed, in.MaxLimit, in.NeedsRcpt, active))
		if err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "EXPENSE_HEAD_UPDATED", "expense_heads", out.ID.String(), prev, out, "")
	})
	return
}

// ---- program advances ----

type AdvanceView struct {
	ID           uuid.UUID `json:"id"`
	EmployeeID   uuid.UUID `json:"employee_id"`
	EmpCode      string    `json:"emp_code"`
	EmployeeName string    `json:"employee_name"`
	Program      string    `json:"program_name"`
	Purpose      *string   `json:"purpose"`
	Requested    int64     `json:"requested_paise"`
	Approved     int64     `json:"approved_paise"`
	Adjusted     int64     `json:"adjusted_paise"`
	Balance      int64     `json:"balance_paise"`
	Status       string    `json:"status"`
	Mode         *string   `json:"settlement_mode"`
	PaymentRef   *string   `json:"payment_ref"`
	SupNotes     *string   `json:"supervisor_notes"`
	AdminNotes   *string   `json:"admin_notes"`
	CreatedAt    string    `json:"created_at"`
}

const advSelect = `SELECT a.id, a.employee_id, e.emp_code, trim(e.first_name||' '||e.last_name), a.program_name, a.purpose, a.requested_paise, a.approved_paise, a.adjusted_paise, a.balance_paise,
	a.status, a.settlement_mode, a.payment_ref, a.supervisor_notes, a.admin_notes, to_char(a.created_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS"Z"')
	FROM program_advances a JOIN employees e ON e.id=a.employee_id`

func scanAdv(r pgx.Row) (v AdvanceView, err error) {
	err = r.Scan(&v.ID, &v.EmployeeID, &v.EmpCode, &v.EmployeeName, &v.Program, &v.Purpose, &v.Requested, &v.Approved, &v.Adjusted, &v.Balance, &v.Status, &v.Mode, &v.PaymentRef, &v.SupNotes, &v.AdminNotes, &v.CreatedAt)
	return
}

type AdvanceInput struct {
	Program   string `json:"program_name" binding:"required,max=120"`
	Purpose   string `json:"purpose" binding:"max=300"`
	Requested int64  `json:"requested_paise" binding:"required,min=1,max=10000000000"`
}

func (s *Service) RequestAdvance(ctx context.Context, p middleware.Principal, in AdvanceInput) (out AdvanceView, err error) {
	err = s.tx(ctx, p, "program advance", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		me, err := employeeOf(ctx, tx, p)
		if err != nil {
			return err
		}
		e, err := loadEmp(ctx, tx, cid, me)
		if err != nil {
			return err
		}
		status := "PENDING_ADMIN"
		if e.Supervisor != nil {
			status = "PENDING_SUPERVISOR"
		}
		var id uuid.UUID
		if err := tx.QueryRow(ctx, `INSERT INTO program_advances (company_id, employee_id, program_name, purpose, requested_paise, status) VALUES ($1,$2,$3,NULLIF($4,''),$5,$6) RETURNING id`,
			cid, me, in.Program, in.Purpose, in.Requested, status).Scan(&id); err != nil {
			return err
		}
		out, err = scanAdv(tx.QueryRow(ctx, advSelect+` WHERE a.id=$1`, id))
		if err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "PROGRAM_ADVANCE_REQUESTED", "program_advances", id.String(), nil, out, "")
	})
	return
}

func scopeWhere(ctx context.Context, tx pgx.Tx, p middleware.Principal, mode, col string, args *[]any) (string, error) {
	if mode == "admin" {
		return "", nil
	}
	me, err := employeeOf(ctx, tx, p)
	if err != nil {
		return "", err
	}
	*args = append(*args, me)
	if mode == "mine" {
		return ` AND ` + col + `.employee_id=$` + itoa(len(*args)), nil
	}
	return ` AND e.supervisor_id=$` + itoa(len(*args)), nil
}

func (s *Service) ListAdvances(ctx context.Context, p middleware.Principal, mode, status string) (out []AdvanceView, err error) {
	out = []AdvanceView{}
	err = s.tx(ctx, p, "program advance", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		args := []any{cid}
		w, err := scopeWhere(ctx, tx, p, mode, "a", &args)
		if err != nil {
			return err
		}
		if status != "" {
			args = append(args, status)
			w += ` AND a.status=$` + itoa(len(args))
		}
		rows, err := tx.Query(ctx, advSelect+` WHERE a.company_id=$1`+w+` ORDER BY a.created_at DESC LIMIT 500`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			v, err := scanAdv(rows)
			if err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return
}

func lockAdvance(ctx context.Context, tx pgx.Tx, cid, id uuid.UUID) (AdvanceView, error) {
	if _, err := tx.Exec(ctx, `SELECT 1 FROM program_advances WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, cid); err != nil {
		return AdvanceView{}, err
	}
	v, err := scanAdv(tx.QueryRow(ctx, advSelect+` WHERE a.id=$1 AND a.company_id=$2`, id, cid))
	if err == pgx.ErrNoRows {
		err = httpx.NotFound("program advance not found")
	}
	return v, err
}

func (s *Service) SupervisorReviewAdvance(ctx context.Context, p middleware.Principal, id uuid.UUID, in ReviewIn) (out AdvanceView, err error) {
	err = s.tx(ctx, p, "program advance", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		prev, err := lockAdvance(ctx, tx, cid, id)
		if err != nil {
			return err
		}
		if _, sup, err := canSee(ctx, tx, cid, p, prev.EmployeeID); err != nil {
			return err
		} else if !sup {
			return httpx.NotFound("program advance not found")
		}
		if prev.Status != "PENDING_SUPERVISOR" {
			return httpx.Conflict("this request is not waiting for supervisor review")
		}
		if !in.Approve && in.Notes == "" {
			return httpx.Validation(map[string]string{"notes": "required when rejecting"})
		}
		next := "PENDING_ADMIN"
		if !in.Approve {
			next = "REJECTED"
		}
		if _, err := tx.Exec(ctx, `UPDATE program_advances SET status=$3, supervisor_reviewed_by=$4, supervisor_reviewed_at=now(), supervisor_notes=NULLIF($5,'') WHERE id=$1 AND company_id=$2`, id, cid, next, p.UserID, in.Notes); err != nil {
			return err
		}
		out, err = scanAdv(tx.QueryRow(ctx, advSelect+` WHERE a.id=$1`, id))
		if err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "PROGRAM_ADVANCE_SUPERVISOR_REVIEWED", "program_advances", id.String(), prev, out, in.Notes)
	})
	return
}

type AdvanceDecision struct {
	Approve    bool   `json:"approve"`
	Approved   *int64 `json:"approved_paise" binding:"omitempty,min=1,max=10000000000"`
	PaymentRef string `json:"payment_ref" binding:"max=60"`
	Notes      string `json:"notes" binding:"max=300"`
}

// AdminDecideAdvance approves and records the disbursement in one step.
func (s *Service) AdminDecideAdvance(ctx context.Context, p middleware.Principal, id uuid.UUID, in AdvanceDecision) (out AdvanceView, err error) {
	err = s.tx(ctx, p, "program advance", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		prev, err := lockAdvance(ctx, tx, cid, id)
		if err != nil {
			return err
		}
		if prev.Status != "PENDING_ADMIN" && !(prev.Status == "PENDING_SUPERVISOR" && !in.Approve) {
			return httpx.Conflict("this request is not waiting for admin review")
		}
		if !in.Approve && in.Notes == "" {
			return httpx.Validation(map[string]string{"notes": "required when rejecting"})
		}
		amt := prev.Requested
		if in.Approved != nil {
			amt = *in.Approved
		}
		if in.Approve && amt > prev.Requested {
			return httpx.Validation(map[string]string{"approved_paise": "cannot exceed the amount requested"})
		}
		if in.Approve {
			_, err = tx.Exec(ctx, `UPDATE program_advances SET status='DISBURSED', approved_paise=$3, balance_paise=$3, disbursed_at=$4, payment_ref=NULLIF($5,''), admin_reviewed_by=$6, admin_reviewed_at=now(), admin_notes=NULLIF($7,'') WHERE id=$1 AND company_id=$2`,
				id, cid, amt, s.now().Format("2006-01-02"), in.PaymentRef, p.UserID, in.Notes)
		} else {
			_, err = tx.Exec(ctx, `UPDATE program_advances SET status='REJECTED', admin_reviewed_by=$3, admin_reviewed_at=now(), admin_notes=NULLIF($4,'') WHERE id=$1 AND company_id=$2`, id, cid, p.UserID, in.Notes)
		}
		if err != nil {
			return err
		}
		out, err = scanAdv(tx.QueryRow(ctx, advSelect+` WHERE a.id=$1`, id))
		if err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "PROGRAM_ADVANCE_ADMIN_DECIDED", "program_advances", id.String(), prev, out, in.Notes)
	})
	return
}

type SettleInput struct {
	Mode string `json:"mode" binding:"required,oneof=REFUND PAYROLL"`
	Note string `json:"note" binding:"max=200"`
}

// SettleAdvance closes an advance. Whatever is unspent is either returned in cash (REFUND) or
// queued as a recovery that payroll deducts under LOAN_DED (PAYROLL).
func (s *Service) SettleAdvance(ctx context.Context, p middleware.Principal, id uuid.UUID, in SettleInput) (out AdvanceView, err error) {
	err = s.tx(ctx, p, "program advance", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		prev, err := lockAdvance(ctx, tx, cid, id)
		if err != nil {
			return err
		}
		if prev.Status != "DISBURSED" && prev.Status != "PARTIALLY_ADJUSTED" {
			return httpx.Conflict("only a disbursed advance can be settled")
		}
		if prev.Balance > 0 && in.Mode == "PAYROLL" {
			if _, err := tx.Exec(ctx, `INSERT INTO finance_recoveries (company_id, employee_id, source_type, source_id, amount_paise, note) VALUES ($1,$2,'PROGRAM_ADVANCE',$3,$4,NULLIF($5,''))`, cid, prev.EmployeeID, id, prev.Balance, in.Note); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE program_advances SET status='SETTLED', balance_paise=0, settlement_mode=$3, settled_at=now() WHERE id=$1 AND company_id=$2`, id, cid, in.Mode); err != nil {
			return err
		}
		out, err = scanAdv(tx.QueryRow(ctx, advSelect+` WHERE a.id=$1`, id))
		if err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "PROGRAM_ADVANCE_SETTLED", "program_advances", id.String(), prev, map[string]any{"mode": in.Mode, "unspent_paise": prev.Balance}, in.Note)
	})
	return
}

// ---- expense claims ----

type ClaimLine struct {
	ID          uuid.UUID `json:"id"`
	HeadID      uuid.UUID `json:"expense_head_id"`
	HeadCode    string    `json:"head_code"`
	HeadName    string    `json:"head_name"`
	HeadType    string    `json:"expense_type"`
	Date        string    `json:"expense_date"`
	Description *string   `json:"description"`
	DistanceKm  *float64  `json:"distance_km"`
	Claimed     int64     `json:"claimed_paise"`
	Approved    int64     `json:"approved_paise"`
	HasReceipt  bool      `json:"has_receipt"`
	Receipt     *string   `json:"receipt_filename"`
}

type ClaimView struct {
	ID           uuid.UUID   `json:"id"`
	No           int         `json:"claim_no"`
	EmployeeID   uuid.UUID   `json:"employee_id"`
	EmpCode      string      `json:"emp_code"`
	EmployeeName string      `json:"employee_name"`
	Title        string      `json:"title"`
	AdvanceID    *uuid.UUID  `json:"program_advance_id"`
	Program      *string     `json:"program_name"`
	Status       string      `json:"status"`
	Claimed      int64       `json:"total_claimed_paise"`
	Approved     int64       `json:"total_approved_paise"`
	Adjusted     int64       `json:"advance_adjusted_paise"`
	NetPayable   int64       `json:"net_payable_paise"`
	PaymentRef   *string     `json:"payment_ref"`
	SupNotes     *string     `json:"supervisor_notes"`
	AdminNotes   *string     `json:"admin_notes"`
	CreatedAt    string      `json:"created_at"`
	Lines        []ClaimLine `json:"lines,omitempty"`
}

const claimSelect = `SELECT c.id, c.claim_no, c.employee_id, e.emp_code, trim(e.first_name||' '||e.last_name), c.title, c.program_advance_id, pa.program_name, c.status,
	c.total_claimed_paise, c.total_approved_paise, c.advance_adjusted_paise, c.net_payable_paise, c.payment_ref, c.supervisor_notes, c.admin_notes, to_char(c.created_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS"Z"')
	FROM expense_claims c JOIN employees e ON e.id=c.employee_id LEFT JOIN program_advances pa ON pa.id=c.program_advance_id`

func scanClaim(r pgx.Row) (v ClaimView, err error) {
	err = r.Scan(&v.ID, &v.No, &v.EmployeeID, &v.EmpCode, &v.EmployeeName, &v.Title, &v.AdvanceID, &v.Program, &v.Status, &v.Claimed, &v.Approved, &v.Adjusted, &v.NetPayable, &v.PaymentRef, &v.SupNotes, &v.AdminNotes, &v.CreatedAt)
	return
}

func loadClaimLines(ctx context.Context, tx pgx.Tx, claim uuid.UUID) ([]ClaimLine, error) {
	rows, err := tx.Query(ctx, `SELECT l.id, l.expense_head_id, h.code, h.name, h.expense_type, to_char(l.expense_date,'YYYY-MM-DD'), l.description, l.distance_km::float8, l.claimed_paise, l.approved_paise,
		l.receipt_minio_key IS NOT NULL, l.receipt_filename FROM expense_claim_lines l JOIN expense_heads h ON h.id=l.expense_head_id WHERE l.claim_id=$1 ORDER BY l.expense_date, l.created_at, l.id`, claim)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ClaimLine{}
	for rows.Next() {
		var l ClaimLine
		if err := rows.Scan(&l.ID, &l.HeadID, &l.HeadCode, &l.HeadName, &l.HeadType, &l.Date, &l.Description, &l.DistanceKm, &l.Claimed, &l.Approved, &l.HasReceipt, &l.Receipt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

type ClaimLineInput struct {
	HeadID      uuid.UUID `json:"expense_head_id" binding:"required"`
	Date        string    `json:"expense_date" binding:"required"`
	Description string    `json:"description" binding:"max=300"`
	DistanceKm  float64   `json:"distance_km" binding:"min=0,max=5000"`
	AmountPaise int64     `json:"amount_paise" binding:"min=0,max=10000000000"`
}
type ClaimInput struct {
	Title     string           `json:"title" binding:"required,max=120"`
	AdvanceID *uuid.UUID       `json:"program_advance_id"`
	Lines     []ClaimLineInput `json:"lines" binding:"required,min=1,max=50,dive"`
}

// CreateClaim stores a draft. Per-km and fixed-allowance lines are priced here from the head;
// the client's amount is only used for the other types.
func (s *Service) CreateClaim(ctx context.Context, p middleware.Principal, in ClaimInput) (out ClaimView, err error) {
	err = s.tx(ctx, p, "expense claim", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		me, err := employeeOf(ctx, tx, p)
		if err != nil {
			return err
		}
		if in.AdvanceID != nil {
			var st string
			if err := tx.QueryRow(ctx, `SELECT status FROM program_advances WHERE id=$1 AND company_id=$2 AND employee_id=$3`, *in.AdvanceID, cid, me).Scan(&st); err == pgx.ErrNoRows {
				return httpx.Validation(map[string]string{"program_advance_id": "not one of your advances"})
			} else if err != nil {
				return err
			}
			if st != "DISBURSED" && st != "PARTIALLY_ADJUSTED" {
				return httpx.Validation(map[string]string{"program_advance_id": "this advance is not open"})
			}
		}
		type priced struct {
			in      ClaimLineInput
			date    time.Time
			claimed int64
		}
		var lines []priced
		var total int64
		for i, l := range in.Lines {
			key := fmt.Sprintf("lines[%d]", i)
			d, err := time.Parse("2006-01-02", l.Date)
			if err != nil || d.After(s.now().AddDate(0, 0, 1)) {
				return httpx.Validation(map[string]string{key + ".expense_date": "use a past or current date (YYYY-MM-DD)"})
			}
			h, err := scanExHead(tx.QueryRow(ctx, `SELECT `+exHeadCols+` FROM expense_heads WHERE id=$1 AND company_id=$2`, l.HeadID, cid))
			if err == pgx.ErrNoRows || (err == nil && !h.IsActive) {
				return httpx.Validation(map[string]string{key + ".expense_head_id": "choose an active expense type"})
			} else if err != nil {
				return err
			}
			var amt int64
			switch h.Type {
			case "TRAVEL_PER_KM":
				if l.DistanceKm <= 0 {
					return httpx.Validation(map[string]string{key + ".distance_km": "required for per-km travel"})
				}
				amt = (h.RatePerKm*int64(math.Round(l.DistanceKm*100)) + 50) / 100
			case "TRAVEL_FIXED_ALLOWANCE":
				amt = h.Fixed
			default:
				amt = l.AmountPaise
			}
			if amt <= 0 {
				return httpx.Validation(map[string]string{key + ".amount_paise": "enter the amount"})
			}
			if h.MaxLimit > 0 && amt > h.MaxLimit {
				return httpx.Validation(map[string]string{key + ".amount_paise": "exceeds the limit for this expense type"})
			}
			lines = append(lines, priced{l, d, amt})
			total += amt
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "expense_claim_no:"+cid.String()); err != nil {
			return err
		}
		var no int
		if err := tx.QueryRow(ctx, `SELECT COALESCE(max(claim_no),0)+1 FROM expense_claims WHERE company_id=$1`, cid).Scan(&no); err != nil {
			return err
		}
		var id uuid.UUID
		if err := tx.QueryRow(ctx, `INSERT INTO expense_claims (company_id, employee_id, claim_no, title, program_advance_id, status, total_claimed_paise) VALUES ($1,$2,$3,$4,$5,'DRAFT',$6) RETURNING id`,
			cid, me, no, in.Title, in.AdvanceID, total).Scan(&id); err != nil {
			return err
		}
		for _, l := range lines {
			var km any
			if l.in.DistanceKm > 0 {
				km = l.in.DistanceKm
			}
			if _, err := tx.Exec(ctx, `INSERT INTO expense_claim_lines (company_id, claim_id, expense_head_id, expense_date, description, distance_km, claimed_paise) VALUES ($1,$2,$3,$4,NULLIF($5,''),$6,$7)`,
				cid, id, l.in.HeadID, l.date, l.in.Description, km, l.claimed); err != nil {
				return err
			}
		}
		out, err = scanClaim(tx.QueryRow(ctx, claimSelect+` WHERE c.id=$1`, id))
		if err != nil {
			return err
		}
		out.Lines, err = loadClaimLines(ctx, tx, id)
		if err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "EXPENSE_CLAIM_CREATED", "expense_claims", id.String(), nil, out, "")
	})
	return
}

func (s *Service) ListClaims(ctx context.Context, p middleware.Principal, mode, status string) (out []ClaimView, err error) {
	out = []ClaimView{}
	err = s.tx(ctx, p, "expense claim", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		args := []any{cid}
		w, err := scopeWhere(ctx, tx, p, mode, "c", &args)
		if err != nil {
			return err
		}
		if status != "" {
			args = append(args, status)
			w += ` AND c.status=$` + itoa(len(args))
		}
		if mode != "mine" {
			w += ` AND c.status <> 'DRAFT'`
		}
		rows, err := tx.Query(ctx, claimSelect+` WHERE c.company_id=$1`+w+` ORDER BY c.created_at DESC LIMIT 500`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			v, err := scanClaim(rows)
			if err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return
}

func (s *Service) GetClaim(ctx context.Context, p middleware.Principal, id uuid.UUID) (out ClaimView, err error) {
	err = s.tx(ctx, p, "expense claim", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		out, err = scanClaim(tx.QueryRow(ctx, claimSelect+` WHERE c.id=$1 AND c.company_id=$2`, id, cid))
		if err == pgx.ErrNoRows {
			return httpx.NotFound("claim not found")
		} else if err != nil {
			return err
		}
		ok, _, err := canSee(ctx, tx, cid, p, out.EmployeeID)
		if err != nil {
			return err
		}
		if !ok {
			return httpx.NotFound("claim not found")
		}
		out.Lines, err = loadClaimLines(ctx, tx, id)
		return err
	})
	return
}

func lockClaim(ctx context.Context, tx pgx.Tx, cid, id uuid.UUID) (ClaimView, error) {
	if _, err := tx.Exec(ctx, `SELECT 1 FROM expense_claims WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, cid); err != nil {
		return ClaimView{}, err
	}
	v, err := scanClaim(tx.QueryRow(ctx, claimSelect+` WHERE c.id=$1 AND c.company_id=$2`, id, cid))
	if err == pgx.ErrNoRows {
		err = httpx.NotFound("claim not found")
	}
	return v, err
}

var receiptTypes = map[string]string{".pdf": "application/pdf", ".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg"}

// UploadReceipt stores a receipt in object storage against one line of the caller's draft claim.
func (s *Service) UploadReceipt(ctx context.Context, p middleware.Principal, claim, line uuid.UUID, filename string, r io.Reader, size int64) (out ClaimLine, err error) {
	ext := strings.ToLower(path.Ext(filename))
	want, ok := receiptTypes[ext]
	if !ok {
		return out, httpx.BadRequest("only PDF, PNG or JPG receipts are accepted")
	}
	if size <= 0 || size > 5<<20 {
		return out, httpx.BadRequest("receipt must be under 5 MB")
	}
	// Trust the bytes, not the file name: sniff the first 512 bytes and require them to match the extension.
	br := bufio.NewReader(r)
	head, _ := br.Peek(512)
	ct := http.DetectContentType(head)
	if ct != want {
		return out, httpx.BadRequest("the file content does not match a PDF, PNG or JPG receipt")
	}
	r = br
	if s.Store == nil {
		return out, httpx.Conflict("file storage is not configured")
	}
	err = s.tx(ctx, p, "expense claim", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		c, err := lockClaim(ctx, tx, cid, claim)
		if err != nil {
			return err
		}
		me, err := employeeOf(ctx, tx, p)
		if err != nil {
			return err
		}
		if c.EmployeeID != me {
			return httpx.NotFound("claim not found")
		}
		if c.Status != "DRAFT" {
			return httpx.Conflict("receipts can only be added to a draft claim")
		}
		key := fmt.Sprintf("expenses/%s/%s/%s%s", cid, claim, line, ext)
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT true FROM expense_claim_lines WHERE id=$1 AND claim_id=$2`, line, claim).Scan(&exists); err == pgx.ErrNoRows {
			return httpx.NotFound("claim line not found")
		} else if err != nil {
			return err
		}
		if err := s.Store.Put(ctx, key, r, size, ct); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE expense_claim_lines SET receipt_minio_key=$3, receipt_filename=$4 WHERE id=$1 AND claim_id=$2`, line, claim, key, path.Base(filename)); err != nil {
			return err
		}
		ls, err := loadClaimLines(ctx, tx, claim)
		if err != nil {
			return err
		}
		for _, l := range ls {
			if l.ID == line {
				out = l
			}
		}
		return auditLog(ctx, q, cid, "EXPENSE_RECEIPT_UPLOADED", "expense_claims", claim.String(), nil, map[string]any{"line_id": line, "file": path.Base(filename)}, "")
	})
	return
}

type ReceiptLink struct {
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expires_at"`
	Filename  string    `json:"filename"`
}

// ReceiptURL returns a short-lived download link for a line's receipt to the owner, their supervisor or an admin.
func (s *Service) ReceiptURL(ctx context.Context, p middleware.Principal, line uuid.UUID) (out ReceiptLink, err error) {
	err = s.tx(ctx, p, "expense claim", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		var key, name *string
		var emp uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT l.receipt_minio_key, l.receipt_filename, c.employee_id FROM expense_claim_lines l JOIN expense_claims c ON c.id=l.claim_id WHERE l.id=$1 AND l.company_id=$2`, line, cid).Scan(&key, &name, &emp); err == pgx.ErrNoRows {
			return httpx.NotFound("receipt not found")
		} else if err != nil {
			return err
		}
		if ok, _, err := canSee(ctx, tx, cid, p, emp); err != nil {
			return err
		} else if !ok || key == nil {
			return httpx.NotFound("receipt not found")
		}
		out.URL, out.ExpiresAt, err = s.Store.PresignGet(ctx, *key, *name)
		out.Filename = *name
		return err
	})
	return
}

// SubmitClaim sends a draft for approval after checking that every line that needs a receipt has one.
func (s *Service) SubmitClaim(ctx context.Context, p middleware.Principal, id uuid.UUID) (out ClaimView, err error) {
	err = s.tx(ctx, p, "expense claim", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		c, err := lockClaim(ctx, tx, cid, id)
		if err != nil {
			return err
		}
		me, err := employeeOf(ctx, tx, p)
		if err != nil {
			return err
		}
		if c.EmployeeID != me {
			return httpx.NotFound("claim not found")
		}
		if c.Status != "DRAFT" {
			return httpx.Conflict("this claim has already been submitted")
		}
		var missing int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM expense_claim_lines l JOIN expense_heads h ON h.id=l.expense_head_id WHERE l.claim_id=$1 AND h.requires_receipt AND l.receipt_minio_key IS NULL`, id).Scan(&missing); err != nil {
			return err
		}
		if missing > 0 {
			return httpx.Validation(map[string]string{"lines": fmt.Sprintf("%d line(s) need a receipt", missing)})
		}
		e, err := loadEmp(ctx, tx, cid, me)
		if err != nil {
			return err
		}
		next := "PENDING_ADMIN"
		if e.Supervisor != nil {
			next = "PENDING_SUPERVISOR"
		}
		if _, err := tx.Exec(ctx, `UPDATE expense_claims SET status=$3, submitted_at=now() WHERE id=$1 AND company_id=$2`, id, cid, next); err != nil {
			return err
		}
		out, err = scanClaim(tx.QueryRow(ctx, claimSelect+` WHERE c.id=$1`, id))
		if err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "EXPENSE_CLAIM_SUBMITTED", "expense_claims", id.String(), map[string]any{"status": "DRAFT"}, map[string]any{"status": next}, "")
	})
	return
}

type LineApproval struct {
	ID       uuid.UUID `json:"id" binding:"required"`
	Approved int64     `json:"approved_paise" binding:"min=0,max=10000000000"`
}
type ClaimReview struct {
	Approve bool           `json:"approve"`
	Notes   string         `json:"notes" binding:"max=300"`
	Lines   []LineApproval `json:"lines" binding:"dive"`
}

// setApprovals writes per-line approved amounts (never above the claim) and returns the total;
// lines not mentioned keep their current approved amount, or the claimed amount if none was set.
func setApprovals(ctx context.Context, tx pgx.Tx, claim uuid.UUID, ls []LineApproval) (int64, error) {
	ids := make([]uuid.UUID, 0, len(ls))
	for _, l := range ls {
		ct, err := tx.Exec(ctx, `UPDATE expense_claim_lines SET approved_paise=$3 WHERE id=$1 AND claim_id=$2 AND claimed_paise >= $3`, l.ID, claim, l.Approved)
		if err != nil {
			return 0, err
		}
		if ct.RowsAffected() == 0 {
			return 0, httpx.Validation(map[string]string{"lines": "approved amount is above the claimed amount, or the line is not part of this claim"})
		}
		ids = append(ids, l.ID)
	}
	if _, err := tx.Exec(ctx, `UPDATE expense_claim_lines SET approved_paise=claimed_paise WHERE claim_id=$1 AND approved_paise=0 AND id <> ALL($2::uuid[])`, claim, ids); err != nil {
		return 0, err
	}
	var total int64
	err := tx.QueryRow(ctx, `SELECT COALESCE(sum(approved_paise),0) FROM expense_claim_lines WHERE claim_id=$1`, claim).Scan(&total)
	return total, err
}

func (s *Service) SupervisorReviewClaim(ctx context.Context, p middleware.Principal, id uuid.UUID, in ClaimReview) (out ClaimView, err error) {
	err = s.tx(ctx, p, "expense claim", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		prev, err := lockClaim(ctx, tx, cid, id)
		if err != nil {
			return err
		}
		if _, sup, err := canSee(ctx, tx, cid, p, prev.EmployeeID); err != nil {
			return err
		} else if !sup {
			return httpx.NotFound("claim not found")
		}
		if prev.Status != "PENDING_SUPERVISOR" {
			return httpx.Conflict("this claim is not waiting for supervisor review")
		}
		if !in.Approve && in.Notes == "" {
			return httpx.Validation(map[string]string{"notes": "required when rejecting"})
		}
		next := "PENDING_ADMIN"
		var total int64
		if in.Approve {
			if total, err = setApprovals(ctx, tx, id, in.Lines); err != nil {
				return err
			}
			if total == 0 {
				return httpx.Validation(map[string]string{"lines": "approve at least one amount, or reject the claim"})
			}
		} else {
			next = "REJECTED"
		}
		if _, err := tx.Exec(ctx, `UPDATE expense_claims SET status=$3, total_approved_paise=$4, supervisor_reviewed_by=$5, supervisor_reviewed_at=now(), supervisor_notes=NULLIF($6,'') WHERE id=$1 AND company_id=$2`, id, cid, next, total, p.UserID, in.Notes); err != nil {
			return err
		}
		out, err = scanClaim(tx.QueryRow(ctx, claimSelect+` WHERE c.id=$1`, id))
		if err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "EXPENSE_CLAIM_SUPERVISOR_REVIEWED", "expense_claims", id.String(), prev, out, in.Notes)
	})
	return
}

// AdminDecideClaim gives the final approval. With a linked program advance the approved total is
// first set against the advance balance; only the rest is payable to the employee.
func (s *Service) AdminDecideClaim(ctx context.Context, p middleware.Principal, id uuid.UUID, in ClaimReview) (out ClaimView, err error) {
	err = s.tx(ctx, p, "expense claim", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		prev, err := lockClaim(ctx, tx, cid, id)
		if err != nil {
			return err
		}
		if prev.Status != "PENDING_ADMIN" && !(prev.Status == "PENDING_SUPERVISOR" && !in.Approve) {
			return httpx.Conflict("this claim is not waiting for admin review")
		}
		if !in.Approve && in.Notes == "" {
			return httpx.Validation(map[string]string{"notes": "required when rejecting"})
		}
		if !in.Approve {
			if _, err := tx.Exec(ctx, `UPDATE expense_claims SET status='REJECTED', total_approved_paise=0, admin_reviewed_by=$3, admin_reviewed_at=now(), admin_notes=NULLIF($4,'') WHERE id=$1 AND company_id=$2`, id, cid, p.UserID, in.Notes); err != nil {
				return err
			}
		} else {
			total, err := setApprovals(ctx, tx, id, in.Lines)
			if err != nil {
				return err
			}
			if total == 0 {
				return httpx.Validation(map[string]string{"lines": "approve at least one amount, or reject the claim"})
			}
			var adj int64
			if prev.AdvanceID != nil {
				a, err := lockAdvance(ctx, tx, cid, *prev.AdvanceID)
				if err != nil {
					return err
				}
				adj = total
				if adj > a.Balance {
					adj = a.Balance
				}
				bal, st := a.Balance-adj, "PARTIALLY_ADJUSTED"
				if bal == 0 {
					st = "SETTLED"
				}
				if _, err := tx.Exec(ctx, `UPDATE program_advances SET adjusted_paise = adjusted_paise + $3, balance_paise=$4, status=$5, settled_at = CASE WHEN $5='SETTLED' THEN now() ELSE settled_at END WHERE id=$1 AND company_id=$2`, a.ID, cid, adj, bal, st); err != nil {
					return err
				}
			}
			net, st := total-adj, "APPROVED"
			if net == 0 {
				st = "SETTLED"
			}
			if _, err := tx.Exec(ctx, `UPDATE expense_claims SET status=$3, total_approved_paise=$4, advance_adjusted_paise=$5, net_payable_paise=$6, admin_reviewed_by=$7, admin_reviewed_at=now(), admin_notes=NULLIF($8,'') WHERE id=$1 AND company_id=$2`,
				id, cid, st, total, adj, net, p.UserID, in.Notes); err != nil {
				return err
			}
		}
		out, err = scanClaim(tx.QueryRow(ctx, claimSelect+` WHERE c.id=$1`, id))
		if err != nil {
			return err
		}
		out.Lines, err = loadClaimLines(ctx, tx, id)
		if err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "EXPENSE_CLAIM_ADMIN_DECIDED", "expense_claims", id.String(), prev, out, in.Notes)
	})
	return
}

type ReimburseInput struct {
	PaymentRef string `json:"payment_ref" binding:"required,max=60"`
}

func (s *Service) MarkReimbursed(ctx context.Context, p middleware.Principal, id uuid.UUID, in ReimburseInput) (out ClaimView, err error) {
	err = s.tx(ctx, p, "expense claim", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		prev, err := lockClaim(ctx, tx, cid, id)
		if err != nil {
			return err
		}
		if prev.Status != "APPROVED" {
			return httpx.Conflict("only an approved claim with an amount payable can be marked reimbursed")
		}
		if _, err := tx.Exec(ctx, `UPDATE expense_claims SET status='REIMBURSED', payment_ref=$3, reimbursed_at=now() WHERE id=$1 AND company_id=$2`, id, cid, in.PaymentRef); err != nil {
			return err
		}
		out, err = scanClaim(tx.QueryRow(ctx, claimSelect+` WHERE c.id=$1`, id))
		if err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "EXPENSE_CLAIM_REIMBURSED", "expense_claims", id.String(), prev, out, "")
	})
	return
}
