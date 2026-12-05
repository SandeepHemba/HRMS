# PROJECT_PLAN — HRMS (16 weeks)

Refs: [ENGINEERING_CONVENTIONS](ENGINEERING_CONVENTIONS.md) · [DATABASE_DESIGN](DATABASE_DESIGN.md)
Repo: `D:\HRMS` (local) -> `https://github.com/SandeepHemba/HRMS` (remote; nothing pushed yet).
Contract: *Software Development Agreement – HRMS* (PDF in `D:\HRMS`, git-ignored: contains party/commercial data).

## 1. Assumptions / open items (resolve W1)
> Q1–Q14 answered in [DECISIONS.md](DECISIONS.md) (proposed, pending Client confirmation). Hard gates: **D5** payroll sample data, **D6** HR/CA statutory sign-off. Still open: SMTP, hosting, PDF branding, coordinator/UAT turnaround, languages, bulk import.
| # | Item | Default if unanswered |
|---|---|---|
| Q1 | Client's previous app: company sign-up + GST screens/fields  | std GSTIN form + state-code validation; admin approval of sign-up |
| Q2 | Tenancy: single deployment multi-company (SaaS-like) vs one company/deploy | multi-company via `company_id` + RLS (superset) |
| Q3 | Email provider (SMTP creds) | SMTP via env; MailHog in dev |
| Q4 | Payslip/report PDF engine | chromedp vs Go lib; decide W2 spike |
| Q5 | Statutory rule data (state PT/LWF slabs, min wages) source & sign-off | seed from govt notifications; Client HR signs off |
| Q6 | TDS: new/old regime, Form 16/24Q scope | calc + declarations + reports; no e-filing |
| Q7 | Auth: password only vs +TOTP | password + optional TOTP |
| Q8 | Hosting spec (CPU/RAM/disk, domain, TLS) | single Docker host 8 vCPU/16 GB |
| Q9 | Languages (i18n) | English only; i18n-ready keys |
| Q10 | Uniform "sales" scope & ledger depth (accounting-lite vs full) | party ledger + vouchers, no GL |
| Exclusions | mobile app, biometric, data migration, hosting/maintenance, AI/ML | out |

## 1a. Contract constraints (from Agreement)
| § | Term | Plan impact |
|---|---|---|
| 3.8.1 | Stack fixed: Go, Gin, Python, PG, sqlc, pgx, Redis, NATS, MinIO, React, TS, Vite, Tailwind, Docker | no core-stack deviation w/o change request; supporting libs OK w/ notice (3.8.2) |
| 3.8.3 | Python = scripting/automation/aux only; **no AI/ML** | `scripts/python` only |
| 3.8.5 | Docker delivery; Client hosts PG/Redis/NATS/MinIO | compose + sizing doc; Client bears infra cost (11.2) |
| 4.1 | 16 wks from Commencement (= 1st payment + initial project info) | W1 starts only on both; Client delays extend schedule (15.2) |
| 4.3 | Activity order adjustable, scope fixed | allows pulling items across weeks |
| 6.2 | Pay: 25% / 45% / 30%; 2nd at ~80% scope + demo; final at handover | **~80% demo gate at end W12–W13** (see §4); final needs acceptance |
| 7 | Client provides: requirements, sample employee/salary/statutory rules, coordinator, hosting, domain, 3rd-party accounts | W1 intake checklist (Q1–Q10) |
| 9 | Out-of-scope = written change request, charged separately | change-request log in `docs/CHANGE_LOG.md`; MoSCoW tags |
| 10 | UAT; Client accepts/lists defects within 7 working days; deemed accepted after +3 | UAT window W15–W16 sized to this |
| 12 | Confidentiality; DPDP Act 2023; sample/anonymised data for dev | synthetic seed data only; PII encryption; no prod data in repo |
| 13 | Source/admin creds transfer on full payment | handover gated on final payment |
| 14 | 30-day warranty from production deploy; statutory-rule changes excluded | post-W16 hypercare = warranty; rule changes = new work |
| 17.4 | **Client verifies payroll/statutory outputs before use** | payroll parity sign-off + disclaimer in UI/docs; explainable calc trace |
| 3.7 | Exclusions: mobile, biometric, data migration, hosting/maintenance | bulk import = admin xlsx upload only for *new* entry convenience; flag as optional, not migration |

## 2. Architecture
```
Browser (React SPA, Vite) ──HTTPS──> Nginx/Caddy ──> hrms-gateway ──> identity | workforce | time | payroll | operations (Go/Gin)
                                                    ├─ pgx pool ─> PostgreSQL 17 (RLS, audit trg)
                                                    ├─ Redis (sessions denylist, role/perm cache, rate-limit, asynq-style queues, locks)
                                                    ├─ NATS JetStream (events)
                                                    └─ MinIO (files, payslips, exports)
hrms-platform (Go) ── outbox relay + NATS consumers + housekeeping; hrms-time runs its own monitor/accrual jobs (SKIP LOCKED / idempotent, safe with several replicas)
scripts/python (aux: report builders, data seeders, statutory rule importers, ops scripts)
```
- **Service-oriented monorepo** (decision A1 in `docs/DECISIONS.md`, supersedes the monolith): `hrms-gateway`, `hrms-identity`, `hrms-workforce`, `hrms-time`, `hrms-payroll`, `hrms-operations`, `hrms-platform` + `hrms-web`; one Go module per service plus `shared/`. Packages `internal/<module>` w/ `handler|service`; services react to each other through NATS events and write only their own tables.
- Data access: sqlc (pgx/v5) per module `db/queries/<module>/*.sql`; migrations golang-migrate.
- Layers: handler (bind/validate/authz) → service (tx, rules, audit reason) → repo (sqlc).
- Tx helper: `WithTenantTx(ctx, companyID, userID, fn)` sets `app.company_id`, `app.user_id`, `app.request_id` → RLS + audit trigger.
- Errors: `httpx` envelope `{error:{code,message,details,request_id}}`; ids UUID; cursor pagination; `/api/v1`; OpenAPI 3.1 contract-first (`docs/openapi.yaml`, oapi-codegen types + TS client via openapi-typescript).
- AuthN: argon2id; access JWT 15 min (EdDSA) + rotating refresh (httpOnly cookie, hash in `iam_sessions`); Redis denylist; login rate-limit per IP+email; lockout; optional TOTP.
- AuthZ: permission codes `module.resource.action`; roles→perms (system roles Admin/Supervisor/Employee + custom); scope (`iam_user_scopes`); middleware `Require("payroll.run.approve")`; scope predicate injected into queries via `ScopeFilter`; Redis cache 30 s (A9); deny by default.
- Approvals: generic workflow engine (`wf_*`): leave, regularization, expense, loan, replacement, perf, F&F.
- Events (NATS subjects `hrms.<module>.<event>`): `attendance.checked_in`, `attendance.absent_auto_marked`, `leave.applied/approved`, `payroll.run.posted`, `notification.requested`, `report.requested`, … Outbox relay → JetStream (stream per domain, durable consumers, DLQ) per A4.
- Scheduler (worker): table `sys_scheduled_runs` idempotency key; Redis lock leader; jobs:
  | Job | Cadence | Action |
  |---|---|---|
  | `att.checkin_reminder` | per company configured time | no check-in by T → notify |
  | `att.checkout_reminder` | every 5 min | open sessions past shift end / T-before-deadline |
  | `att.auto_absent` | every 1–5 min | `SELECT … FROM att_sessions WHERE state='open' AND deadline_at<=now() FOR UPDATE SKIP LOCKED` → mark `AA`, log, audit, notify |
  | `att.missing_punch` / `att.regularization_reminder` | daily | |
  | `att.daily_summary` (sup/admin) | daily | |
  | `att.monthly_report` | 1st monthly | admin email + xlsx |
  | `lv.accrual` | monthly/yearly | ledger credits |
  | `lv.year_end` | FY end | carry/lapse |
  | `pay.reminders`, `ins.renewal`, `doc.expiry`, `inv.reorder`, `inv.replacement_due` | daily | |
  | `audit.partition` , `outbox.relay`, `outbox.dlq` | cron | |
- **24h auto-absent rule**: deadline = `check_in_at + auto_absent_hours` (stored `deadline_at`, not midnight). Reminder at `deadline − reminder_before_min`. Overnight shifts: session independent of calendar date; `business_date` = shift start date; exceptions via regularization. Edge: DST n/a (IST); clock skew → server time only; idempotent (`SKIP LOCKED`, state transition guarded); correction by Admin w/ reason → audit + `att_auto_absent_log`.
- Payroll engine: pure functions, deterministic, versioned.
  - Pipeline: lock attendance → payable days → structure/fixation resolve (priority: employee > project > location > dept > branch > designation > area) → earnings (formula DSL, topo-sorted, cycle detect) → statutory wage bases per head flags → EPF/EPS/EDLI, ESIC (ceiling + contribution-period rule), PT (state slab, gender, Feb adj), LWF (state, month list), Bonus, TDS (projected annual, regime, declarations, cess, rebate) → loans/advances/uniform/expense recoveries → net → rounding rules → snapshot rules JSON.
  - Effective-dated lookups by period end date ("as per rules applicable from their implementation dates"); arrears for retro changes.
  - Golden-file tests per statute; property tests (net = gross − ded); dry-run/preview; run states draft→calculated→approved→posted→locked; reversible until locked.
  - Formula DSL: arithmetic + `min max round if` + head refs; parsed to AST; no eval; unit-tested.
- Files: MinIO presigned PUT/GET, MIME+size allow-list, sha256, AV hook (clamd optional), bucket-per-env, key `company/{id}/{entity}/{uuid}`.
- Exports: xlsx (excelize), PDF (chosen engine); async `sys_export_jobs` for big sets; sync for small.
- Observability: zerolog JSON, request-id, otel traces (optional), Prometheus `/metrics`, health `/healthz /readyz`.
- Security: OWASP ASVS L2 checklist; CSP; CORS allow-list; body limits; SQLi via sqlc; field encryption; secrets via env/Docker secrets; dependency scan (govulncheck, npm audit, trivy).

## 3. Repo layout (target)
```
hrms-platform/
  shared/{config,boot,server,platform,middleware,httpx,audit,outbox,token,identity,events,recipients,db,queries,sqlc.yaml}
  services/{hrms-gateway,hrms-identity,hrms-workforce,hrms-time,hrms-payroll,hrms-operations,hrms-platform,hrms-web}/{cmd/server,app,internal/<module>,migrations,Dockerfile}
  tests/e2e
  frontend/{src/{app,routes,features/{admin,supervisor,employee,shared},components/{ui,table,form},lib/{api,auth,permissions},styles},index.html,vite.config.ts,tailwind.config.ts}
  scripts/{python/{seed_statutory.py,import_employees.py?,gen_demo_data.py},sh}
  deploy/{docker/{api.Dockerfile,worker.Dockerfile,web.Dockerfile},docker-compose.yml,docker-compose.dev.yml,nginx/,env.example,backup/}
  docs/
```
- Frontend stack: React 19 + TS + Vite + Tailwind; react-router; TanStack Query + Table; react-hook-form + zod; shadcn-style primitives ; recharts; permission-aware route guards/`<Can>`; role-based layout shells (Admin/Supervisor/Employee); responsive (mobile-first sidebars).
- Python: scripts only (statutory rule seeders, demo-data generators, ops/backup helpers); no runtime service dependency; no AI/ML.

## 4. Roadmap (16 wks)
Legend: BE backend · FE frontend · DB · QA · OPS · DOC. Exit = gate to next phase.

### Phase 1 — Month 1 (W1–W4): Foundations
| Wk | Deliverables |
|---|---|
| **W1** | Requirement workshops, resolve Q1–Q10, SRS sign-off; module/permission matrix; risk register; repo bootstrap (`backend` go mod, `frontend` vite, lint, pre-commit, CI pipeline [GitLab]); docker-compose dev stack (PG17, Redis, NATS-JS, MinIO, MailHog); ADRs 1–8 (monolith, sqlc/pgx, RLS, audit-in-tx, JWT, outbox, effective-dated rules, formula DSL) |
| **W2** | UI/UX: design tokens, component kit, wireframes → hi-fi for 3 dashboards (nav, tables, forms, approval inbox, payslip, attendance); clickable prototype review. DB: migrations framework, core DDL (iam, companies, masters skeleton, audit_log+trigger+partitions, files, outbox), RLS helper, `WithTenantTx`; PDF engine spike (Q4) |
| **W3** | Auth: login, refresh, logout, password reset, lockout, rate limits, TOTP optional; RBAC (perm seed, roles, scopes, middleware, cache); httpx errors/pagination; OpenAPI skeleton + TS client gen; FE shell: router, auth store, `<Can>`, layout shells, data-table, form kit, toasts |
| **W4** | Company sign-up + GST (per Q1) + admin approval; company profile; audit viewer API; notification service skeleton (templates, in-app, email via outbox→worker); scheduler framework (`sys_scheduled_runs`, leader lock); CI green (lint, vet, test, sqlc-diff, migration up/down, trivy); test strategy doc |
**Exit M1**: auth+RBAC+audit+tenancy demoable; design signed; infra reproducible with one `docker compose up`.

### Phase 2 — Month 2 (W5–W8): Admin masters, employees, uniform masters
| Wk | BE/DB | FE |
|---|---|---|
| **W5** | Masters CRUD: branch, dept, designation (+ID format), project, location, area, employee type, holiday list, shifts, attendance policy; generic master scaffolding (codegen template) | Admin master screens (reuse generic CRUD page) |
| **W6** | Salary heads, formulas DSL + validator, advance heads, expense categories (travel master), leave types/policies, insurance plans; statutory masters (EPF/ESIC/PT/LWF/Bonus/min-wage/gratuity/tax slabs) effective-dated + state/area; Python seeders `seed_statutory.py` | Statutory + salary-head UIs, effective-date timeline UI |
| **W7** | Employee: registration, ID generation, profile, KYC (encrypted), bank, statutory, documents (MinIO), assignments, transfer/promotion, status mgmt, joining/exit records; bulk import (xlsx) validator | Employee list/search/filter, wizard form, profile tabs, doc viewer |
| **W8** | Uniform masters: item group/category/item/variants, GST master (+HSN), stores, parties, size mgmt, entitlements, allocation basics; users/roles/permissions UI; supervisor scope assignment; company-wise data maintenance & login transactions report; **initial testing** (unit ≥70% on services, RLS cross-tenant tests, API contract tests) | Role/permission UI, uniform masters UI |
**Exit M2**: Admin can fully configure a company & onboard employees; statutory masters loaded; demo to Client; defect triage.

### Phase 3 — Month 3 (W9–W12): Dashboards, attendance, leave, payroll, expenses
| Wk | BE/DB | FE |
|---|---|---|
| **W9** | Attendance: check-in/out (`att_sessions`, `att_punches`), daily compute (late/early/OT/HD), shifts incl. overnight, regularization workflow, monthly summary, reports (emp/dept/project/location), period lock; Employee + Supervisor dashboard shells & scope enforcement | Emp check-in widget/history/regularize; Supervisor team attendance |
| **W10** | Reminders & notifications: all event types, admin-configurable (`m_notification_settings`), email templates, notification log w/ trigger event; scheduler jobs; **24h monitor + auto-absent** + reminder + audit + admin correction; supervisor/admin summaries & monthly reports; Leave: policies, accrual ledger, apply/approve/cancel, calendar, encashment, reports | Notification settings UI, alerts/inbox, leave screens (emp/sup/admin), leave calendar |
| **W11** | Payroll core: salary structures, fixation (scope rules), pay periods, run engine (earnings, PF, ESI, PT, LWF, bonus, TDS), adjustments, bonus/incentive, payslips (PDF, MinIO), bank advice, statutory return files (ECR etc.), TDS declarations; payroll reports | Payroll run wizard, review grid w/ drill-down trace, payslip viewer, tax declaration (emp) |
| **W12** | Loans/advances (schedule, EMI recovery in payroll), expense/reimbursement, travel (actual/per-km/fixed), program advances & adjustments; inventory transactions: purchase, sale, issue, return/exchange, damage/loss, stock ledger, vouchers (receipt/payment/adjust), ledger/receipts/payments/stock statements (date range), acknowledgement + replacement request (employee), uniform deduction → payroll; supervisor approvals for expense/loan/regularization/leave | Loan, expense, uniform screens (admin/emp/sup), reports w/ date range, xlsx/pdf export |
**Contract gate (§6.2): ~80% scope demo at end W12 -> triggers 2nd-stage payment milestone; demo script = Admin masters+employees, attendance+auto-absent, leave, payroll+payslip, loan/expense, uniform txns.**
**Exit M3**: end-to-end month cycle (attendance→leave→payroll→payslip) on pilot data; parity check vs Client's sample payroll (spreadsheet reconciliation, tolerance ₹0).

### Phase 4 — Month 4 (W13–W16): Remaining modules, hardening, UAT, go-live
| Wk | Deliverables |
|---|---|
| **W13** | Performance mgmt (cycles, goals, reviews, feedback, supervisor monitoring); insurance & group insurance (enroll, dependents, premium deduction, renewal alerts); full & final (exit workflow, clearance incl. uniform/loan recoveries, leave encash, gratuity, notice recovery, F&F statement PDF); announcements, HR tickets, doc access; FE for all |
| **W14** | Statutory reports (EPF ECR, ESIC, PT, LWF, Bonus, Form 16 / 24Q data, TDS records), employee & payroll report pack, annual salary statements; dashboards (KPIs, charts); global search; export hardening; **system integration** pass; perf tuning (EXPLAIN, indexes, N+1), caching |
| **W15** | **Testing**: functional regression (all modules), security (ASVS checklist, authz matrix test: role×endpoint, IDOR/scope tests, RLS tests, rate-limit, session, file upload), notification triggers, **24h timing** (fake clock tests, boundary: 23:59/24:00/24:01, reminder time, overnight shift, DST-free, clock skew, concurrent sweeps, duplicate sends), permission tests, load test (k6: 2k employees payroll < N min, 200 concurrent users), backup/restore drill; bug-fix sprint; UAT env + UAT script + data seeding; docs: tech doc, API ref, runbooks |
| **W16** | UAT (Client) + fixes; production deploy (Docker compose, TLS, env/secrets, backups, monitoring, log rotation), smoke tests, admin credentials handover, user guide (Admin/Supervisor/Employee, screenshots), training session, source handover, final report; 2-day hypercare |
**Exit**: UAT sign-off; prod live; deliverables 1–9 handed over.

## 5. Module build template (each module)
1. Migration + RLS + audit trigger + indexes → 2. sqlc queries → 3. service (tx, rules) + unit tests → 4. handler + OpenAPI + perm codes → 5. FE feature (list/detail/form/approval) → 6. integration tests (testcontainers PG/Redis/NATS) → 7. seed/demo data → 8. docs. DoD: lint/vet/test green, ≥70% service coverage (payroll/statutory ≥90%), audit rows verified, permission matrix test, a11y basic, responsive check.

## 6. Testing strategy
| Level | Tool | Focus |
|---|---|---|
| Unit | go test, vitest | formula DSL, statutory calc golden files, leave accrual, attendance compute |
| Integration | testcontainers (PG, Redis, NATS, MinIO) | repos, RLS, outbox, scheduler, audit trigger |
| Contract | OpenAPI validation (schemathesis/dredd-style) | API vs spec |
| E2E | Playwright | login, check-in, leave flow, payroll run, payslip, uniform issue |
| Time-based | injectable `Clock` interface + fake clock | 24h rule, reminders, month-end |
| Security | govulncheck, gosec, npm audit, trivy, ZAP baseline, authz matrix | |
| Perf | k6, pgbench, EXPLAIN gates | |
| UAT | scripted scenarios per dashboard | Client sign-off |

## 7. CI/CD & environments
- GitHub `SandeepHemba/HRMS`: feature branch -> PR (`gh`) -> squash-merge; `main` protected; no direct push. Commits anonymous (no AI/co-author trailers). Push/commit only on explicit instruction.
- Pipeline (GitHub Actions): lint(golangci, eslint, tsc) → test (unit+integration) → sqlc/migration drift check → build images → trivy → deploy dev (auto) / UAT (manual) / prod (manual tag).
- Envs: local compose · dev · UAT · prod. Config 12-factor via env; `deploy/env.example`; no secrets in repo (P8).
- Docker: multi-stage distroless images (api, worker, web[nginx static]); healthchecks; non-root; read-only FS; resource limits; `restart: unless-stopped`; log rotation.
- Compose services: `postgres`, `redis`, `nats`, `minio`(+init bucket), `api`, `worker`, `web`(nginx), `migrate`(one-shot), optional `mailhog`(dev), `prometheus/grafana`(opt).
- Backups: nightly `pg_dump` + WAL archive → MinIO/remote; MinIO versioning; quarterly restore drill; runbooks `docs/runbooks/`.

## 8. Risks
| Risk | Mitigation |
|---|---|
| Q1 reference app unavailable | W1 escalation; fallback default form |
| Statutory rule correctness (state-wise PT/LWF, TDS) | effective-dated data; Client HR/CA sign-off; golden tests from official examples; parallel run vs Client's current payroll |
| Scope breadth vs 16 wks | module template, generic master CRUD scaffolding, shared components; MoSCoW; weekly demo; freeze at W14 |
| 24h absent logic bugs | fake-clock tests, idempotent sweeps, dry-run mode flag per company, admin correction path |
| Data leakage across tenants/scopes | RLS + scope predicates + automated authz tests |
| Payroll rounding disputes | rules snapshot + trace per line + documented rounding policy |
| Email deliverability | SMTP config doc, SPF/DKIM guidance, retry + suppression |
| Client-side hosting delays | early env spec (Q8), image tars + compose offline install path |
| Aadhaar/PII compliance | encryption, masking, minimal retention, access logs |

## 9. Deliverables map
| # | Deliverable | Where |
|---|---|---|
| 1 | Web app, 3 dashboards | `services/hrms-web/`, `services/hrms-*` |
| 2 | Integrated DB | `services/*/migrations`, `docs/DATABASE_DESIGN.md` |
| 3 | RBAC | `iam`, permission matrix doc |
| 4 | All scope modules + tests | §4 |
| 5 | Docker deployment | `deploy/` |
| 6 | Source + project files | repo |
| 7 | Technical docs | `docs/` (arch, API, runbooks) |
| 8 | User guidance + handover | `docs/user-guide/`, training |
| 9 | Admin credentials | secure handover at W16 |

## 10. Immediate next actions (post-approval)
1. Client answers Q1–Q10.
2. Bootstrap backend/frontend/deploy skeleton + CI (W1).
3. Create ADR set; freeze permission matrix.
4. Start W2 migrations (iam, companies, audit_log).
