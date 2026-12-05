DELETE FROM role_permissions WHERE permission_code IN ('inventory.vouchers.manage', 'inventory.reports.view', 'inventory.requests.review');
DELETE FROM permissions WHERE code IN ('inventory.vouchers.manage', 'inventory.reports.view', 'inventory.requests.review');
DROP TABLE IF EXISTS inv_salary_recoveries, inv_replacement_requests, inv_party_ledger, inv_voucher_lines, inv_vouchers, inv_voucher_counters, inv_parties CASCADE;
ALTER TABLE inv_allocations DROP COLUMN IF EXISTS confirmed_at, DROP COLUMN IF EXISTS confirmed_by;
ALTER TABLE inv_stock_ledger DROP COLUMN IF EXISTS voucher_id;
ALTER TABLE inv_items DROP COLUMN IF EXISTS gst_slab_id;
ALTER TABLE inv_item_groups DROP COLUMN IF EXISTS gst_slab_id, DROP COLUMN IF EXISTS hsn_code;
DROP TABLE IF EXISTS inv_gst_slabs CASCADE;
