// Package recipients resolves who is told about an employee-related event.
package recipients

import (
	"context"

	"github.com/SandeepHemba/HRMS/backend/internal/db"
)

// Resolve returns the distinct e-mail addresses for an employee event. When the
// employee has no address of their own (shop-floor staff), the supervisor's address
// stands in so the message is never silently dropped.
func Resolve(ctx context.Context, q *db.Queries, emp db.Employee, toEmployee, toSupervisor, toAdmins bool) []string {
	seen := map[string]bool{}
	var out []string
	add := func(a string) {
		if a != "" && !seen[a] {
			seen[a] = true
			out = append(out, a)
		}
	}
	supEmail := ""
	if sup, err := q.EmployeeSupervisorUser(ctx, emp.ID); err == nil {
		supEmail = sup.Email
	}
	if toEmployee {
		if emp.Email != nil && *emp.Email != "" {
			add(*emp.Email)
		} else {
			add(supEmail)
		}
	}
	if toSupervisor {
		add(supEmail)
	}
	if toAdmins {
		if admins, err := q.ListCompanyAdminEmails(ctx, &emp.CompanyID); err == nil {
			for _, a := range admins {
				add(a)
			}
		}
	}
	return out
}
