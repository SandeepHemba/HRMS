package people

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// ---- performance ----

type CycleInput struct {
	Name                  string `json:"name" binding:"required,min=1,max=120"`
	PeriodStart           string `json:"period_start" binding:"required"`
	PeriodEnd             string `json:"period_end" binding:"required"`
	SelfReviewDeadline    string `json:"self_review_deadline" binding:"required"`
	ManagerReviewDeadline string `json:"manager_review_deadline" binding:"required"`
}

// CycleWrite is a validated review cycle ready to persist.
type CycleWrite struct {
	Name                                      string
	Start, End, SelfDeadline, ManagerDeadline time.Time
}

type CycleView struct {
	ID                    uuid.UUID `json:"id"`
	Name                  string    `json:"name"`
	PeriodStart           string    `json:"period_start"`
	PeriodEnd             string    `json:"period_end"`
	SelfReviewDeadline    string    `json:"self_review_deadline"`
	ManagerReviewDeadline string    `json:"manager_review_deadline"`
	Status                string    `json:"status"`
	Reviews               int       `json:"reviews"`
	Completed             int       `json:"completed"`
}

// CycleWindow is what goal and review work needs to know about a cycle.
type CycleWindow struct {
	Status                    string
	SelfDeadline, MgrDeadline time.Time
}

type GoalInput struct {
	CycleID      uuid.UUID `json:"cycle_id" binding:"required"`
	EmployeeID   uuid.UUID `json:"employee_id" binding:"required"`
	Title        string    `json:"title" binding:"required,min=1,max=160"`
	Description  string    `json:"description" binding:"max=2000"`
	TargetMetric string    `json:"target_metric" binding:"max=200"`
	WeightagePct int       `json:"weightage_pct" binding:"required,min=1,max=100"`
}

type GoalUpdate struct {
	ProgressPct *int   `json:"progress_pct" binding:"omitempty,min=0,max=100"`
	Status      string `json:"status" binding:"omitempty,oneof=IN_PROGRESS COMPLETED CANCELLED"`
}

type ProgressInput struct {
	ProgressPct int `json:"progress_pct" binding:"min=0,max=100"`
}

type GoalView struct {
	ID           uuid.UUID `json:"id"`
	CycleID      uuid.UUID `json:"cycle_id"`
	EmployeeID   uuid.UUID `json:"employee_id"`
	Title        string    `json:"title"`
	Description  string    `json:"description"`
	TargetMetric string    `json:"target_metric"`
	WeightagePct int       `json:"weightage_pct"`
	ProgressPct  int       `json:"progress_pct"`
	Status       string    `json:"status"`
}

// NewGoal is a goal to insert.
type NewGoal struct {
	CycleID, EmployeeID, AssignedBy uuid.UUID
	Title, Description, Metric      string
	WeightagePct                    int
}

// GoalState is the locked goal row an update starts from.
type GoalState struct {
	CycleID, EmployeeID uuid.UUID
	Status              string
	Progress            int
}

type SelfInput struct {
	Rating   int    `json:"self_rating" binding:"required,min=1,max=5"`
	Comments string `json:"self_comments" binding:"max=4000"`
}

type ScoreInput struct {
	Rating   int    `json:"manager_rating" binding:"required,min=1,max=5"`
	Comments string `json:"manager_comments" binding:"max=4000"`
}

type ReviewView struct {
	ID              uuid.UUID  `json:"id"`
	CycleID         uuid.UUID  `json:"cycle_id"`
	CycleName       string     `json:"cycle_name"`
	EmployeeID      uuid.UUID  `json:"employee_id"`
	EmpCode         string     `json:"emp_code"`
	EmployeeName    string     `json:"employee_name"`
	ReviewerID      *uuid.UUID `json:"reviewer_id"`
	SelfRating      *int       `json:"self_rating"`
	SelfComments    string     `json:"self_comments"`
	ManagerRating   *int       `json:"manager_rating"`
	ManagerComments string     `json:"manager_comments"`
	FinalRating     *int       `json:"final_rating"`
	Status          string     `json:"status"`
	SubmittedAt     *time.Time `json:"submitted_at"`
	ReviewedAt      *time.Time `json:"reviewed_at"`
	Goals           []GoalView `json:"goals,omitempty"`
	GoalScorePct    *int       `json:"goal_score_pct,omitempty"`
}

// ReviewState is the locked review row a score starts from.
type ReviewState struct {
	CycleID, EmployeeID uuid.UUID
	Status              string
}

// ---- insurance ----

type PolicyInput struct {
	PolicyNumber         string `json:"policy_number" binding:"required,min=1,max=60"`
	ProviderName         string `json:"provider_name" binding:"required,min=1,max=120"`
	PolicyType           string `json:"policy_type" binding:"required,oneof=GROUP_HEALTH GROUP_ACCIDENT TERM_LIFE CUSTOM"`
	SumInsuredPaise      int64  `json:"sum_insured_paise" binding:"min=0,max=10000000000"`
	EmployeePremiumPaise int64  `json:"employee_premium_paise" binding:"min=0,max=10000000000"`
	EmployerPremiumPaise int64  `json:"employer_premium_paise" binding:"min=0,max=10000000000"`
	ValidFrom            string `json:"valid_from" binding:"required"`
	ValidTo              string `json:"valid_to" binding:"required"`
	IsActive             *bool  `json:"is_active"`
}

// PolicyWrite is a validated policy ready to persist.
type PolicyWrite struct {
	Number, Provider, Type string
	SumInsured             int64
	EmployeePremium        int64
	EmployerPremium        int64
	From, To               time.Time
	Active                 bool
}

type PolicyView struct {
	ID                   uuid.UUID `json:"id"`
	PolicyNumber         string    `json:"policy_number"`
	ProviderName         string    `json:"provider_name"`
	PolicyType           string    `json:"policy_type"`
	SumInsuredPaise      int64     `json:"sum_insured_paise"`
	EmployeePremiumPaise int64     `json:"employee_premium_paise"`
	EmployerPremiumPaise int64     `json:"employer_premium_paise"`
	ValidFrom            string    `json:"valid_from"`
	ValidTo              string    `json:"valid_to"`
	IsActive             bool      `json:"is_active"`
	Enrolled             int       `json:"enrolled"`
}

type Dependent struct {
	Name     string `json:"name" binding:"required,min=1,max=120"`
	Relation string `json:"relation" binding:"required,min=1,max=40"`
	DOB      string `json:"dob"`
}

type EnrollInput struct {
	PolicyID         uuid.UUID   `json:"policy_id" binding:"required"`
	EmployeeID       uuid.UUID   `json:"employee_id" binding:"required"`
	MemberCardNumber string      `json:"member_card_number" binding:"max=60"`
	NomineeName      string      `json:"nominee_name" binding:"max=120"`
	NomineeRelation  string      `json:"nominee_relation" binding:"max=40"`
	Dependents       []Dependent `json:"dependents" binding:"max=10,dive"`
}

type NomineeInput struct {
	NomineeName     string      `json:"nominee_name" binding:"required,min=1,max=120"`
	NomineeRelation string      `json:"nominee_relation" binding:"required,min=1,max=40"`
	Dependents      []Dependent `json:"dependents" binding:"max=10,dive"`
}

type EnrollmentView struct {
	ID               uuid.UUID       `json:"id"`
	PolicyID         uuid.UUID       `json:"policy_id"`
	PolicyNumber     string          `json:"policy_number"`
	ProviderName     string          `json:"provider_name"`
	PolicyType       string          `json:"policy_type"`
	SumInsuredPaise  int64           `json:"sum_insured_paise"`
	EmployeePremium  int64           `json:"employee_premium_paise"`
	ValidFrom        string          `json:"valid_from"`
	ValidTo          string          `json:"valid_to"`
	EmployeeID       uuid.UUID       `json:"employee_id"`
	EmpCode          string          `json:"emp_code"`
	EmployeeName     string          `json:"employee_name"`
	MemberCardNumber string          `json:"member_card_number"`
	NomineeName      string          `json:"nominee_name"`
	NomineeRelation  string          `json:"nominee_relation"`
	Dependents       json.RawMessage `json:"dependents"`
	Status           string          `json:"status"`
	EnrolledAt       time.Time       `json:"enrolled_at"`
}

// NewEnrollment is an enrollment to insert.
type NewEnrollment struct {
	PolicyID, EmployeeID           uuid.UUID
	Card, Nominee, NomineeRelation string
	Dependents                     []byte
}

// ---- announcements ----

type AnnouncementInput struct {
	Title        string     `json:"title" binding:"required,min=1,max=160"`
	Body         string     `json:"body" binding:"required,min=1,max=4000"`
	Priority     string     `json:"priority" binding:"omitempty,oneof=NORMAL URGENT"`
	DepartmentID *uuid.UUID `json:"target_department_id"`
	ExpiresAt    *time.Time `json:"expires_at"`
}

type AnnouncementView struct {
	ID           uuid.UUID  `json:"id"`
	Title        string     `json:"title"`
	Body         string     `json:"body"`
	Priority     string     `json:"priority"`
	DepartmentID *uuid.UUID `json:"target_department_id"`
	Department   string     `json:"target_department,omitempty"`
	PublishedAt  time.Time  `json:"published_at"`
	ExpiresAt    *time.Time `json:"expires_at"`
	IsActive     bool       `json:"is_active"`
}

// NewAnnouncement is an announcement to insert.
type NewAnnouncement struct {
	Title, Body, Priority string
	DepartmentID          *uuid.UUID
	ExpiresAt             *time.Time
	PublishedBy           uuid.UUID
	PublishedAt           time.Time
}

// ---- tickets ----

type TicketInput struct {
	Category    string `json:"category" binding:"required,oneof=PAYROLL ATTENDANCE LEAVE UNIFORM DOCUMENTS OTHER"`
	Subject     string `json:"subject" binding:"required,min=1,max=160"`
	Description string `json:"description" binding:"required,min=1,max=4000"`
	Priority    string `json:"priority" binding:"omitempty,oneof=LOW NORMAL HIGH"`
}

type TicketUpdate struct {
	Status   string `json:"status" binding:"omitempty,oneof=OPEN IN_PROGRESS RESOLVED CLOSED"`
	Priority string `json:"priority" binding:"omitempty,oneof=LOW NORMAL HIGH"`
}

type MessageInput struct {
	Message string `json:"message" binding:"required,min=1,max=4000"`
}

type TicketView struct {
	ID            uuid.UUID     `json:"id"`
	Number        string        `json:"ticket_number"`
	EmployeeID    uuid.UUID     `json:"employee_id"`
	EmployeeName  string        `json:"employee_name"`
	EmpCode       string        `json:"emp_code"`
	Category      string        `json:"category"`
	Subject       string        `json:"subject"`
	Description   string        `json:"description"`
	Priority      string        `json:"priority"`
	Status        string        `json:"status"`
	AssignedTo    *uuid.UUID    `json:"assigned_to"`
	HasAttachment bool          `json:"has_attachment"`
	CreatedAt     time.Time     `json:"created_at"`
	UpdatedAt     time.Time     `json:"updated_at"`
	Messages      []MessageView `json:"messages,omitempty"`
}

type MessageView struct {
	ID         uuid.UUID `json:"id"`
	AuthorRole string    `json:"author_role"`
	Message    string    `json:"message"`
	CreatedAt  time.Time `json:"created_at"`
}

// NewTicket is a ticket to insert.
type NewTicket struct {
	Number                                   string
	EmployeeID                               uuid.UUID
	Category, Subject, Description, Priority string
}

// ---- documents ----

type DocumentView struct {
	ID           uuid.UUID  `json:"id"`
	EmployeeID   uuid.UUID  `json:"employee_id"`
	EmpCode      string     `json:"emp_code"`
	EmployeeName string     `json:"employee_name"`
	DocType      string     `json:"doc_type"`
	Title        string     `json:"title"`
	ContentType  string     `json:"content_type"`
	SizeBytes    int64      `json:"size_bytes"`
	IsVerified   bool       `json:"is_verified"`
	VerifiedAt   *time.Time `json:"verified_at"`
	UploadedBy   uuid.UUID  `json:"uploaded_by"`
	CreatedAt    time.Time  `json:"created_at"`
}

// NewDocument is a vault document to insert.
type NewDocument struct {
	ID, EmployeeID, UploadedBy uuid.UUID
	DocType, Title, Key        string
	ContentType                string
	Size                       int64
}
