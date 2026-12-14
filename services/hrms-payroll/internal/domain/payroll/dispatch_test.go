package payroll

import (
	"strings"
	"testing"
)

func TestDispatchCountsLeaveOutHeldSentAndAddressless(t *testing.T) {
	item := func(payout, email, status string, sending bool) DispatchItem {
		return DispatchItem{PayoutStatus: payout, Email: email, Status: status, Sending: sending, Key: "k"}
	}
	v := dispatchView(true, []DispatchItem{
		item(PayoutPayable, "a@x.co", DispatchNotSent, false),
		item(PayoutReleased, "b@x.co", DispatchFailed, false),
		item(PayoutOnHold, "c@x.co", DispatchNotSent, false),
		item(PayoutPayable, "", DispatchNotSent, false),
		item(PayoutPayable, "d@x.co", DispatchSent, false),
		item(PayoutPayable, "e@x.co", DispatchNotSent, true),
	})
	if v.Recipients != 2 || v.OnHold != 1 || v.NoEmail != 1 || v.Sent != 1 || v.Failed != 1 || v.Sending != 1 {
		t.Fatalf("%+v", v)
	}
}

func TestPayslipMailHasDisplayDateAndDeepLink(t *testing.T) {
	m := payslipMail("https://hrms.example.com", "Acme", 5, 2026, DispatchItem{EmpCode: "E1", Name: "Ravi", Email: "r@x.co"}, "2026-06-05", []byte("%PDF"))
	if m.Subject != "Payslip for May 2026 - Acme" || m.Filename != "payslip-E1-2026-05.pdf" || m.To != "r@x.co" {
		t.Fatalf("%+v", m)
	}
	for _, want := range []string{"Salary paid on: 05-06-2026", "https://hrms.example.com/employee/payslips"} {
		if !strings.Contains(m.Body, want) {
			t.Errorf("body lacks %q: %s", want, m.Body)
		}
	}
}
