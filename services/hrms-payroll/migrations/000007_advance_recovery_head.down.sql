-- payroll 000007_advance_recovery_head.down.sql
DELETE FROM salary_heads WHERE code = 'ADVANCE_DED' AND is_system;
