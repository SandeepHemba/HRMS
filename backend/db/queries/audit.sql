-- name: InsertAuditLog :exec
INSERT INTO audit_logs (
    company_id, actor_type, actor_user_id, actor_role, action,
    entity_type, entity_id, previous_values, new_values, reason,
    ip_address, user_agent, request_id
) VALUES (
    $1, $2, $3, $4, $5,
    $6, $7, $8, $9, $10,
    $11, $12, $13
);
