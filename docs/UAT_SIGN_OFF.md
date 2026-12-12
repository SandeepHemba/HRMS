# Client UAT Sign-Off

Formal user-acceptance checklist for the HRMS release. Work through each module in order on the UAT environment, tick **Pass** or **Fail** per scenario, and note anything unexpected under **Remarks**.

| | |
|---|---|
| Client | ____________________________ |
| Environment / URL | ____________________________ |
| Release / commit | ____________________________ |
| UAT window | ____________ to ____________ |
| Test company code | ____________ |

## How to use

1. Start from a clean environment (`deploy/scripts/reset-staging.sh --confirm-reset`) and sign in as the platform administrator.
2. Use the client's real masters and a copy of one month's payroll spreadsheet for reconciliation (module 5).
3. Record every Fail with the scenario ID, the steps, a screenshot and the time, and raise a defect.
4. A module passes only when every scenario is Pass, or the failures are accepted in writing in Remarks.

## 1. Company Sign-up and GST Approval (W1)

| ID | Scenario | Steps | Expected result | Pass | Fail | Remarks |
|---|---|---|---|:-:|:-:|---|
| 1.1 | Register a company | Open /signup, enter a valid GSTIN and upload the GST certificate, then enter admin details | GST details prefilled (PAN, state); company code issued; status PENDING_APPROVAL | ☐ | ☐ | |
| 1.2 | Invalid GSTIN is refused | Enter a GSTIN with a bad checksum | Clear field error; no company created | ☐ | ☐ | |
| 1.3 | Duplicate registration is refused | Register the same GSTIN again | Conflict message; no second company | ☐ | ☐ | |
| 1.4 | Platform review | Sign in as PLATFORM_ADMIN, open Companies, review the application | Application details and certificate visible | ☐ | ☐ | |
| 1.5 | Approve | Approve the pending company | Status ACTIVE; approval e-mail sent to the admin | ☐ | ☐ | |
| 1.6 | Reject | Reject a second application with a reason | Status REJECTED; rejection e-mail carries the reason | ☐ | ☐ | |
| 1.7 | Pending company cannot sign in | Company admin tries to sign in before approval | Sign-in refused | ☐ | ☐ | |
| 1.8 | First admin sign-in | Sign in with the company code, set a new password, enrol the authenticator (TOTP) | Forced password change and TOTP enrolment, then dashboard | ☐ | ☐ | |

## 2. Organisation Masters and Bulk CSV Import (W2)

| ID | Scenario | Steps | Expected result | Pass | Fail | Remarks |
|---|---|---|---|:-:|:-:|---|
| 2.1 | Departments, designations, locations | Create, edit and deactivate one of each | Saved; duplicates refused; inactive items hidden from pickers | ☐ | ☐ | |
| 2.2 | Shifts incl. overnight | Create a day shift 09:00-18:00 and a night shift 22:00-06:00 | Night shift flagged overnight; grace and half/full-day minutes saved | ☐ | ☐ | |
| 2.3 | Holidays and attendance policy | Add holidays; open Attendance Policy | Holidays saved; auto-absent and reminder hours are shown read-only | ☐ | ☐ | |
| 2.4 | Add employee manually | Create an employee with e-mail, designation, shift, supervisor | Employee code generated; temporary password shown once | ☐ | ☐ | |
| 2.5 | Bulk CSV import - valid file | Upload the template with 20 valid rows | 20 created; credentials CSV downloadable | ☐ | ☐ | |
| 2.6 | Bulk CSV import - bad rows | Upload a file with a duplicate e-mail, bad date and missing designation | Row-level errors listed with line numbers; no partial corruption | ☐ | ☐ | |
| 2.7 | CSV formula safety | Import a name starting with = + - @ and download the credentials CSV | Cell is neutralised and does not execute as a formula | ☐ | ☐ | |
| 2.8 | Temporary password flow | New employee signs in with the temporary password | Forced change of password; old session revoked | ☐ | ☐ | |

## 3. GPS Attendance, Overnight Shifts and 24-hour Auto-Absent (W3-W4)

| ID | Scenario | Steps | Expected result | Pass | Fail | Remarks |
|---|---|---|---|:-:|:-:|---|
| 3.1 | Check in / check out | Employee checks in and out with location allowed | Times recorded; worked minutes and status computed | ☐ | ☐ | |
| 3.2 | Location denied | Deny the browser location prompt | Check-in rules apply as configured; clear message | ☐ | ☐ | |
| 3.3 | Late mark | Check in after shift start plus grace | Late minutes shown; supervisor notified | ☐ | ☐ | |
| 3.4 | Overnight shift | Check in at 22:30 and out at 06:00 on a night shift; also check in at 01:00 | Attendance belongs to the date the shift started | ☐ | ☐ | |
| 3.5 | Checkout reminder | Leave a session open past the reminder hours | Reminder e-mail sent once | ☐ | ☐ | |
| 3.6 | 24-hour auto-absent | Leave a session open past the deadline | Session closed as AUTO_ABSENT; employee, supervisor and admin notified; log entry created | ☐ | ☐ | |
| 3.7 | Late check-out after auto-absent | Employee checks out after the deadline | Day stays AUTO_ABSENT; correction needed via regularization | ☐ | ☐ | |
| 3.8 | Regularization | Employee requests a correction; supervisor approves one and rejects another | Daily status updates on approval; decision e-mails sent | ☐ | ☐ | |
| 3.9 | Admin attendance view | Filter by date, department, status | Counts match the underlying records; export works | ☐ | ☐ | |

## 4. Leave Accruals and Approvals (W5)

| ID | Scenario | Steps | Expected result | Pass | Fail | Remarks |
|---|---|---|---|:-:|:-:|---|
| 4.1 | Leave types and policy | Create leave types with accrual rules | Saved; balances start correctly | ☐ | ☐ | |
| 4.2 | Monthly accrual | Run or wait for the accrual job; run it twice | Ledger lines posted once; second run posts nothing | ☐ | ☐ | |
| 4.3 | Apply for leave | Employee applies for leave; balance shown in the dropdown | Application PENDING; balance reserved | ☐ | ☐ | |
| 4.4 | Overlapping leave | Apply for overlapping dates | Refused with a clear message | ☐ | ☐ | |
| 4.5 | Approve and reject | Supervisor approves one request and rejects another with remarks | Balance deducted on approval and restored on rejection; e-mails sent | ☐ | ☐ | |
| 4.6 | Cancel | Employee cancels a pending request | Status CANCELLED; balance restored | ☐ | ☐ | |
| 4.7 | Half day and holidays | Apply half-day leave across a holiday and a weekly off | Day count excludes holidays and weekly offs | ☐ | ☐ | |

## 5. Payroll, Parallel Spreadsheet Reconciliation and Payslip PDFs (W6-W8)

| ID | Scenario | Steps | Expected result | Pass | Fail | Remarks |
|---|---|---|---|:-:|:-:|---|
| 5.1 | Salary structure | Create components (earning, deduction, formula) and assign to employees | Formulas validate; invalid formulas are refused | ☐ | ☐ | |
| 5.2 | Payroll run | Create and process a run for a closed month | Gross, deductions and net computed for every employee | ☐ | ☐ | |
| 5.3 | Parallel reconciliation | Compare the run with the client's existing spreadsheet for the same month, employee by employee | Every employee's net matches within INR 1; differences documented in Remarks | ☐ | ☐ | |
| 5.4 | Attendance and leave impact | Include an LWP day and an unpaid absence | Pay is pro-rated as per the spreadsheet | ☐ | ☐ | |
| 5.5 | Approve and lock run | Approve the run | Run locked; further edits refused | ☐ | ☐ | |
| 5.6 | Payslip PDFs | Generate payslips; employee downloads their own | PDF shows correct company, employee, earnings, deductions, net; opens in a reader | ☐ | ☐ | |
| 5.7 | Access control | Employee tries to open another employee's payslip | Not found / forbidden | ☐ | ☐ | |
| 5.8 | Large amounts | Enter very large salary values | Values above the allowed cap are refused; no overflow | ☐ | ☐ | |

## 6. Statutory Exports (W9)

| ID | Scenario | Steps | Expected result | Pass | Fail | Remarks |
|---|---|---|---|:-:|:-:|---|
| 6.1 | PF ECR | Export ECR for the month | File accepted by the EPFO portal's validator; wages and contributions match the run | ☐ | ☐ | |
| 6.2 | ESIC | Export the ESIC return | Only eligible employees; contributions match | ☐ | ☐ | |
| 6.3 | Professional Tax | Export PT for the state | Slab amounts correct per employee | ☐ | ☐ | |
| 6.4 | Labour Welfare Fund | Export LWF | Employee and employer shares correct | ☐ | ☐ | |
| 6.5 | TDS 24Q | Export 24Q for the quarter | Deductee rows and totals match the run; accepted by the TDS validation utility | ☐ | ☐ | |
| 6.6 | Form 16 | Generate Form 16 for the year | Part A/B figures match payroll; PDF readable | ☐ | ☐ | |
| 6.7 | Tax declaration | Employee saves an investment declaration | TDS recomputed in the next run | ☐ | ☐ | |

## 7. Loans and Expenses (W10)

| ID | Scenario | Steps | Expected result | Pass | Fail | Remarks |
|---|---|---|---|:-:|:-:|---|
| 7.1 | Loan application | Employee applies; admin approves with an instalment plan | Schedule created; EMI deducted in payroll | ☐ | ☐ | |
| 7.2 | Loan closure | Pay off a loan early | Remaining instalments cleared | ☐ | ☐ | |
| 7.3 | Expense claim | Submit a claim with a receipt image and a per-km claim | Amount computed; receipt stored | ☐ | ☐ | |
| 7.4 | Expense approval | Supervisor or admin approves and rejects claims | Approved amount flows to payroll; rejected does not | ☐ | ☐ | |

## 8. Uniforms, Inventory and GST Registers (W11-W12)

| ID | Scenario | Steps | Expected result | Pass | Fail | Remarks |
|---|---|---|---|:-:|:-:|---|
| 8.1 | Inventory masters and stock | Create items, receive stock with GST | Stock and GST ledgers updated | ☐ | ☐ | |
| 8.2 | Issue uniform | Issue to an employee; record sizes | Stock reduces; employee sees the issue | ☐ | ☐ | |
| 8.3 | Replacement request | Employee requests a replacement; admin approves | Stock and request status update | ☐ | ☐ | |
| 8.4 | Vouchers and statements | Open vouchers and stock statements | Totals reconcile with movements | ☐ | ☐ | |
| 8.5 | GST registers | Export the GST Purchase Register and Sales Register | Taxable value and GST by rate match the entries | ☐ | ☐ | |
| 8.6 | Amount limits | Enter very large quantities or prices | Refused above the cap; no overflow | ☐ | ☐ | |

## 9. Performance, Insurance and Full-and-Final Settlement (W13-W14)

| ID | Scenario | Steps | Expected result | Pass | Fail | Remarks |
|---|---|---|---|:-:|:-:|---|
| 9.1 | Performance cycle | Create a cycle; employee self-review; manager review | Deadlines enforced; ratings recorded | ☐ | ☐ | |
| 9.2 | Insurance | Enrol dependants; update nominee | Policy and nominee details saved; limits enforced | ☐ | ☐ | |
| 9.3 | Announcements and tickets | Publish an announcement; employee raises an HR ticket with an attachment | Visible to the right audience; ticket thread works | ☐ | ☐ | |
| 9.4 | Documents vault | Employee uploads a document; admin verifies | Verified documents cannot be deleted by the employee | ☐ | ☐ | |
| 9.5 | Exit and F&F | Start an exit; compute settlement (notice, leave encashment, loans) | Settlement figures match the client's manual working; PDF generated | ☐ | ☐ | |
| 9.6 | Reports and search | Open dashboards and global search as admin and as supervisor | Counts correct; supervisors do not see HR tickets they should not | ☐ | ☐ | |

## 10. Security and Disaster Recovery (W15-W16)

| ID | Scenario | Steps | Expected result | Pass | Fail | Remarks |
|---|---|---|---|:-:|:-:|---|
| 10.1 | Wrong password handling | Enter a wrong password five times, then the right one | Every failure shows the same generic message; locked state is not revealed | ☐ | ☐ | |
| 10.2 | Forgot password | Use Forgot password with company code and e-mail; enter the e-mailed code and a new password | Code works once; sessions on other devices are signed out | ☐ | ☐ | |
| 10.3 | Reset code abuse | Enter a wrong code 5 times; reuse a used code; request many codes | Code is invalidated; reuse refused; throttled with 429 | ☐ | ☐ | |
| 10.4 | Password rules | Try a password containing the e-mail, employee code or mobile; reuse one of the last 3 | Rejected with a clear message | ☐ | ☐ | |
| 10.5 | Role access | Employee and supervisor open admin URLs | Redirected or refused | ☐ | ☐ | |
| 10.6 | Two-factor | Admin signs in with TOTP | Required for admin roles; wrong code refused | ☐ | ☐ | |
| 10.7 | Audit log | Open the audit log after the above steps | Sign-ins, lockouts, resets, approvals appear and cannot be edited | ☐ | ☐ | |
| 10.8 | Backup | Run deploy/scripts/backup.sh | Dump and file mirror created with a checksum | ☐ | ☐ | |
| 10.9 | Restore drill | Run deploy/scripts/restore.sh against a scratch database and bucket | Completes with exit 0; row counts match the source | ☐ | ☐ | |
| 10.10 | Responsive layout | Open key screens at 320px and 768px widths | No horizontal scrolling; menus usable | ☐ | ☐ | |

## Defect log

| # | Scenario ID | Description | Severity (High/Med/Low) | Raised by | Status |
|---|---|---|---|---|---|
| 1 | | | | | |
| 2 | | | | | |
| 3 | | | | | |

## Module summary

| Module | Scenarios | Pass | Fail | Accepted with remarks | Module sign-off (initials) |
|---|:-:|:-:|:-:|:-:|---|
| 1. Company Sign-up and GST Approval | 8 | | | | |
| 2. Organisation Masters and Bulk CSV Import | 8 | | | | |
| 3. GPS Attendance, Overnight Shifts and 24-hour Auto-Absent | 9 | | | | |
| 4. Leave Accruals and Approvals | 7 | | | | |
| 5. Payroll, Parallel Spreadsheet Reconciliation and Payslip PDFs | 8 | | | | |
| 6. Statutory Exports | 7 | | | | |
| 7. Loans and Expenses | 4 | | | | |
| 8. Uniforms, Inventory and GST Registers | 6 | | | | |
| 9. Performance, Insurance and Full-and-Final Settlement | 6 | | | | |
| 10. Security and Disaster Recovery | 10 | | | | |

## Final sign-off

Overall result:  ☐ Accepted   ☐ Accepted with the conditions below   ☐ Not accepted

Conditions / open items: ______________________________________________________________

| Role | Name | Signature | Date |
|---|---|---|---|
| Client business owner | | | |
| Client HR / payroll lead | | | |
| Client finance / statutory lead | | | |
| Client IT / security representative | | | |
| Delivery lead | | | |
| QA lead | | | |
