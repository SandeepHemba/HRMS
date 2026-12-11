-- Tier 3 of the attendance fallback: company admins enter, override and bulk-import attendance for anyone.
INSERT INTO permissions (code, description) VALUES
    ('attendance.manage', 'Add, override or bulk-import attendance for any employee and any past date (company admin)')
ON CONFLICT (code) DO NOTHING;
INSERT INTO role_permissions (role, permission_code) VALUES ('COMPANY_ADMIN', 'attendance.manage')
ON CONFLICT DO NOTHING;
