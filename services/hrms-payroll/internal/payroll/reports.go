package payroll

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/SandeepHemba/HRMS/shared/platform/crypto"
)

// pfWageCeiling is the EPS/EDLI wage ceiling (Rs 15,000) in paise.
const pfWageCeiling = 1500000

// ecrTable is the EPFO Electronic Challan-cum-Return member sheet for one run.
// Contribution columns come from the frozen run snapshot, so they match the payslips.
func ecrTable(items []exItem) Table {
	t := Table{Name: "EPF ECR", Header: []string{"UAN", "Member Name", "Gross Wages", "EPF Wages", "EPS Wages", "EDLI Wages",
		"EPF Contribution (EE 12%)", "EPS Contribution (8.33%)", "EPF Diff (ER 3.67%)", "NCP Days", "Refund of Advances"}}
	var tEE, tER, tEPS int64
	for _, it := range items {
		if it.sub("epf", "wage") <= 0 {
			continue
		}
		wage := it.n("pf_wage_paise")
		capped := wage
		if capped > pfWageCeiling {
			capped = pfWageCeiling
		}
		eps, ee, er := it.sub("epf", "eps"), it.sub("epf", "ee"), it.sub("epf", "epf_er")
		t.Rows = append(t.Rows, []Cell{T(it.s("uan")), T(it.Name), NR(it.Gross), NR(wage), NR(capped), NR(capped), NR(ee), NR(eps), NR(er), N(fmt.Sprintf("%.1f", it.LOPDays)), NR(0)})
		tEE, tEPS, tER = tEE+ee, tEPS+eps, tER+er
	}
	t.Rows = append(t.Rows, []Cell{T(""), T("TOTAL"), {}, {}, {}, {}, NR(tEE), NR(tEPS), NR(tER), {}, {}})
	return t
}

// WriteECRText writes the EPFO upload layout: whole rupees separated by "#~#", no header, no totals.
func WriteECRText(w io.Writer, t Table) error {
	for _, r := range t.Rows {
		if r[0].S == "" && r[1].S == "TOTAL" {
			continue
		}
		whole := func(c Cell) string { return fmt.Sprintf("%d", (parseRupees(c.S)+50)/100) }
		line := strings.Join([]string{r[0].S, r[1].S, whole(r[2]), whole(r[3]), whole(r[4]), whole(r[5]), whole(r[6]), whole(r[7]), whole(r[8]), strings.TrimSuffix(r[9].S, ".0"), whole(r[10])}, "#~#")
		if _, err := io.WriteString(w, line+"\n"); err != nil {
			return err
		}
	}
	return nil
}

// ESIC reason codes for a zero-wage month.
const (
	esicOnLeave     = 1
	esicLeftService = 2
)

func esicTable(items []exItem, run RunView) Table {
	t := Table{Name: "ESIC Monthly Contribution", Header: []string{"IP Number", "IP Name", "No of Days Paid", "Total Monthly Wages", "Employee Contribution (0.75%)",
		"Employer Contribution (3.25%)", "Reason Code (zero days)", "Last Working Day"}}
	monthEnd := time.Date(run.PayYear, time.Month(run.PayMonth)+1, 0, 0, 0, 0, 0, time.UTC)
	var tEE, tER int64
	for _, it := range items {
		ee, er := it.line("ESI_EE"), it.line("ESI_ER")
		if ee == 0 && er == 0 && (it.s("esic_no") == "" || it.PaidDays > 0) {
			continue
		}
		reason, last := "0", ""
		if it.PaidDays == 0 {
			reason = fmt.Sprint(esicOnLeave)
			if it.ExitDate != nil && !it.ExitDate.After(monthEnd) {
				reason, last = fmt.Sprint(esicLeftService), it.ExitDate.Format("02/01/2006")
			}
		}
		t.Rows = append(t.Rows, []Cell{T(it.s("esic_no")), T(it.Name), N(fmt.Sprintf("%.0f", it.PaidDays)), NR(it.n("esi_wage_paise")), NR(ee), NR(er), N(reason), T(last)})
		tEE, tER = tEE+ee, tER+er
	}
	t.Rows = append(t.Rows, []Cell{T(""), T("TOTAL"), {}, {}, NR(tEE), NR(tER), {}, {}})
	return t
}

type ptAgg struct {
	heads, ptHeads, lwfHeads int
	gross, pt, lwfEE, lwfER  int64
}

// ptLwfTables summarises Professional Tax and Labour Welfare Fund by work-location state.
func ptLwfTables(items []exItem) []Table {
	byState := map[string]*ptAgg{}
	type slabKey struct {
		state string
		pt    int64
	}
	slabs := map[slabKey]*ptAgg{}
	for _, it := range items {
		st := it.s("state_code")
		a := byState[st]
		if a == nil {
			a = &ptAgg{}
			byState[st] = a
		}
		a.heads++
		a.gross += it.Gross
		if v := it.line("PT"); v > 0 {
			a.ptHeads++
			a.pt += v
			k := slabKey{st, v}
			sa := slabs[k]
			if sa == nil {
				sa = &ptAgg{}
				slabs[k] = sa
			}
			sa.ptHeads++
			sa.gross += it.Gross
			sa.pt += v
		}
		if ee, er := it.line("LWF_EE"), it.line("LWF_ER"); ee > 0 || er > 0 {
			a.lwfHeads++
			a.lwfEE += ee
			a.lwfER += er
		}
	}
	states := make([]string, 0, len(byState))
	for k := range byState {
		states = append(states, k)
	}
	sort.Strings(states)
	name := func(code string) string {
		if n, ok := crypto.StateName(code); ok {
			return n
		}
		return "Unassigned"
	}
	sum := Table{Name: "State-wise PT and LWF Summary", Header: []string{"State Code", "State", "Headcount", "PT Employees", "Gross Wages", "PT Deducted", "LWF Employees", "LWF Employee Share", "LWF Employer Share"}}
	var tot ptAgg
	for _, st := range states {
		a := byState[st]
		sum.Rows = append(sum.Rows, []Cell{T(st), T(name(st)), N(fmt.Sprint(a.heads)), N(fmt.Sprint(a.ptHeads)), NR(a.gross), NR(a.pt), N(fmt.Sprint(a.lwfHeads)), NR(a.lwfEE), NR(a.lwfER)})
		tot.heads, tot.ptHeads, tot.lwfHeads = tot.heads+a.heads, tot.ptHeads+a.ptHeads, tot.lwfHeads+a.lwfHeads
		tot.gross, tot.pt, tot.lwfEE, tot.lwfER = tot.gross+a.gross, tot.pt+a.pt, tot.lwfEE+a.lwfEE, tot.lwfER+a.lwfER
	}
	sum.Rows = append(sum.Rows, []Cell{T(""), T("TOTAL"), N(fmt.Sprint(tot.heads)), N(fmt.Sprint(tot.ptHeads)), NR(tot.gross), NR(tot.pt), N(fmt.Sprint(tot.lwfHeads)), NR(tot.lwfEE), NR(tot.lwfER)})

	keys := make([]slabKey, 0, len(slabs))
	for k := range slabs {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].state != keys[j].state {
			return keys[i].state < keys[j].state
		}
		return keys[i].pt < keys[j].pt
	})
	slab := Table{Name: "PT Slab-wise Breakup", Header: []string{"State Code", "State", "PT per Employee", "Employees", "Gross Wages", "PT Deducted"}}
	for _, k := range keys {
		a := slabs[k]
		slab.Rows = append(slab.Rows, []Cell{T(k.state), T(name(k.state)), NR(k.pt), N(fmt.Sprint(a.ptHeads)), NR(a.gross), NR(a.pt)})
	}
	return []Table{sum, slab}
}
