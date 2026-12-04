DELETE FROM role_permissions WHERE permission_code LIKE 'leave.%';
DELETE FROM permissions WHERE code LIKE 'leave.%';
REVOKE DELETE ON att_daily FROM hrms_app;
DROP FUNCTION IF EXISTS seed_default_leave_types(uuid);
DROP TABLE IF EXISTS leave_ledger;
DROP FUNCTION IF EXISTS leave_ledger_immutable();
DROP TABLE IF EXISTS leave_days;
DROP TABLE IF EXISTS leave_applications;
DROP TABLE IF EXISTS holidays;
DROP TABLE IF EXISTS leave_types;
DROP TYPE IF EXISTS holiday_kind;
DROP TYPE IF EXISTS leave_txn;
DROP TYPE IF EXISTS leave_half;
DROP TYPE IF EXISTS leave_status;
DROP TYPE IF EXISTS leave_accrual;
-- NOTE: the 'LEAVE' value added to att_day_status cannot be dropped in PostgreSQL; it is harmless when unused.
