package inventory

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

// ---- entitlements ----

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

func (s *Service) ListEntitlements(ctx context.Context, p middleware.Principal) (out []EntitlementView, err error) {
	out = []EntitlementView{}
	err = s.tx(ctx, p, "entitlement", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		rows, err := tx.Query(ctx, `SELECT e.id, d.name, e.designation_id, e.item_id, i.code, i.name, e.qty, e.cycle_days
			FROM inv_entitlements e JOIN designations d ON d.id=e.designation_id JOIN inv_items i ON i.id=e.item_id WHERE e.company_id=$1 ORDER BY d.name, i.code`, cid)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v EntitlementView
			if err := rows.Scan(&v.ID, &v.Designation, &v.DesignID, &v.ItemID, &v.ItemCode, &v.Item, &v.Qty, &v.CycleDays); err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return
}

func (s *Service) SaveEntitlement(ctx context.Context, p middleware.Principal, in EntitlementInput) error {
	return s.tx(ctx, p, "entitlement", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		if _, err := tx.Exec(ctx, `INSERT INTO inv_entitlements (company_id, designation_id, item_id, qty, cycle_days) VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (company_id, designation_id, item_id) DO UPDATE SET qty=EXCLUDED.qty, cycle_days=EXCLUDED.cycle_days`, cid, in.DesignationID, in.ItemID, in.Qty, in.CycleDays); err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "inventory.entitlement.save", "inv_entitlements", in.DesignationID.String(), nil, in, "")
	})
}

func (s *Service) DeleteEntitlement(ctx context.Context, p middleware.Principal, id uuid.UUID) error {
	return s.tx(ctx, p, "entitlement", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		ct, err := tx.Exec(ctx, `DELETE FROM inv_entitlements WHERE id=$1 AND company_id=$2`, id, cid)
		if err != nil {
			return err
		}
		if ct.RowsAffected() == 0 {
			return httpx.NotFound("entitlement not found")
		}
		return auditLog(ctx, q, cid, "inventory.entitlement.delete", "inv_entitlements", id.String(), nil, nil, "")
	})
}

// ---- allocations ----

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

const allocSelect = `SELECT a.id, a.employee_id, e.emp_code, trim(e.first_name||' '||e.last_name), a.item_id, i.code, i.name, a.size, a.qty, a.returned_qty,
	to_char(a.issue_date,'YYYY-MM-DD'), to_char(a.next_replacement_date,'YYYY-MM-DD'), a.status, a.note, to_char(a.confirmed_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS"Z"'), COALESCE(i.sizes, '{}')
	FROM inv_allocations a JOIN employees e ON e.id=a.employee_id JOIN inv_items i ON i.id=a.item_id`

func scanAlloc(r pgx.Row) (v AllocationView, err error) {
	err = r.Scan(&v.ID, &v.EmployeeID, &v.EmpCode, &v.EmployeeName, &v.ItemID, &v.ItemCode, &v.Item, &v.Size, &v.Qty, &v.ReturnedQty, &v.IssueDate, &v.NextDue, &v.Status, &v.Note, &v.ConfirmedAt, &v.ItemSizes)
	return
}

func (s *Service) Issue(ctx context.Context, p middleware.Principal, in IssueInput) (out AllocationView, err error) {
	err = s.tx(ctx, p, "allocation", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		out, err = s.issueIn(ctx, tx, q, cid, p, in)
		return err
	})
	return
}

// issueIn issues stock to an employee inside the caller's transaction.
func (s *Service) issueIn(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID, p middleware.Principal, in IssueInput) (out AllocationView, err error) {
	d, err := s.date(in.IssueDate)
	if err != nil {
		return out, err
	}
	err = func() error {
		var status string
		var desig uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT status::text, designation_id FROM employees WHERE id=$1 AND company_id=$2`, in.EmployeeID, cid).Scan(&status, &desig); err != nil {
			return err
		}
		if status != "ACTIVE" {
			return httpx.Conflict("items can only be issued to active employees")
		}
		size, err := checkItemSize(ctx, tx, cid, in.ItemID, in.Size)
		if err != nil {
			return err
		}
		var next *time.Time
		var cycle int
		if err := tx.QueryRow(ctx, `SELECT cycle_days FROM inv_entitlements WHERE company_id=$1 AND designation_id=$2 AND item_id=$3`, cid, desig, in.ItemID).Scan(&cycle); err == nil {
			n := d.AddDate(0, 0, cycle)
			next = &n
		} else if err != pgx.ErrNoRows {
			return err
		}
		var id uuid.UUID
		if err := tx.QueryRow(ctx, `INSERT INTO inv_allocations (company_id, employee_id, item_id, store_id, size, qty, issue_date, next_replacement_date, issued_by, note)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,NULLIF($10,'')) RETURNING id`, cid, in.EmployeeID, in.ItemID, in.StoreID, size, in.Qty, d, next, p.UserID, in.Note).Scan(&id); err != nil {
			return err
		}
		party, err := ensureEmployeeParty(ctx, tx, cid, in.EmployeeID)
		if err != nil {
			return err
		}
		st := in.StoreID
		if _, err := postVoucher(ctx, tx, cid, voucherDraft{Type: "ISSUE", Date: d, PartyID: &party, StoreID: &st, Notes: in.Note, By: p.UserID, RefType: "allocation", RefID: &id,
			Lines: []lineDraft{{ItemID: in.ItemID, Size: size, Qty: in.Qty, Sign: -1}}}); err != nil {
			return err
		}
		if out, err = scanAlloc(tx.QueryRow(ctx, allocSelect+` WHERE a.id=$1`, id)); err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "inventory.allocation.issue", "inv_allocations", id.String(), nil, out, "")
	}()
	return
}

func (s *Service) Return(ctx context.Context, p middleware.Principal, id uuid.UUID, in ReturnInput) (out AllocationView, err error) {
	err = s.tx(ctx, p, "allocation", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		var qty, ret int
		var itemID, storeID, empID uuid.UUID
		var size string
		if err := tx.QueryRow(ctx, `SELECT qty, returned_qty, item_id, store_id, size, employee_id FROM inv_allocations WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, cid).Scan(&qty, &ret, &itemID, &storeID, &size, &empID); err != nil {
			return err
		}
		out0 := qty - ret
		n := in.Qty
		if n == 0 {
			n = out0
		}
		if n <= 0 || n > out0 {
			return httpx.Validation(map[string]string{"qty": "must be between 1 and the quantity still issued"})
		}
		status := "ISSUED"
		if ret+n == qty {
			status = "RETURNED"
		}
		note := strings.TrimSpace(in.Action + " " + in.Note)
		if _, err := tx.Exec(ctx, `UPDATE inv_allocations SET returned_qty=returned_qty+$3, status=$4, note=COALESCE(NULLIF($5,''), note) WHERE id=$1 AND company_id=$2`, id, cid, n, status, note); err != nil {
			return err
		}
		if in.Action == "RESTOCK" {
			d, _ := s.date("")
			party, err := ensureEmployeeParty(ctx, tx, cid, empID)
			if err != nil {
				return err
			}
			if _, err := postVoucher(ctx, tx, cid, voucherDraft{Type: "RETURN", Date: d, PartyID: &party, StoreID: &storeID, Notes: in.Note, By: p.UserID, RefType: "allocation", RefID: &id,
				Lines: []lineDraft{{ItemID: itemID, Size: size, Qty: n, Sign: 1}}}); err != nil {
				return err
			}
		}
		if in.Action == "SCRAP" && in.Chargeable {
			amt := in.AmountPaise
			if amt == 0 {
				var cost int64
				if err := tx.QueryRow(ctx, `SELECT unit_cost_paise FROM inv_items WHERE id=$1 AND company_id=$2`, itemID, cid).Scan(&cost); err != nil {
					return err
				}
				amt = cost * int64(n)
			}
			if amt <= 0 {
				return httpx.Validation(map[string]string{"amount_paise": "the item has no cost; enter the amount to recover"})
			}
			if err := addRecovery(ctx, tx, q, cid, empID, "SCRAP_RETURN", id, amt, in.Note); err != nil {
				return err
			}
		}
		var err error
		if out, err = scanAlloc(tx.QueryRow(ctx, allocSelect+` WHERE a.id=$1`, id)); err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "inventory.allocation.return", "inv_allocations", id.String(), nil, out, in.Action)
	})
	return
}

func (s *Service) ListAllocations(ctx context.Context, p middleware.Principal, employeeID *uuid.UUID, status string, mine bool) (out []AllocationView, err error) {
	out = []AllocationView{}
	err = s.tx(ctx, p, "allocation", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		if mine {
			id, err := employeeOf(ctx, tx, p)
			if err != nil {
				return err
			}
			employeeID = &id
		}
		rows, err := tx.Query(ctx, allocSelect+` WHERE a.company_id=$1 AND ($2::uuid IS NULL OR a.employee_id=$2) AND ($3='' OR a.status=$3) ORDER BY a.issue_date DESC, a.created_at DESC LIMIT 500`, cid, employeeID, status)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			v, err := scanAlloc(rows)
			if err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return
}

// ---- employee sizes ----

type SizeView struct {
	SizeKey string `json:"size_key"`
	Size    string `json:"size"`
}

func (s *Service) Sizes(ctx context.Context, p middleware.Principal, employeeID *uuid.UUID) (out []SizeView, err error) {
	out = []SizeView{}
	err = s.tx(ctx, p, "sizes", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		id, err := s.sizeTarget(ctx, tx, p, employeeID)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT size_key, size FROM inv_employee_sizes WHERE company_id=$1 AND employee_id=$2 ORDER BY size_key`, cid, id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v SizeView
			if err := rows.Scan(&v.SizeKey, &v.Size); err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return
}

// sizeTarget is the employee whose sizes are read or written: the caller when employeeID is nil.
func (s *Service) sizeTarget(ctx context.Context, tx pgx.Tx, p middleware.Principal, employeeID *uuid.UUID) (uuid.UUID, error) {
	if employeeID != nil {
		// Row-level security scopes this lookup to the caller's company, so another tenant's id is "not found".
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT true FROM employees WHERE id=$1`, *employeeID).Scan(&ok); err == pgx.ErrNoRows {
			return uuid.Nil, httpx.NotFound("employee not found")
		} else if err != nil {
			return uuid.Nil, err
		}
		return *employeeID, nil
	}
	return employeeOf(ctx, tx, p)
}

func (s *Service) SaveSizes(ctx context.Context, p middleware.Principal, employeeID *uuid.UUID, in []SizeView) error {
	if len(in) == 0 || len(in) > 20 {
		return httpx.Validation(map[string]string{"sizes": "send between 1 and 20 entries"})
	}
	return s.tx(ctx, p, "sizes", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		id, err := s.sizeTarget(ctx, tx, p, employeeID)
		if err != nil {
			return err
		}
		for _, v := range in {
			k, z := strings.ToUpper(strings.TrimSpace(v.SizeKey)), strings.ToUpper(strings.TrimSpace(v.Size))
			if _, err := tx.Exec(ctx, `INSERT INTO inv_employee_sizes (company_id, employee_id, size_key, size) VALUES ($1,$2,$3,$4)
				ON CONFLICT (company_id, employee_id, size_key) DO UPDATE SET size=EXCLUDED.size, updated_at=now()`, cid, id, k, z); err != nil {
				return err
			}
		}
		return auditLog(ctx, q, cid, "inventory.sizes.save", "inv_employee_sizes", id.String(), nil, in, "")
	})
}
