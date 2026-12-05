DELETE FROM role_permissions WHERE permission_code LIKE 'inventory.%';
DELETE FROM permissions WHERE code LIKE 'inventory.%';
DROP TABLE IF EXISTS inv_allocations, inv_employee_sizes, inv_entitlements, inv_stock_ledger, inv_stock_balance, inv_stores, inv_items, inv_item_groups CASCADE;
DROP FUNCTION IF EXISTS inv_ledger_immutable();
