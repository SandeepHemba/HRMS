package payroll

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func exFixture() []exItem {
	exit := time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)
	mk := func(code, name, state string, paid, lop float64, gross int64, snap map[string]any, lines ...LineView) exItem {
		snap["state_code"] = state
		return exItem{Code: code, Name: name, PaidDays: paid, LOPDays: lop, Gross: gross, Snap: snap, Lines: lines}
	}
	a := mk("E1", "Asha", "27", 30, 0, 3000000, map[string]any{"uan": "100000000001", "pf_wage_paise": 1800000.0, "esi_wage_paise": 0.0,
		"epf": map[string]any{"wage": 1800000.0, "ee": 216000.0, "eps": 124950.0, "epf_er": 91050.0}},
		LineView{Code: "PT", AmountPaise: 20000}, LineView{Code: "LWF_EE", AmountPaise: 2000}, LineView{Code: "LWF_ER", AmountPaise: 4000})
	b := mk("E2", "Bala", "27", 28, 2, 1800000, map[string]any{"esic_no": "1234567890", "esi_wage_paise": 1800000.0, "pf_wage_paise": 0.0, "epf": map[string]any{"wage": 0.0}},
		LineView{Code: "ESI_EE", AmountPaise: 13500}, LineView{Code: "ESI_ER", AmountPaise: 58500}, LineView{Code: "PT", AmountPaise: 20000})
	c := mk("E3", "Chitra", "29", 0, 30, 0, map[string]any{"esic_no": "9876543210", "esi_wage_paise": 0.0, "epf": map[string]any{"wage": 0.0}})
	c.ExitDate = &exit
	d := mk("E4", "Dev", "29", 0, 30, 0, map[string]any{"esic_no": "1111111111", "esi_wage_paise": 0.0, "epf": map[string]any{"wage": 0.0}})
	return []exItem{a, b, c, d}
}

func TestECRTableAndText(t *testing.T) {
	tb := ecrTable(exFixture())
	if len(tb.Rows) != 2 { // one member plus the totals row; non-PF employees are excluded
		t.Fatalf("rows: %d", len(tb.Rows))
	}
	r := tb.Rows[0]
	if r[0].S != "100000000001" || r[3].S != "18000.00" || r[4].S != "15000.00" || r[5].S != "15000.00" {
		t.Fatalf("EPS and EDLI wages must be capped at 15,000: %+v", r)
	}
	var buf bytes.Buffer
	if err := WriteECRText(&buf, tb); err != nil {
		t.Fatal(err)
	}
	want := "100000000001#~#Asha#~#30000#~#18000#~#15000#~#15000#~#2160#~#1250#~#911#~#0#~#0\n"
	if buf.String() != want {
		t.Fatalf("ECR text:\n%q\nwant\n%q", buf.String(), want)
	}
}

func TestESICReasonCodes(t *testing.T) {
	run := RunView{PayMonth: 11, PayYear: 2026}
	tb := esicTable(exFixture(), run)
	got := map[string][2]string{}
	for _, r := range tb.Rows {
		got[r[1].S] = [2]string{r[6].S, r[7].S}
	}
	if len(tb.Rows) != 4 { // Bala (contributing), Chitra (left), Dev (on leave), totals
		t.Fatalf("rows: %v", got)
	}
	if got["Bala"][0] != "0" || got["Chitra"] != [2]string{"2", "10/11/2026"} || got["Dev"][0] != "1" {
		t.Fatalf("reason codes: %v", got)
	}
}

func TestPTLWFByState(t *testing.T) {
	tbs := ptLwfTables(exFixture())
	sum := tbs[0]
	if sum.Rows[0][0].S != "27" || sum.Rows[0][2].S != "2" || sum.Rows[0][3].S != "2" || sum.Rows[0][5].S != "400.00" || sum.Rows[0][6].S != "1" || sum.Rows[0][7].S != "20.00" || sum.Rows[0][8].S != "40.00" {
		t.Fatalf("Maharashtra row: %+v", sum.Rows[0])
	}
	if sum.Rows[0][1].S != "Maharashtra" || sum.Rows[len(sum.Rows)-1][5].S != "400.00" {
		t.Fatalf("name or total: %+v", sum.Rows)
	}
	if len(tbs[1].Rows) != 1 || tbs[1].Rows[0][3].S != "2" {
		t.Fatalf("slab breakup: %+v", tbs[1].Rows)
	}
}

func TestParseFY(t *testing.T) {
	if f, to, err := parseFY("2026-27"); err != nil || f != 202604 || to != 202703 {
		t.Fatalf("%d %d %v", f, to, err)
	}
	for _, bad := range []string{"", "2026", "2026-28", "26-27", "2026-2027", "1999-00", "2026-27;--"} {
		if _, _, err := parseFY(bad); err == nil {
			t.Fatalf("%q must be rejected", bad)
		}
	}
}

func TestAnnualStatementRender(t *testing.T) {
	a := AnnualStatement{FinancialYear: "2026-27", EmpCode: "E1", Name: "Asha", Company: CompanyInfo{Name: "Acme"},
		Heads:      []AnnualHead{{Code: "BASIC", Name: "Basic", Type: "EARNING"}, {Code: "TDS", Name: "TDS", Type: "DEDUCTION"}},
		HeadTotals: map[string]int64{"BASIC": 6000000, "TDS": 100000},
		Months: []AnnualMonth{{PayMonth: 4, PayYear: 2026, PaidDays: 30, Gross: 3000000, Deductions: 50000, Net: 2950000, TDS: 50000, Lines: []LineView{{Code: "BASIC", Type: "EARNING", AmountPaise: 3000000}, {Code: "TDS", Type: "DEDUCTION", AmountPaise: 50000}}},
			{PayMonth: 5, PayYear: 2026, PaidDays: 31, Gross: 3000000, Deductions: 50000, Net: 2950000, TDS: 50000, Lines: []LineView{{Code: "BASIC", Type: "EARNING", AmountPaise: 3000000}, {Code: "TDS", Type: "DEDUCTION", AmountPaise: 50000}}}},
		Totals: AnnualMonth{PaidDays: 61, Gross: 6000000, Deductions: 100000, Net: 5900000, TDS: 100000},
		Form16: Form16Summary{Regime: "NEW", TaxPayable: 120000, TDSDeducted: 100000, BalanceTax: 20000, MonthsCovered: 2}}
	pdf, err := RenderAnnualStatement(a)
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF-")) || len(pdf) < 1000 {
		t.Fatalf("pdf: %v len=%d", err, len(pdf))
	}
	tb := a.Table()
	if len(tb.Rows) != 3 || tb.Rows[2][0].S != "TOTAL" || tb.Header[len(tb.Header)-1] != "TDS" || tb.Rows[0][0].S != "Apr 2026" {
		t.Fatalf("table: %+v", tb)
	}
	var csv bytes.Buffer
	_ = WriteCSV(&csv, []Table{tb, a.SummaryTable()})
	if !strings.Contains(csv.String(), "Balance tax,200.00") {
		t.Fatalf("csv: %s", csv.String())
	}
}
