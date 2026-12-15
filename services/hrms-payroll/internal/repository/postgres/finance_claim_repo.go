package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/finance"
)

const exHeadCols = `id, code, name, expense_type, rate_per_km_paise, fixed_allowance_paise, max_limit_paise, requires_receipt, is_active`

func scanExHead(r pgx.Row) (h finance.ExpenseHead, err error) {
	err = r.Scan(&h.ID, &h.Code, &h.Name, &h.Type, &h.RatePerKm, &h.Fixed, &h.MaxLimit, &h.NeedsRcpt, &h.IsActive)
	return
}

func (t *financeTx) ExpenseHeads(ctx context.Context) ([]finance.ExpenseHead, error) {
	rows, err := t.tx.Query(ctx, `SELECT `+exHeadCols+` FROM expense_heads WHERE company_id=$1 ORDER BY code`, t.cid)
	return collect(rows, err, scanExHead)
}

func (t *financeTx) ExpenseHead(ctx context.Context, id uuid.UUID) (finance.ExpenseHead, error) {
	h, err := scanExHead(t.tx.QueryRow(ctx, `SELECT `+exHeadCols+` FROM expense_heads WHERE id=$1 AND company_id=$2`, id, t.cid))
	return h, nr(err)
}

func (t *financeTx) ExpenseHeadForUpdate(ctx context.Context, id uuid.UUID) (finance.ExpenseHead, error) {
	h, err := scanExHead(t.tx.QueryRow(ctx, `SELECT `+exHeadCols+` FROM expense_heads WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, t.cid))
	return h, nr(err)
}

func (t *financeTx) InsertExpenseHead(ctx context.Context, in finance.ExpenseHeadInput) (finance.ExpenseHead, error) {
	return scanExHead(t.tx.QueryRow(ctx, `INSERT INTO expense_heads (company_id, code, name, expense_type, rate_per_km_paise, fixed_allowance_paise, max_limit_paise, requires_receipt)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING `+exHeadCols, t.cid, in.Code, in.Name, in.Type, in.RatePerKm, in.Fixed, in.MaxLimit, in.NeedsRcpt))
}

func (t *financeTx) UpdateExpenseHead(ctx context.Context, id uuid.UUID, in finance.ExpenseHeadInput, active bool) (finance.ExpenseHead, error) {
	return scanExHead(t.tx.QueryRow(ctx, `UPDATE expense_heads SET name=$3, expense_type=$4, rate_per_km_paise=$5, fixed_allowance_paise=$6, max_limit_paise=$7, requires_receipt=$8, is_active=$9
		WHERE id=$1 AND company_id=$2 RETURNING `+exHeadCols, id, t.cid, in.Name, in.Type, in.RatePerKm, in.Fixed, in.MaxLimit, in.NeedsRcpt, active))
}

// ---------------------------------------------------------------------------
// Claims
// ---------------------------------------------------------------------------

const claimSelect = `SELECT c.id, c.claim_no, c.employee_id, e.emp_code, trim(e.first_name||' '||e.last_name), pr.code, c.title, c.program_advance_id, pa.program_name, c.status,
	c.total_claimed_paise, c.total_approved_paise, c.advance_adjusted_paise, c.net_payable_paise, c.payment_ref, c.supervisor_notes, c.admin_notes, to_char(c.created_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS"Z"')
	FROM expense_claims c JOIN employees e ON e.id=c.employee_id LEFT JOIN projects pr ON pr.id=e.project_id LEFT JOIN program_advances pa ON pa.id=c.program_advance_id`

func scanClaim(r pgx.Row) (v finance.ClaimView, err error) {
	err = r.Scan(&v.ID, &v.No, &v.EmployeeID, &v.EmpCode, &v.EmployeeName, &v.ProjectCode, &v.Title, &v.AdvanceID, &v.Program, &v.Status, &v.Claimed, &v.Approved, &v.Adjusted, &v.NetPayable, &v.PaymentRef, &v.SupNotes, &v.AdminNotes, &v.CreatedAt)
	return
}

func (t *financeTx) NextClaimNo(ctx context.Context) (no int, err error) {
	if _, err = t.tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "expense_claim_no:"+t.cid.String()); err != nil {
		return 0, err
	}
	err = t.tx.QueryRow(ctx, `SELECT COALESCE(max(claim_no),0)+1 FROM expense_claims WHERE company_id=$1`, t.cid).Scan(&no)
	return
}

func (t *financeTx) InsertClaim(ctx context.Context, emp uuid.UUID, no int, title string, advance *uuid.UUID, total int64) (id uuid.UUID, err error) {
	err = t.tx.QueryRow(ctx, `INSERT INTO expense_claims (company_id, employee_id, claim_no, title, program_advance_id, status, total_claimed_paise) VALUES ($1,$2,$3,$4,$5,'DRAFT',$6) RETURNING id`,
		t.cid, emp, no, title, advance, total).Scan(&id)
	return
}

func (t *financeTx) InsertClaimLine(ctx context.Context, claim, head uuid.UUID, date time.Time, description string, km *float64, claimed int64) error {
	var dist any
	if km != nil {
		dist = *km
	}
	_, err := t.tx.Exec(ctx, `INSERT INTO expense_claim_lines (company_id, claim_id, expense_head_id, expense_date, description, distance_km, claimed_paise) VALUES ($1,$2,$3,$4,NULLIF($5,''),$6,$7)`,
		t.cid, claim, head, date, description, dist, claimed)
	return err
}

func (t *financeTx) Claim(ctx context.Context, id uuid.UUID) (finance.ClaimView, error) {
	v, err := scanClaim(t.tx.QueryRow(ctx, claimSelect+` WHERE c.id=$1 AND c.company_id=$2`, id, t.cid))
	return v, nr(err)
}

func (t *financeTx) ClaimForUpdate(ctx context.Context, id uuid.UUID) (finance.ClaimView, error) {
	if _, err := t.tx.Exec(ctx, `SELECT 1 FROM expense_claims WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, t.cid); err != nil {
		return finance.ClaimView{}, err
	}
	return t.Claim(ctx, id)
}

func (t *financeTx) Claims(ctx context.Context, sc finance.Scope, status string, includeDrafts bool) ([]finance.ClaimView, error) {
	args := []any{t.cid}
	w := ""
	if sc.Mode != "admin" {
		args = append(args, sc.Me)
		if sc.Mode == "mine" {
			w = ` AND c.employee_id=$2`
		} else {
			w = ` AND e.supervisor_id=$2`
		}
	}
	if sc.Project != nil {
		args = append(args, *sc.Project)
		w += ` AND e.project_id=$` + itoa(len(args))
	}
	if status != "" {
		args = append(args, status)
		w += ` AND c.status=$` + itoa(len(args))
	}
	if !includeDrafts {
		w += ` AND c.status <> 'DRAFT'`
	}
	rows, err := t.tx.Query(ctx, claimSelect+` WHERE c.company_id=$1`+w+` ORDER BY c.created_at DESC LIMIT 500`, args...)
	return collect(rows, err, scanClaim)
}

func (t *financeTx) ClaimLines(ctx context.Context, claim uuid.UUID) ([]finance.ClaimLine, error) {
	rows, err := t.tx.Query(ctx, `SELECT l.id, l.expense_head_id, h.code, h.name, h.expense_type, to_char(l.expense_date,'YYYY-MM-DD'), l.description, l.distance_km::float8, l.claimed_paise, l.approved_paise,
		l.receipt_minio_key IS NOT NULL, l.receipt_filename FROM expense_claim_lines l JOIN expense_heads h ON h.id=l.expense_head_id WHERE l.claim_id=$1 ORDER BY l.expense_date, l.created_at, l.id`, claim)
	return collect(rows, err, func(r pgx.Row) (l finance.ClaimLine, err error) {
		err = r.Scan(&l.ID, &l.HeadID, &l.HeadCode, &l.HeadName, &l.HeadType, &l.Date, &l.Description, &l.DistanceKm, &l.Claimed, &l.Approved, &l.HasReceipt, &l.Receipt)
		return
	})
}

func (t *financeTx) LineExists(ctx context.Context, claim, line uuid.UUID) (bool, error) {
	var ok bool
	err := t.tx.QueryRow(ctx, `SELECT true FROM expense_claim_lines WHERE id=$1 AND claim_id=$2`, line, claim).Scan(&ok)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return ok, err
}

func (t *financeTx) SetReceipt(ctx context.Context, claim, line uuid.UUID, key, filename string) error {
	_, err := t.tx.Exec(ctx, `UPDATE expense_claim_lines SET receipt_minio_key=$3, receipt_filename=$4 WHERE id=$1 AND claim_id=$2`, line, claim, key, filename)
	return err
}

func (t *financeTx) ReceiptOf(ctx context.Context, line uuid.UUID) (r finance.ReceiptRef, err error) {
	err = t.tx.QueryRow(ctx, `SELECT l.receipt_minio_key, l.receipt_filename, c.employee_id FROM expense_claim_lines l JOIN expense_claims c ON c.id=l.claim_id WHERE l.id=$1 AND l.company_id=$2`, line, t.cid).Scan(&r.Key, &r.Name, &r.Employee)
	return r, nr(err)
}

func (t *financeTx) MissingReceipts(ctx context.Context, claim uuid.UUID) (n int, err error) {
	err = t.tx.QueryRow(ctx, `SELECT count(*) FROM expense_claim_lines l JOIN expense_heads h ON h.id=l.expense_head_id WHERE l.claim_id=$1 AND h.requires_receipt AND l.receipt_minio_key IS NULL`, claim).Scan(&n)
	return
}

func (t *financeTx) SubmitClaimRow(ctx context.Context, id uuid.UUID, next string) error {
	_, err := t.tx.Exec(ctx, `UPDATE expense_claims SET status=$3, submitted_at=now() WHERE id=$1 AND company_id=$2`, id, t.cid, next)
	return err
}

func (t *financeTx) ApproveLine(ctx context.Context, claim, line uuid.UUID, approved int64) (bool, error) {
	ct, err := t.tx.Exec(ctx, `UPDATE expense_claim_lines SET approved_paise=$3 WHERE id=$1 AND claim_id=$2 AND claimed_paise >= $3`, line, claim, approved)
	return ct.RowsAffected() > 0, err
}

func (t *financeTx) DefaultApprovals(ctx context.Context, claim uuid.UUID, except []uuid.UUID) error {
	_, err := t.tx.Exec(ctx, `UPDATE expense_claim_lines SET approved_paise=claimed_paise WHERE claim_id=$1 AND approved_paise=0 AND id <> ALL($2::uuid[])`, claim, except)
	return err
}

func (t *financeTx) ApprovedTotal(ctx context.Context, claim uuid.UUID) (total int64, err error) {
	err = t.tx.QueryRow(ctx, `SELECT COALESCE(sum(approved_paise),0) FROM expense_claim_lines WHERE claim_id=$1`, claim).Scan(&total)
	return
}

func (t *financeTx) SetClaimSupervisorReview(ctx context.Context, id uuid.UUID, next string, total int64, by uuid.UUID, notes string) error {
	_, err := t.tx.Exec(ctx, `UPDATE expense_claims SET status=$3, total_approved_paise=$4, supervisor_reviewed_by=$5, supervisor_reviewed_at=now(), supervisor_notes=NULLIF($6,'') WHERE id=$1 AND company_id=$2`, id, t.cid, next, total, by, notes)
	return err
}

func (t *financeTx) RejectClaim(ctx context.Context, id, by uuid.UUID, notes string) error {
	_, err := t.tx.Exec(ctx, `UPDATE expense_claims SET status='REJECTED', total_approved_paise=0, admin_reviewed_by=$3, admin_reviewed_at=now(), admin_notes=NULLIF($4,'') WHERE id=$1 AND company_id=$2`, id, t.cid, by, notes)
	return err
}

func (t *financeTx) ApproveClaim(ctx context.Context, id uuid.UUID, status string, total, adjusted, net int64, by uuid.UUID, notes string) error {
	_, err := t.tx.Exec(ctx, `UPDATE expense_claims SET status=$3, total_approved_paise=$4, advance_adjusted_paise=$5, net_payable_paise=$6, admin_reviewed_by=$7, admin_reviewed_at=now(), admin_notes=NULLIF($8,'') WHERE id=$1 AND company_id=$2`,
		id, t.cid, status, total, adjusted, net, by, notes)
	return err
}

func (t *financeTx) MarkClaimReimbursed(ctx context.Context, id uuid.UUID, ref string) error {
	_, err := t.tx.Exec(ctx, `UPDATE expense_claims SET status='REIMBURSED', payment_ref=$3, reimbursed_at=now() WHERE id=$1 AND company_id=$2`, id, t.cid, ref)
	return err
}
