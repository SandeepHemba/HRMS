package httptransport

// Routes maps a path prefix (e.g. "/api/v1/auth") to an upstream base URL.
type Routes map[string]string

// DefaultRoutes is the area-to-service map. Upstream hosts are the compose service names.
func DefaultRoutes(identity, workforce, timeSvc string, extra ...string) Routes {
	r := Routes{
		"/api/v1/auth": identity, "/api/v1/admin/users": identity, "/api/v1/admin/roles": identity, "/api/v1/admin/audit-logs": identity, "/api/v1/onboarding": identity, "/api/v1/platform": identity,
		"/api/v1/org": workforce, "/api/v1/employees": workforce,
		"/api/v1/attendance": timeSvc, "/api/v1/leave": timeSvc, "/api/v1/notifications": timeSvc,
	}
	// extra: payroll URL, then operations URL.
	if len(extra) > 0 && extra[0] != "" {
		r["/api/v1/admin/payroll"], r["/api/v1/payroll"] = extra[0], extra[0]
		r["/api/v1/admin/finance"], r["/api/v1/finance"] = extra[0], extra[0]
		r["/api/v1/admin/fnf"] = extra[0]                                // loans, advances, expenses and full-and-final settlement live in payroll
		r["/api/v1/dashboard"], r["/api/v1/search"] = extra[0], extra[0] // live KPIs and global search read across services from payroll
	}
	if len(extra) > 1 && extra[1] != "" {
		r["/api/v1/admin/inventory"], r["/api/v1/inventory"] = extra[1], extra[1]
		r["/api/v1/admin/people"], r["/api/v1/people"] = extra[1], extra[1] // performance, insurance, announcements, tickets, documents
	}
	return r
}
