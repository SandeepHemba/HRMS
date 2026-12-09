package people

import (
	"context"
	"io"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// fakeTx is a configurable in-memory Tx; methods the tests do not exercise panic on the
// embedded nil interface, which flags an unexpected persistence call.
type fakeTx struct {
	Tx
	me       uuid.UUID
	reports  map[uuid.UUID]bool // employees that report to me
	window   CycleWindow
	windowOK bool
	used     int
	goal     GoalState
	review   ReviewState
	selfID   uuid.UUID
	selfStat string

	policyActive bool
	policyTo     time.Time
	empStatus    string

	ticket   TicketView
	messages []MessageView

	docKey      string
	docVerified bool

	audits    []domain.AuditEntry
	inserted  []NewGoal
	updated   [][2]any
	scored    int
	submitted int
	replied   []string
	enrolled  []NewEnrollment
	removed   []string
}

func (f *fakeTx) Audit(_ context.Context, e domain.AuditEntry) error {
	f.audits = append(f.audits, e)
	return nil
}
func (f *fakeTx) EmployeeByUser(context.Context, uuid.UUID) (uuid.UUID, error) { return f.me, nil }
func (f *fakeTx) ReportsTo(_ context.Context, _, emp uuid.UUID) (bool, error) {
	return f.reports[emp], nil
}
func (f *fakeTx) EmployeeInCompany(context.Context, uuid.UUID) (bool, error) { return true, nil }
func (f *fakeTx) EmployeeStatus(context.Context, uuid.UUID) (string, error)  { return f.empStatus, nil }
func (f *fakeTx) CycleWindow(context.Context, uuid.UUID) (CycleWindow, error) {
	if !f.windowOK {
		return CycleWindow{}, domain.ErrNoRows
	}
	return f.window, nil
}
func (f *fakeTx) EnsureReviews(context.Context, *uuid.UUID, *uuid.UUID) error { return nil }
func (f *fakeTx) GoalWeightUsed(context.Context, uuid.UUID, uuid.UUID) (int, error) {
	return f.used, nil
}
func (f *fakeTx) InsertGoal(_ context.Context, g NewGoal) (uuid.UUID, error) {
	f.inserted = append(f.inserted, g)
	return uuid.New(), nil
}
func (f *fakeTx) Goal(context.Context, uuid.UUID) (GoalView, error) { return GoalView{}, nil }
func (f *fakeTx) GoalForUpdate(context.Context, uuid.UUID) (GoalState, error) {
	return f.goal, nil
}
func (f *fakeTx) UpdateGoal(_ context.Context, _ uuid.UUID, progress int, status string) error {
	f.updated = append(f.updated, [2]any{progress, status})
	return nil
}
func (f *fakeTx) ReviewForUpdate(context.Context, uuid.UUID) (ReviewState, error) {
	return f.review, nil
}
func (f *fakeTx) ScoreReview(context.Context, uuid.UUID, uuid.UUID, int, string, time.Time) error {
	f.scored++
	return nil
}
func (f *fakeTx) Review(context.Context, uuid.UUID) (ReviewView, error) { return ReviewView{}, nil }
func (f *fakeTx) SelfReviewForUpdate(context.Context, uuid.UUID, uuid.UUID) (uuid.UUID, string, error) {
	return f.selfID, f.selfStat, nil
}
func (f *fakeTx) SubmitSelfReview(context.Context, uuid.UUID, int, string, time.Time) error {
	f.submitted++
	return nil
}

func (f *fakeTx) PolicyOpenState(context.Context, uuid.UUID) (bool, time.Time, error) {
	return f.policyActive, f.policyTo, nil
}
func (f *fakeTx) InsertEnrollment(_ context.Context, n NewEnrollment) (uuid.UUID, error) {
	f.enrolled = append(f.enrolled, n)
	return uuid.New(), nil
}
func (f *fakeTx) Enrollment(context.Context, uuid.UUID) (EnrollmentView, error) {
	return EnrollmentView{}, nil
}

func (f *fakeTx) Ticket(context.Context, uuid.UUID) (TicketView, error) { return f.ticket, nil }
func (f *fakeTx) TicketMessages(context.Context, uuid.UUID) ([]MessageView, error) {
	return f.messages, nil
}
func (f *fakeTx) InsertTicketMessage(context.Context, uuid.UUID, uuid.UUID, string, string) error {
	return nil
}
func (f *fakeTx) ApplyReply(_ context.Context, _ uuid.UUID, status string, _ bool, _ uuid.UUID) error {
	f.replied = append(f.replied, status)
	return nil
}

func (f *fakeTx) OwnDocument(context.Context, uuid.UUID, uuid.UUID) (string, bool, error) {
	return f.docKey, f.docVerified, nil
}
func (f *fakeTx) DeleteDocument(context.Context, uuid.UUID) error { return nil }

type fakeUoW struct{ tx *fakeTx }

func (u fakeUoW) Do(ctx context.Context, _ domain.Actor, _ string, fn func(context.Context, Tx) error) error {
	return fn(ctx, u.tx)
}

type fakeStore struct {
	puts, removes []string
}

func (s *fakeStore) Put(_ context.Context, key string, _ io.Reader, _ int64, _ string) error {
	s.puts = append(s.puts, key)
	return nil
}
func (s *fakeStore) Remove(_ context.Context, key string) error {
	s.removes = append(s.removes, key)
	return nil
}
func (s *fakeStore) PresignGet(context.Context, string, string) (string, time.Time, error) {
	return "http://signed", time.Time{}, nil
}

var _ = domerr.KindNotFound

func actor(role string) domain.Actor {
	c := uuid.New()
	return domain.Actor{UserID: uuid.New(), CompanyID: &c, Role: role}
}

func clockAt(t time.Time) func() time.Time { return func() time.Time { return t } }

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
