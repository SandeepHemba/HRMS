# ENGINEERING_CONVENTIONS — HRMS

Adopted patterns (A#) and design rules to avoid known pitfalls (P#). Referenced from other docs.

## 1. Stack decisions
| Layer | Choice |
|---|---|
| Lang/API | Go 1.26, Gin |
| DB | PostgreSQL 17, sqlc (`sql_package: pgx/v5`), pgxpool, golang-migrate |
| Cache | Redis 7: rate-limit, role/permission cache (30 s), session denylist, locks |
| Bus | NATS JetStream + transactional outbox |
| Objects | MinIO |
| AuthN | in-app JWT (argon2id, short access + rotating refresh), optional TOTP |
| AuthZ | permission-code RBAC + data scopes; deny by default |
| Obs | zerolog JSON, request-id, Prometheus, optional otel |
| FE | React 19, TS, Vite, Tailwind, react-router, TanStack Query/Table, zod |
| Deploy | Docker Compose, multi-stage non-root images |
| Lint | golangci-lint v2 (standard + misspell, errcheck, govet, staticcheck), pre-commit |

## 2. Adopted patterns
| # | Pattern | HRMS use |
|---|---|---|
| A1 | Vertical slice `internal/<module>/{handler,service,routes,dto,model,mapper}` | each module |
| A2 | sqlc, queries per module, generated code committed, `make sqlc` | all data access |
| A3 | Uniform error envelope `{error:{code,message,details,request_id}}`, codes NOT_FOUND/BAD_REQUEST/UNAUTHORIZED/FORBIDDEN/CONFLICT/UNPROCESSABLE_ENTITY/RATE_LIMITED; request-id; cursor pagination; body limits | API contract |
| A4 | Transactional outbox + relay (claim, backoff, dead-letter, partial indexes) + DLQ replay | notifications, absent-marking, payroll events |
| A5 | Append-only audit log w/ entity/time indexes (**extended**: old/new values) | spec audit trail |
| A6 | Notification `dedup_key` | idempotent reminders |
| A7 | Email delivery + suppression tables | notification log |
| A8 | Scheduled-run table w/ idempotency key + checkpointing | scheduler |
| A9 | Redis role cache 30 s; tiered rate limits (reads/writes/public/auth per-IP & per-email) | RBAC perf, login protection |
| A10 | Soft delete + partial indexes `WHERE deleted_at IS NULL` | masters |
| A11 | Single-use invite tokens, history tables for membership changes | employee invites, assignment history |
| A12 | excelize (xlsx) + headless-Chrome PDF | exports, payslips (final choice W2 spike) |
| A13 | Multi-stage distroless Docker, healthchecks, log rotation, resource limits, runbooks | `deploy/` |
| A14 | Audience-split FE components (admin / supervisor / employee), shared data-table, export menu, toasts, theming | 3 dashboards |
| A15 | Hash-chained status history | optional tamper evidence |
| A16 | Pinned trusted proxies for correct client IP; fail-closed on authz dependency error | gateway/edge config |

## 3. Design rules (pitfalls avoided)
| # | Pitfall | Rule |
|---|---|---|
| P1 | Schema in two places (monolithic schema file + migrations) -> drift | **Ordered migrations only**; sqlc reads migrations; CI: fresh migrate == schema dump |
| P2 | Duplicate migration numbers | timestamped names; CI uniqueness check |
| P3 | UUID default added late by ALTER | default at creation; prefer UUIDv7 |
| P4 | Mixed drivers (`lib/pq` + `database/sql`) | pgx/v5 + pgxpool + `pgtype` only |
| P5 | Tenant isolation by app-layer `WHERE` only | **Postgres RLS** on `company_id` via `set_config('app.company_id')` per tx; per-table cross-tenant tests |
| P6 | Role enum in CHECK; role rename needed data migration | permission tables (`roles`,`permissions`,`role_permissions`,`user_roles`) |
| P7 | Async-only audit; nullable actor; no before/after | audit in same tx (trigger), then outbox mirror; REVOKE UPDATE/DELETE; monthly partitions |
| P8 | Logs, scan output, venvs, env files near repo | `.gitignore`, pre-commit secret/large-file hooks |
| P9 | Too many services for team size | **domain-grouped services** (7, not one per module): gateway, identity, workforce, time, payroll, operations, platform; see decision A1 |
| P10 | Fail-open authz when dependency disabled | deny by default |
| P11 | Docs scattered/stale | single `docs/`, ADR index, link-check in CI |
| P12 | Seeds/backfills mixed with schema | `db/seeds` idempotent; data-fix migrations labelled |
| P13 | Ad-hoc CHECK strings everywhere | lookup tables / PG enums for stable sets; CHECK for invariants only |
| P14 | No money/rounding policy | `NUMERIC(14,2)`, no float, per-head rounding rules |
| P15 | No business-date concept | `DATE` in company TZ (default Asia/Kolkata), UTC instants |
| P16 | Heavy FE bundle (3D/animation libs) | lean Vite bundle |

## 4. Net-new build (no prior art)
Payroll + statutory engine with effective-dated rules; attendance scheduler with 24 h-from-check-in monitor; inventory/uniform ledger + GST; approval workflow engine; company sign-up + GSTIN (needs Client's reference app); payslip PDF.
