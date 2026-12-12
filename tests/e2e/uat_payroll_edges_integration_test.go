//go:build integration

package e2e

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestPayrollJoinExitAndZeroAttendance: joining and exit dates, a month with no attendance, overtime and
// employees with no bank or statutory profile, through real runs.
func TestPayrollJoinExitAndZeroAttendance(t *testing.T) {
	p := newP2(t)
	ctx := context.Background()
	p.clk.set(time.Date(2027, 1, 5, 10, 0, 0, 0, time.FixedZone("IST", 5*3600+1800)))
	const base = "/api/v1/admin/payroll"
	exec := func(q string, args ...any) {
		if _, err := p.env.Owner.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	gID := str(p.must("POST", "/api/v1/org/designations", p.admin, map[string]any{"code": "ENG", "name": "Engineer", "id_prefix": "ENG"}, 201), "id")
	sID := str(p.must("POST", "/api/v1/org/shifts", p.admin, map[string]any{"code": "GEN", "name": "General", "start_time": "09:00", "end_time": "18:00"}, 201), "id")

	hire := func(name string) string {
		id := str(p.hire(name, name+"@acme.co", "EMPLOYEE", "", sID, gID, ""), "id")
		p.must("POST", base+"/employees/"+id+"/structure", p.admin, map[string]any{"effective_from": "2026-10-01", "components": []any{
			map[string]any{"head_code": "BASIC", "amount_paise": 1400000},
			map[string]any{"head_code": "SPL_ALLOW", "amount_paise": 100000},
		}}, 201)
		return id
	}
	joiner, leaver, absent := hire("Joiner"), hire("Leaver"), hire("Absent")
	exec(`UPDATE employees SET doj='2026-12-12' WHERE id=$1`, joiner)
	exec(`UPDATE employees SET exit_date='2026-11-15', status='EXITED' WHERE id=$1`, leaver)

	present := func(id string, from, to time.Time) {
		for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
			if d.Weekday() != time.Sunday {
				exec(`INSERT INTO att_daily (company_id, employee_id, business_date, status, worked_min) VALUES ($1,$2,$3,'PRESENT',480)`, p.co, id, d)
			}
		}
	}
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	present(leaver, day(11, 1), day(11, 15))
	present(joiner, day(12, 12), day(12, 31))
	// overtime is paid only inside an approved slot: two hours after the shift on 15 December
	exec(`UPDATE att_daily SET worked_min=600, source='CLIENT_IMPORT', verified_by=$2, verified_at=now(), first_in='2026-12-15 09:00+05:30', last_out='2026-12-15 20:00+05:30'
		WHERE employee_id=$1 AND business_date='2026-12-15'`, joiner, uuid.New())
	exec(`INSERT INTO att_ot_slots (company_id, employee_id, business_date, starts_at, ends_at, max_minutes, reason, created_by)
		VALUES ($1,$2,'2026-12-15','2026-12-15 18:00+05:30','2026-12-15 20:00+05:30',120,'month end stock count',$3)`, p.co, joiner, uuid.New())

	run := func(month int) (string, map[string]map[string]any) {
		r := p.must("POST", base+"/runs", p.admin, map[string]any{"month": month, "year": 2026}, 201)
		id := str(r["run"].(map[string]any), "id")
		out := map[string]map[string]any{}
		for _, it := range items(t, p.must("GET", base+"/runs/"+id+"?lines=true", p.admin, nil, 200), "items") {
			out[str(it, "employee_id")] = it
		}
		return id, out
	}
	line := func(it map[string]any, code string) int64 {
		var sum int64
		for _, l := range items(t, it, "lines") {
			if l["code"] == code {
				sum += num(l, "amount_paise")
			}
		}
		return sum
	}
	days := func(it map[string]any, k string) float64 { v, _ := it[k].(float64); return v }
	zero := func(it map[string]any, label string) {
		t.Helper()
		if days(it, "paid_days") != 0 || num(it, "gross_paise") != 0 || num(it, "net_paise") != 0 || line(it, "PF_EE") != 0 || line(it, "PT") != 0 {
			t.Fatalf("%s: a month never at work pays nothing: %v", label, it)
		}
	}

	novID, nov := run(11)
	if _, ok := nov[joiner]; ok {
		t.Fatalf("someone who joins in December is not in November: %v", nov[joiner])
	}
	if it := nov[leaver]; it == nil || days(it, "paid_days") != 15 || line(it, "BASIC") != 700000 || line(it, "PF_EE") != 84000 {
		t.Fatalf("leaver is paid to the exit date, PF on the reduced basic: %v", it)
	}
	zero(nov[absent], "November")
	for _, step := range []string{"process", "lock"} {
		p.must("POST", base+"/runs/"+novID+"/"+step, p.admin, nil, 200)
	}
	p.must("POST", base+"/runs/"+novID+"/mark-paid", p.admin, map[string]any{}, 200)

	_, dec := run(12)
	if _, ok := dec[leaver]; ok {
		t.Fatalf("an employee who left in November is not in December: %v", dec[leaver])
	}
	it := dec[joiner]
	if it == nil || days(it, "paid_days") != 20 || days(it, "lop_days") != 11 || num(it, "overtime_minutes") != 120 {
		t.Fatalf("joiner is paid from 12 December with the worked overtime: %v", it)
	}
	if got, want := line(it, "BASIC"), int64(1400000*20/31); got < want-100 || got > want+100 {
		t.Fatalf("basic pro-rated to 20/31 days: %d want about %d", got, want)
	}
	if num(it, "gross_paise") <= line(it, "BASIC")+line(it, "SPL_ALLOW") {
		t.Fatalf("overtime is paid on top: %v", it)
	}
	zero(dec[absent], "December")
}
