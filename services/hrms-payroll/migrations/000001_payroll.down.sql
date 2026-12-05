DROP TRIGGER IF EXISTS att_daily_payroll_lock ON att_daily;
DROP FUNCTION IF EXISTS payroll_queue_late_attendance();
DROP FUNCTION IF EXISTS payroll_att_lop(text);
DROP TABLE IF EXISTS payroll_item_lines, payroll_items, payroll_arrears, payroll_runs, employee_tax_declarations,
    tax_slabs, tax_regime_params, statutory_configs, employee_salary_components, employee_salary_structures,
    employee_payroll_profiles, salary_heads, payroll_settings;
DELETE FROM role_permissions WHERE permission_code LIKE 'payroll.%';
DELETE FROM permissions WHERE code LIKE 'payroll.%';
