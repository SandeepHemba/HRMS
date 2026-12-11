-- Tier 2 of the attendance fallback: supervisors verify and enter attendance for direct reports.
INSERT INTO permissions (code, description) VALUES
    ('attendance.verify', 'Verify, add or correct the attendance of direct reports (supervisor, last 45 days, with a reason)')
ON CONFLICT (code) DO NOTHING;
INSERT INTO role_permissions (role, permission_code) VALUES ('SUPERVISOR', 'attendance.verify')
ON CONFLICT DO NOTHING;
