DELETE FROM role_permissions WHERE permission_code = 'fnf.manage';
DELETE FROM permissions WHERE code = 'fnf.manage';
DROP TABLE IF EXISTS fnf_settlements, fnf_encashment_rules, fnf_notice_policies;
DROP FUNCTION IF EXISTS fnf_settled_immutable();
DELETE FROM salary_heads WHERE code = 'INSURANCE_DED';
