package inventory

import (
	"context"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

func addRecovery(ctx context.Context, tx pgx.Tx, q *db.Queries, cid, emp uuid.UUID, source string, sourceID uuid.UUID, amount int64, note string) error {
	var id uuid.UUID
	if err := tx.QueryRow(ctx, `INSERT INTO inv_salary_recoveries (company_id, employee_id, source_type, source_id, amount_paise, note) VALUES ($1,$2,$3,$4,$5,NULLIF($6,'')) RETURNING id`,
		cid, emp, source, sourceID, amount, note).Scan(&id); err != nil {
		return err
	}
	return auditLog(ctx, q, cid, "inventory.recovery.create", "inv_salary_recoveries", id.String(), nil, map[string]any{"employee_id": emp, "source": source, "amount_paise": amount}, "")
}

// ---- delivery confirmation ----

func (s *Service) Confirm(ctx context.Context, p middleware.Principal, id uuid.UUID) (out AllocationView, err error) {
	err = s.tx(ctx, p, "allocation", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		emp, err := employeeOf(ctx, tx, p)
		if err != nil {
			return err
		}
		ct, err := tx.Exec(ctx, `UPDATE inv_allocations SET confirmed_at=COALESCE(confirmed_at, now()), confirmed_by=COALESCE(confirmed_by, $3) WHERE id=$1 AND company_id=$2 AND employee_id=$4`, id, cid, p.UserID, emp)
		if err != nil {
			return err
		}
		if ct.RowsAffected() == 0 {
			return httpx.NotFound("allocation not found")
		}
		if out, err = scanAlloc(tx.QueryRow(ctx, allocSelect+` WHERE a.id=$1`, id)); err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "inventory.allocation.confirm", "inv_allocations", id.String(), nil, out, "")
	})
	return
}

// ---- replacement requests ----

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

const reqSelect = `SELECT r.id, r.employee_id, e.emp_code, trim(e.first_name||' '||e.last_name), r.allocation_id, r.item_id, i.code, i.name, r.qty, r.requested_size, r.reason, r.employee_note,
	r.is_chargeable, r.charge_amount_paise, r.status, to_char(r.reviewed_at,'YYYY-MM-DD"T"HH24:MI:SS"Z"'), r.review_notes, to_char(r.created_at,'YYYY-MM-DD"T"HH24:MI:SS"Z"')
	FROM inv_replacement_requests r JOIN employees e ON e.id=r.employee_id JOIN inv_items i ON i.id=r.item_id`

func scanReq(r pgx.Row) (v RequestView, err error) {
	err = r.Scan(&v.ID, &v.EmployeeID, &v.EmpCode, &v.EmployeeName, &v.AllocationID, &v.ItemID, &v.ItemCode, &v.Item, &v.Qty, &v.RequestedSize, &v.Reason, &v.EmployeeNote,
		&v.IsChargeable, &v.ChargePaise, &v.Status, &v.ReviewedAt, &v.ReviewNotes, &v.CreatedAt)
	return
}

type RequestInput struct {
	AllocationID  uuid.UUID `json:"allocation_id" binding:"required"`
	Qty           int       `json:"qty" binding:"omitempty,min=1,max=100"`
	Reason        string    `json:"reason" binding:"required,oneof=WORN_OUT DAMAGED LOST SIZE_CHANGE"`
	RequestedSize string    `json:"requested_size"`
	Note          string    `json:"note" binding:"max=300"`
}

func (s *Service) CreateRequest(ctx context.Context, p middleware.Principal, in RequestInput) (out RequestView, err error) {
	if in.Qty == 0 {
		in.Qty = 1
	}
	err = s.tx(ctx, p, "replacement request", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		emp, err := employeeOf(ctx, tx, p)
		if err != nil {
			return err
		}
		var itemID uuid.UUID
		var size string
		var qty, ret int
		if err := tx.QueryRow(ctx, `SELECT item_id, size, qty, returned_qty FROM inv_allocations WHERE id=$1 AND company_id=$2 AND employee_id=$3`, in.AllocationID, cid, emp).Scan(&itemID, &size, &qty, &ret); err != nil {
			return err
		}
		if qty-ret <= 0 {
			return httpx.Conflict("this uniform has already been returned")
		}
		if in.Qty > qty-ret {
			return httpx.Validation(map[string]string{"qty": "you only hold " + itoa(qty-ret) + " of this item"})
		}
		want := in.RequestedSize
		if want == "" {
			want = size
		}
		want, err = checkItemSize(ctx, tx, cid, itemID, want)
		if err != nil {
			return err
		}
		var open int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM inv_replacement_requests WHERE company_id=$1 AND allocation_id=$2 AND status IN ('PENDING','APPROVED')`, cid, in.AllocationID).Scan(&open); err != nil {
			return err
		}
		if open > 0 {
			return httpx.Conflict("a request for this uniform is already open")
		}
		chargeable := in.Reason == "DAMAGED" || in.Reason == "LOST"
		var id uuid.UUID
		if err := tx.QueryRow(ctx, `INSERT INTO inv_replacement_requests (company_id, employee_id, allocation_id, item_id, qty, requested_size, reason, employee_note, is_chargeable)
			VALUES ($1,$2,$3,$4,$5,$6,$7,NULLIF($8,''),$9) RETURNING id`, cid, emp, in.AllocationID, itemID, in.Qty, want, in.Reason, in.Note, chargeable).Scan(&id); err != nil {
			return err
		}
		if out, err = scanReq(tx.QueryRow(ctx, reqSelect+` WHERE r.id=$1`, id)); err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "inventory.request.create", "inv_replacement_requests", id.String(), nil, out, "")
	})
	return
}

func itoa(n int) string { return strconv.Itoa(n) }

func (s *Service) ListRequests(ctx context.Context, p middleware.Principal, status string, mine bool) (out []RequestView, err error) {
	out = []RequestView{}
	err = s.tx(ctx, p, "replacement request", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		var emp *uuid.UUID
		if mine {
			id, err := employeeOf(ctx, tx, p)
			if err != nil {
				return err
			}
			emp = &id
		}
		rows, err := tx.Query(ctx, reqSelect+` WHERE r.company_id=$1 AND ($2='' OR r.status=$2) AND ($3::uuid IS NULL OR r.employee_id=$3) ORDER BY r.created_at DESC LIMIT 500`, cid, status, emp)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			v, err := scanReq(rows)
			if err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return
}

type ReviewInput struct {
	IsChargeable      *bool      `json:"is_chargeable"`
	ChargeAmountPaise *int64     `json:"charge_amount_paise" binding:"omitempty,min=0,max=10000000000"`
	IssueReplacement  bool       `json:"issue_replacement"`
	StoreID           *uuid.UUID `json:"store_id"`
	ReviewNotes       string     `json:"review_notes" binding:"max=300"`
}

func (s *Service) Review(ctx context.Context, p middleware.Principal, id uuid.UUID, approve bool, in ReviewInput) (out RequestView, err error) {
	if !approve && strings.TrimSpace(in.ReviewNotes) == "" {
		return out, httpx.Validation(map[string]string{"review_notes": "give a reason for rejecting"})
	}
	err = s.tx(ctx, p, "replacement request", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		cur, err := scanReq(tx.QueryRow(ctx, reqSelect+` WHERE r.id=$1 AND r.company_id=$2 FOR UPDATE OF r`, id, cid))
		if err != nil {
			return err
		}
		if cur.Status != "PENDING" {
			return httpx.Conflict("this request has already been " + strings.ToLower(cur.Status))
		}
		if !approve {
			if _, err := tx.Exec(ctx, `UPDATE inv_replacement_requests SET status='REJECTED', reviewed_by=$3, reviewed_at=now(), review_notes=$4 WHERE id=$1 AND company_id=$2`, id, cid, p.UserID, in.ReviewNotes); err != nil {
				return err
			}
		} else {
			chargeable := cur.IsChargeable
			if in.IsChargeable != nil {
				chargeable = *in.IsChargeable
			}
			var charge int64
			if chargeable {
				if in.ChargeAmountPaise != nil {
					charge = *in.ChargeAmountPaise
				} else {
					var cost int64
					if err := tx.QueryRow(ctx, `SELECT unit_cost_paise FROM inv_items WHERE id=$1 AND company_id=$2`, cur.ItemID, cid).Scan(&cost); err != nil {
						return err
					}
					charge = cost * int64(cur.Qty)
				}
				if charge <= 0 {
					return httpx.Validation(map[string]string{"charge_amount_paise": "the item has no cost; enter the amount to charge"})
				}
			}
			status := "APPROVED"
			if in.IssueReplacement {
				if in.StoreID == nil {
					return httpx.Validation(map[string]string{"store_id": "choose the store to issue from"})
				}
				if _, err := s.issueIn(ctx, tx, q, cid, p, IssueInput{EmployeeID: cur.EmployeeID, ItemID: cur.ItemID, StoreID: *in.StoreID, Size: cur.RequestedSize, Qty: cur.Qty, Note: "replacement " + cur.Reason}); err != nil {
					return err
				}
				status = "FULFILLED"
			}
			if _, err := tx.Exec(ctx, `UPDATE inv_replacement_requests SET status=$3, is_chargeable=$4, charge_amount_paise=$5, reviewed_by=$6, reviewed_at=now(), review_notes=NULLIF($7,'') WHERE id=$1 AND company_id=$2`,
				id, cid, status, chargeable, charge, p.UserID, in.ReviewNotes); err != nil {
				return err
			}
			if chargeable {
				if err := addRecovery(ctx, tx, q, cid, cur.EmployeeID, "CHARGEABLE_REPLACEMENT", id, charge, cur.Reason); err != nil {
					return err
				}
			}
		}
		if out, err = scanReq(tx.QueryRow(ctx, reqSelect+` WHERE r.id=$1`, id)); err != nil {
			return err
		}
		action := "inventory.request.reject"
		if approve {
			action = "inventory.request.approve"
		}
		return auditLog(ctx, q, cid, action, "inv_replacement_requests", id.String(), cur, out, in.ReviewNotes)
	})
	return
}

// ---- salary recoveries ----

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

func (s *Service) ListRecoveries(ctx context.Context, p middleware.Principal, status string, employeeID *uuid.UUID, mine bool) (out []RecoveryView, err error) {
	out = []RecoveryView{}
	err = s.tx(ctx, p, "recovery", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		if mine {
			id, err := employeeOf(ctx, tx, p)
			if err != nil {
				return err
			}
			employeeID = &id
		}
		rows, err := tx.Query(ctx, `SELECT r.id, r.employee_id, e.emp_code, trim(e.first_name||' '||e.last_name), r.source_type, r.source_id, r.amount_paise, r.recovered_paise, r.status, r.note,
				to_char(r.created_at,'YYYY-MM-DD"T"HH24:MI:SS"Z"')
			FROM inv_salary_recoveries r JOIN employees e ON e.id=r.employee_id
			WHERE r.company_id=$1 AND ($2='' OR r.status=$2) AND ($3::uuid IS NULL OR r.employee_id=$3) ORDER BY r.created_at DESC LIMIT 500`, cid, status, employeeID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v RecoveryView
			if err := rows.Scan(&v.ID, &v.EmployeeID, &v.EmpCode, &v.EmployeeName, &v.SourceType, &v.SourceID, &v.AmountPaise, &v.Recovered, &v.Status, &v.Note, &v.CreatedAt); err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return
}

func (s *Service) Waive(ctx context.Context, p middleware.Principal, id uuid.UUID, reason string) error {
	if strings.TrimSpace(reason) == "" {
		return httpx.Validation(map[string]string{"reason": "required"})
	}
	return s.tx(ctx, p, "recovery", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		var status string
		var reserved int64
		if err := tx.QueryRow(ctx, `SELECT status, reserved_paise FROM inv_salary_recoveries WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, cid).Scan(&status, &reserved); err != nil {
			return err
		}
		if status != "PENDING" {
			return httpx.Conflict("only pending recoveries can be waived")
		}
		if reserved > 0 {
			return httpx.Conflict("this recovery is part of an open payroll run; regenerate or lock the run first")
		}
		if _, err := tx.Exec(ctx, `UPDATE inv_salary_recoveries SET status='WAIVED', note=$3 WHERE id=$1 AND company_id=$2`, id, cid, reason); err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "inventory.recovery.waive", "inv_salary_recoveries", id.String(), nil, nil, reason)
	})
}
