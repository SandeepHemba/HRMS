# HRMS manual QA and UAT checklist

## 0. Before you start

### Items in your list that the product does not have
Don't raise these as test failures. They are scope gaps to agree with the client.

| Asked for | What exists instead |
|---|---|
| Company suspension, platform settings, tenant management | Platform dashboard, company list, approve and reject |
| Grades | Departments and designations |
| Custom roles and permissions | Four fixed roles; the Roles tab is read-only |
| Company settings screen | Attendance policy and payroll settings only |
| Warehouses, stock transfer voucher | "Stores". Manual vouchers are Purchase, Sale, Receipt, Payment |
| Bank or NEFT file export | Payment mode and reference are recorded; no bank file |
| Tax proof upload | Declaration amounts only; admin verifies or rejects |
| Company document vault | Employee documents only |
| Early-exit calculation | Late minutes and overtime only |

Two docs are stale: `USER_GUIDE.md` says to ask an admin for a forgotten password (self-service exists), and `UAT_SIGN_OFF.md` 8.5 says "issue register" (it is a sales register).

### Setup
- **Tenants:** two approved companies, `T1` (main) and `T2` (isolation checks).
- **Users in T1:** admin, supervisor `S1`, employees `E1` and `E2` reporting to S1, and `E3` not reporting to S1.
- **Dates:** `M` is the current month and `M-1` the previous one. Give employees a joining date before the 1st of `M-1`.
- **E-mail:** use a real inbox, or MailHog (`dev` compose profile, port 8025).
- **Devices:** desktop 1440 px, tablet 768 px, phones 375 px and 320 px.
- **Rate limits:** 10 sign-ins a minute per IP, 10 onboarding calls an hour. Pace your runs.

---

## Smoke run order (fresh tenant, about 25 steps)

| # | As | Do this | IDs |
|---|---|---|---|
| 1 | Visitor | Register company with GST certificate and admin | A-01 |
| 2 | Platform admin | Approve it | B-03 |
| 3 | Company admin | First sign-in, enrol TOTP | A-05, A-12 |
| 4 | Admin | Department, designation, location, shift, holiday, attendance policy | C-01 to C-07 |
| 5 | Admin | Check leave types | F-01 |
| 6 | Admin | Payroll settings, salary heads, statutory, tax slabs | G-01 to G-04 |
| 7 | Admin | Create S1 (role Supervisor), then E1, E2 (supervisor S1), E3 | D-01 |
| 8 | Each user | Sign in with the temporary password and change it | A-06 |
| 9 | Admin | Salary fixation and payroll profile for everyone | G-05, G-07 |
| 10 | Admin | Bulk-import `M-1` attendance for all working days, leaving a few days ABSENT for E1 and E2 | E3-04 to E3-06 |
| 11 | Employee | Check in and out today | E1-01, E1-02 |
| 12 | Employee, S1 | Apply for leave; approve | F-03, F-07 |
| 13 | S1 | Verify a day; correct a day | E2-02, E2-04 |
| 14 | Admin | `M-1` run: preview, draft, process, lock | G-10 to G-14 |
| 15 | Admin | Mark `M-1` run paid | G-16 |
| 16 | Admin | Change E1 and E2 `M-1` ABSENT days to PRESENT | H-01 |
| 17 | Admin | Open Missed Salary; two PENDING adjustments | H-02 |
| 18 | Admin | Queue E1's adjustment | H-09 |
| 19 | Admin | Pay E2's off-cycle; download receipt | H-14, H-17 |
| 20 | Admin | `M` run: draft, process, lock, mark paid | H-10 to H-12 |
| 21 | E1, E2 | Payslips, recovery section, PDFs | H-18 to H-22 |
| 22 | Admin | Statutory reports | G-19 |

**Watch out:** finish payroll setup before creating a run (rules are frozen while a run is open), and lock each run before starting the next.

---

## A. Authentication, security and multi-tenancy

| ID | Feature | Role / Pre | Steps | Expected |
|---|---|---|---|---|
| ☐ A-01 | Registration | Visitor | `/signup`: valid GSTIN, certificate, admin details | Company code issued; status pending approval |
| ☐ A-02 | Registration validation | Visitor | Bad GSTIN checksum; duplicate GSTIN; no certificate; wrong file type | Field error or conflict; nothing created |
| ☐ A-03 | Pending or rejected company | New admin | Sign in before approval, and after rejection | Refused |
| ☐ A-04 | Login identifiers | Any user | Sign in with company code plus e-mail, then mobile, then employee ID | All three work; lands on the role's home |
| ☐ A-05 | TOTP enrolment | New company or platform admin | First sign-in | Forced to enrol; no other screen until a valid code is entered |
| ☐ A-06 | Forced password change | New employee | Sign in with temporary password; try another URL | Held on change-password until changed |
| ☐ A-07 | Password policy | Any | Try: 9 characters; only 2 character types; contains own e-mail, code or mobile; one of last 3 | Each refused with a specific message (minimum 10, 3 of 4 types) |
| ☐ A-08 | Generic failure | Any | Wrong password, unknown user, wrong company code | Same generic message each time |
| ☐ A-09 | Lockout | E1 | 5 wrong passwords, then the right one | Still refused with the same message; works after 15 minutes |
| ☐ A-10 | Admin unlock | Admin | Users & Roles → Locked only → Unlock E1 | E1 signs in at once |
| ☐ A-11 | Rate limit | Any | 11 sign-ins within a minute | "Too many requests"; recovers after a minute |
| ☐ A-12 | TOTP sign-in | TOTP user | Sign in with no code, wrong code, right code, then reuse that code | Code required; wrong and reused refused |
| ☐ A-13 | TOTP disable | Admin; employee | Admin tries to disable own; employee enables then disables | Admin refused (mandatory role); employee allowed |
| ☐ A-14 | Admin resets TOTP | Admin | Users & Roles → disable a user's TOTP | User can sign in and re-enrol |
| ☐ A-15 | Logout | Any | Sign out, then press Back and reload | Sign-in page; no data |
| ☐ A-16 | Token refresh | Any | Stay signed in over 15 minutes, then act | Works with no prompt |
| ☐ A-17 | Session revocation | User on two devices | Change password on one | The other is signed out |
| ☐ A-18 | Forgot password | E1 | `/forgot-password` → code → new password | Code works once; other sessions end |
| ☐ A-19 | Reset abuse | E1 | 5 wrong codes; code older than 10 minutes; 4 requests in 10 minutes | Code invalid; expired; 4th throttled |
| ☐ A-20 | Unknown account reset | Visitor | Request a code for a non-existent user | Same response as for a real user |
| ☐ A-21 | URL role guard | Employee, supervisor | Open `/admin/payroll/runs`, `/platform` | Redirected to own home |
| ☐ A-22 | Tenant isolation, lists | T2 admin | Browse employees, runs, search, audit, reports | No T1 data anywhere |
| ☐ A-23 | Tenant isolation, IDs | T2 admin | Paste a T1 employee or run URL | Not found |
| ☐ A-24 | Own-data scope | E1 | Paste E2's payslip or profile URL | Not found or redirected |

## B. Platform admin

| ID | Feature | Pre | Steps | Expected |
|---|---|---|---|---|
| ☐ B-01 | Dashboard | Platform admin | Open `/platform` | Counts match the company list |
| ☐ B-02 | Review | A pending company | Companies → open it → view certificate | Details and file visible |
| ☐ B-03 | Approve | Pending | Approve | Active; approval e-mail; default leave types exist |
| ☐ B-04 | Reject | Pending | Reject with no reason, then with one | Reason required; e-mail carries it |
| ☐ B-05 | Double decision | Decided company | Try to approve or reject again | Not offered or refused |
| ☐ B-06 | Platform scope | Platform admin | Open `/admin/...` URLs | No tenant business data |

## C. Organisation masters and access

| ID | Feature | Steps (as admin) | Expected |
|---|---|---|---|
| ☐ C-01 | Departments | Create, edit, deactivate, reactivate, duplicate | Saved; duplicate refused; inactive hidden from pickers |
| ☐ C-02 | Designations | Same, with employee ID prefix | New employee codes use it |
| ☐ C-03 | Locations | Create one with Capture GPS and one without | Only the first asks for location at check-in |
| ☐ C-04 | Day shift | 09:00–18:00, grace, half and full-day minutes, weekly offs | Saved and applied |
| ☐ C-05 | Night shift | 22:00–06:00 | Treated as overnight |
| ☐ C-06 | Holidays | Add company-wide and location holidays; delete one | Calendar, leave counts and payroll respect them |
| ☐ C-07 | Attendance policy | Open Attendance Policy | Auto-absent and reminder hours are shown read-only; there is no edit control (by design) |
| ☐ C-08 | Roles view | Users & Roles → Roles & permissions | Lists permissions per role, read-only |
| ☐ C-09 | Role change | Change an employee to Supervisor | Their sessions end; new menu at next sign-in |
| ☐ C-10 | Audit log | Filter by date, actor, entity, action; page through | Actions appear; no edit or delete |

## D. Workforce lifecycle

| ID | Feature | Role / Pre | Steps | Expected |
|---|---|---|---|---|
| ☐ D-01 | Add employee | Admin | Employees → Add with shift, location, supervisor | Code generated; temporary password shown once |
| ☐ D-02 | Validation | Admin | Duplicate e-mail or mobile; missing required fields | Field errors |
| ☐ D-03 | Edit | Admin | Change department and supervisor | Team lists and approvals follow |
| ☐ D-04 | Reporting cycle | Admin | Make S1 report to their own report | Refused |
| ☐ D-05 | Search and filter | Admin | By name, status, department, supervisor; paginate; export | Correct rows and files |
| ☐ D-06 | Bulk template | Admin | Bulk Import → Template | CSV with 13 columns |
| ☐ D-07 | Bulk preview | 20 rows, 3 bad | Validate | Line-level errors; nothing created |
| ☐ D-08 | Bulk commit | Valid file | Commit; download credentials | Created; one-time passwords |
| ☐ D-09 | Bulk limits | Admin | 501 rows; name starting `=` or `@` | Refused; formula neutralised in the credentials CSV |
| ☐ D-10 | Password reset | Admin | Profile → Reset password | New temporary password; old sessions end |
| ☐ D-11 | Status change | Admin | On notice, Suspended, Active; try own status | Suspended cannot punch or apply; own change refused |
| ☐ D-12 | Exit | Admin | Set Exited with no date; then with date; exit a supervisor who has reports | Date required; reassignment required |
| ☐ D-13 | Exited employee | Admin | Edit them | Refused; no rehire |
| ☐ D-14 | My profile | Employee | Open My Profile | Own details; bank and IDs masked |
| ☐ D-15 | My Team | Supervisor | Open team and a report's profile | Direct reports only; no admin actions |
| ☐ D-16 | Upload document | Employee | PDF, PNG, JPG; then 6 MB and a renamed `.exe` | Valid saved; others refused |
| ☐ D-17 | Verify document | Admin | Document Vault → view → verify, unverify; upload a letter for E1 | Status updates; E1 sees the letter |
| ☐ D-18 | Delete document | Employee | Delete unverified, then verified | Only unverified removable |

## E. Attendance

### Tier 1: employee and regularization

| ID | Feature | Role / Pre | Steps | Expected |
|---|---|---|---|---|
| ☐ E1-01 | Check in | Employee | Check in | Timer runs; supervisor view shows it |
| ☐ E1-02 | Check out | Checked in | Check out | Worked time; Present or Half day by shift thresholds |
| ☐ E1-03 | Double punch | Employee | Check in twice (two tabs) | Second refused |
| ☐ E1-04 | Second session | After check-out | Check in again | New session; minutes add up |
| ☐ E1-05 | Late | Past start plus grace | Check in | Late minutes shown; supervisor e-mailed |
| ☐ E1-06 | GPS | GPS location | Allow, then deny location | Stored; denial gives a clear message |
| ☐ E1-07 | Overnight | Night shift | In 22:30, out 06:00 | Counted on the shift's start date |
| ☐ E1-08 | Overtime | Full-day shift | Work beyond full-day minutes; run payroll | Overtime minutes and pay appear |
| ☐ E1-09 | Reminder | Open session | Pass reminder hours | One e-mail |
| ☐ E1-10 | Auto-absent | Open session | Pass auto-absent hours; then try check-out | Auto-absent log entry; e-mails; told to regularize |
| ☐ E1-11 | My logs | Employee | Filter date ranges | Own days, with source badges on manual days |
| ☐ E1-12 | Regularization | Employee | Request a date within 14 days; 15 days ago; future | First accepted; others refused |
| ☐ E1-13 | Regularization rules | Employee | Second pending request; out before in; over 24 h; cancel pending | Refused as appropriate; cancel works |
| ☐ E1-14 | Decide | S1 / admin | Approve one, reject one (reason required) | Day recalculated only on approval; e-mails |
| ☐ E1-15 | Self approval | S1 | Try to decide own request | Refused |

### Tier 2: supervisor

| ID | Feature | Pre | Steps (as S1) | Expected |
|---|---|---|---|---|
| ☐ E2-01 | Team view | Team data | Team Attendance: date range, status, auto-absent tab, export | Correct rows, badges and files |
| ☐ E2-02 | Verify | Unverified day of a report | Verify with a note | Verified mark; status and times unchanged |
| ☐ E2-03 | Verify, no record | Empty date | Look for Verify | Not possible; add an entry instead |
| ☐ E2-04 | Mark / correct | Report | Set PRESENT with times and reason | Saved; "Supervisor Entry" |
| ☐ E2-05 | All statuses | Report | HALF_DAY, ABSENT, WEEK_OFF; client reference | Each saved |
| ☐ E2-06 | Validation | Report | Reason empty or 2 characters; out before in; future date; before joining | Field errors |
| ☐ E2-07 | 45-day boundary | Report | Enter today−45, then today−46 | 45 accepted; 46 refused with "ask your admin" |
| ☐ E2-08 | Scope | S1 | Look for E3 and self in the picker and rows | Not offered |
| ☐ E2-09 | Punch protection | Entry made today | Employee then checks in and out | Supervisor entry is not overwritten |

### Tier 3: admin override and import

| ID | Feature | Pre | Steps (as admin) | Expected |
|---|---|---|---|---|
| ☐ E3-01 | Override | A day over 45 days old | Attendance → Admin override | Saved; "Admin Override" |
| ☐ E3-02 | Override limits | Admin | Future date; before joining; no reason; own record | First three refused |
| ☐ E3-03 | Override of others | Punch and supervisor days | Override each | Admin value wins |
| ☐ E3-04 | Template | Import page | Download template | `employee_id,date,status,in_time,out_time,client_reference,remarks` |
| ☐ E3-05 | CSV preview | Mixed file | Preview with new, changed, identical and bad rows | ADD, UPDATE, UNCHANGED, highlighted errors; nothing saved |
| ☐ E3-06 | Commit | After preview | Commit | Valid rows saved as "Client Import"; summary matches |
| ☐ E3-07 | Idempotency | Same file | Commit again | All UNCHANGED |
| ☐ E3-08 | XLSX | Excel date and time cells | Preview and commit | Dates and times read correctly |
| ☐ E3-09 | Times | File | `HH:MM`, full date-time, night shift with out earlier than in | Out rolls to next day |
| ☐ E3-10 | Reasons | File | Blank remarks with, then without, batch reason | Batch reason used; else error |
| ☐ E3-11 | Bad files | Admin | `.pdf`, empty, missing column, over 2 MB, over 1000 rows | Refused clearly |
| ☐ E3-12 | History | DBA | Check `att_daily_history`; try updating a row | One row per change; update blocked |

## F. Leave

| ID | Feature | Role / Pre | Steps | Expected |
|---|---|---|---|---|
| ☐ F-01 | Types | Admin | Check CL, SL, EL, LWP; add and edit a type | Seeded: CL 12 and SL 12 yearly, EL 15 monthly with carry 30, LWP unlimited unpaid |
| ☐ F-02 | Balances | Admin | Adjust a balance with reason; push it negative | Ledger entry; negative refused |
| ☐ F-03 | Apply | Employee | Preview and apply full days | Days and balance shown; reserved while pending |
| ☐ F-04 | Half day | Employee | First half; second half | 0.5 each |
| ☐ F-05 | Counting | Holiday and weekly off in range | Apply across them | Excluded (unless sandwich rule on) |
| ☐ F-06 | Validation | Employee | Overlap; over balance; over 30 days back; across two years | Each refused |
| ☐ F-07 | Approve / reject | S1, admin | Approve one; reject one with reason | Approved shows Leave; rejected restores balance; e-mails |
| ☐ F-08 | LWP | Employee | Apply and approve LWP | Loss of pay in payroll |
| ☐ F-09 | Cancel | Employee / admin | Cancel pending; approved future; approved already started | Balance restored; started leave needs admin |
| ☐ F-10 | Self approval | S1 | Decide own leave | Refused |
| ☐ F-11 | Manual day wins | Day entered by S1 or admin | Approve leave over it, then cancel the leave | Manual status untouched both times |
| ☐ F-12 | Accrual | Admin | Let the monthly job run twice | Accrued once |
| ☐ F-13 | Year end | Test clock or UAT data | Cross the year | Old balance lapses; carry forward capped |

## G. Payroll

| ID | Feature | Steps (as admin unless stated) | Expected |
|---|---|---|---|
| ☐ G-01 | Settings | Days basis, rounding, cut-off day, tax regime, overtime multiplier | Saved |
| ☐ G-02 | Heads | Earning, deduction, employer; taxable and PF/ESIC/PT flags; edit; remove | System heads cannot be deleted; referenced head protected |
| ☐ G-03 | Formulas | Valid, invalid, circular, divide by zero | Valid computes; others refused |
| ☐ G-04 | Statutory and tax | PF ceiling, ESIC threshold, PT by state, LWF, OLD and NEW slabs, cess; leave a slab gap | Saved; gap refused |
| ☐ G-05 | Fixation | Preview, then save structure | Preview saves nothing |
| ☐ G-06 | Revision | Add a mid-year structure; try an earlier start date | History kept; earlier date refused |
| ☐ G-07 | Profile | PAN, UAN, ESIC, state, bank, IFSC | Saved; masked; bad formats refused |
| ☐ G-08 | Declaration | Employee picks regime and declares 80C, 80D, rent, metro | Submitted |
| ☐ G-09 | Verify TDS | Verify one, reject one with remarks | Verified figures drive TDS |
| ☐ G-10 | Preview | New run → Preview | Figures and warnings; nothing saved; future month blocked |
| ☐ G-11 | Draft | Create; change an attendance day; regenerate | Figures update; no double deductions |
| ☐ G-12 | Open-run guard | Try a second run; edit settings or heads | Refused until locked |
| ☐ G-13 | Process | Process | Attendance frozen |
| ☐ G-14 | Lock | Lock | Payslips and e-mails; no further edits |
| ☐ G-15 | State order | Try mark paid on a draft; lock a draft | Refused or not offered |
| ☐ G-16 | Mark paid, blank | Mark paid with all fields empty | Paid; bank transfer, `PAYROLL-YYYY-MM`, today |
| ☐ G-17 | Mark paid, custom | On another run: mode, UTR, date, note | Recorded on each payslip; future date refused |
| ☐ G-18 | Reconcile | Compare 100% of employees with the client spreadsheet, including LOP, PF, ESIC, PT, TDS | Within ₹1 |
| ☐ G-19 | Exports | EPF ECR, ESIC, PT & LWF, 24Q, statutory bundle, register | Totals match the run; unprocessed run refused |
| ☐ G-20 | Annual | Bonus register; annual statement and Form 16 Part B summary | Match locked runs |
| ☐ G-21 | Legacy arrears | After lock, approve a regularization for that month | Arrear in next run, not in Missed Salary |

## H. Retroactive recovery and payments

Precondition: `M-1` is processed, locked or paid.

| ID | Feature | Steps | Expected |
|---|---|---|---|
| ☐ H-01 | Triggers | Make ABSENT → PRESENT by supervisor (within 45 days), import and override | Each records an adjustment |
| ☐ H-02 | Queue page | Payroll → Missed Salary; filter; expand | One open adjustment per employee and month, per-date old and new status, source, verifier |
| ☐ H-03 | Verify only | Verify a day without changing it | No adjustment |
| ☐ H-04 | No false delta | Enter WEEK_OFF on a weekly off, or a holiday, that had no record | No adjustment |
| ☐ H-05 | Netting | ABSENT → PRESENT → ABSENT | Void; nothing payable |
| ☐ H-06 | Half day | ABSENT → HALF_DAY | 0.5 day |
| ☐ H-07 | Frozen pricing | Raise the salary from `M`, change a statutory rate, then re-price | `M-1` amounts unchanged |
| ☐ H-08 | Hand check | Recompute gross, PF, ESIC, PT, TDS and net for one employee | Matches |
| ☐ H-09 | Queue / unqueue | Queue one and in bulk; unqueue | Status moves between Pending and Queued |
| ☐ H-10 | Next run | Create the `M` draft | Line `Missed Attendance Pay (MMM YYYY)` plus its statutory line |
| ☐ H-11 | Regeneration | Regenerate twice; unqueue while the run is DRAFT; try again after Process | Appears once; unqueue recalculates the draft without it; refused once processed |
| ☐ H-12 | Paid via run | Lock and mark paid | Adjustment PAID; no unqueue or second payment |
| ☐ H-13 | Negative change | PRESENT → ABSENT on a paid month | Negative amount; Pay off-cycle disabled with an explanation; recovered only via a run |
| ☐ H-14 | Off-cycle | Pay off-cycle with mode, UTR, date | PAID; ledger entry |
| ☐ H-15 | Off-cycle validation | Blank mode, UTR or date; future date; pay a queued one | Refused |
| ☐ H-16 | Duplicate and batch | Pay the same one from two tabs; batch pay several | Second refused; batch paid once each |
| ☐ H-17 | Receipt PDF | Download as admin and employee | Correct amounts, dates, UTR |
| ☐ H-18 | Payslip with recovery | E1 views the `M` payslip and `M-1` source | Recovery section with dates, source and verifier; the source payslip names the run that settled it |
| ☐ H-19 | Off-cycle on payslip | E2 views `M-1` | Original net, recovery, payment, receipt button |
| ☐ H-20 | Ledger | Payment history for both | Regular-run and off-cycle entries, correct references |
| ☐ H-21 | PDF conditional | Compare an unaffected payslip PDF with an affected one | Only the affected one has recovery and payment sections |
| ☐ H-22 | Receipt access | E1 requests E2's receipt; admin views an unpaid one | Not found; no receipt |
| ☐ H-23 | Date edge | Just after local midnight, use today's date | Known limit: may be refused as future (UTC) |

Also known: manual PRESENT days carry no retro overtime, and off-cycle tax is not added to later year-to-date figures.

## I. Loans, advances, expenses, full and final

| ID | Feature | Role / Pre | Steps | Expected |
|---|---|---|---|---|
| ☐ I-01 | Heads | Admin | Loan and advance types; per-km, fixed and general expense types | Saved |
| ☐ I-02 | Apply | Employee | Apply; exceed limits; apply twice for one type | EMI estimate; refusals |
| ☐ I-03 | Approval | S1 then admin | Recommend; approve with changed amount or tenure; reject with reason | Correct stage only |
| ☐ I-04 | Disburse | Admin | Date and first deduction month | Schedule created |
| ☐ I-05 | EMI | Run payroll | Regenerate, then lock | "Loan Recovery" once; balance drops |
| ☐ I-06 | Skip / prepay | Admin | Skip an instalment; part-prepay; foreclose | Schedule updates; blocked while a run holds it; foreclosure takes principal plus interest to date and waives the rest |
| ☐ I-07 | Claim | Employee | Draft, lines, receipt, submit | Per-km = distance × rate; missing required receipt blocks |
| ☐ I-08 | Receipt limits | Employee | Over 5 MB; wrong type | Refused |
| ☐ I-09 | Claim approval | S1 then admin | Review; approve partial; over-approve | Over-approval refused |
| ☐ I-10 | Reimburse | Admin | Mark reimbursed with reference | Status updated |
| ☐ I-11 | Program advance | All three | Request, review, disburse, adjust in a claim | Balance correct |
| ☐ I-12 | Settle balance | Admin | Refund; separately, recover in payroll | Deducted in next run for the latter |
| ☐ I-13 | F&F policies | Admin | Set notice days and encashment caps | Saved |
| ☐ I-14 | F&F calculate | Exiting employee | Last day, notice served, reason, basis, manual adjustment | Gratuity (from 5 years; a part year over 6 months rounds up), encashment, notice shortfall, loans at principal plus interest to date, recoveries |
| ☐ I-15 | Settle | Admin | Approve → Settle & exit; download PDF | Employee exited; record immutable |
| ☐ I-16 | F&F guards | Admin | Has reports; no structure; balances changed after approval | Refused with reason |

## J. Uniforms and inventory

| ID | Feature | Role / Pre | Steps | Expected |
|---|---|---|---|---|
| ☐ J-01 | Masters | Admin | GST slabs, parties, stores, groups, items with sizes | Saved; bad GSTIN refused |
| ☐ J-02 | Stock | Admin | Receive, adjust with reason, write off | Stock and ledger match |
| ☐ J-03 | No negative stock | Admin | Issue more than held | Refused |
| ☐ J-04 | Entitlements | Admin | Define per designation; delete | Shown on issue |
| ☐ J-05 | Issue | Admin, then employee | Issue; employee confirms receipt | Stock down; confirmed |
| ☐ J-06 | Return / exchange | Admin | Return; exchange size (restock and scrap) | Stock and vouchers correct |
| ☐ J-07 | Damage / loss | Admin | Chargeable and not | Recovery raised only if chargeable |
| ☐ J-08 | Sizes and replacement | Employee | Save sizes; request replacement twice | One open request per item |
| ☐ J-09 | Decide replacement | Admin | Approve with charge and issue; reject | Statuses and stock update |
| ☐ J-10 | Recovery | Admin | Run payroll; waive another | Deducted once; waived not deducted; held one cannot be waived |
| ☐ J-11 | Vouchers | Admin | Purchase, sale, receipt, payment; intra and inter-state | CGST+SGST or IGST correct |
| ☐ J-12 | Statements | Admin | Ledger, receipts, payments, valuation, GST purchase and sales; CSV and Excel | Reconcile with vouchers |

## K. People, support, dashboards

| ID | Feature | Role / Pre | Steps | Expected |
|---|---|---|---|---|
| ☐ K-01 | Review cycle | Admin | Create, activate, close; bad deadlines; edit closed | Order enforced |
| ☐ K-02 | Goals | S1, E1 | Assign; weight over 100; update progress | Cap enforced |
| ☐ K-03 | Appraisal | E1, S1 | Self-review, then score; late submission | Deadlines enforced; feedback hidden until completed |
| ☐ K-04 | Insurance | Admin | Policy; enroll; cancel; enroll an exited employee | Exited refused |
| ☐ K-05 | Nominee | Employee | Edit nominee and dependents | Saved; name and relation required |
| ☐ K-06 | Premium | Payroll | Run | "Insurance Premium" deducted |
| ☐ K-07 | Announcements | Admin, employees | Publish to all and one department, urgent, expiry; withdraw | Right audience; gone after expiry or withdrawal |
| ☐ K-08 | Raise ticket | Employee | Each category and priority, with attachment | Ticket listed |
| ☐ K-09 | Handle ticket | Admin, employee | Reply, resolve, close; post on closed | Thread works; closed refuses |
| ☐ K-10 | Dashboards | All four roles | Compare tiles with source screens | Match |
| ☐ K-11 | Search | Admin, S1, E1 | `Ctrl K`; 1 character; `%`; names, tickets, modules | Needs 2 characters; results respect role |
| ☐ K-12 | Approvals queue | Admin, S1 | Bell count vs queue | Match |

## L. UI and responsive

Run every row at 320, 375, 768 and 1440 px.

| ID | Feature | Steps | Expected |
|---|---|---|---|
| ☐ L-01 | No page overflow | Visit every menu item per role | No sideways page scroll |
| ☐ L-02 | Tables | Swipe wide tables | Table scrolls inside itself; nothing squashed |
| ☐ L-03 | Floating labels | Empty, focus, filled, error on inputs, selects, dates, text areas | Label sits cleanly in the border |
| ☐ L-04 | Autofill | Chrome-saved login | No overlapping label |
| ☐ L-05 | Drawer | Phone and tablet hamburger | Full labels and section headers; closes on navigate, overlay, Esc |
| ☐ L-06 | Bottom bar, admin | Phone | Home, Employees, Attendance, Payroll, More |
| ☐ L-07 | Bottom bar, supervisor and employee | Phone | Home, Attendance, Leave, Payslips, More |
| ☐ L-08 | Bottom bar, platform | Phone | Home, Companies, More |
| ☐ L-09 | Active tab | Visit Payroll sub-pages | Payroll stays highlighted |
| ☐ L-10 | Clearance | Trigger toasts; open long dialogs; scroll to page end | Nothing hidden behind the bar |
| ☐ L-11 | Dialogs | Entry, verify, payment, payslip dialogs with errors | Fit, scroll, buttons reachable |
| ☐ L-12 | Keyboard | Tab through a form and dialog | Visible focus; Esc closes |
| ☐ L-13 | Double submit | Double-click save, approve, pay | One action |
| ☐ L-14 | Real devices | iOS Safari and Android Chrome: camera upload, location, PDF download | All work |

---

## Sign-off

| Module | A | B | C | D | E | F | G | H | I | J | K | L |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| Cases | 24 | 6 | 10 | 18 | 36 | 13 | 21 | 23 | 16 | 12 | 12 | 14 |
| Passed | | | | | | | | | | | | |

**205 cases.** For each failure record the ID, role, screen width, steps, screenshot and time.
