-- payroll 000002_finance.down.sql
DELETE FROM role_permissions WHERE permission_code LIKE 'finance.%';
DELETE FROM permissions WHERE code LIKE 'finance.%';
DROP TABLE IF EXISTS expense_claim_lines, expense_claims, program_advances, expense_heads, finance_recoveries, loan_repayment_schedule, employee_loans, loan_advance_heads;
