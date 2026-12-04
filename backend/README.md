# hrms backend (Go)

Modular monolith: `cmd/api` (REST) + `cmd/worker` (outbox relay, NATS consumers, housekeeping).
Stack: Go 1.26 · Gin · PostgreSQL 16 (RLS) · pgx/v5 + sqlc · golang-migrate · Redis · NATS JetStream · MinIO.

## Layout
```
cmd/{api,worker}
internal/
  config/            typed env config + startup validation
  platform/{postgres,redis,nats,minio,crypto,logger}
  middleware/        request-id, access log, recovery, headers, CORS, body limit, rate limit, auth_rls (JWT + Redis session + RBAC)
  httpx/             error envelope, binding
  audit/             in-transaction append-only audit writer
  outbox/            transactional outbox + relay
  auth/              login (email | employee id | mobile), refresh rotation, logout, TOTP
  company/           2-step onboarding (GSTIN, GST certificate), platform approval
  org/               departments, designations, locations, shifts
  employee/          employee master, ID generator, login account + temporary password, lifecycle
  attendance/        check-in/out sessions, 24 h auto-absent monitor, daily roll-up, regularization
  notify/            SMTP mailer + company and attendance e-mails
  server/            router assembly (httptest-able)
  db/                sqlc output (generated, committed)
db/{migrations,queries}
```

## Run (Docker)
```powershell
cd D:\HRMS\deploy
copy .env.example .env      # replace every CHANGE_ME
docker compose --profile dev up -d --build
```
API on `:8080`; MailHog UI on `:8025` (dev profile). Migrations run via the one-shot `migrate` service.

## Develop
```powershell
cd D:\HRMS\backend
go install github.com/sqlc-dev/sqlc/cmd/sqlc@latest
sqlc generate                         # after editing db/queries or db/migrations
go test ./...                         # unit tests
go test -tags integration ./...       # real PostgreSQL 16 (embedded, no Docker), miniredis, in-process NATS JetStream
```

## Tenancy & security model
- Every request transaction starts with `set_tenant_context(company, user, role, is_platform)`; RLS policies read those transaction-local settings. App role `hrms_app` is not owner and has no BYPASSRLS; `FORCE ROW LEVEL SECURITY` is on.
- `WithSystemTx` (pre-auth lookups, workers) is the only cross-tenant path; it is never used for handlers acting for a tenant user.
- `audit_logs`: append-only (trigger + no UPDATE/DELETE/TRUNCATE grant). Written in the same transaction as the change.
- Passwords Argon2id; TOTP secret AES-256-GCM (AAD-bound to the user); refresh tokens SHA-256 hashed, rotated, reuse revokes the family; access JWT (HS256, 15 min) is valid only while its Redis session key exists.
- PII helpers: `crypto.FieldCipher` for bank/government IDs (used by the employee module next); logger redacts secrets, PAN, Aadhaar patterns.

## Phase-1 API
| Method | Path | Auth |
|---|---|---|
| POST | `/api/v1/onboarding/company` (multipart: legal_name, trade_name, gstin, registered_address, city, pincode, contact_email, contact_mobile, gst_certificate) | public, 10/h/IP |
| POST | `/api/v1/onboarding/admin` (onboarding_token, full_name, email, mobile, password) | public |
| POST | `/api/v1/auth/login` (company_code, identifier, password, totp_code) | public, rate-limited |
| POST | `/api/v1/auth/refresh` | public |
| POST | `/api/v1/auth/logout`, GET `/api/v1/auth/me` | session |
| POST | `/api/v1/auth/totp/{setup,enable,disable}` | session (setup-restricted tokens allowed) |
| GET | `/api/v1/platform/companies[?status=]`, `/:id`, `/:id/gst-certificate` | PLATFORM_ADMIN |
| POST | `/api/v1/platform/companies/:id/{approve,reject}` | PLATFORM_ADMIN |
| GET | `/healthz`, `/readyz` | open |

Login needs `company_code` (returned by onboarding step 1) except for platform administrators.

## Conventions
- Migrations: `make migrate-new name=...` (timestamped up/down pair); each migration grants `hrms_app` explicitly. Never `UPDATE/DELETE` grants on audit tables.
- New tenant table checklist: `company_id NOT NULL`, ENABLE+FORCE RLS with the standard policy, grants, audit calls in services, integration test of cross-tenant denial.

## API (v1) - implemented so far
All responses use the error envelope `{"error":{"code","message","details","request_id"}}`. Bearer JWT unless noted.

| Area | Endpoints |
|---|---|
| Onboarding (public, rate-limited) | `POST /onboarding/company` (multipart, GST certificate) - `POST /onboarding/admin` |
| Platform admin | `GET /platform/companies` - `GET /platform/companies/:id` - `GET .../gst-certificate` - `POST .../approve` - `POST .../reject` |
| Auth | `POST /auth/login` - `/refresh` - `/logout` - `GET /auth/me` - `POST /auth/change-password` - `POST /auth/totp/{setup,enable,disable}` |
| Org masters (`org.read` / `org.manage`) | `GET/POST /org/{departments,designations,locations,shifts}` - `PUT /org/<kind>/:id` |
| Employees | `GET /employees/me` - `GET /employees` (`q`, `status`, `department_id`, `supervisor_id`, `page`, `page_size`) - `GET /employees/:id` - `POST /employees` - `PUT /employees/:id` - `POST /employees/:id/status` - `POST /employees/:id/reset-password` |
| Attendance | `POST /attendance/check-in` - `POST /attendance/check-out` - `GET /attendance/today` - `GET /attendance/me` - `GET /attendance/team` - `GET /attendance/auto-absent` |
| Regularization | `GET/POST /attendance/regularizations` - `POST .../:id/{approve,reject,cancel}` |

Behaviour worth knowing
- **Employee ID**: company template (default `{DESG}{YY}{SEQ:5}`; tokens `{COMP} {DESG} {DEPT} {LOC} {YYYY} {YY} {SEQ:N}`), counter per rendered prefix, atomic UPSERT, optional yearly reset. The ID is also the shop-floor login name.
- **New employees** get a random 12-character temporary password, returned once. Their token can only call `change-password`, `me` and `logout` until they set their own (`PASSWORD_CHANGE_REQUIRED`). Changing or admin-resetting a password revokes every session of that user.
- **Visibility**: admins see the company; supervisors see themselves and direct reports; employees see themselves. Out-of-scope ids answer 404.
- **24 h rule**: each check-in stores `deadline_at = check_in + auto_absent_hours` (default 24) and `reminder_at` (default 22 h). The worker monitor (`ATTENDANCE_MONITOR_INTERVAL`, default 30 s) sends the reminder, then marks the session `AUTO_ABSENT`, writes `att_auto_absent_log`, audits as SYSTEM and notifies employee + supervisor + admins. A check-out after the deadline enforces the rule itself if the worker is behind.
- **Overnight shifts** (D11): the business date is the date the shift started.
- **GPS** (D10): coordinates are stored only for locations with `capture_gps`, and never required.
- **Regularization**: employee requests within 14 days, supervisor (own reports) or admin decides, never the requester. Approval adds a `REGULARIZED` session, recomputes the day and marks the auto-absent log corrected.
- **Presigned downloads** are signed for `MINIO_PUBLIC_ENDPOINT` (browser-reachable), while the API talks to MinIO on `MINIO_ENDPOINT`.

Not built yet (planned): check-in reminder / missing-attendance / daily and monthly summary notifications from the D12 matrix, bulk employee import, leave, payroll.
