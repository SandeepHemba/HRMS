DELETE FROM role_permissions WHERE permission_code IN ('org.read','org.manage','employee.read','employee.read_team','employee.manage','attendance.self','attendance.team.read','attendance.read_all','attendance.regularize','attendance.approve');
DELETE FROM permissions WHERE code IN ('org.read','org.manage','employee.read','employee.read_team','employee.manage','attendance.self','attendance.team.read','attendance.read_all','attendance.regularize','attendance.approve');
DROP TABLE IF EXISTS employee_id_sequences;
DROP TABLE IF EXISTS employees;
DROP TABLE IF EXISTS shifts;
DROP TABLE IF EXISTS locations;
DROP TABLE IF EXISTS designations;
DROP TABLE IF EXISTS departments;
ALTER TABLE companies DROP CONSTRAINT IF EXISTS companies_reminder_before_absent,
    DROP CONSTRAINT IF EXISTS companies_absent_hours_range,
    DROP COLUMN IF EXISTS checkout_reminder_hours,
    DROP COLUMN IF EXISTS auto_absent_hours;
DROP TYPE IF EXISTS gender;
DROP TYPE IF EXISTS employee_status;
