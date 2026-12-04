-- name: ListPermissionsForRole :many
SELECT permission_code FROM role_permissions WHERE role = $1 ORDER BY permission_code;
