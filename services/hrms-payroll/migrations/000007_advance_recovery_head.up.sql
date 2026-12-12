-- payroll 000007_advance_recovery_head.up.sql
-- Salary and programme advances are deducted under their own head, apart from loan instalments.

-- For companies whose payroll was already initialised.
INSERT INTO salary_heads (company_id, code, name, head_type, calculation_type, is_taxable, is_pf_wage, is_esi_wage, is_pt_wage, display_order, is_system)
SELECT company_id, 'ADVANCE_DED', 'Advance Recovery', 'DEDUCTION', 'STATUTORY', false, false, false, false, 155, true
FROM payroll_settings
ON CONFLICT DO NOTHING;
