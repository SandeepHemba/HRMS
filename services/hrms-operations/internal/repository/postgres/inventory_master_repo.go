package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-operations/internal/domain/inventory"
	"github.com/SandeepHemba/HRMS/shared/domain"
)

// InventoryUnitOfWork implements inventory.UnitOfWork.
type InventoryUnitOfWork struct{ Store *Store }

var _ inventory.UnitOfWork = (*InventoryUnitOfWork)(nil)

// Do runs fn in one tenant transaction.
func (u *InventoryUnitOfWork) Do(ctx context.Context, a domain.Actor, what string, fn func(ctx context.Context, tx inventory.Tx) error) error {
	return u.Store.run(ctx, a, what, func(ctx context.Context, b base) error { return fn(ctx, &invTx{b}) })
}

// invTx implements inventory.Tx over one open tenant transaction.
type invTx struct{ base }

var _ inventory.Tx = (*invTx)(nil)

func (t *invTx) EmployeeVisible(ctx context.Context, id uuid.UUID) (bool, error) {
	// Row-level security scopes this lookup to the caller's company.
	var ok bool
	err := t.tx.QueryRow(ctx, `SELECT true FROM employees WHERE id=$1`, id).Scan(&ok)
	if err == pgx.ErrNoRows {
		return false, nil
	}
	return ok, err
}

func (t *invTx) EmployeeIssueInfo(ctx context.Context, id uuid.UUID) (status string, desig uuid.UUID, err error) {
	err = t.tx.QueryRow(ctx, `SELECT status::text, designation_id FROM employees WHERE id=$1 AND company_id=$2`, id, t.cid).Scan(&status, &desig)
	return status, desig, nr(err)
}

func (t *invTx) EmployeeDesignation(ctx context.Context, id uuid.UUID) (desig uuid.UUID, err error) {
	err = t.tx.QueryRow(ctx, `SELECT designation_id FROM employees WHERE id=$1 AND company_id=$2`, id, t.cid).Scan(&desig)
	return desig, nr(err)
}

// ---- groups ----

func scanGroup(r pgx.Row) (v inventory.GroupView, err error) {
	err = r.Scan(&v.ID, &v.Code, &v.Name, &v.GSTSlab, &v.HSNCode, &v.IsActive)
	return
}

const groupCols = `id, code, name, gst_slab_id, hsn_code, is_active`

func (t *invTx) ListGroups(ctx context.Context) ([]inventory.GroupView, error) {
	rows, err := t.tx.Query(ctx, `SELECT `+groupCols+` FROM inv_item_groups WHERE company_id=$1 ORDER BY code`, t.cid)
	return collect(rows, err, scanGroup)
}

func (t *invTx) GroupForUpdate(ctx context.Context, id uuid.UUID) (inventory.GroupView, error) {
	v, err := scanGroup(t.tx.QueryRow(ctx, `SELECT `+groupCols+` FROM inv_item_groups WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, t.cid))
	return v, nr(err)
}

func (t *invTx) InsertGroup(ctx context.Context, w inventory.GroupWrite) (inventory.GroupView, error) {
	return scanGroup(t.tx.QueryRow(ctx, `INSERT INTO inv_item_groups (company_id, code, name, is_active, gst_slab_id, hsn_code) VALUES ($1,$2,$3,$4,$5,NULLIF($6,'')) RETURNING `+groupCols,
		t.cid, w.Code, w.Name, w.Active, w.Slab, w.HSN))
}

func (t *invTx) UpdateGroup(ctx context.Context, id uuid.UUID, w inventory.GroupWrite) (inventory.GroupView, error) {
	v, err := scanGroup(t.tx.QueryRow(ctx, `UPDATE inv_item_groups SET name=$3, is_active=$4, gst_slab_id=$5, hsn_code=NULLIF($6,'') WHERE id=$1 AND company_id=$2 RETURNING `+groupCols,
		id, t.cid, w.Name, w.Active, w.Slab, w.HSN))
	return v, nr(err)
}

// ---- items ----

const itemCols = `id, group_id, code, name, item_type, uom, hsn_code, gst_slab_id, size_applicable, sizes, unit_cost_paise, reorder_level, is_active`

func scanItem(r pgx.Row) (v inventory.ItemView, err error) {
	err = r.Scan(&v.ID, &v.GroupID, &v.Code, &v.Name, &v.ItemType, &v.UOM, &v.HSNCode, &v.GSTSlab, &v.SizeApplicable, &v.Sizes, &v.UnitCostPaise, &v.ReorderLevel, &v.IsActive)
	if v.Sizes == nil {
		v.Sizes = []string{}
	}
	return
}

func (t *invTx) ListItems(ctx context.Context) ([]inventory.ItemView, error) {
	rows, err := t.tx.Query(ctx, `SELECT `+itemCols+` FROM inv_items WHERE company_id=$1 ORDER BY code`, t.cid)
	return collect(rows, err, scanItem)
}

func (t *invTx) ItemForUpdate(ctx context.Context, id uuid.UUID) (inventory.ItemView, error) {
	v, err := scanItem(t.tx.QueryRow(ctx, `SELECT `+itemCols+` FROM inv_items WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, t.cid))
	return v, nr(err)
}

func (t *invTx) InsertItem(ctx context.Context, w inventory.ItemWrite) (inventory.ItemView, error) {
	return scanItem(t.tx.QueryRow(ctx, `INSERT INTO inv_items (company_id, group_id, code, name, item_type, uom, hsn_code, gst_slab_id, size_applicable, sizes, unit_cost_paise, reorder_level, is_active)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$13,$8,$9,$10,$11,$12) RETURNING `+itemCols,
		t.cid, w.GroupID, w.Code, w.Name, w.ItemType, w.UOM, w.HSNCode, w.SizeApplicable, w.Sizes, w.UnitCostPaise, w.ReorderLevel, w.Active, w.GSTSlab))
}

func (t *invTx) UpdateItem(ctx context.Context, id uuid.UUID, w inventory.ItemWrite) (inventory.ItemView, error) {
	v, err := scanItem(t.tx.QueryRow(ctx, `UPDATE inv_items SET group_id=$3, name=$4, item_type=$5, uom=$6, hsn_code=$7, size_applicable=$8, sizes=$9, unit_cost_paise=$10, reorder_level=$11, is_active=$12, gst_slab_id=$13
		WHERE id=$1 AND company_id=$2 RETURNING `+itemCols, id, t.cid, w.GroupID, w.Name, w.ItemType, w.UOM, w.HSNCode, w.SizeApplicable, w.Sizes, w.UnitCostPaise, w.ReorderLevel, w.Active, w.GSTSlab))
	return v, nr(err)
}

func (t *invTx) ItemSizing(ctx context.Context, id uuid.UUID) (v inventory.ItemSizing, err error) {
	err = t.tx.QueryRow(ctx, `SELECT size_applicable, sizes, is_active FROM inv_items WHERE id=$1 AND company_id=$2`, id, t.cid).Scan(&v.Applicable, &v.Sizes, &v.Active)
	return v, nr(err)
}

func (t *invTx) ItemUnitCost(ctx context.Context, id uuid.UUID) (cost int64, err error) {
	err = t.tx.QueryRow(ctx, `SELECT unit_cost_paise FROM inv_items WHERE id=$1 AND company_id=$2`, id, t.cid).Scan(&cost)
	return cost, nr(err)
}

func (t *invTx) SizedStockExists(ctx context.Context, itemID uuid.UUID) (inUse bool, err error) {
	err = t.tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM inv_stock_ledger WHERE company_id=$1 AND item_id=$2 AND size <> '')`, t.cid, itemID).Scan(&inUse)
	return
}

// ---- stores ----

func scanStore(r pgx.Row) (v inventory.StoreView, err error) {
	err = r.Scan(&v.ID, &v.Code, &v.Name, &v.LocationID, &v.IsActive)
	return
}

const storeCols = `id, code, name, location_id, is_active`

func (t *invTx) ListStores(ctx context.Context) ([]inventory.StoreView, error) {
	rows, err := t.tx.Query(ctx, `SELECT `+storeCols+` FROM inv_stores WHERE company_id=$1 ORDER BY code`, t.cid)
	return collect(rows, err, scanStore)
}

func (t *invTx) StoreForUpdate(ctx context.Context, id uuid.UUID) (inventory.StoreView, error) {
	v, err := scanStore(t.tx.QueryRow(ctx, `SELECT `+storeCols+` FROM inv_stores WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, t.cid))
	return v, nr(err)
}

func (t *invTx) InsertStore(ctx context.Context, w inventory.StoreWrite) (inventory.StoreView, error) {
	return scanStore(t.tx.QueryRow(ctx, `INSERT INTO inv_stores (company_id, code, name, location_id, is_active) VALUES ($1,$2,$3,$4,$5) RETURNING `+storeCols,
		t.cid, w.Code, w.Name, w.LocationID, w.Active))
}

func (t *invTx) UpdateStore(ctx context.Context, id uuid.UUID, w inventory.StoreWrite) (inventory.StoreView, error) {
	v, err := scanStore(t.tx.QueryRow(ctx, `UPDATE inv_stores SET name=$3, location_id=$4, is_active=$5 WHERE id=$1 AND company_id=$2 RETURNING `+storeCols, id, t.cid, w.Name, w.LocationID, w.Active))
	return v, nr(err)
}

func (t *invTx) StoreActive(ctx context.Context, id uuid.UUID) (active bool, err error) {
	err = t.tx.QueryRow(ctx, `SELECT is_active FROM inv_stores WHERE id=$1 AND company_id=$2`, id, t.cid).Scan(&active)
	return active, nr(err)
}

// ---- GST slabs ----

func scanSlab(r pgx.Row) (v inventory.SlabView, err error) {
	err = r.Scan(&v.ID, &v.Name, &v.HSN, &v.RateBP, &v.IsActive)
	return
}

const slabCols = `id, name, hsn_code, rate_bps, is_active`

func (t *invTx) ListSlabs(ctx context.Context) ([]inventory.SlabView, error) {
	rows, err := t.tx.Query(ctx, `SELECT `+slabCols+` FROM inv_gst_slabs WHERE company_id=$1 ORDER BY rate_bps, name`, t.cid)
	return collect(rows, err, scanSlab)
}

func (t *invTx) SlabForUpdate(ctx context.Context, id uuid.UUID) (inventory.SlabView, error) {
	v, err := scanSlab(t.tx.QueryRow(ctx, `SELECT `+slabCols+` FROM inv_gst_slabs WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, t.cid))
	return v, nr(err)
}

func (t *invTx) InsertSlab(ctx context.Context, w inventory.SlabWrite) (inventory.SlabView, error) {
	return scanSlab(t.tx.QueryRow(ctx, `INSERT INTO inv_gst_slabs (company_id, name, hsn_code, rate_bps, is_active) VALUES ($1,$2,NULLIF($3,''),$4,$5) RETURNING `+slabCols,
		t.cid, w.Name, w.HSN, w.RateBP, w.Active))
}

func (t *invTx) UpdateSlab(ctx context.Context, id uuid.UUID, w inventory.SlabWrite) (inventory.SlabView, error) {
	v, err := scanSlab(t.tx.QueryRow(ctx, `UPDATE inv_gst_slabs SET name=$3, hsn_code=NULLIF($4,''), rate_bps=$5, is_active=$6 WHERE id=$1 AND company_id=$2 RETURNING `+slabCols,
		id, t.cid, w.Name, w.HSN, w.RateBP, w.Active))
	return v, nr(err)
}

// ---- parties ----

const partyCols = `id, party_type, employee_id, name, gstin, state_code::text, contact_phone, contact_email, address, is_active`

func scanParty(r pgx.Row) (v inventory.PartyView, err error) {
	err = r.Scan(&v.ID, &v.PartyType, &v.EmployeeID, &v.Name, &v.GSTIN, &v.StateCode, &v.Phone, &v.Email, &v.Address, &v.IsActive)
	return
}

func (t *invTx) ListParties(ctx context.Context, partyType string) ([]inventory.PartyView, error) {
	rows, err := t.tx.Query(ctx, `SELECT `+partyCols+` FROM inv_parties WHERE company_id=$1 AND ($2='' OR party_type=$2) ORDER BY name`, t.cid, partyType)
	return collect(rows, err, scanParty)
}

func (t *invTx) PartyForUpdate(ctx context.Context, id uuid.UUID) (inventory.PartyView, error) {
	v, err := scanParty(t.tx.QueryRow(ctx, `SELECT `+partyCols+` FROM inv_parties WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, t.cid))
	return v, nr(err)
}

func (t *invTx) InsertSupplier(ctx context.Context, w inventory.PartyWrite) (inventory.PartyView, error) {
	return scanParty(t.tx.QueryRow(ctx, `INSERT INTO inv_parties (company_id, party_type, name, gstin, state_code, contact_phone, contact_email, address, is_active)
		VALUES ($1,'SUPPLIER',$2,NULLIF($3,''),$4,NULLIF($5,''),NULLIF($6,''),NULLIF($7,''),$8) RETURNING `+partyCols, t.cid, w.Name, w.GSTIN, w.State, w.Phone, w.Email, w.Address, w.Active))
}

func (t *invTx) UpdateSupplier(ctx context.Context, id uuid.UUID, w inventory.PartyWrite) (inventory.PartyView, error) {
	v, err := scanParty(t.tx.QueryRow(ctx, `UPDATE inv_parties SET name=$3, gstin=NULLIF($4,''), state_code=$5, contact_phone=NULLIF($6,''), contact_email=NULLIF($7,''), address=NULLIF($8,''), is_active=$9
		WHERE id=$1 AND company_id=$2 RETURNING `+partyCols, id, t.cid, w.Name, w.GSTIN, w.State, w.Phone, w.Email, w.Address, w.Active))
	return v, nr(err)
}

func (t *invTx) PartyRef(ctx context.Context, id uuid.UUID) (p inventory.PartyRef, err error) {
	err = t.tx.QueryRow(ctx, `SELECT name, state_code::text, party_type FROM inv_parties WHERE id=$1 AND company_id=$2 AND is_active`, id, t.cid).Scan(&p.Name, &p.State, &p.Type)
	return p, nr(err)
}

func (t *invTx) PartyForEmployee(ctx context.Context, employeeID uuid.UUID) (id uuid.UUID, err error) {
	err = t.tx.QueryRow(ctx, `SELECT id FROM inv_parties WHERE company_id=$1 AND employee_id=$2`, t.cid, employeeID).Scan(&id)
	return id, nr(err)
}

func (t *invTx) CreateEmployeeParty(ctx context.Context, employeeID uuid.UUID) (id uuid.UUID, err error) {
	err = t.tx.QueryRow(ctx, `INSERT INTO inv_parties (company_id, party_type, employee_id, name, state_code, contact_email, contact_phone)
		SELECT e.company_id, 'EMPLOYEE', e.id, trim(e.first_name||' '||e.last_name||' ('||e.emp_code||')'), c.gst_state_code, e.email::text, e.mobile
		FROM employees e JOIN companies c ON c.id = e.company_id WHERE e.id=$2 AND e.company_id=$1 RETURNING id`, t.cid, employeeID).Scan(&id)
	return id, nr(err)
}
