package leave

import (
	"strings"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/timeutil"
)

// Notice is the content of an in-app notification. Link is a path in the web app; LinkApprovals is
// resolved per recipient to the approvals page of their role.
type Notice struct{ Kind, Title, Body, Link string }

// Where a leave notification leads.
const (
	LinkApprovals = "APPROVALS"
	LinkMyLeave   = "/employee/leave"
)

func fullName(e Employee) string { return strings.TrimSpace(e.FirstName + " " + e.LastName) }

// span is the dates of an application in words.
func span(a Application) string {
	s := timeutil.DisplayDate(a.From)
	if !a.To.Equal(a.From) {
		s += " to " + timeutil.DisplayDate(a.To)
	}
	return s
}

func notedBy(span, remarks string) string {
	if remarks == "" {
		return span
	}
	return span + ". Note: " + remarks
}

// without drops the acting user: nobody is notified of what they did themselves.
func without(users []uuid.UUID, actor uuid.UUID) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(users))
	for _, u := range users {
		if u != actor {
			out = append(out, u)
		}
	}
	return out
}
