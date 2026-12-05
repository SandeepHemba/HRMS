-- name: CreateDraftCompany :one
INSERT INTO companies (
    id, code, legal_name, trade_name, gstin, pan, gst_state_code,
    registered_address, city, pincode, contact_email, contact_mobile,
    gst_certificate_key, gst_certificate_name, gst_certificate_mime, gst_certificate_size,
    status, onboarding_token_hash, onboarding_expires_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7,
    $8, $9, $10, $11, $12,
    $13, $14, $15, $16,
    'DRAFT', $17, $18
)
RETURNING *;

-- name: ExpireDraftsByGSTIN :many
-- Expired onboarding drafts are closed (not deleted: audit rows reference them), which
-- frees the GSTIN for a fresh application. The stored certificate is detached; the
-- caller removes the object.
UPDATE companies c
SET status = 'REJECTED',
    rejection_reason = 'onboarding expired',
    onboarding_token_hash = NULL,
    onboarding_expires_at = NULL,
    gst_certificate_key = NULL
FROM (
    SELECT x.id, x.gst_certificate_key AS old_key
    FROM companies x
    WHERE x.gstin = $1 AND x.status = 'DRAFT' AND x.onboarding_expires_at < now()
    FOR UPDATE
) o
WHERE c.id = o.id
RETURNING c.id, o.old_key::text AS old_key;

-- name: GetCompanyByID :one
SELECT * FROM companies WHERE id = $1;

-- name: GetCompanyByCode :one
SELECT * FROM companies WHERE code = $1;

-- name: GetDraftCompanyByTokenForUpdate :one
SELECT * FROM companies
WHERE onboarding_token_hash = $1 AND status = 'DRAFT' AND onboarding_expires_at > now()
FOR UPDATE;

-- name: SubmitCompany :one
UPDATE companies
SET status = 'PENDING_APPROVAL',
    onboarding_token_hash = NULL,
    onboarding_expires_at = NULL,
    submitted_at = now()
WHERE id = $1 AND status = 'DRAFT'
RETURNING *;

-- name: DecideCompany :one
UPDATE companies
SET status = @status::company_status,
    approved_by = @decided_by,
    approved_at = now(),
    rejection_reason = sqlc.narg(rejection_reason)
WHERE id = @id AND status = 'PENDING_APPROVAL'
RETURNING *;

-- name: ListCompanies :many
SELECT * FROM companies
WHERE (sqlc.narg(status)::company_status IS NULL OR status = sqlc.narg(status)::company_status)
  AND status <> 'DRAFT'
ORDER BY created_at DESC
LIMIT @page_limit OFFSET @page_offset;

-- name: GetCompanyAdmin :one
SELECT * FROM users
WHERE company_id = $1 AND role = 'COMPANY_ADMIN'
ORDER BY created_at
LIMIT 1;
