package insight

import (
	"time"

	"github.com/google/uuid"
)

// Response models. JSON field names are the public HTTP contract and are unchanged.

type Headcount struct {
	Active   int `json:"active"`
	OnNotice int `json:"on_notice"`
	Exited   int `json:"exited"`
}

type AttendanceToday struct {
	Present        int `json:"present"`
	HalfDay        int `json:"half_day"`
	Late           int `json:"late"`
	Absent         int `json:"absent"`
	AutoAbsent     int `json:"auto_absent"`
	OnLeave        int `json:"on_leave"`
	NotCheckedIn   int `json:"not_checked_in"`
	TotalWorkforce int `json:"total_workforce"`
}

type Approvals struct {
	Leaves          int `json:"leaves"`
	Regularizations int `json:"regularizations"`
	Loans           int `json:"loans"`
	Advances        int `json:"advances"`
	Expenses        int `json:"expenses"`
	Replacements    int `json:"replacements"`
	OpenTickets     int `json:"open_tickets"`
	Total           int `json:"total"`
}

type PayrollSummary struct {
	Month      int    `json:"month"`
	Year       int    `json:"year"`
	Status     string `json:"status"`
	Employees  int    `json:"employees"`
	Gross      int64  `json:"gross_paise"`
	Deductions int64  `json:"deductions_paise"`
	Net        int64  `json:"net_paise"`
}

type Appraisal struct {
	CycleID        uuid.UUID `json:"cycle_id"`
	Cycle          string    `json:"cycle"`
	Total          int       `json:"total"`
	Completed      int       `json:"completed"`
	PendingSelf    int       `json:"pending_self"`
	PendingManager int       `json:"pending_manager"`
}

type CheckIn struct {
	State      string     `json:"state"` // NOT_CHECKED_IN, CHECKED_IN, CHECKED_OUT, ON_LEAVE
	CheckInAt  *time.Time `json:"check_in_at"`
	CheckOutAt *time.Time `json:"check_out_at"`
	WorkedMin  int        `json:"worked_min"`
	ElapsedSec int64      `json:"elapsed_sec"`
}

type LeaveBalance struct {
	Code    string  `json:"code"`
	Name    string  `json:"name"`
	Balance float64 `json:"balance"`
}

type Summary struct {
	Role       string           `json:"role"`
	AsOf       string           `json:"as_of"`
	Headcount  *Headcount       `json:"headcount,omitempty"`
	TeamSize   *int             `json:"team_size,omitempty"`
	Attendance *AttendanceToday `json:"attendance,omitempty"`
	Approvals  *Approvals       `json:"approvals,omitempty"`
	Payroll    *PayrollSummary  `json:"payroll,omitempty"`
	Appraisal  *Appraisal       `json:"appraisal,omitempty"`
	// Employee only.
	CheckIn             *CheckIn       `json:"check_in,omitempty"`
	LeaveBalances       []LeaveBalance `json:"leave_balances,omitempty"`
	LoanOutstanding     *int64         `json:"loan_outstanding_paise,omitempty"`
	PendingExpenses     *int           `json:"pending_expense_claims,omitempty"`
	UrgentAnnouncements *int           `json:"urgent_announcements,omitempty"`
	OpenTickets         *int           `json:"open_tickets,omitempty"`
}

type Hit struct {
	Type     string `json:"type"` // EMPLOYEE, TICKET, ANNOUNCEMENT, MODULE
	ID       string `json:"id,omitempty"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
	Route    string `json:"route"`
}

type SearchResult struct {
	Query   string `json:"query"`
	Results []Hit  `json:"results"`
}
