package finance

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

type stubPayroll struct{ got int64 }

func (p *stubPayroll) FinalSalary(_ context.Context, _ domain.Actor, _ uuid.UUID, _ time.Time, taxable int64) (FnfSalary, error) {
	p.got = taxable
	return FnfSalary{Included: true, Month: 12, Year: 2026, PaidDays: 15, Gross: 3_000_000, Deductions: 200_000}, nil
}
func (p *stubPayroll) RecalculateDrafts(context.Context, domain.Actor) error { return nil }

func TestCalcSalaryDuesBuyoutAndOverrides(t *testing.T) {
	tx := settlementFake()
	amount := func(n int64) *int64 { return &n }
	tx.held = []FnfDue{{ID: uuid.New(), Label: "Held salary Nov 2026", Amount: amount(1_000_000)}}
	tx.retro = []FnfDue{{ID: uuid.New(), Label: "Missed salary Oct 2026", Amount: amount(250_000)}, {ID: uuid.New(), Label: "Missed salary Sep 2026", Amount: amount(-50_000)}}
	pay := &stubPayroll{}
	s := svc(tx)
	s.Payroll = pay
	days, gratuity := 4.0, int64(250_000_000)
	in := FnfInput{EmployeeID: uuid.New(), LastWorkingDay: "2026-12-15", ExitReason: "released early", NoticeBuyoutDays: 15,
		EncashmentBasis: "BASIC_30", LeaveDaysOverride: &days, GratuityOverridePaise: &gratuity, GratuityOverrideReason: "as agreed in the contract"}
	c, err := s.calc(context.Background(), tx, domain.Actor{}, in, nil)
	if err != nil {
		t.Fatal(err)
	}
	v := c.v
	if v.NoticeBuyoutPaise != 3_000_000 || v.LeaveEncashmentPaise != 400_000 || v.GratuityPaise != gratuity {
		t.Errorf("buyout, leave, gratuity: %+v", v)
	}
	if v.GratuityExemptPaise != gratuityCapPaise || v.GratuityTaxablePaise != 50_000_000 || pay.got != 50_000_000 {
		t.Errorf("exempt %d taxable %d sent to payroll %d", v.GratuityExemptPaise, v.GratuityTaxablePaise, pay.got)
	}
	if v.HeldSalaryPaise != 1_000_000 || v.RetroPayPaise != 250_000 || v.RetroRecoveryPaise != 50_000 {
		t.Errorf("dues: %+v", v)
	}
	if v.TotalEarningsPaise != 3_000_000+400_000+gratuity+3_000_000+1_000_000+250_000 || v.TotalRecoveriesPaise != 200_000+50_000 {
		t.Errorf("totals: %d %d", v.TotalEarningsPaise, v.TotalRecoveriesPaise)
	}

	in.GratuityOverrideReason = ""
	if _, err := s.calc(context.Background(), tx, domain.Actor{}, in, nil); kind(err) != domerr.KindValidation {
		t.Errorf("an override needs a reason: %v", err)
	}
	short, in2 := 10, in
	in2.GratuityOverrideReason, in2.NoticeServedDays = "as agreed", &short
	if _, err := s.calc(context.Background(), tx, domain.Actor{}, in2, nil); kind(err) != domerr.KindValidation {
		t.Errorf("notice cannot be short and bought out: %v", err)
	}
}
