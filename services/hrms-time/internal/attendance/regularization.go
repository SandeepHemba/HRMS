package attendance

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/audit"
	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/events"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
	"github.com/SandeepHemba/HRMS/shared/outbox"
	"github.com/SandeepHemba/HRMS/shared/platform/postgres"
)

type RegInput struct {
	BusinessDate string    `json:"business_date" binding:"required"`
	ReqIn        time.Time `json:"req_in" binding:"required"`
	ReqOut       time.Time `json:"req_out" binding:"required"`
	Reason       string    `json:"reason" binding:"required,max=500"`
}

type RegView struct {
	ID           uuid.UUID  `json:"id"`
	EmployeeID   uuid.UUID  `json:"employee_id"`
	EmpCode      string     `json:"emp_code,omitempty"`
	EmployeeName string     `json:"employee_name,omitempty"`
	BusinessDate string     `json:"business_date"`
	ReqIn        time.Time  `json:"req_in"`
	ReqOut       time.Time  `json:"req_out"`
	Reason       string     `json:"reason"`
	Status       string     `json:"status"`
	DecidedAt    *time.Time `json:"decided_at,omitempty"`
	Remarks      *string    `json:"remarks,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
}

func regView(r db.AttRegularization) RegView {
	return RegView{ID: r.ID, EmployeeID: r.EmployeeID, BusinessDate: r.BusinessDate.Format(dateLayout), ReqIn: r.ReqIn, ReqOut: r.ReqOut,
		Reason: r.Reason, Status: string(r.Status), DecidedAt: r.DecidedAt, Remarks: r.Remarks, CreatedAt: r.CreatedAt}
}

// Request files a regularization for a past/current business date (D11: overnight
// shifts are regularized against the date the shift started).
func (s *Service) Request(ctx context.Context, p middleware.Principal, in RegInput) (*RegView, error) {
	v := map[string]string{}
	bd, err := time.Parse(dateLayout, in.BusinessDate)
	if err != nil {
		v["business_date"] = "use YYYY-MM-DD"
	}
	reason := strings.TrimSpace(in.Reason)
	if len([]rune(reason)) < 5 {
		v["reason"] = "at least 5 characters"
	}
	if !in.ReqOut.After(in.ReqIn) || in.ReqOut.Sub(in.ReqIn) > 24*time.Hour {
		v["req_out"] = "must be after req_in and within 24 hours of it"
	}
	if len(v) > 0 {
		return nil, httpx.Validation(v)
	}
	var out RegView
	err = s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		emp, err := s.employeeOf(ctx, q, p)
		if err != nil {
			return err
		}
		co, err := q.GetCompanyByID(ctx, emp.CompanyID)
		if err != nil {
			return err
		}
		today := dateOnly(s.now().In(companyLoc(co)))
		if bd.After(today) || bd.Before(today.AddDate(0, 0, -regWindowDays)) {
			return httpx.Validation(map[string]string{"business_date": "must be within the last 14 days and not in the future"})
		}
		if in.ReqIn.In(companyLoc(co)).Format(dateLayout) != bd.Format(dateLayout) {
			return httpx.Validation(map[string]string{"req_in": "must fall on the business date (overnight shifts are filed against the day they started)"})
		}
		if in.ReqIn.After(s.now().Add(5*time.Minute)) || in.ReqOut.After(s.now().Add(5*time.Minute)) {
			return httpx.Validation(map[string]string{"req_out": "cannot be in the future"})
		}
		if emp.Doj.After(bd) {
			return httpx.Validation(map[string]string{"business_date": "before the date of joining"})
		}
		n, err := q.CountOverlappingSessions(ctx, db.CountOverlappingSessionsParams{EmployeeID: emp.ID, ReqIn: &in.ReqIn, ReqOut: in.ReqOut})
		if err != nil {
			return err
		}
		if n > 0 {
			return httpx.Conflict("the requested period overlaps time that is already recorded")
		}
		r, err := q.InsertRegularization(ctx, db.InsertRegularizationParams{CompanyID: emp.CompanyID, EmployeeID: emp.ID, BusinessDate: bd,
			ReqIn: in.ReqIn, ReqOut: in.ReqOut, Reason: reason})
		if err != nil {
			if c, ok := postgres.UniqueViolation(err); ok && c == "att_reg_one_pending_uq" {
				return httpx.Conflict("a regularization for this date is already pending")
			}
			return err
		}
		out = regView(r)
		ev := baseEvent(emp, bd)
		ev.Reason = reason
		// Approver is the supervisor; companies without one route to the admins.
		ev.To = recipients(ctx, q, emp, false, true, false)
		if len(ev.To) == 0 {
			ev.To = recipients(ctx, q, emp, false, false, true)
		}
		if err := outbox.Enqueue(ctx, q, &emp.CompanyID, events.SubjectAttRegRequested, ev); err != nil {
			return err
		}
		return audit.Record(ctx, q, audit.Entry{CompanyID: &emp.CompanyID, Action: "REGULARIZATION_REQUESTED", EntityType: "att_regularization",
			EntityID: r.ID.String(), New: out})
	})
	if err != nil {
		return nil, postgres.MapError(err, "regularization")
	}
	return &out, nil
}

func (s *Service) Cancel(ctx context.Context, p middleware.Principal, id uuid.UUID) (*RegView, error) {
	var out RegView
	err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		emp, err := s.employeeOf(ctx, q, p)
		if err != nil {
			return err
		}
		r, err := q.GetRegularizationForUpdate(ctx, id)
		if err != nil || r.EmployeeID != emp.ID {
			return pgx.ErrNoRows
		}
		r, err = q.CancelRegularization(ctx, id)
		if err != nil {
			return httpx.Conflict("only a pending request can be cancelled")
		}
		out = regView(r)
		return audit.Record(ctx, q, audit.Entry{CompanyID: &emp.CompanyID, Action: "REGULARIZATION_CANCELLED", EntityType: "att_regularization", EntityID: id.String()})
	})
	if err != nil {
		return nil, postgres.MapError(err, "regularization")
	}
	return &out, nil
}

// Decide approves or rejects. Supervisors decide only for direct reports; admins for
// anyone; nobody decides their own request.
func (s *Service) Decide(ctx context.Context, p middleware.Principal, id uuid.UUID, approve bool, remarks string) (*RegView, error) {
	remarks = strings.TrimSpace(remarks)
	if !approve && len([]rune(remarks)) < 3 {
		return nil, httpx.Validation(map[string]string{"remarks": "a reason of at least 3 characters is required to reject"})
	}
	var out RegView
	err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		reg, err := q.GetRegularizationForUpdate(ctx, id)
		if err != nil {
			return err
		}
		emp, err := q.GetEmployeeByID(ctx, reg.EmployeeID)
		if err != nil {
			return err
		}
		if emp.UserID == p.UserID {
			return httpx.Forbidden("you cannot decide your own request")
		}
		if p.Role != string(db.UserRoleCOMPANYADMIN) {
			me, err := q.GetEmployeeByUser(ctx, p.UserID)
			if err != nil || emp.SupervisorID == nil || *emp.SupervisorID != me.ID {
				return pgx.ErrNoRows // outside the caller's team: same answer as "does not exist"
			}
		}
		if reg.Status != db.RegStatusPENDING {
			return httpx.Conflict("this request was already " + strings.ToLower(string(reg.Status)))
		}
		status := db.RegStatusREJECTED
		if approve {
			status = db.RegStatusAPPROVED
		}
		var rm *string
		if remarks != "" {
			rm = &remarks
		}
		dec, err := q.DecideRegularization(ctx, db.DecideRegularizationParams{ID: id, Status: status, DecidedBy: &p.UserID, Remarks: rm})
		if err != nil {
			return err
		}
		if approve {
			n, err := q.CountOverlappingSessions(ctx, db.CountOverlappingSessionsParams{EmployeeID: emp.ID, ReqIn: &reg.ReqIn, ReqOut: reg.ReqOut})
			if err != nil {
				return err
			}
			if n > 0 {
				return httpx.Conflict("time has been recorded for this period since the request was made")
			}
			sh := loadShift(ctx, q, emp.ShiftID)
			if _, err := q.InsertRegularizedSession(ctx, db.InsertRegularizedSessionParams{CompanyID: emp.CompanyID, EmployeeID: emp.ID,
				BusinessDate: reg.BusinessDate, ShiftID: emp.ShiftID, CheckInAt: reg.ReqIn, CheckOutAt: &reg.ReqOut,
				WorkedMin: int32(reg.ReqOut.Sub(reg.ReqIn).Minutes())}); err != nil {
				return err
			}
			if err := q.CorrectAutoAbsentLog(ctx, db.CorrectAutoAbsentLogParams{CorrectedBy: &p.UserID, Reason: &remarks,
				EmployeeID: emp.ID, BusinessDate: reg.BusinessDate}); err != nil {
				return err
			}
			if err := recompute(ctx, q, emp.CompanyID, emp.ID, reg.BusinessDate, sh); err != nil {
				return err
			}
		}
		ev := baseEvent(emp, reg.BusinessDate)
		ev.Decision, ev.Remarks = string(status), remarks
		ev.To = recipients(ctx, q, emp, true, false, false)
		if err := outbox.Enqueue(ctx, q, &emp.CompanyID, events.SubjectAttRegDecided, ev); err != nil {
			return err
		}
		out = regView(dec)
		return audit.Record(ctx, q, audit.Entry{CompanyID: &emp.CompanyID, Action: "REGULARIZATION_" + string(status), EntityType: "att_regularization",
			EntityID: id.String(), Previous: map[string]any{"status": reg.Status}, New: map[string]any{"status": status}, Reason: remarks})
	})
	if err != nil {
		return nil, postgres.MapError(err, "regularization")
	}
	return &out, nil
}

// ListRegs returns the caller's view: employees see their own, supervisors their
// team's (mine=true narrows to their own), admins everything.
func (s *Service) ListRegs(ctx context.Context, p middleware.Principal, status string, mine bool) ([]RegView, error) {
	args := db.ListRegularizationsParams{}
	if status != "" {
		st := db.RegStatus(status)
		if !st.Valid() {
			return nil, httpx.Validation(map[string]string{"status": "unknown status"})
		}
		args.Status = &st
	}
	out := []RegView{}
	err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		if p.Role != string(db.UserRoleCOMPANYADMIN) {
			me, err := q.GetEmployeeByUser(ctx, p.UserID)
			if err != nil {
				return httpx.Forbidden("your account has no employee profile")
			}
			if p.Role == string(db.UserRoleEMPLOYEE) || mine {
				args.EmployeeID = &me.ID
			} else {
				args.ScopeSupervisor = &me.ID
			}
		}
		rows, err := q.ListRegularizations(ctx, args)
		for _, r := range rows {
			v := regView(db.AttRegularization{ID: r.ID, EmployeeID: r.EmployeeID, BusinessDate: r.BusinessDate, ReqIn: r.ReqIn, ReqOut: r.ReqOut,
				Reason: r.Reason, Status: r.Status, DecidedAt: r.DecidedAt, Remarks: r.Remarks, CreatedAt: r.CreatedAt})
			v.EmpCode, v.EmployeeName = r.EmpCode, r.EmployeeName
			out = append(out, v)
		}
		return err
	})
	return out, postgres.MapError(err, "regularization")
}
