package inventory

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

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

const itemCols = `id, group_id, code, name, item_type, uom, hsn_code, gst_slab_id, size_applicable, sizes, unit_cost_paise, reorder_level, is_active`

func scanItem(r pgx.Row) (v ItemView, err error) {
	err = r.Scan(&v.ID, &v.GroupID, &v.Code, &v.Name, &v.ItemType, &v.UOM, &v.HSNCode, &v.GSTSlab, &v.SizeApplicable, &v.Sizes, &v.UnitCostPaise, &v.ReorderLevel, &v.IsActive)
	if v.Sizes == nil {
		v.Sizes = []string{}
	}
	return
}

func norm(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }

// ---- groups ----

func (s *Service) ListGroups(ctx context.Context, p middleware.Principal) (out []GroupView, err error) {
	out = []GroupView{}
	err = s.tx(ctx, p, "item group", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		rows, err := tx.Query(ctx, `SELECT id, code, name, gst_slab_id, hsn_code, is_active FROM inv_item_groups WHERE company_id=$1 ORDER BY code`, cid)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v GroupView
			if err := rows.Scan(&v.ID, &v.Code, &v.Name, &v.GSTSlab, &v.HSNCode, &v.IsActive); err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return
}

func (s *Service) SaveGroup(ctx context.Context, p middleware.Principal, id *uuid.UUID, in GroupInput) (out GroupView, err error) {
	err = s.tx(ctx, p, "item group", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		active := in.IsActive == nil || *in.IsActive
		if id == nil {
			if norm(in.Code) == "" {
				return httpx.Validation(map[string]string{"code": "required"})
			}
			err := tx.QueryRow(ctx, `INSERT INTO inv_item_groups (company_id, code, name, is_active, gst_slab_id, hsn_code) VALUES ($1,$2,$3,$4,$5,NULLIF($6,'')) RETURNING id, code, name, gst_slab_id, hsn_code, is_active`,
				cid, norm(in.Code), strings.TrimSpace(in.Name), active, in.GSTSlab, in.HSNCode).Scan(&out.ID, &out.Code, &out.Name, &out.GSTSlab, &out.HSNCode, &out.IsActive)
			if err != nil {
				return err
			}
			return auditLog(ctx, q, cid, "inventory.group.create", "inv_item_groups", out.ID.String(), nil, out, "")
		}
		var prev GroupView
		if err := tx.QueryRow(ctx, `SELECT id, code, name, gst_slab_id, hsn_code, is_active FROM inv_item_groups WHERE id=$1 AND company_id=$2 FOR UPDATE`, *id, cid).Scan(&prev.ID, &prev.Code, &prev.Name, &prev.GSTSlab, &prev.HSNCode, &prev.IsActive); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `UPDATE inv_item_groups SET name=$3, is_active=$4, gst_slab_id=$5, hsn_code=NULLIF($6,'') WHERE id=$1 AND company_id=$2 RETURNING id, code, name, gst_slab_id, hsn_code, is_active`,
			*id, cid, strings.TrimSpace(in.Name), active, in.GSTSlab, in.HSNCode).Scan(&out.ID, &out.Code, &out.Name, &out.GSTSlab, &out.HSNCode, &out.IsActive); err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "inventory.group.update", "inv_item_groups", id.String(), prev, out, "")
	})
	return
}

// ---- items ----

func (s *Service) ListItems(ctx context.Context, p middleware.Principal) (out []ItemView, err error) {
	out = []ItemView{}
	err = s.tx(ctx, p, "item", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		rows, err := tx.Query(ctx, `SELECT `+itemCols+` FROM inv_items WHERE company_id=$1 ORDER BY code`, cid)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			v, err := scanItem(rows)
			if err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return
}

func cleanSizes(in ItemInput) ([]string, error) {
	if !in.SizeApplicable {
		if len(in.Sizes) > 0 {
			return nil, httpx.Validation(map[string]string{"sizes": "sizes are only allowed when size_applicable is true"})
		}
		return []string{}, nil
	}
	seen := map[string]bool{}
	out := []string{}
	for _, z := range in.Sizes {
		z = strings.ToUpper(strings.TrimSpace(z))
		if z == "" || len(z) > 10 {
			return nil, httpx.Validation(map[string]string{"sizes": "each size must be 1 to 10 characters"})
		}
		if !seen[z] {
			seen[z] = true
			out = append(out, z)
		}
	}
	if len(out) == 0 {
		return nil, httpx.Validation(map[string]string{"sizes": "list at least one size"})
	}
	return out, nil
}

func (s *Service) SaveItem(ctx context.Context, p middleware.Principal, id *uuid.UUID, in ItemInput) (out ItemView, err error) {
	sizes, err := cleanSizes(in)
	if err != nil {
		return out, err
	}
	uom := strings.ToUpper(strings.TrimSpace(in.UOM))
	if uom == "" {
		uom = "PCS"
	}
	err = s.tx(ctx, p, "item", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		active := in.IsActive == nil || *in.IsActive
		if id == nil {
			if norm(in.Code) == "" {
				return httpx.Validation(map[string]string{"code": "required"})
			}
			v, err := scanItem(tx.QueryRow(ctx, `INSERT INTO inv_items (company_id, group_id, code, name, item_type, uom, hsn_code, gst_slab_id, size_applicable, sizes, unit_cost_paise, reorder_level, is_active)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$13,$8,$9,$10,$11,$12) RETURNING `+itemCols,
				cid, in.GroupID, norm(in.Code), strings.TrimSpace(in.Name), in.ItemType, uom, in.HSNCode, in.SizeApplicable, sizes, in.UnitCostPaise, in.ReorderLevel, active, in.GSTSlab))
			if err != nil {
				return err
			}
			out = v
			return auditLog(ctx, q, cid, "inventory.item.create", "inv_items", v.ID.String(), nil, v, "")
		}
		prev, err := scanItem(tx.QueryRow(ctx, `SELECT `+itemCols+` FROM inv_items WHERE id=$1 AND company_id=$2 FOR UPDATE`, *id, cid))
		if err != nil {
			return err
		}
		// Sizes in use by stock or allocations may not be removed or turned off.
		var inUse bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM inv_stock_ledger WHERE company_id=$1 AND item_id=$2 AND size <> '')`, cid, *id).Scan(&inUse); err != nil {
			return err
		}
		if inUse && (prev.SizeApplicable != in.SizeApplicable) {
			return httpx.Conflict("size applicability cannot change once stock has moved for this item")
		}
		out, err = scanItem(tx.QueryRow(ctx, `UPDATE inv_items SET group_id=$3, name=$4, item_type=$5, uom=$6, hsn_code=$7, size_applicable=$8, sizes=$9, unit_cost_paise=$10, reorder_level=$11, is_active=$12, gst_slab_id=$13
			WHERE id=$1 AND company_id=$2 RETURNING `+itemCols, *id, cid, in.GroupID, strings.TrimSpace(in.Name), in.ItemType, uom, in.HSNCode, in.SizeApplicable, sizes, in.UnitCostPaise, in.ReorderLevel, active, in.GSTSlab))
		if err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "inventory.item.update", "inv_items", id.String(), prev, out, "")
	})
	return
}

// ---- stores ----

func (s *Service) ListStores(ctx context.Context, p middleware.Principal) (out []StoreView, err error) {
	out = []StoreView{}
	err = s.tx(ctx, p, "store", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		rows, err := tx.Query(ctx, `SELECT id, code, name, location_id, is_active FROM inv_stores WHERE company_id=$1 ORDER BY code`, cid)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v StoreView
			if err := rows.Scan(&v.ID, &v.Code, &v.Name, &v.LocationID, &v.IsActive); err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return
}

func (s *Service) SaveStore(ctx context.Context, p middleware.Principal, id *uuid.UUID, in StoreInput) (out StoreView, err error) {
	err = s.tx(ctx, p, "store", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		active := in.IsActive == nil || *in.IsActive
		if id == nil {
			if norm(in.Code) == "" {
				return httpx.Validation(map[string]string{"code": "required"})
			}
			err := tx.QueryRow(ctx, `INSERT INTO inv_stores (company_id, code, name, location_id, is_active) VALUES ($1,$2,$3,$4,$5) RETURNING id, code, name, location_id, is_active`,
				cid, norm(in.Code), strings.TrimSpace(in.Name), in.LocationID, active).Scan(&out.ID, &out.Code, &out.Name, &out.LocationID, &out.IsActive)
			if err != nil {
				return err
			}
			return auditLog(ctx, q, cid, "inventory.store.create", "inv_stores", out.ID.String(), nil, out, "")
		}
		var prev StoreView
		if err := tx.QueryRow(ctx, `SELECT id, code, name, location_id, is_active FROM inv_stores WHERE id=$1 AND company_id=$2 FOR UPDATE`, *id, cid).Scan(&prev.ID, &prev.Code, &prev.Name, &prev.LocationID, &prev.IsActive); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `UPDATE inv_stores SET name=$3, location_id=$4, is_active=$5 WHERE id=$1 AND company_id=$2 RETURNING id, code, name, location_id, is_active`,
			*id, cid, strings.TrimSpace(in.Name), in.LocationID, active).Scan(&out.ID, &out.Code, &out.Name, &out.LocationID, &out.IsActive); err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "inventory.store.update", "inv_stores", id.String(), prev, out, "")
	})
	return
}
