package app

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/finance"
	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/payroll"
	"github.com/SandeepHemba/HRMS/shared/domain"
)

// finalSalary gives the settlement the payroll pipeline.
type finalSalary struct{ pay *payroll.Service }

func (f finalSalary) FinalSalary(ctx context.Context, a domain.Actor, emp uuid.UUID, lastDay time.Time, otherTaxable int64) (finance.FnfSalary, error) {
	v, err := f.pay.FinalSalaryFor(ctx, a, emp, lastDay, otherTaxable)
	if err != nil {
		return finance.FnfSalary{}, err
	}
	out := finance.FnfSalary{Included: v.Included, Month: v.Month, Year: v.Year, PaidDays: v.PaidDays, LOPDays: v.LOPDays, Gross: v.Gross, Deductions: v.Deductions,
		ArrearIDs: v.ArrearIDs, Warnings: v.Warnings, Lines: []finance.FnfPayRow{}}
	for _, l := range v.Lines {
		out.Lines = append(out.Lines, finance.FnfPayRow{Code: l.Code, Name: l.Name, Type: l.Type, Amount: l.AmountPaise})
	}
	return out, nil
}

func (f finalSalary) RecalculateDrafts(ctx context.Context, a domain.Actor) error {
	return f.pay.RecalculateDrafts(ctx, a)
}
