# HRMS User Guide (Deliverable 8)

Three guides: **[Company Admin](#1-company-admin)**, **[Supervisor](#2-supervisor)**, **[Employee](#3-employee)**. Sign in at your company's HRMS address with the company code, then your e-mail, mobile number or employee ID. A temporary password must be changed at first sign-in. The top bar has Search (`Ctrl K`), the approvals bell (approvers) and your account menu (change password, sign out). On phones, open the menu with the hamburger button.

---

## 1. Company Admin

### 1.1 First-time setup (in this order)
1. **Master Data**: *Department*, *Designation* (set the Employee-ID prefix), *Work Location* (tick **Capture GPS** for sites where check-in must record location), *Shift* (a shift whose end is earlier than its start is **overnight**; the attendance day belongs to the day it started), *Holiday*, *Attendance Policy* (late grace, auto-absent window).
2. **Leave Types**: review the defaults seeded for your company; set yearly entitlement, carry-forward and half-day rules.
3. **Payroll -> Setup**: salary heads (earnings, deductions, employer contributions), statutory configuration (PF, ESIC, Professional Tax, Labour Welfare Fund, bonus), tax slabs.
4. **Loan & Expense Heads**: create loan heads (max amount, tenure, interest) and expense heads (*Per-km* with a rate, *Fixed allowance*, *General reimbursement* with limit and **receipt required**).
5. **Uniform & Inventory -> Masters**: GST slabs, supplier/customer parties, stores, item groups, items (sizes, unit cost, reorder level); then **Issue & Returns -> Entitlements** to define what each designation receives and how often.
6. **Performance**: create a review cycle and activate it. **Group Insurance**: add policies. **Announcements**: publish notices (everyone or a department).

### 1.2 Onboarding employees
- **Employees -> Add** (or **Bulk Import** with the CSV template: preview first, then commit). Choose role, supervisor, shift, location and department. A one-time **temporary password** is shown once; share it securely.
- **Payroll -> Salary Fixation**: set the salary structure for the employee (effective date, head amounts).
- Row actions on every master list: **Edit**, **Deactivate / Activate** (asks for confirmation; history is kept), **View**.

### 1.3 Attendance
- **Attendance** shows the day for everyone. Check-in/out is by the employee; GPS is recorded only at GPS-enabled locations.
- **Overnight shifts**: a night worker checks in at 22:00 and out at 06:00; the session counts for the day it started.
- **24-hour rule**: if an employee never checks out, a reminder is sent after 22 hours and the session is auto-closed and marked **absent** at 24 hours (see *Auto-absent* on the attendance screen). Employees can ask for **regularization** within 14 days; a supervisor (their own team) or an admin decides, never the requester.
- **Approvals** is the single queue for leave and regularization requests.

### 1.4 Leave
Approve or reject under **Approvals** (a rejection needs a reason). Balances update on approval; cancelled leave restores the balance.

### 1.5 Payroll (monthly)
1. **Payroll Runs -> New run**: pick the month (it opens on the first month that is not yet locked; future months are not allowed). **Preview** calculates everyone and saves nothing; read the warnings.
2. **Create draft run**, open it, check attendance, LOP days, loan EMIs, insurance premium and recoveries.
3. **Process** (recalculates and freezes attendance), then **Lock** (generates and e-mails payslips; figures can no longer change), then **Mark paid**.
4. **TDS Declarations**: verify or reject the employee's declared investments; verified amounts drive TDS.
5. **Statutory & Tax Reports**: EPF ECR, ESIC, Professional Tax, LWF, bonus register, annual statement / Form 16 summary (CSV, Excel or PDF). Every download is audit-logged.
- **Full & Final**: *Calculate* with the last working day and reason; the draft shows gratuity, leave encashment, notice shortfall and recoveries (open loans, advances, uniforms). It is a draft until you **Approve** and then **Settle**, which exits the employee. Review the draft carefully before approving.

### 1.6 Loans, advances and expenses
- Employee applies -> supervisor reviews and forwards -> you **Approve**, then **Disburse** (choose the first deduction month; an EMI schedule is generated and deducted automatically in payroll as *Loan Recovery*, or *Advance Recovery* for a salary advance). Foreclosing takes the principal owed plus interest to date.
- Expense claims: open the **receipt preview** on each line, approve, then **Reimburse** (enter the payment reference). Program advances: **Approve & Disburse**; the employee later adjusts them against a claim.

### 1.7 Uniforms and GST vouchers
- **Stock**: receive, adjust, write off. **Issue & Returns**: choose an employee -> *Issue item*, *Return*, *Exchange* (new size; good unit back to stock or scrapped), *Damage / Loss* (optionally chargeable to salary).
- **Replacements**: approve employee requests; optionally charge and **issue now** from a store.
- **Vouchers**: post **Purchase** (supplier, store, lines with GST), **Sale**, **Receipt**, **Payment**. CGST+SGST vs IGST follows the place of supply.
- **Statements**: Party Ledger, Receipts, Payments, Stock valuation, **GST purchase / sales registers** (HSN-wise and slab-wise), exportable to CSV or Excel.

### 1.8 People services
- **Group Insurance -> Enrollments -> Enroll** an employee (member card, nominee); the employee share is deducted in payroll as *Insurance Premium*.
- **HR Tickets**: open a ticket, **Reply** (moves it to *In progress*), then **Mark resolved** or **Close**.
- **Document Vault**: open an employee document (secure, expiring link), then **Verify**; you can also upload letters on their behalf.
- **Performance**: monitor cycles and ratings. **Users & Roles**: unlock, reset password, change role. **Audit Log**: who did what and when.

---

## 2. Supervisor

Your dashboard shows your team, today's attendance and what needs action. The bell shows pending approvals.

- **My Team / Team Attendance**: see each report's status, lateness and open sessions.
- **Approvals**: *Leave* - **Approve** or **Reject** (reason required to reject). *Regularization* - review the requested times and reason, approve or reject. You cannot decide your own requests.
- **Loans & Expenses**: review each team member's loan, advance or expense claim. For claims, **open every receipt** before deciding; **Forward** passes it to the admin for final approval, **Reject** needs a reason.
- **Team Performance**: **Assign goal** (title, target, weight) to a team member; when the employee submits a self-appraisal, enter your **manager score** and remarks to complete the review.
- You also have every Employee screen for your own attendance, leave and payslips (see below).

---

## 3. Employee

### 3.1 Attendance
- **Dashboard -> Check in / Check out**. At GPS-enabled locations your browser asks for location permission; allow it, otherwise check-in fails. A running timer shows the active session; a second check-in the same day starts a new session and shows its own start time. Night shifts work the same way across midnight.
- Forgot to check out? After 22 h you get a reminder; at 24 h the session is closed as absent. Fix mistakes within 14 days with **My Attendance -> Request regularization** (dates, times, reason).

### 3.2 Leave
**My Leave -> Apply for leave**: choose the type (the dropdown shows your remaining days, e.g. *Casual Leave (12 days available)*), dates, optional half day, reason. A preview shows days and balance after. **Cancel** a pending or approved leave from the list (optional reason); the balance is restored.

### 3.3 Pay, tax and documents
- **My Payslips**: *Breakup* or *PDF* per month; *Annual statement & Form 16* tab for the financial year.
- **My Salary & Tax**: choose the regime and declare 80C/80D, rent paid and **Metro city (50% HRA exemption)**; **Submit declaration**. The admin verifies it.
- **My Documents**: upload KYC/ID files (PDF/PNG/JPG up to 5 MB) and preview them; the admin verifies.
- **My Profile**: personal details, bank and statutory IDs (masked).

### 3.4 Loans, advances and expenses
- **My Loans & Advances -> Apply**: pick the type, amount and months; the screen shows the estimated EMI. You can have one open application or running balance per loan type.
- **My Expenses & Travel -> New claim**: add a title and lines. *Per-km* lines need the distance (amount = km x rate); other lines need an amount and, where required, a **receipt**. **Save draft**, attach receipts, then **Submit**. Use **Request advance** for a program advance and adjust it in a later claim.

### 3.5 Uniforms
**My Uniforms**: *Sizes* tab - save your sizes. *Issued items* - **Confirm receipt** when you get an item; **Replace** to request a replacement (worn out, damaged, lost, size change; choose the size you need). Damaged or lost items may be charged to your salary; see *Deductions*. Track status under *Replacement requests*.

### 3.6 Performance, insurance and help
- **My Performance**: update progress on goals your supervisor assigned, then submit your **self-appraisal** rating and comments.
- **My Insurance**: policy, member card, nominee and dependents (**Edit nominee & dependents**).
- **Announcements**: company notices. **Help Desk -> Raise**: pick a category, subject and description (optional attachment). Replies appear in the ticket thread; you can mark it resolved.

---

### Quick troubleshooting
| Problem | What to do |
|---|---|
| "Too many attempts" at sign-in | wait one minute, then retry |
| Check-in says location required | allow location in the browser for this site |
| Leave button disabled | the preview found a problem (balance, overlap, past date); read the message under the dates |
| Cannot find a screen | press `Ctrl K` and type its name |
| Forgot password | on the sign-in page choose **Forgot password?** (`/forgot-password`), enter your company code and e-mail or employee ID, then the 6-digit code sent to your registered e-mail (valid 10 minutes) and a new password. Your company admin can also reset it (Users & Roles) |
