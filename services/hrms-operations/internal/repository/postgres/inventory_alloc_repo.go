package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-operations/internal/domain/inventory"
)

// ---- entitlements ----

func (t *invTx) ListEntitlements(ctx context.Context) ([]inventory.EntitlementView, error) {
	rows, err := t.tx.Query(ctx, `SELECT e.id, d.name, e.designation_id, e.item_id, i.code, i.name, e.qty, e.cycle_days
		FROM inv_entitlements e JOIN designations d ON d.id=e.designation_id JOIN inv_items i ON i.id=e.item_id WHERE e.company_id=$1 ORDER BY d.name, i.code`, t.cid)
	return collect(rows, err, func(r pgx.Row) (v inventory.EntitlementView, err error) {
		err = r.Scan(&v.ID, &v.Designation, &v.DesignID, &v.ItemID, &v.ItemCode, &v.Item, &v.Qty, &v.CycleDays)
		return
	})
}

func (t *invTx) UpsertEntitlement(ctx context.Context, in inventory.EntitlementInput) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO inv_entitlements (company_id, designation_id, item_id, qty, cycle_days) VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (company_id, designation_id, item_id) DO UPDATE SET qty=EXCLUDED.qty, cycle_days=EXCLUDED.cycle_days`, t.cid, in.DesignationID, in.ItemID, in.Qty, in.CycleDays)
	return err
}

func (t *invTx) DeleteEntitlement(ctx context.Context, id uuid.UUID) (bool, error) {
	ct, err := t.tx.Exec(ctx, `DELETE FROM inv_entitlements WHERE id=$1 AND company_id=$2`, id, t.cid)
	if err != nil {
		return false, err
	}
	return ct.RowsAffected() > 0, nil
}

func (t *invTx) EntitlementCycle(ctx context.Context, designation, itemID uuid.UUID) (days int, found bool, err error) {
	err = t.tx.QueryRow(ctx, `SELECT cycle_days FROM inv_entitlements WHERE company_id=$1 AND designation_id=$2 AND item_id=$3`, t.cid, designation, itemID).Scan(&days)
	if err == pgx.ErrNoRows {
		return 0, false, nil
	}
	return days, err == nil, err
}

// ---- allocations ----

const allocSelect = `SELECT a.id, a.employee_id, e.emp_code, trim(e.first_name||' '||e.last_name), a.item_id, i.code, i.name, a.size, a.qty, a.returned_qty,
	to_char(a.issue_date,'YYYY-MM-DD'), to_char(a.next_replacement_date,'YYYY-MM-DD'), a.status, a.note, to_char(a.confirmed_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS"Z"'), COALESCE(i.sizes, '{}')
	FROM inv_allocations a JOIN employees e ON e.id=a.employee_id JOIN inv_items i ON i.id=a.item_id`

func scanAlloc(r pgx.Row) (v inventory.AllocationView, err error) {
	err = r.Scan(&v.ID, &v.EmployeeID, &v.EmpCode, &v.EmployeeName, &v.ItemID, &v.ItemCode, &v.Item, &v.Size, &v.Qty, &v.ReturnedQty, &v.IssueDate, &v.NextDue, &v.Status, &v.Note, &v.ConfirmedAt, &v.ItemSizes)
	return
}

func (t *invTx) InsertAllocation(ctx context.Context, a inventory.NewAllocation) (id uuid.UUID, err error) {
	err = t.tx.QueryRow(ctx, `INSERT INTO inv_allocations (company_id, employee_id, item_id, store_id, size, qty, issue_date, next_replacement_date, issued_by, note)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,NULLIF($10,'')) RETURNING id`, t.cid, a.EmployeeID, a.ItemID, a.StoreID, a.Size, a.Qty, a.IssueDate, a.NextReplacement, a.IssuedBy, a.Note).Scan(&id)
	return
}

func (t *invTx) Allocation(ctx context.Context, id uuid.UUID) (inventory.AllocationView, error) {
	v, err := scanAlloc(t.tx.QueryRow(ctx, allocSelect+` WHERE a.id=$1`, id))
	return v, nr(err)
}

func (t *invTx) AllocationForUpdate(ctx context.Context, id uuid.UUID) (s inventory.AllocationState, err error) {
	err = t.tx.QueryRow(ctx, `SELECT qty, returned_qty, item_id, store_id, size, employee_id FROM inv_allocations WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, t.cid).
		Scan(&s.Qty, &s.Returned, &s.ItemID, &s.StoreID, &s.Size, &s.EmployeeID)
	return s, nr(err)
}

func (t *invTx) ListAllocations(ctx context.Context, employeeID *uuid.UUID, status string) ([]inventory.AllocationView, error) {
	rows, err := t.tx.Query(ctx, allocSelect+` WHERE a.company_id=$1 AND ($2::uuid IS NULL OR a.employee_id=$2) AND ($3='' OR a.status=$3) ORDER BY a.issue_date DESC, a.created_at DESC LIMIT 500`, t.cid, employeeID, status)
	return collect(rows, err, scanAlloc)
}

func (t *invTx) RecordReturn(ctx context.Context, id uuid.UUID, n int, status, note string) error {
	_, err := t.tx.Exec(ctx, `UPDATE inv_allocations SET returned_qty=returned_qty+$3, status=$4, note=COALESCE(NULLIF($5,''), note) WHERE id=$1 AND company_id=$2`, id, t.cid, n, status, note)
	return err
}

func (t *invTx) ConfirmAllocation(ctx context.Context, id, by, employeeID uuid.UUID) (bool, error) {
	ct, err := t.tx.Exec(ctx, `UPDATE inv_allocations SET confirmed_at=COALESCE(confirmed_at, now()), confirmed_by=COALESCE(confirmed_by, $3) WHERE id=$1 AND company_id=$2 AND employee_id=$4`, id, t.cid, by, employeeID)
	if err != nil {
		return false, err
	}
	return ct.RowsAffected() > 0, nil
}

// ---- employee sizes ----

func (t *invTx) ListSizes(ctx context.Context, employeeID uuid.UUID) ([]inventory.SizeView, error) {
	rows, err := t.tx.Query(ctx, `SELECT size_key, size FROM inv_employee_sizes WHERE company_id=$1 AND employee_id=$2 ORDER BY size_key`, t.cid, employeeID)
	return collect(rows, err, func(r pgx.Row) (v inventory.SizeView, err error) {
		err = r.Scan(&v.SizeKey, &v.Size)
		return
	})
}

func (t *invTx) UpsertSize(ctx context.Context, employeeID uuid.UUID, key, size string) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO inv_employee_sizes (company_id, employee_id, size_key, size) VALUES ($1,$2,$3,$4)
		ON CONFLICT (company_id, employee_id, size_key) DO UPDATE SET size=EXCLUDED.size, updated_at=now()`, t.cid, employeeID, key, size)
	return err
}

// ---- replacement requests ----

const reqSelect = `SELECT r.id, r.employee_id, e.emp_code, trim(e.first_name||' '||e.last_name), r.allocation_id, r.item_id, i.code, i.name, r.qty, r.requested_size, r.reason, r.employee_note,
	r.is_chargeable, r.charge_amount_paise, r.status, to_char(r.reviewed_at,'YYYY-MM-DD"T"HH24:MI:SS"Z"'), r.review_notes, to_char(r.created_at,'YYYY-MM-DD"T"HH24:MI:SS"Z"')
	FROM inv_replacement_requests r JOIN employees e ON e.id=r.employee_id JOIN inv_items i ON i.id=r.item_id`

func scanReq(r pgx.Row) (v inventory.RequestView, err error) {
	err = r.Scan(&v.ID, &v.EmployeeID, &v.EmpCode, &v.EmployeeName, &v.AllocationID, &v.ItemID, &v.ItemCode, &v.Item, &v.Qty, &v.RequestedSize, &v.Reason, &v.EmployeeNote,
		&v.IsChargeable, &v.ChargePaise, &v.Status, &v.ReviewedAt, &v.ReviewNotes, &v.CreatedAt)
	return
}

func (t *invTx) HeldAllocation(ctx context.Context, id, employeeID uuid.UUID) (h inventory.HeldAllocation, err error) {
	err = t.tx.QueryRow(ctx, `SELECT item_id, size, qty, returned_qty FROM inv_allocations WHERE id=$1 AND company_id=$2 AND employee_id=$3`, id, t.cid, employeeID).Scan(&h.ItemID, &h.Size, &h.Qty, &h.Returned)
	return h, nr(err)
}

func (t *invTx) OpenRequestCount(ctx context.Context, allocationID uuid.UUID) (n int, err error) {
	err = t.tx.QueryRow(ctx, `SELECT count(*) FROM inv_replacement_requests WHERE company_id=$1 AND allocation_id=$2 AND status IN ('PENDING','APPROVED')`, t.cid, allocationID).Scan(&n)
	return
}

func (t *invTx) InsertRequest(ctx context.Context, r inventory.NewRequest) (id uuid.UUID, err error) {
	err = t.tx.QueryRow(ctx, `INSERT INTO inv_replacement_requests (company_id, employee_id, allocation_id, item_id, qty, requested_size, reason, employee_note, is_chargeable)
		VALUES ($1,$2,$3,$4,$5,$6,$7,NULLIF($8,''),$9) RETURNING id`, t.cid, r.EmployeeID, r.AllocationID, r.ItemID, r.Qty, r.Size, r.Reason, r.Note, r.Chargeable).Scan(&id)
	return
}

func (t *invTx) Request(ctx context.Context, id uuid.UUID) (inventory.RequestView, error) {
	v, err := scanReq(t.tx.QueryRow(ctx, reqSelect+` WHERE r.id=$1`, id))
	return v, nr(err)
}

func (t *invTx) RequestForUpdate(ctx context.Context, id uuid.UUID) (inventory.RequestView, error) {
	v, err := scanReq(t.tx.QueryRow(ctx, reqSelect+` WHERE r.id=$1 AND r.company_id=$2 FOR UPDATE OF r`, id, t.cid))
	return v, nr(err)
}

func (t *invTx) ListRequests(ctx context.Context, status string, employeeID *uuid.UUID) ([]inventory.RequestView, error) {
	rows, err := t.tx.Query(ctx, reqSelect+` WHERE r.company_id=$1 AND ($2='' OR r.status=$2) AND ($3::uuid IS NULL OR r.employee_id=$3) ORDER BY r.created_at DESC LIMIT 500`, t.cid, status, employeeID)
	return collect(rows, err, scanReq)
}

func (t *invTx) RejectRequest(ctx context.Context, id, by uuid.UUID, notes string) error {
	_, err := t.tx.Exec(ctx, `UPDATE inv_replacement_requests SET status='REJECTED', reviewed_by=$3, reviewed_at=now(), review_notes=$4 WHERE id=$1 AND company_id=$2`, id, t.cid, by, notes)
	return err
}

func (t *invTx) ResolveRequest(ctx context.Context, id uuid.UUID, status string, chargeable bool, charge int64, by uuid.UUID, notes string) error {
	_, err := t.tx.Exec(ctx, `UPDATE inv_replacement_requests SET status=$3, is_chargeable=$4, charge_amount_paise=$5, reviewed_by=$6, reviewed_at=now(), review_notes=NULLIF($7,'') WHERE id=$1 AND company_id=$2`,
		id, t.cid, status, chargeable, charge, by, notes)
	return err
}

// ---- salary recoveries ----

func (t *invTx) InsertRecovery(ctx context.Context, employeeID uuid.UUID, source string, sourceID uuid.UUID, amount int64, note string) (id uuid.UUID, err error) {
	err = t.tx.QueryRow(ctx, `INSERT INTO inv_salary_recoveries (company_id, employee_id, source_type, source_id, amount_paise, note) VALUES ($1,$2,$3,$4,$5,NULLIF($6,'')) RETURNING id`,
		t.cid, employeeID, source, sourceID, amount, note).Scan(&id)
	return
}

func (t *invTx) ListRecoveries(ctx context.Context, status string, employeeID *uuid.UUID) ([]inventory.RecoveryView, error) {
	rows, err := t.tx.Query(ctx, `SELECT r.id, r.employee_id, e.emp_code, trim(e.first_name||' '||e.last_name), r.source_type, r.source_id, r.amount_paise, r.recovered_paise, r.status, r.note,
			to_char(r.created_at,'YYYY-MM-DD"T"HH24:MI:SS"Z"')
		FROM inv_salary_recoveries r JOIN employees e ON e.id=r.employee_id
		WHERE r.company_id=$1 AND ($2='' OR r.status=$2) AND ($3::uuid IS NULL OR r.employee_id=$3) ORDER BY r.created_at DESC LIMIT 500`, t.cid, status, employeeID)
	return collect(rows, err, func(r pgx.Row) (v inventory.RecoveryView, err error) {
		err = r.Scan(&v.ID, &v.EmployeeID, &v.EmpCode, &v.EmployeeName, &v.SourceType, &v.SourceID, &v.AmountPaise, &v.Recovered, &v.Status, &v.Note, &v.CreatedAt)
		return
	})
}

func (t *invTx) RecoveryForUpdate(ctx context.Context, id uuid.UUID) (status string, reserved int64, err error) {
	err = t.tx.QueryRow(ctx, `SELECT status, reserved_paise FROM inv_salary_recoveries WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, t.cid).Scan(&status, &reserved)
	return status, reserved, nr(err)
}

func (t *invTx) WaiveRecovery(ctx context.Context, id uuid.UUID, reason string) error {
	_, err := t.tx.Exec(ctx, `UPDATE inv_salary_recoveries SET status='WAIVED', note=$3 WHERE id=$1 AND company_id=$2`, id, t.cid, reason)
	return err
}
