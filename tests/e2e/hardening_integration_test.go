//go:build integration

package e2e

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/SandeepHemba/HRMS/shared/config"
)

var hardIST = time.FixedZone("IST", 5*3600+1800)

// hardSetup is one supervisor, one report and an unrelated supervisor on a 09:00-18:00 shift.
type hardSetup struct {
	p                        *p2
	supTok, otherTok, empTok string
	empID                    string
}

func newHardSetup(t *testing.T, opts ...func(*config.Config)) hardSetup {
	p := newP2(t, opts...)
	p.clk.set(time.Date(2026, 11, 2, 9, 0, 0, 0, hardIST))
	desg := p.must("POST", "/api/v1/org/designations", p.admin, map[string]any{"code": "OPR", "name": "Operator", "id_prefix": "OPR"}, 201)
	shift := p.must("POST", "/api/v1/org/shifts", p.admin, map[string]any{"code": "GEN", "name": "General Day Shift", "start_time": "09:00", "end_time": "18:00"}, 201)
	gID, sID := str(desg, "id"), str(shift, "id")
	sup := p.hire("Sita", "sita@acme.co", "SUPERVISOR", "", sID, gID, "")
	other := p.hire("Omar", "omar@acme.co", "SUPERVISOR", "", sID, gID, "")
	emp := p.hire("Ravi", "ravi@acme.co", "EMPLOYEE", str(sup, "id"), sID, gID, "")
	s := hardSetup{p: p, supTok: p.activate(sup), otherTok: p.activate(other), empTok: p.activate(emp), empID: str(emp, "id")}
	p.must("PUT", "/api/v1/admin/payroll/settings", p.admin, map[string]any{"days_basis": "FIXED_30", "rounding_mode": "NEAREST_RUPEE", "attendance_cutoff_day": 31, "default_tax_regime": "NEW"}, 200)
	p.must("POST", "/api/v1/admin/payroll/employees/"+s.empID+"/structure", p.admin, map[string]any{"effective_from": "2026-01-05", "components": []any{
		map[string]any{"head_code": "BASIC", "amount_paise": 3000000}, map[string]any{"head_code": "HRA"}, map[string]any{"head_code": "SPL_ALLOW", "amount_paise": 800000}}}, 201)
	return s
}

// present marks every day of a month PRESENT, except the ones listed as ABSENT.
func (s hardSetup) present(year int, month time.Month, absent ...int) {
	for d := time.Date(year, month, 1, 0, 0, 0, 0, time.UTC); d.Month() == month; d = d.AddDate(0, 0, 1) {
		status := "PRESENT"
		for _, a := range absent {
			if d.Day() == a {
				status = "ABSENT"
			}
		}
		s.p.sql(`INSERT INTO att_daily (company_id, employee_id, business_date, status, worked_min) VALUES ($1,$2,$3,$4::att_day_status,480)
			ON CONFLICT DO NOTHING`, s.p.co, s.empID, d, status)
	}
}

// lockRun generates, processes and locks a month and returns the employee's line.
func (s hardSetup) lockRun(t *testing.T, month, year int) map[string]any {
	t.Helper()
	const pb = "/api/v1/admin/payroll"
	p := s.p
	run := p.must("POST", pb+"/runs", p.admin, map[string]any{"month": month, "year": year}, 201)
	rid := str(run["run"].(map[string]any), "id")
	p.must("POST", pb+"/runs/"+rid+"/process", p.admin, nil, 200)
	p.must("POST", pb+"/runs/"+rid+"/lock", p.admin, nil, 200)
	for _, it := range items(t, p.must("GET", pb+"/runs/"+rid+"?lines=true", p.admin, nil, 200), "items") {
		if str(it, "employee_id") == s.empID {
			return it
		}
	}
	t.Fatalf("no line for the employee in %d-%d", month, year)
	return nil
}

func TestOvertimeOnlyInsideApprovedSlots(t *testing.T) {
	s := newHardSetup(t)
	p := s.p
	const att = "/api/v1/attendance"
	ctx := context.Background()

	// a real punch day: 09:00 AM to 09:00 PM without a slot records the time but no overtime
	p.must("POST", att+"/check-in", s.empTok, nil, 201)
	p.clk.set(time.Date(2026, 11, 2, 21, 0, 0, 0, hardIST))
	p.must("POST", att+"/check-out", s.empTok, nil, 200)

	day := func(d int) string { return fmt.Sprintf("2026-11-%02d", d) }
	work := func(d, outHour int) {
		t.Helper()
		p.clk.set(time.Date(2026, 11, d, 23, 0, 0, 0, hardIST))
		p.must("PUT", att+"/admin/entry", p.admin, map[string]any{"employee_id": s.empID, "business_date": day(d), "status": "PRESENT",
			"in_time": time.Date(2026, 11, d, 9, 0, 0, 0, hardIST), "out_time": time.Date(2026, 11, d, outHour, 0, 0, 0, hardIST), "reason": "register"}, 200)
	}
	slot := func(tok, date, from, to string, max any, want int) map[string]any {
		t.Helper()
		body := map[string]any{"employee_id": s.empID, "date": date, "start_time": from, "end_time": to, "reason": "stock count"}
		if max != nil {
			body["max_approved_minutes"] = max
		}
		return p.must("POST", att+"/ot-slots", tok, body, want)
	}

	// who may assign
	p.clk.set(time.Date(2026, 11, 3, 8, 0, 0, 0, hardIST))
	slot(s.empTok, day(5), "18:00", "20:00", nil, 403)
	slot(s.otherTok, day(5), "18:00", "20:00", nil, 404)
	slot(s.supTok, day(5), "17:00", "20:00", nil, 422) // overlaps the shift itself
	slot(s.supTok, day(5), "18:00", "20:00", 500, 422) // cap longer than the slot
	a := slot(s.supTok, day(5), "18:00", "20:00", nil, 201)
	slot(s.supTok, day(5), "20:00", "21:00", nil, 409)
	slot(p.admin, day(6), "18:00", "22:00", 90, 201)
	slot(s.supTok, day(9), "18:00", "20:00", nil, 201)
	cancelled := slot(s.supTok, day(10), "18:00", "20:00", nil, 201)
	p.must("DELETE", att+"/ot-slots/"+str(cancelled, "id"), s.supTok, nil, 204)
	if num(a, "max_approved_minutes") != 120 || num(a, "approved_ot_minutes") != 0 {
		t.Fatalf("slot before any punch: %v", a)
	}

	work(3, 18) // the normal shift
	work(4, 21) // late, no slot
	work(5, 21) // 3h late, 2h approved
	work(6, 21) // capped at 90 minutes
	work(9, 19) // left before the slot ended
	work(10, 21)

	p.clk.set(time.Date(2026, 11, 11, 10, 0, 0, 0, hardIST))
	want := map[string]int64{day(2): 0, day(3): 0, day(4): 0, day(5): 120, day(6): 90, day(9): 60, day(10): 0}
	for _, d := range items(t, p.must("GET", att+"/me?from="+day(1)+"&to="+day(11), s.empTok, nil, 200), "items") {
		if w, ok := want[str(d, "business_date")]; ok && num(d, "approved_ot_minutes") != w {
			t.Errorf("%s: approved OT %d, want %d", str(d, "business_date"), num(d, "approved_ot_minutes"), w)
		}
	}
	// the punched day keeps its real worked time
	var worked int
	if err := p.env.Owner.QueryRow(ctx, `SELECT worked_min FROM att_daily WHERE company_id=$1 AND employee_id=$2 AND business_date='2026-11-02'`, p.co, s.empID).Scan(&worked); err != nil || worked != 720 {
		t.Fatalf("worked minutes are still recorded: %d %v", worked, err)
	}

	p.clk.set(time.Date(2026, 12, 2, 10, 0, 0, 0, hardIST))
	s.present(2026, 11)
	it := s.lockRun(t, 11, 2026)
	if num(it, "overtime_minutes") != 270 || lineAmt(it, "OT_PAY") <= 0 {
		t.Fatalf("payroll pays exactly the approved overlap: %v", it)
	}
	slot(p.admin, day(12), "18:00", "20:00", nil, 409) // the month is closed
}

func TestClosedMonthSettlement(t *testing.T) {
	s := newHardSetup(t)
	p := s.p
	const pay, pb = "/api/v1/payroll", "/api/v1/admin/payroll"

	s.present(2026, 11, 10, 11)
	p.clk.set(time.Date(2026, 12, 2, 10, 0, 0, 0, hardIST))
	if v := p.must("GET", pay+"/closed-period?date=2026-11-10", p.admin, nil, 200); v["closed"] != false {
		t.Fatalf("no run yet: %v", v)
	}
	s.lockRun(t, 11, 2026)
	if v := p.must("GET", pay+"/closed-period?date=2026-11-10", s.supTok, nil, 200); v["closed"] != true || v["status"] != "LOCKED" || num(v, "month") != 11 {
		t.Fatalf("closed period: %v", v)
	}
	p.must("GET", pay+"/closed-period?date=2026-11-10", s.empTok, nil, 403)

	settle := func(tok, choice, date string, want int) map[string]any {
		t.Helper()
		return p.must("POST", pay+"/retro-settlement", tok, map[string]any{"choice": choice, "items": []any{map[string]any{"employee_id": s.empID, "date": date}}}, want)
	}
	mark := func(date string) {
		t.Helper()
		p.must("PUT", "/api/v1/attendance/admin/entry", p.admin, map[string]any{"employee_id": s.empID, "business_date": date, "status": "PRESENT", "reason": "register missed"}, 200)
	}
	outcome := func(v map[string]any) string { return str(items(t, v, "items")[0], "outcome") }

	mark("2026-11-10")
	settle(s.otherTok, "NEXT_RUN", "2026-11-10", 404)
	settle(s.empTok, "NEXT_RUN", "2026-11-10", 403)
	settle(p.admin, "LATER", "2026-11-10", 422)
	if o := outcome(settle(s.supTok, "NEXT_RUN", "2026-11-10", 200)); o != "QUEUED" {
		t.Fatalf("next run: %s", o)
	}
	mark("2026-11-11")
	if o := outcome(settle(p.admin, "OFF_CYCLE", "2026-11-11", 200)); o != "OFF_CYCLE" {
		t.Fatalf("off-cycle: %s", o)
	}
	byStatus := map[string]map[string]any{}
	for _, a := range items(t, p.must("GET", pb+"/retro-adjustments", p.admin, nil, 200), "items") {
		byStatus[str(a, "status")+"/"+str(a, "disbursement")] = a
	}
	queued, off := byStatus["QUEUED_NEXT_RUN/NEXT_RUN"], byStatus["PENDING/OFF_CYCLE"]
	if queued == nil || off == nil || num(queued, "net_paise") <= 0 || num(off, "net_paise") <= 0 {
		t.Fatalf("one queued, one waiting for an off-cycle payout: %v", byStatus)
	}

	// the next regular run absorbs only the queued day
	p.clk.set(time.Date(2027, 1, 2, 10, 0, 0, 0, hardIST))
	s.present(2026, 12)
	dec := s.lockRun(t, 12, 2026)
	if got := lineAmt(dec, "MISSED_ATT_PAY"); got != num(queued, "gross_paise") {
		t.Fatalf("December pays the queued day as missed attendance, got %d want %d: %v", got, num(queued, "gross_paise"), dec)
	}
	p.must("POST", pb+"/retro-adjustments/"+str(off, "id")+"/pay-off-cycle", p.admin, map[string]any{"payment_mode": "NEFT", "payment_reference": "UTR-OFF-1", "paid_on": "2027-01-02"}, 200)
}

func TestLoanAndAdvanceLifecycle(t *testing.T) {
	s := newHardSetup(t)
	p := s.p
	const fa, fm, fe = "/api/v1/admin/finance", "/api/v1/finance", "/api/v1/finance/team"
	p.clk.set(time.Date(2026, 11, 2, 10, 0, 0, 0, hardIST))

	borrow := func(code, category string, amount int64, months int) string {
		t.Helper()
		head := p.must("POST", fa+"/loan-heads", p.admin, map[string]any{"code": code, "name": code, "category": category, "max_amount_paise": 2000000, "max_tenure_months": months}, 201)
		l := p.must("POST", fm+"/my-loans", s.empTok, map[string]any{"head_id": str(head, "id"), "principal_paise": amount, "tenure_months": months, "reason": "medical"}, 201)
		id := str(l, "id")
		p.must("POST", fe+"/loans/"+id+"/review", s.supTok, map[string]any{"approve": true}, 200)
		p.must("POST", fa+"/loans/"+id+"/decide", p.admin, map[string]any{"approve": true}, 200)
		p.must("POST", fa+"/loans/"+id+"/disburse", p.admin, map[string]any{"disbursement_date": "2026-11-02", "start_deduction_month": 11, "start_deduction_year": 2026}, 200)
		return id
	}
	adv := borrow("SAL_ADV", "SALARY_ADVANCE", 300000, 1) // ₹3,000, one month
	loan := borrow("PL", "LOAN", 1200000, 3)              // ₹12,000, 3 × ₹4,000

	state := func(id string) (string, int64) {
		v := p.must("GET", fm+"/my-loans/"+id, s.empTok, nil, 200)
		return str(v, "status"), num(v, "outstanding_paise")
	}
	steps := []struct {
		month, year     int
		loanDed, advDed int64
		loanLeft        int64
		loanState       string
	}{
		{11, 2026, 400000, 300000, 800000, "DISBURSED"},
		{12, 2026, 400000, -1, 400000, "DISBURSED"},
		{1, 2027, 400000, -1, 0, "CLOSED"},
		{2, 2027, -1, -1, 0, "CLOSED"}, // nothing left to recover
	}
	for _, x := range steps {
		p.clk.set(time.Date(x.year, time.Month(x.month)+1, 2, 10, 0, 0, 0, hardIST))
		s.present(x.year, time.Month(x.month))
		it := s.lockRun(t, x.month, x.year)
		if lineAmt(it, "LOAN_DED") != x.loanDed || lineAmt(it, "ADVANCE_DED") != x.advDed {
			t.Fatalf("%d-%d: LOAN_DED %d want %d, ADVANCE_DED %d want %d", x.month, x.year, lineAmt(it, "LOAN_DED"), x.loanDed, lineAmt(it, "ADVANCE_DED"), x.advDed)
		}
		if st, left := state(loan); st != x.loanState || left != x.loanLeft {
			t.Fatalf("%d-%d: loan %s %d, want %s %d", x.month, x.year, st, left, x.loanState, x.loanLeft)
		}
		if st, left := state(adv); st != "CLOSED" || left != 0 {
			t.Fatalf("%d-%d: advance %s %d", x.month, x.year, st, left)
		}
	}
}

func TestIndianDateAndTimeFormats(t *testing.T) {
	s := newHardSetup(t)
	p := s.p
	p.clk.set(time.Date(2026, 11, 3, 10, 0, 0, 0, hardIST))

	// the import accepts what the template shows, and answers in ISO
	csv := "employee_id,date,status,in_time,out_time,remarks\n" + s.empID + ",02-11-2026,PRESENT,09:00 AM,06:00 PM,register\n"
	code, out := p.upload("/api/v1/attendance/admin/import?mode=commit&reason=register", p.admin, "a.csv", []byte(csv))
	if code != 200 || num(out, "added") != 1 {
		t.Fatalf("import: %d %v", code, out)
	}
	if rows := items(t, out, "rows"); str(rows[0], "date") != "2026-11-02" {
		t.Fatalf("API dates stay ISO: %v", rows)
	}

	p.clk.set(time.Date(2026, 12, 2, 10, 0, 0, 0, hardIST))
	types := items(t, p.must("GET", "/api/v1/leave/types", s.empTok, nil, 200), "items")
	if len(types) == 0 {
		p.must("POST", "/api/v1/leave/types", p.admin, map[string]any{"code": "UNP", "name": "Unpaid", "paid": false, "tracked": false, "accrual": "NONE"}, 201)
		types = items(t, p.must("GET", "/api/v1/leave/types", s.empTok, nil, 200), "items")
	}
	p.must("POST", "/api/v1/leave/applications", s.empTok, map[string]any{"leave_type_id": str(types[len(types)-1], "id"), "from_date": "2026-12-14", "reason": "family function"}, 201)
	n := items(t, p.must("GET", "/api/v1/notifications", s.supTok, nil, 200), "items")
	if len(n) == 0 || !strings.Contains(fmt.Sprint(n[0]), "14-12-2026") || strings.Contains(str(n[0], "body"), "2026-12-14") {
		t.Fatalf("notifications use DD-MM-YYYY: %v", n)
	}
}
