# HRMS backend (Go services)

Service-oriented monorepo behind one gateway. Stack: Go 1.26 · Gin · PostgreSQL 16 (RLS) · pgx/v5 + sqlc · golang-migrate · Redis · NATS JetStream · MinIO.

## Services
| Service | Port | Owns | Routes (via gateway `:8080`) |
|---|---|---|---|
| `hrms-gateway` | 8080 | edge: request id, secure headers, CORS, body limit, reverse proxy | all `/api/v1/*` |
| `hrms-identity` | 8081 | users, sessions, TOTP, companies, onboarding, permissions | `/auth`, `/onboarding`, `/platform` |
| `hrms-workforce` | 8082 | departments, designations, locations, shifts, employees | `/org`, `/employees` |
| `hrms-time` | 8083 | attendance, regularization, leave, holidays, ledger; jobs: 24 h monitor, accrual, default leave types | `/attendance`, `/leave` |
| `hrms-payroll` | 8085 | salary heads/structures, statutory + tax masters, payroll runs, payslip PDFs, exports, TDS declarations | `/admin/payroll`, `/payroll` |
| `hrms-operations` | 8086 | uniform and inventory: item masters, stores, append-only stock ledger, entitlements, allocations, employee sizes (performance, insurance, announcements, tickets follow) | `/admin/inventory`, `/inventory` |
| `hrms-platform` | 8084 (health only) | outbox relay, notification consumers (SMTP), housekeeping | - |

- The gateway is the only published port. Services still verify the JWT and the Redis session themselves (defence in depth); they trust only the gateway's `X-Forwarded-For` (`TRUSTED_PROXIES`).
- One PostgreSQL with RLS. Each service has its own migrations folder and its own `schema_migrations_<service>` table, applied in dependency order: identity -> workforce -> time.
- Cross-service reads of workforce reference data (employees, shifts, locations) use the shared sqlc layer inside the caller's transaction so row locks stay correct (`GetEmployeeForUpdate`); a service writes only its own tables, except workforce provisioning the employee's login user. Cross-service reactions use events: `hrms.company.approved` -> hrms-time seeds the default leave types (plus an idempotent sweep).

## Layout
```
shared/            module github.com/SandeepHemba/HRMS/shared
  config/ boot/ server/        env config, process bootstrap, engine + probes
  platform/{postgres,redis,nats,minio,crypto,logger}
  middleware/ httpx/ audit/ outbox/ token/ identity/ events/ recipients/ timeutil/ testutil/
  db/ queries/ sqlc.yaml       sqlc output (generated, committed) and its queries
services/hrms-<name>/
  cmd/server/main.go           thin main
  app/                         exported assembly used by main and by tests/
  internal/<module>/           handlers, services, jobs
  migrations/                  this service's *.up/down.sql
  Dockerfile                   build context = repository root
tests/e2e/                     gateway + identity + workforce + time on an embedded Postgres
```

## Run (Docker)
```powershell
cd D:\HRMS\deploy
copy .env.example .env      # replace every CHANGE_ME
docker compose --profile dev up -d --build
```
Gateway on `:8080`; MailHog UI on `:8025` (dev profile). Migrations run via the one-shot `migrate-identity`, `migrate-workforce`, `migrate-time` services.

## Develop
```powershell
cd D:\HRMS
go install github.com/sqlc-dev/sqlc/cmd/sqlc@latest
make sqlc                    # after editing shared/queries or any service migration
make test                    # unit tests
make test-all                # + integration tests: embedded PostgreSQL 16, miniredis, in-process NATS JetStream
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
| Leave types / holidays | `GET/POST /leave/types` - `PUT /leave/types/:id` - `GET/POST /leave/holidays?year=` - `DELETE /leave/holidays/:id` |
| Leave requests | `POST /leave/applications/preview` - `POST/GET /leave/applications` - `POST .../:id/{approve,reject,cancel}` |
| Leave balances | `GET /leave/balances?year=&employee_id=` - `POST /leave/balances/adjust` (admin) |
| Regularization | `GET/POST /attendance/regularizations` - `POST .../:id/{approve,reject,cancel}` |

Behaviour worth knowing
- **Employee ID**: company template (default `{DESG}{YY}{SEQ:5}`; tokens `{COMP} {DESG} {DEPT} {LOC} {YYYY} {YY} {SEQ:N}`), counter per rendered prefix, atomic UPSERT, optional yearly reset. The ID is also the shop-floor login name.
- **New employees** get a random 12-character temporary password, returned once. Their token can only call `change-password`, `me` and `logout` until they set their own (`PASSWORD_CHANGE_REQUIRED`). Changing or admin-resetting a password revokes every session of that user.
- **Visibility**: admins see the company; supervisors see themselves and direct reports; employees see themselves. Out-of-scope ids answer 404.
- **24 h rule**: each check-in stores `deadline_at = check_in + auto_absent_hours` (default 24) and `reminder_at` (default 22 h). The hrms-time monitor (`ATTENDANCE_MONITOR_INTERVAL`, default 30 s) sends the reminder, then marks the session `AUTO_ABSENT`, writes `att_auto_absent_log`, audits as SYSTEM and notifies employee + supervisor + admins. A check-out after the deadline enforces the rule itself if the worker is behind.
- **Overnight shifts** (D11): the business date is the date the shift started.
- **GPS** (D10): coordinates are stored only for locations with `capture_gps`, and never required.
- **Regularization**: employee requests within 14 days, supervisor (own reports) or admin decides, never the requester. Approval adds a `REGULARIZED` session, recomputes the day and marks the auto-absent log corrected.
- **Presigned downloads** are signed for `MINIO_PUBLIC_ENDPOINT` (browser-reachable), while the API talks to MinIO on `MINIO_ENDPOINT`.

Leave
- **Types** are per company (CL, SL, EL, LWP are seeded on company approval): paid or not, tracked (balance enforced) or unlimited, `YEARLY` / `MONTHLY` accrual, carry-forward cap, half days, gender restriction, max consecutive days, optional sandwich rule (weekly offs between two leave days count).
- **Counting**: public holidays are never charged; weekly offs come from the employee's shift; a request cannot span two calendar years or be back-dated more than 30 days.
- **Balance** is an append-only ledger (`leave_ledger`, updates and deletes blocked by trigger). Applying reserves the days at once (DEBIT), rejecting or cancelling credits them back, so pending requests can never over-commit a balance. Overlap is impossible by construction (unique half-day slot per employee and date).
- **Accrual job** (hrms-time, hourly, idempotent): yearly grants pro-rated by joining month to the nearest half day, monthly accrual caught up to the current month, and at year end the old balance is lapsed and up to `carry_forward_max` is carried in.
- **Approval** mirrors regularization: direct supervisor or admin, never the requester. Approved full days write `LEAVE` rows into the attendance roll-up; cancelling removes them. The owner can cancel pending requests and approved ones that have not started; the admin can cancel any live one with a reason.

Not built yet (planned): check-in reminder / missing-attendance / daily and monthly summary notifications from the D12 matrix, bulk employee import, supporting documents on leave (e.g. medical certificates), leave encashment, payroll.


## Payroll (`hrms-payroll`, via gateway)
All money is integer paise (`*_paise`). Errors use `{error:{code,message,details,request_id}}`.

Admin (`/api/v1/admin/payroll`, `payroll.*` permissions)
| Area | Endpoints |
|---|---|
| Settings | `GET/PUT /settings` (`days_basis, rounding_mode, attendance_cutoff_day, default_tax_regime, ot_multiplier_bp`) |
| Heads | `GET/POST /heads` - `PUT/DELETE /heads/:id` - `POST /heads/validate-formula` (`{expression, sample{CODE:paise}}`) |
| Statutory / tax | `GET/POST /statutory` - `PUT /statutory/:id` - `GET /tax-slabs?financial_year=` - `POST /tax-slabs` - `PUT /tax-slabs/:id` - `PUT /tax-params` |
| Structures | `GET/POST /employees/:id/structure` - `POST /employees/:id/structure/preview` - `GET/PUT /employees/:id/profile` |
| TDS | `GET /tds-declarations?status=&financial_year=` - `POST /tds-declarations/:id/verify` (`{status,remarks}`) |
| Runs | `POST /runs/preview?lines=true` - `GET/POST /runs` (`{month,year}`) - `GET /runs/:id?lines=true` - `GET /runs/:id/items/:item` - `POST /runs/:id/{process,lock,mark-paid}` |
| Exports | `GET /runs/:id/export/{register,statutory,tds-24q}?format=csv\|xlsx` |
| Arrears | `GET /arrears?status=` |

Employee (`/api/v1/payroll`, `payroll.self.view`): `GET /my-structure` - `GET /my-payslips` - `GET /my-payslips/:id` - `GET /my-payslips/:id/pdf` (`{url,expires_at,filename}`, presigned MinIO) - `GET/POST /my-tax-declaration` (`{regime, financial_year?, declarations{sec_80c_paise,sec_80d_paise,nps_80ccd1b_paise,hra_rent_annual_paise,hra_metro,other_paise}}`).

Run lifecycle: `POST /runs` -> DRAFT (re-POST regenerates) -> `/process` -> PROCESSED (freezes attendance) -> `/lock` -> LOCKED (payslip PDFs at `{company_id}/payslips/{year}/{month}/{employee_code}.pdf`, `hrms.payroll.payslip_ready` events, arrears applied) -> `/mark-paid` -> PAID. One open run at a time; settings/heads/statutory/tax edits are blocked while a run is open. Attendance edits inside a processed/locked cutoff window queue arrears into the next run.

### Payroll UI (`services/hrms-web`, `src/pages/payroll/`)
| Route | Role | Screen |
|---|---|---|
| `/admin/payroll/setup` | COMPANY_ADMIN | Tabs: pay-cycle settings; salary heads with formula builder (insert head codes, validate against a sample value); statutory rules (JSON editor, paise); tax slabs and regime parameters per financial year |
| `/admin/payroll/salary` | COMPANY_ADMIN | Employee list; dialog with salary structure (components, effective date, preview before save, revision history) and payroll profile (PAN, UAN, ESIC, state, bank; account number is write-only, only the last 4 digits come back) |
| `/admin/payroll/runs` | COMPANY_ADMIN | Run list and 2-step New run wizard (month/year, then a non-persisting preview with totals and skipped employees) |
| `/admin/payroll/runs/:id` | COMPANY_ADMIN | Totals, per-employee table and breakup, Process / Re-process / Lock / Mark paid with confirmation, Reports menu (register, statutory, TDS 24Q as CSV or XLSX) |
| `/admin/payroll/tds` | COMPANY_ADMIN | Declaration queue (default pending); verify, or reject with required remarks |
| `/employee/payslips` | EMPLOYEE, SUPERVISOR | Payslip cards, breakup dialog, PDF via presigned link |
| `/employee/salary` | EMPLOYEE, SUPERVISOR | Own salary structure and tax declaration (regime, 80C, 80D, NPS, rent, metro flag) with a NEW vs OLD tax comparison |

Frontend notes
- API client and types: `src/lib/api/payroll.ts`. Money helpers: `src/lib/money.ts` (display from paise, rupee strings parsed to paise with integer maths, no floats).
- Report downloads use `fetch` with the bearer token and save a blob; a plain link would not carry the token.
- Payslip PDFs open through the presigned MinIO URL (`MINIO_PUBLIC_ENDPOINT`), which expires shortly.
- Layout verified at 1440 and 320 px: no horizontal scroll on any payroll page or dialog.

## Operations: uniform and inventory (`hrms-operations`, via gateway)
Quantities are integers; money is paise (`unit_cost_paise`). Errors use the standard envelope. Sizes are upper-cased; items without sizes use `size: ""`.

Admin (`/api/v1/admin/inventory`; `inventory.manage` for masters and stock, `inventory.issue` for allocations and sizes; reads need either)
| Area | Endpoints |
|---|---|
| Masters | `GET/POST /groups` - `PUT /groups/:id` (`code`, `name`, `is_active`) - `GET/POST /items` - `PUT /items/:id` (`code,name,item_type UNIFORM\|ACCESSORY\|PPE\|OTHER,group_id?,uom,hsn_code?,size_applicable,sizes[],unit_cost_paise,reorder_level,is_active`) - `GET/POST /stores` - `PUT /stores/:id` (`code,name,location_id?`) |
| Stock | `POST /stock/receipts` (`store_id,item_id,size,qty,unit_cost_paise,supplier,invoice_no,date,note`) - `POST /stock/adjustments` (signed `qty`, `reason` required) - `GET /stock?store_id=&item_id=` (rows carry `item_total`, `reorder_level`, `low`) - `GET /stock/ledger?store_id=&item_id=&from=&to=` (latest 500) |
| Entitlements | `GET/POST /entitlements` (`designation_id,item_id,qty,cycle_days`; posting again updates) - `DELETE /entitlements/:id` |
| Allocations | `GET /allocations?employee_id=&status=` - `POST /allocations` (`employee_id,item_id,store_id,size,qty,issue_date?,note`) - `POST /allocations/:id/return` (`qty` (0 = all still out), `action RESTOCK\|SCRAP`, `note`) |
| Sizes | `GET/PUT /employees/:id/sizes` (`{sizes:[{size_key,size}]}`) |

Slice 2 admin additions (`inventory.vouchers.manage` for slabs, parties, vouchers and waivers; `inventory.reports.view` for statements; `inventory.requests.review` for approve/reject; reads accept the matching permission)
| Area | Endpoints |
|---|---|
| GST slabs | `GET/POST /gst-slabs` - `PUT /gst-slabs/:id` (`name,hsn_code?,rate_bps 0-4000,is_active`). Groups take `gst_slab_id,hsn_code`; items take `gst_slab_id,hsn_code`. Effective slab: item, else group, else exempt; HSN: item, else slab, else group |
| Parties | `GET /parties?party_type=SUPPLIER\|EMPLOYEE` - `POST/PUT /parties` for suppliers (`name,gstin?,state_code,contact_phone,contact_email,address`; the GSTIN's first two digits must equal `state_code`). Employee parties are created automatically on first issue/sale |
| Vouchers | `GET /vouchers?voucher_type=&party_id=&from_date=&to_date=` - `GET /vouchers/:id` (with lines) - `POST /vouchers` (`voucher_type PURCHASE\|SALE\|RECEIPT\|PAYMENT`, `voucher_date,party_id`; PURCHASE/SALE: `store_id,invoice_number,place_of_supply?,lines[{item_id,size,qty,rate_paise}]`; RECEIPT/PAYMENT: `amount_paise,payment_mode,ref_voucher_id?`). ISSUE, RETURN and ADJUSTMENT vouchers are written by issue, return, receipt and adjustment calls. Numbers run per company and type (`PUR-00001`, `SALE-00001`, `ISS-`, `RET-`, `REC-`, `PAY-`, `ADJ-`) |
| Statements | `GET /statements/:kind?from_date=&to_date=&party_id=&store_id=&format=json\|csv\|xlsx`, kind = `party-ledger` (needs `party_id`; opening, debit, credit, running balance `Dr/Cr`) - `receipts` - `payments` - `stock` (opening, in, out, closing, weighted-average valuation) - `gst-purchase` - `gst-sales` (HSN-wise and tax-slab-wise tables). JSON is `{title,tables:[{name,header,rows}]}` |
| Replacements | `GET /replacement-requests?status=` - `POST /replacement-requests/:id/approve` (`is_chargeable?,charge_amount_paise?,issue_replacement,store_id,review_notes`) - `POST /replacement-requests/:id/reject` (`review_notes` required) |
| Recoveries | `GET /recoveries?status=&employee_id=` - `POST /recoveries/:id/waive` (`reason` required; blocked while an open payroll run holds it). Returns also accept `chargeable` and `amount_paise` on SCRAP to raise a recovery |

Employee (`/api/v1/inventory`, `inventory.self.view`): `GET /my-allocations?status=` (rows carry `confirmed_at`) - `POST /my-allocations/:id/confirm` - `GET/PUT /my-sizes` - `GET/POST /my-replacement-requests` (`allocation_id,qty,reason WORN_OUT\|DAMAGED\|LOST\|SIZE_CHANGE,requested_size,note`; one open request per allocation, `409` otherwise) - `GET /my-recoveries`.

Rules
- The stock ledger is append-only (a trigger rejects UPDATE and DELETE); each movement also updates `inv_stock_balance`, which can never go below zero (`409` "not enough stock").
- Issuing needs an active employee and sets `next_replacement_date` from the designation entitlement's `cycle_days` when one exists. RESTOCK returns re-enter stock; SCRAP returns only close the allocation.
- Tax: `tax = (taxable x rate_bps + 5000) / 10000` (half-up paise) per voucher line. When the place of supply equals the company's GST state (from its GSTIN) the tax splits `cgst = tax/2`, `sgst = tax - cgst` (the odd paisa goes to SGST); otherwise it is IGST. Only PURCHASE and SALE carry tax. Vouchers, voucher lines and the party ledger are append-only like the stock ledger.
- Party ledger: PURCHASE and RECEIPT credit the party, SALE and PAYMENT debit it; balance is debits minus credits.
- Payroll hook: payroll reads pending rows of `inv_salary_recoveries` (SCRAP_RETURN, CHARGEABLE_REPLACEMENT) into the `UNIFORM_DED` head. A draft run reserves the amount actually deducted (`reserved_paise`, `payroll_run_id`; regenerating releases and re-reserves); locking the run moves it to `recovered_paise` and marks the recovery DEDUCTED once fully recovered, otherwise it stays PENDING for the next run.
- Deferred to later operations work: performance, insurance, announcements and tickets.

### Inventory UI (`services/hrms-web`, `src/pages/inventory/`)
Admin (COMPANY_ADMIN), under the "Uniform & Inventory" menu: `/admin/inventory/masters` (items, groups, stores, GST slabs, suppliers) - `/stock` (balances, receive/adjust, ledger) - `/issue` (per-employee issue, return RESTOCK or SCRAP with optional charge, sizes; entitlements by designation) - `/requests` (replacement review with chargeable toggle and optional immediate issue; salary recoveries with waive) - `/vouchers` (post purchase, sale, receipt, payment; view tax split) - `/statements` (party ledger, receipts, payments, stock, GST purchase and sales registers with date range and CSV/Excel download). Employees and supervisors: `/employee/uniforms` (issued items with receipt confirmation, replacement requests, deductions, sizes). Money is held as paise and converted only at the input/display edge (`lib/money.ts`); tax, balances and statement figures always come from the server.

## Loans, advances and expenses (`hrms-payroll`, via gateway)
Admin (`/api/v1/admin/payroll`): `GET/POST /loan-heads` - `PUT /loan-heads/:id`; `GET/POST /expense-heads` - `PUT /expense-heads/:id`; `GET /loans` - `GET /loans/:id` (with EMI schedule) - `POST /loans/:id/decide` (approve/reject) - `POST /loans/:id/disburse` - `POST /loans/:id/installments/:no/skip` - `POST /loans/:id/prepay` (part or foreclose); `GET /program-advances` - `POST /program-advances/:id/decide` - `POST /program-advances/:id/settle`; `GET /expense-claims` - `GET /expense-claims/:id` - `POST /expense-claims/:id/decide` - `POST /expense-claims/:id/reimburse` (payment reference); `GET /receipts/:id` (presigned MinIO link).
Supervisor (team scope): `GET /loans|program-advances|expense-claims` (+ `/:id`) and `POST .../:id/review` (recommend or reject). Employee: `GET /loan-heads|expense-heads`, `GET/POST /my-loans`, `GET/POST /my-advances`, `GET/POST /my-claims`, `POST /my-claims/:id/submit`, `POST /my-claims/:id/lines/:line/receipt` (multipart; stored in MinIO).
Flow: employee applies -> supervisor reviews -> admin decides -> admin disburses. Approved loans generate an EMI schedule; each locked payroll run deducts due EMIs through the `LOAN_DED` head (reserved at draft, finalised at lock, same pattern as uniform recoveries) and the loan closes automatically when the last EMI is paid. Skipped EMIs move to the end. Per-km expense lines compute `km x rate` from the expense head.

## Inventory exchange and damage/loss (`hrms-operations`)
`POST /admin/inventory/allocations/:id/damage-loss` (`kind DAMAGED|LOST, qty (0 = all), chargeable, amount_paise, note`) - `POST /admin/inventory/allocations/:id/exchange` (`qty (0 = all), new_size, return_condition RESTOCK|SCRAP, chargeable, amount_paise, note`; the replacement is issued in the same size-changed form from the allocation's store) - `POST /admin/inventory/stock/write-offs` (`store_id, item_id, size, qty, reason`). New voucher types `EXCHANGE` (`EXC-`) and `DAMAGE_LOSS` (`DML-`); chargeable amounts raise salary recoveries (`DAMAGE_LOSS`, `EXCHANGE`) picked up by the `UNIFORM_DED` head.

## Administration (identity and workforce)
Users and roles (`user.read` / `user.manage`): `GET /admin/users?role=&locked=&q=` - `PUT /admin/users/:id/role` (revokes the user's sessions; cannot change own role, last admin, or a supervisor with reports) - `POST /admin/users/:id/unlock` - `POST /admin/users/:id/reset-password` (temporary password shown once) - `POST /admin/users/:id/totp/disable` (reason required) - `GET /admin/roles` (role, user count, permissions). Audit (`audit.read`): `GET /admin/audit-logs?from_date=&to_date=&actor_user_id=&entity_type=&action=&q=&page=` - `GET /admin/audit-logs/facets`.
Bulk employee import (`employee.manage`): `GET /employees/bulk-import/template` - `POST /employees/bulk-import?mode=preview|commit` (multipart CSV, up to 500 rows / 1 MB). Preview writes nothing and lists per-row errors; commit creates each valid row in its own transaction with generated employee IDs and one-time temporary passwords.

## People, insurance and support (`hrms-operations`) and full & final (`hrms-payroll`)
Permissions: `perf.manage|team|self`, `insurance.manage|self`, `announcement.manage|read`, `ticket.manage|self`, `document.manage|self`, `fnf.manage`. List endpoints paginate with `page`/`page_size` (default 20, max 100).
Performance. Admin (`/admin/people/performance`): `GET|POST /cycles` - `GET|PUT /cycles/:id` - `POST /cycles/:id/activate|close` - `GET /cycles/:id/overview`. Activating a cycle creates a review for every non-exited employee, reviewer = their supervisor; deadlines are enforced. Supervisor (`/people/team/performance[?cycle_id]`): `POST /people/team/goals` - `PUT /people/team/goals/:id` (total weightage per employee and cycle is capped at 100) - `POST /people/team/reviews/:id/score` (rating 1-5, feedback; the manager rating is the final rating). Employee: `GET /people/performance` - `PUT /people/performance/goals/:id/progress` - `POST /people/performance/cycles/:id/self-review`. Manager feedback stays hidden from the employee until the review is COMPLETED.
Insurance. Admin (`/admin/people/insurance`): `GET|POST /policies` - `PUT /policies/:id` - `GET|POST /enrollments` - `POST /enrollments/:id/cancel`. Employee: `GET /people/insurance` - `PUT /people/insurance/:id/nominee`. One active enrolment per employee and policy; the monthly premium is deducted through the `INSURANCE_DED` head in payroll.
Announcements, tickets, documents. Admin: `GET|POST /admin/people/announcements` - `PUT /:id` - `POST /:id/withdraw`; `GET /admin/people/tickets[?status&category]` - `GET /tickets/:id` - `POST /tickets/:id/messages` (multipart, optional attachment) - `PUT /tickets/:id` (status/priority/assignee) - `GET /tickets/:id/attachment` (presigned); `GET /admin/people/documents` - `GET /documents/:id/url` - `POST /documents/:id/verify|unverify` - `GET /admin/people/employee-documents/:employee_id`. Employee: `GET /people/announcements` - `GET|POST /people/tickets` (TKT-000001 numbering) - `GET /people/tickets/:id` - `POST /people/tickets/:id/messages` - `POST|GET /people/tickets/:id/attachment` - `GET|POST /people/documents` - `GET /people/documents/:id/url` - `DELETE /people/documents/:id` (unverified only). Uploads accept PDF, PNG and JPEG up to 5 MB (extension and content sniffed).
Full & final (`/admin/fnf`, `fnf.manage`): `GET /` - `POST /` (employee_id, last_working_day, exit_reason, notice_served_days?, encashment_basis BASIC_26|GROSS_30, manual_adjustment_paise, manual_adjustment_reason) - `GET|PUT /:id` (recalculate while not settled) - `POST /:id/approve` - `POST /:id/settle` - `GET /:id/pdf` (presigned); `GET|PUT /notice-policies[/:designation_id]` - `GET|PUT /encashment-rules[/:leave_type_id]`. Settle recalculates and returns 409 if totals changed, refuses while payroll deductions are reserved or the employee has active direct reports, closes loans, advances and recoveries, marks the employee EXITED, disables the login, revokes sessions and stores the PDF statement.

### People UI (`services/hrms-web`, `src/pages/people/`)
Admin: `/admin/performance`, `/admin/insurance`, `/admin/announcements`, `/admin/tickets`, `/admin/documents`, `/admin/fnf`. Supervisor: `/supervisor/performance`. Employee and supervisor self-service: `/employee/performance|insurance|documents|announcements|tickets`.

## Statutory reports, annual statements, dashboards and search (`hrms-payroll`, via gateway)
All amounts are integer paise in JSON; CSV/XLSX/PDF show rupees. Every download is audited as `payroll.export`.
- `GET /admin/payroll/runs/:id/export/:type` (`payroll.runs.process`): `type` is one of `epf-ecr`, `esic`, `pt-lwf` (state-wise), plus the existing `form24q`, `statutory`, `register`. `format` is `csv` (default), `xlsx` or, for `epf-ecr` only, `txt` (EPFO upload layout, `#~#` separator, whole rupees; EPS and EDLI wages capped at Rs 15,000). ESIC rows carry reason code 1 (on leave) or 2 (left service) when days paid is zero.
- `GET /admin/payroll/reports/bonus?fy=2026-27&format=csv|xlsx` (`payroll.runs.process`): statutory bonus register, accrued by payroll against bonus paid, per employee.
- `GET /admin/payroll/employees/:id/annual-statement?fy=&format=json|csv|pdf` (`payroll.runs.process`) and `GET /payroll/annual-statement?fy=&format=` (own statement, `payroll.self.view`): month-by-month earnings, deductions and TDS from LOCKED/PAID runs, totals by head and a Form 16 Part B summary (new/old regime figures from the last run's TDS snapshot). It is a payroll summary, not the TRACES-issued Form 16. `fy` defaults to the current Indian financial year.
- `GET /dashboard/summary` (any signed-in company user): role-scoped KPIs. Admin: headcount, today's attendance, pending approvals (leave, regularization, loans, advances, expenses, replacements, open tickets), latest payroll, appraisal progress. Supervisor: the same for direct reports only. Employee: loan outstanding, pending expense claims, urgent announcements, open tickets. "Today" uses the company timezone.
- `GET /search?q=` (min 2 characters, `%`/`_` escaped): role-scoped results grouped as employees, tickets, announcements and pages. Admin searches everyone; a supervisor only direct reports; an employee only their own tickets and announcements and the pages their role may open.

### Reports UI (`services/hrms-web`)
Admin: `/admin/payroll/reports` (By payroll run / By financial year tabs). Employee: `/employee/payslips?tab=annual`. Dashboards at `/admin`, `/supervisor`, `/employee` read `/dashboard/summary`. The Topbar search opens with Ctrl/Cmd+K.

## Attendance fallback: supervisor verification and admin / client entry (`hrms-time`, via gateway)
Three tiers record a day when the employee's own punch is missing or wrong. Tier 1 is the employee punch (unchanged). Tier 2 is a supervisor, Tier 3 a company admin or a client's file. Every manual or imported day carries a source, `EMPLOYEE_PUNCH` | `SUPERVISOR_ENTRY` | `CLIENT_IMPORT` | `ADMIN_OVERRIDE`, and a statuses set `PRESENT | HALF_DAY | ABSENT | WEEK_OFF` (`WEEK_OFF` is new). `GET /attendance/me` and `GET /attendance/team` gain the optional fields `source`, `verified_by`, `verified_at`, `verification_note`, `client_reference` (omitted for punch-derived days, so existing clients are unaffected).

| Endpoint | Permission (role) | Purpose |
|---|---|---|
| `POST /attendance/team/verify` `{employee_id, business_date, note?}` | `attendance.verify` (SUPERVISOR) | Confirm a direct report's day. Result `{action:"VERIFY", day}`. |
| `PUT /attendance/team/entry` `{employee_id, business_date, status, in_time?, out_time?, reason, client_reference?}` | `attendance.verify` | Add or correct a direct report's day. `reason` is mandatory (3 to 500 characters). Result `{action:"ADD"\|"UPDATE", day}`. |
| `PUT /attendance/admin/entry` (same body) | `attendance.manage` (COMPANY_ADMIN) | Add or override any employee's day on any past date. |
| `POST /attendance/admin/import?mode=preview\|commit` multipart `file` (+ optional `reason`) | `attendance.manage` | Client sheet, CSV with header `employee_id,date,status,in_time,out_time,client_reference,remarks`. |
| `GET /attendance/admin/import/template` | `attendance.manage` | The CSV header and one example row (`text/csv`). |

Rules
- A supervisor may act only on direct reports (anyone else answers 404, as if absent), never on themselves, and only on dates in the last 45 days (`SupervisorLookbackDays`) and not before the employee joined or in the future. The admin has no look-back limit but the same joining-date and no-future checks.
- `in_time` / `out_time` are RFC 3339 timestamps. In the import they may also be `HH:MM[:SS]` (on the row's date, company time zone) or `YYYY-MM-DD HH:MM`; a clock-only out time earlier than the in time is the next morning (night shift).
- Import limits: 1000 data rows, 2 MB. `preview` writes nothing. `commit` applies every valid row and skips invalid ones, in one transaction. A row result is `{row, employee_id, name, date, status, state:"OK"\|"ERROR", action:"ADD"\|"UPDATE"\|"UNCHANGED", applied, errors{field:message}}`; the result carries `total, valid, invalid, added, updated, unchanged`. Committing the same file again changes nothing (all rows `UNCHANGED`). The batch `reason` is used for rows without `remarks`; a row with neither is an error.
- Outbox subjects: `hrms.attendance.verified` (a day was verified) and `hrms.attendance.overridden` (a day was added or changed). A change to a date already inside a processed payroll run is routed to a missed-salary adjustment (below).
- Migrations: `hrms-time` `000003_attendance_override` (source, verification columns, `att_daily_history`), `hrms-workforce` `000002_attendance_verify` and `000003_attendance_manage` (the two permissions).

## Missed-salary recovery and payment records (`hrms-payroll`, via gateway)
When attendance of a month whose payroll was already processed is corrected by a supervisor, a client file or an admin, the extra pay is recorded as a retroactive adjustment, one open adjustment per employee per source run, with one row per recovered date. Punch and regularization changes keep using the legacy `payroll_arrears` path (`GET /arrears`).

Admin (`/api/v1/admin/payroll`). Pricing and queueing need `payroll.runs.process`; payments and payouts need `payroll.runs.lock`.
| Endpoint | Permission | Purpose |
|---|---|---|
| `GET /retro-adjustments?status=` | process | `{items:[…]}`, status `PENDING \| QUEUED_NEXT_RUN \| PAID \| VOID`. Stale prices are refreshed on read. |
| `GET /retro-adjustments/:id` | process | One adjustment with `days[]`. |
| `POST /retro-adjustments/:id/reprice` - `POST /retro-adjustments/reprice` | process | Re-price one, or every stale one. |
| `POST /retro-adjustments/queue` `{ids}` - `POST /retro-adjustments/:id/unqueue` | process | Include in the employee's next regular run, or take it back (until that run is processed; a DRAFT run is recalculated without it). |
| `POST /retro-adjustments/:id/dismiss` `{reason}` | process | Cancel a pending adjustment that cannot be priced. |
| `POST /retro-adjustments/:id/pay-off-cycle` `{payment_mode, payment_reference, paid_on, note?}` | lock | Pay now, outside a run. |
| `POST /retro-adjustments/pay-off-cycle` `{ids (max 200), …same}` | lock | Batch payout with one mode, reference and date. |
| `GET /retro-adjustments/:id/pdf` | process | Off-cycle receipt (PDF bytes, only when paid off-cycle). |
| `GET /payments?employee_id=` | process | Payment ledger, `{items:[PaymentView]}`. |
| `POST /runs/:id/mark-paid` `{payment_mode?, payment_reference?, paid_on?, note?}` | lock | Body is optional; defaults are `BANK_TRANSFER`, `PAYROLL-<year>-<month>` and today. Records one `REGULAR_RUN` payment per employee. |
| `GET /runs/:id/items/:item` | process | Gains optional `payments[]` and `retro_adjustments[]`. |

Employee (`/api/v1/payroll`, `payroll.self.view`): `GET /my-payments` (`{items}`) - `GET /my-retro-adjustments/:id/pdf` (own, off-cycle and paid only: 404 for anyone else's or unpaid, 409 when it was paid with a regular payslip). `GET /my-payslips/:id` keeps every existing field and gains `payments[]` and `retro_adjustments[]`, both omitted when empty.

Shapes
- Payment modes: `BANK_TRANSFER, NEFT, RTGS, IMPS, UPI, CHEQUE, CASH, OTHER`. `paid_on` is `YYYY-MM-DD` and not in the future (company date); `payment_reference` is 1 to 100 characters. 409 for settled, void, queued, duplicate or not-yet-payable; 422 for validation.
- `PaymentView`: `id, kind (REGULAR_RUN|OFF_CYCLE_RETRO), amount_paise, payment_mode, payment_reference, paid_on, status, note, recorded_by, paid_by, run_id, retro_adjustment_id, created_at`.
- Adjustment (list item): `id, employee_id, emp_code, employee_name, run_id, source_month, source_year, status, payable_days_delta, dates_count, original_net_paise, gross_paise, statutory_paise, tds_paise, net_paise, taxable_paise, employer_cost_paise, priced_at, stale, disbursement (NEXT_RUN|OFF_CYCLE), applied_run_id, payment_record_id, paid_at, days[]`.
- `days[]`: `business_date, old_status, new_status, settled_lop_days, current_lop_days, payable_days_delta, source, verified_by, verified_by_name, verified_at, verification_note, client_reference`.
- Payslip `retro_adjustments[]`: `adjustment_id, role (INCLUDED_IN_THIS_PAYSLIP|SOURCE_OF_THIS_PAYSLIP), source_period ("Nov 2026"), status, settlement, original_net_paise, gross_paise, statutory_paise, tds_paise, net_paise, payment, paid_at, days[]`.
- Events (outside `hrms.payroll.*`, so payslip subscribers are unaffected): `hrms.retropay.queued`, `hrms.retropay.applied`, `hrms.retropay.paid`.
- Migrations `000004_retro_attendance`, `000005_retro_pricing`, `000006_retro_disbursement`.

### Attendance and missed-salary UI (`services/hrms-web`)
| Route | Role | Screen |
|---|---|---|
| `/supervisor/attendance` | Supervisor | Team attendance with source and verified badges, quick Verify, Mark / Correct dialog (45-day feedback) |
| `/admin/attendance` | Admin | Same table plus Admin override and a link to the import |
| `/admin/attendance/import` | Admin | Template download, `.csv` or `.xlsx` (converted to CSV in the browser, `src/lib/xlsx.ts`, `fflate`), batch reason, preview and commit |
| `/admin/payroll/retro` | Admin | Missed Salary queue: expandable dates, re-price, queue / unqueue, off-cycle payout, receipt PDF |
| `/admin/payroll/runs/:id` | Admin | Mark paid dialog with optional payment details; breakup shows payment history and recovery |
| `/employee/payslips` | Employee | Breakup shows payment details and the recovery breakdown, with the off-cycle receipt download |

**Own payroll identifiers:** `GET /api/v1/payroll/my-profile` (`payroll.self.view`) returns the signed-in employee's PAN, UAN, ESIC number and bank account masked, with the bank name and IFSC.
