//go:build integration

package e2e

import (
	"context"
	"strings"
	"testing"
	"time"
)

const revPB = "/api/v1/admin/payroll"

// revise fixes a new salary: basic 40,000, HRA by formula, special allowance 10,000 (was 30,000 and 8,000).
func (s hardSetup) revise(from string) {
	s.p.must("POST", revPB+"/employees/"+s.empID+"/structure", s.p.admin, map[string]any{"effective_from": from, "components": []any{
		map[string]any{"head_code": "BASIC", "amount_paise": 4000000}, map[string]any{"head_code": "HRA"}, map[string]any{"head_code": "SPL_ALLOW", "amount_paise": 1000000}}}, 201)
}

func within(got, want, slack int64) bool { return got >= want-slack && got <= want+slack }

func TestMidMonthSalaryRevision(t *testing.T) {
	for name, c := range map[string]struct {
		absent           []int
		basic, special   int64 // paise, rounded to the rupee
		oldPaid, newPaid float64
	}{
		// September 2026 on a 30-day basis, revised on the 16th: 15 days at each salary
		"full attendance":    {nil, 3500000, 900000, 15, 15},
		"LOP in first half":  {[]int{3, 4}, 3300000, 846700, 13, 15},
		"LOP in second half": {[]int{21, 22}, 3233300, 833300, 15, 13},
	} {
		t.Run(name, func(t *testing.T) {
			s := newHardSetup(t)
			p := s.p
			s.revise("2026-09-16")
			s.present(2026, 9, c.absent...)
			it := s.lockRun(t, 9, 2026)
			if lineAmt(it, "BASIC") != c.basic || lineAmt(it, "SPL_ALLOW") != c.special {
				t.Fatalf("basic %d special %d, want %d %d", lineAmt(it, "BASIC"), lineAmt(it, "SPL_ALLOW"), c.basic, c.special)
			}
			if lineAmt(it, "PF_EE") != 180000 {
				t.Fatalf("EPF is capped once for the month, got %d", lineAmt(it, "PF_EE"))
			}
			segs := items(t, it, "segments")
			if len(segs) != 2 || str(segs[0], "from") != "2026-09-01" || str(segs[0], "to") != "2026-09-15" || str(segs[1], "from") != "2026-09-16" ||
				str(segs[1], "to") != "2026-09-30" || str(segs[0], "effective_from") != "2026-01-05" || str(segs[1], "effective_from") != "2026-09-16" ||
				segs[0]["paid_days"] != c.oldPaid || segs[1]["paid_days"] != c.newPaid {
				t.Fatalf("segments: %v", segs)
			}
			// the employee sees the same, on screen and in the PDF
			mine := p.must("GET", "/api/v1/payroll/my-payslips/"+str(it, "id"), s.empTok, nil, 200)
			if len(items(t, mine, "segments")) != 2 {
				t.Fatalf("my payslip: %v", mine["segments"])
			}
			var key string
			if err := p.env.Owner.QueryRow(context.Background(), `SELECT payslip_minio_key FROM payroll_items WHERE id=$1`, str(it, "id")).Scan(&key); err != nil {
				t.Fatal(err)
			}
			txt := pdfText(storedPDF(t, key))
			for _, want := range []string{"Salary revised mid-month", "16-09-2026", "05-01-2026"} {
				if !strings.Contains(txt, want) {
					t.Errorf("payslip PDF lacks %q", want)
				}
			}
		})
	}
}

// A revision entered after its month was processed owes only the days from its date.
func TestBackdatedMidMonthRevisionArrears(t *testing.T) {
	s := newHardSetup(t)
	p := s.p
	s.present(2026, 9)
	before := s.lockRun(t, 9, 2026)
	if _, split := before["segments"]; split {
		t.Fatalf("no revision yet: %v", before["segments"])
	}
	oldGross := num(before, "gross_paise")
	s.revise("2026-09-16")
	var newGross, arrears int64
	q := func(sql string, out *int64) {
		if err := p.env.Owner.QueryRow(context.Background(), sql, s.empID).Scan(out); err != nil {
			t.Fatal(err)
		}
	}
	q(`SELECT monthly_gross_paise FROM employee_salary_structures WHERE employee_id=$1 AND effective_to IS NULL`, &newGross)
	q(`SELECT delta_paise FROM payroll_arrears WHERE employee_id=$1 AND kind='REVISION'`, &arrears)
	if !within(arrears, (newGross-oldGross)/2, 100) {
		t.Fatalf("arrears %d, want half of %d", arrears, newGross-oldGross)
	}
}

// A day recovered after the run is paid at the salary of its date.
func TestMissedSalaryAcrossAMidMonthRevision(t *testing.T) {
	s := newHardSetup(t)
	p := s.p
	s.revise("2026-09-16")
	s.present(2026, 9, 3)
	it := s.lockRun(t, 9, 2026)
	var oldGross int64
	if err := p.env.Owner.QueryRow(context.Background(), `SELECT monthly_gross_paise FROM employee_salary_structures WHERE employee_id=$1 AND effective_to IS NOT NULL`, s.empID).Scan(&oldGross); err != nil {
		t.Fatal(err)
	}
	p.clk.set(time.Date(2026, 11, 3, 9, 0, 0, 0, hardIST))
	p.must("PUT", "/api/v1/attendance/admin/entry", p.admin, map[string]any{"employee_id": s.empID, "business_date": "2026-09-03", "status": "PRESENT", "reason": "register missed"}, 200)
	adjs := items(t, p.must("GET", revPB+"/retro-adjustments", p.admin, nil, 200), "items")
	if len(adjs) != 1 {
		t.Fatalf("adjustments: %v (run %v)", adjs, it["id"])
	}
	if gross := num(adjs[0], "gross_paise"); !within(gross, oldGross/30, 200) {
		t.Fatalf("recovered day priced at %d, want a day of the old salary %d", gross, oldGross/30)
	}
}
