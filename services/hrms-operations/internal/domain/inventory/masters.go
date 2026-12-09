package inventory

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// ---- groups ----

func (s *Service) ListGroups(ctx context.Context, a domain.Actor) (out []GroupView, err error) {
	err = s.do(ctx, a, "item group", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		out, err = tx.ListGroups(ctx)
		return err
	})
	return nonNil(out), err
}

func (s *Service) SaveGroup(ctx context.Context, a domain.Actor, id *uuid.UUID, in GroupInput) (out GroupView, err error) {
	err = s.do(ctx, a, "item group", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		active := in.IsActive == nil || *in.IsActive
		w := GroupWrite{Name: strings.TrimSpace(in.Name), Active: active, Slab: in.GSTSlab, HSN: in.HSNCode}
		if id == nil {
			if norm(in.Code) == "" {
				return domerr.Validation(map[string]string{"code": "required"})
			}
			w.Code = norm(in.Code)
			if out, err = tx.InsertGroup(ctx, w); err != nil {
				return err
			}
			return audit(ctx, tx, cid, "inventory.group.create", "inv_item_groups", out.ID.String(), nil, out, "")
		}
		prev, err := tx.GroupForUpdate(ctx, *id)
		if err != nil {
			return err
		}
		if out, err = tx.UpdateGroup(ctx, *id, w); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "inventory.group.update", "inv_item_groups", id.String(), prev, out, "")
	})
	return
}

// ---- items ----

func (s *Service) ListItems(ctx context.Context, a domain.Actor) (out []ItemView, err error) {
	err = s.do(ctx, a, "item", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		out, err = tx.ListItems(ctx)
		return err
	})
	return nonNil(out), err
}

// cleanSizes normalises and de-duplicates the size list of an item master.
func cleanSizes(in ItemInput) ([]string, error) {
	if !in.SizeApplicable {
		if len(in.Sizes) > 0 {
			return nil, domerr.Validation(map[string]string{"sizes": "sizes are only allowed when size_applicable is true"})
		}
		return []string{}, nil
	}
	seen := map[string]bool{}
	out := []string{}
	for _, z := range in.Sizes {
		z = strings.ToUpper(strings.TrimSpace(z))
		if z == "" || len(z) > 10 {
			return nil, domerr.Validation(map[string]string{"sizes": "each size must be 1 to 10 characters"})
		}
		if !seen[z] {
			seen[z] = true
			out = append(out, z)
		}
	}
	if len(out) == 0 {
		return nil, domerr.Validation(map[string]string{"sizes": "list at least one size"})
	}
	return out, nil
}

func (s *Service) SaveItem(ctx context.Context, a domain.Actor, id *uuid.UUID, in ItemInput) (out ItemView, err error) {
	sizes, err := cleanSizes(in)
	if err != nil {
		return out, err
	}
	uom := strings.ToUpper(strings.TrimSpace(in.UOM))
	if uom == "" {
		uom = "PCS"
	}
	err = s.do(ctx, a, "item", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		w := ItemWrite{GroupID: in.GroupID, Name: strings.TrimSpace(in.Name), ItemType: in.ItemType, UOM: uom, HSNCode: in.HSNCode, GSTSlab: in.GSTSlab,
			SizeApplicable: in.SizeApplicable, Sizes: sizes, UnitCostPaise: in.UnitCostPaise, ReorderLevel: in.ReorderLevel, Active: in.IsActive == nil || *in.IsActive}
		if id == nil {
			if norm(in.Code) == "" {
				return domerr.Validation(map[string]string{"code": "required"})
			}
			w.Code = norm(in.Code)
			v, err := tx.InsertItem(ctx, w)
			if err != nil {
				return err
			}
			out = v
			return audit(ctx, tx, cid, "inventory.item.create", "inv_items", v.ID.String(), nil, v, "")
		}
		prev, err := tx.ItemForUpdate(ctx, *id)
		if err != nil {
			return err
		}
		// Sizes in use by stock or allocations may not be removed or turned off.
		inUse, err := tx.SizedStockExists(ctx, *id)
		if err != nil {
			return err
		}
		if inUse && prev.SizeApplicable != in.SizeApplicable {
			return domerr.Conflict("size applicability cannot change once stock has moved for this item")
		}
		if out, err = tx.UpdateItem(ctx, *id, w); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "inventory.item.update", "inv_items", id.String(), prev, out, "")
	})
	return
}

// ---- stores ----

func (s *Service) ListStores(ctx context.Context, a domain.Actor) (out []StoreView, err error) {
	err = s.do(ctx, a, "store", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		out, err = tx.ListStores(ctx)
		return err
	})
	return nonNil(out), err
}

func (s *Service) SaveStore(ctx context.Context, a domain.Actor, id *uuid.UUID, in StoreInput) (out StoreView, err error) {
	err = s.do(ctx, a, "store", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		w := StoreWrite{Name: strings.TrimSpace(in.Name), LocationID: in.LocationID, Active: in.IsActive == nil || *in.IsActive}
		if id == nil {
			if norm(in.Code) == "" {
				return domerr.Validation(map[string]string{"code": "required"})
			}
			w.Code = norm(in.Code)
			if out, err = tx.InsertStore(ctx, w); err != nil {
				return err
			}
			return audit(ctx, tx, cid, "inventory.store.create", "inv_stores", out.ID.String(), nil, out, "")
		}
		prev, err := tx.StoreForUpdate(ctx, *id)
		if err != nil {
			return err
		}
		if out, err = tx.UpdateStore(ctx, *id, w); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "inventory.store.update", "inv_stores", id.String(), prev, out, "")
	})
	return
}

// ---- GST slabs ----

func (s *Service) ListSlabs(ctx context.Context, a domain.Actor) (out []SlabView, err error) {
	err = s.do(ctx, a, "GST slab", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		out, err = tx.ListSlabs(ctx)
		return err
	})
	return nonNil(out), err
}

func (s *Service) SaveSlab(ctx context.Context, a domain.Actor, id *uuid.UUID, in SlabInput) (out SlabView, err error) {
	err = s.do(ctx, a, "GST slab", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		w := SlabWrite{Name: strings.TrimSpace(in.Name), HSN: in.HSN, RateBP: in.RateBP, Active: in.IsActive == nil || *in.IsActive}
		if id == nil {
			if out, err = tx.InsertSlab(ctx, w); err != nil {
				return err
			}
			return audit(ctx, tx, cid, "inventory.gst_slab.create", "inv_gst_slabs", out.ID.String(), nil, out, "")
		}
		prev, err := tx.SlabForUpdate(ctx, *id)
		if err != nil {
			return err
		}
		if out, err = tx.UpdateSlab(ctx, *id, w); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "inventory.gst_slab.update", "inv_gst_slabs", id.String(), prev, out, "")
	})
	return
}

// ---- parties ----

func (s *Service) ListParties(ctx context.Context, a domain.Actor, typ string) (out []PartyView, err error) {
	err = s.do(ctx, a, "party", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		out, err = tx.ListParties(ctx, typ)
		return err
	})
	return nonNil(out), err
}

// SaveParty creates or updates a supplier. Employee parties are created automatically.
func (s *Service) SaveParty(ctx context.Context, a domain.Actor, id *uuid.UUID, in PartyInput) (out PartyView, err error) {
	gstin := strings.ToUpper(strings.TrimSpace(in.GSTIN))
	state := strings.TrimSpace(in.StateCode)
	if gstin != "" {
		if state != "" && state != gstin[:2] {
			return out, domerr.Validation(map[string]string{"state_code": "does not match the GSTIN"})
		}
		state = gstin[:2]
	}
	if state == "" {
		return out, domerr.Validation(map[string]string{"state_code": "enter the GSTIN or the 2-digit state code"})
	}
	err = s.do(ctx, a, "party", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		w := PartyWrite{Name: strings.TrimSpace(in.Name), GSTIN: gstin, State: state, Phone: in.Phone, Email: in.Email, Address: in.Address, Active: in.IsActive == nil || *in.IsActive}
		if id == nil {
			if out, err = tx.InsertSupplier(ctx, w); err != nil {
				return err
			}
			return audit(ctx, tx, cid, "inventory.party.create", "inv_parties", out.ID.String(), nil, out, "")
		}
		prev, err := tx.PartyForUpdate(ctx, *id)
		if err != nil {
			return err
		}
		if prev.PartyType != "SUPPLIER" {
			return domerr.Conflict("employee parties are managed automatically")
		}
		if out, err = tx.UpdateSupplier(ctx, *id, w); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "inventory.party.update", "inv_parties", id.String(), prev, out, "")
	})
	return
}

// nonNil keeps list responses as [] rather than null.
func nonNil[T any](v []T) []T {
	if v == nil {
		return []T{}
	}
	return v
}
