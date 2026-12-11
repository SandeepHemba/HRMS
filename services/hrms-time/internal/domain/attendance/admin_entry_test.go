package attendance

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// adminTx is a map-backed Tx so multi-row sheets and re-uploads behave like the database.
type adminTx struct {
	Tx
	emps    map[string]Employee // by upper-case code
	days    map[string]DailyRecord
	history []DailyHistoryEntry
	events  []string
	audits  []string
}

func dayKey(e uuid.UUID, d time.Time) string { return e.String() + d.Format(DateLayout) }

func (f *adminTx) EmployeeByCode(_ context.Context, c string) (Employee, error) {
	if e, ok := f.emps[strings.ToUpper(c)]; ok {
		return e, nil
	}
	return Employee{}, domain.ErrNoRows
}
func (f *adminTx) EmployeeByID(_ context.Context, id uuid.UUID) (Employee, error) {
	for _, e := range f.emps {
		if e.ID == id {
			return e, nil
		}
	}
	return Employee{}, domain.ErrNoRows
}
func (f *adminTx) Company(context.Context, uuid.UUID) (Company, error) {
	return Company{Timezone: "UTC"}, nil
}
func (f *adminTx) DailyOn(_ context.Context, e uuid.UUID, d time.Time) (DailyRecord, error) {
	if r, ok := f.days[dayKey(e, d)]; ok {
		return r, nil
	}
	return DailyRecord{}, domain.ErrNoRows
}
func (f *adminTx) SaveManualDaily(_ context.Context, m ManualDay, _ int) error {
	f.days[dayKey(m.EmployeeID, m.BusinessDate)] = DailyRecord{Status: m.Status, FirstIn: m.In, LastOut: m.Out, Source: m.Source}
	return nil
}
func (f *adminTx) InsertDailyHistory(_ context.Context, h DailyHistoryEntry) error {
	f.history = append(f.history, h)
	return nil
}
func (f *adminTx) Recipients(context.Context, Employee, bool, bool, bool) []string {
	return []string{"e@x"}
}
func (f *adminTx) Publish(_ context.Context, _ uuid.UUID, s string, _ any) error {
	f.events = append(f.events, s)
	return nil
}
func (f *adminTx) Audit(_ context.Context, e domain.AuditEntry) error {
	f.audits = append(f.audits, e.Action)
	return nil
}

func adminFixture() (*Service, *adminTx, domain.Actor, Employee) {
	cid := uuid.New()
	e := Employee{ID: uuid.New(), CompanyID: cid, EmpCode: "ENG1", FirstName: "Ravi", DOJ: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)}
	tx := &adminTx{emps: map[string]Employee{"ENG1": e}, days: map[string]DailyRecord{}}
	return &Service{UoW: fakeUoW{tx: tx}, Clock: func() time.Time { return now }}, tx, domain.Actor{UserID: uuid.New(), CompanyID: &cid, Role: RoleCompanyAdmin}, e
}

func TestAdminEntryHasNoLookbackCap(t *testing.T) {
	s, tx, a, e := adminFixture()
	in := AdminEntryInput{EmployeeID: e.ID, BusinessDate: "2025-02-03", Status: DayPresent, Reason: "client timesheet received late"}
	res, err := s.AdminEntry(context.Background(), a, in)
	if err != nil || res.Action != HistoryAdd {
		t.Fatalf("a date over a year back must be accepted: %v %v", res, err)
	}
	if h := tx.history[0]; h.NewSource != SourceAdminOverride || h.ActorID != a.UserID {
		t.Fatalf("history: %+v", h)
	}
	if len(tx.events) != 1 || tx.events[0] != "hrms.attendance.overridden" || tx.audits[0] != "ATTENDANCE_ADMIN_OVERRIDE" {
		t.Fatalf("events/audits: %v %v", tx.events, tx.audits)
	}
	in.Status = DayAbsent
	if res, _ = s.AdminEntry(context.Background(), a, in); res.Action != HistoryOverride {
		t.Fatalf("changing an existing day is an OVERRIDE, got %s", res.Action)
	}
}

func TestAdminEntryRejections(t *testing.T) {
	s, _, a, e := adminFixture()
	for name, in := range map[string]AdminEntryInput{
		"future":       {EmployeeID: e.ID, BusinessDate: "2026-12-11", Status: DayPresent, Reason: "tomorrow"},
		"before DOJ":   {EmployeeID: e.ID, BusinessDate: "2024-12-31", Status: DayPresent, Reason: "too early"},
		"short reason": {EmployeeID: e.ID, BusinessDate: "2026-12-01", Status: DayPresent, Reason: "x"},
		"bad status":   {EmployeeID: e.ID, BusinessDate: "2026-12-01", Status: "LEAVE", Reason: "not allowed"},
		"bad date":     {EmployeeID: e.ID, BusinessDate: "01/12/2026", Status: DayPresent, Reason: "format"},
	} {
		if _, err := s.AdminEntry(context.Background(), a, in); err == nil || kind(t, err) != domerr.KindValidation {
			t.Errorf("%s: want validation error, got %v", name, err)
		}
	}
	a.Role = RoleSupervisor
	if _, err := s.AdminEntry(context.Background(), a, AdminEntryInput{EmployeeID: e.ID, BusinessDate: "2026-12-01", Status: DayPresent, Reason: "nope"}); kind(t, err) != domerr.KindForbidden {
		t.Fatalf("non-admin: %v", err)
	}
}

const sheet = `employee_id,date,status,in_time,out_time,client_reference,remarks
ENG1,2026-12-01,PRESENT,09:00,18:00,TS-1,client timesheet
eng1,2026-12-02,HALF_DAY,,,TS-2,
ENG1,2026-12-02,ABSENT,,,TS-3,duplicate of the row above
NOPE,2026-12-03,PRESENT,,,,x
ENG1,2026-12-11,PRESENT,,,,future
ENG1,2026-12-04,WEEK_OFF,,,,
ENG1,2026-12-05,PRESENT,09:00,09:00,,same time
`

func TestImportPreviewDoesNotWriteAndFlagsErrors(t *testing.T) {
	s, tx, a, _ := adminFixture()
	res, err := s.Import(context.Background(), a, "preview", strings.NewReader(sheet), "Client batch 7")
	if err != nil {
		t.Fatal(err)
	}
	if len(tx.days) != 0 || len(tx.history) != 0 || len(tx.events) != 0 || len(tx.audits) != 0 {
		t.Fatal("preview must not write anything")
	}
	if res.Total != 7 || res.Valid != 3 || res.Invalid != 4 || res.Added != 3 {
		t.Fatalf("counts: %+v", res)
	}
	byRow := map[int]ImportRowResult{}
	for _, r := range res.Rows {
		byRow[r.Row] = r
	}
	if byRow[1].Action != "ADD" || byRow[1].EmployeeName != "Ravi" {
		t.Fatalf("row 1: %+v", byRow[1])
	}
	if byRow[2].State != "OK" { // reason falls back to the batch default; code is case-insensitive
		t.Fatalf("row 2: %+v", byRow[2])
	}
	if !strings.Contains(byRow[3].Errors["date"], "duplicate of row 2") {
		t.Fatalf("row 3: %+v", byRow[3])
	}
	if byRow[4].Errors["employee_id"] == "" || byRow[5].Errors["date"] == "" || byRow[7].Errors["out_time"] == "" && byRow[7].Errors["in_time"] == "" && byRow[7].State != "ERROR" {
		t.Fatalf("errors: %+v %+v %+v", byRow[4], byRow[5], byRow[7])
	}
	// no batch reason and no row reason -> error
	res, _ = s.Import(context.Background(), a, "preview", strings.NewReader(sheet), "")
	for _, r := range res.Rows {
		if r.Row == 2 && r.Errors["reason"] == "" {
			t.Fatalf("a row with no reason and no batch default must fail: %+v", r)
		}
	}
}

func TestImportCommitIsIdempotent(t *testing.T) {
	s, tx, a, _ := adminFixture()
	res, err := s.Import(context.Background(), a, "commit", strings.NewReader(sheet), "Client batch 7")
	if err != nil || res.Added != 3 {
		t.Fatalf("first commit: %+v %v", res, err)
	}
	applied := 0
	for _, r := range res.Rows {
		if r.Applied {
			applied++
		}
	}
	if applied != 3 || len(tx.history) != 3 || len(tx.events) != 3 {
		t.Fatalf("applied=%d history=%d events=%d", applied, len(tx.history), len(tx.events))
	}
	for _, h := range tx.history {
		if h.NewSource != SourceClientImport || h.Action != HistoryImport {
			t.Fatalf("history: %+v", h)
		}
	}
	audits := len(tx.audits) // 3 rows + 1 batch summary
	if audits != 4 {
		t.Fatalf("audits: %v", tx.audits)
	}
	// re-upload: everything valid is now UNCHANGED and nothing more is written
	res, err = s.Import(context.Background(), a, "commit", strings.NewReader(sheet), "Client batch 7")
	if err != nil || res.Unchanged != 3 || res.Added+res.Updated != 0 {
		t.Fatalf("second commit: %+v %v", res, err)
	}
	if len(tx.history) != 3 || len(tx.events) != 3 || len(tx.audits) != audits {
		t.Fatalf("re-upload wrote again: history=%d events=%d audits=%d", len(tx.history), len(tx.events), len(tx.audits))
	}
	// a changed row is an UPDATE
	changed := strings.Replace(sheet, "ENG1,2026-12-04,WEEK_OFF", "ENG1,2026-12-04,ABSENT", 1)
	res, _ = s.Import(context.Background(), a, "commit", strings.NewReader(changed), "Client batch 8")
	if res.Updated != 1 || res.Unchanged != 2 || len(tx.history) != 4 {
		t.Fatalf("changed row: %+v history=%d", res, len(tx.history))
	}
}

func TestImportFileRules(t *testing.T) {
	s, _, a, _ := adminFixture()
	for name, body := range map[string]string{
		"empty":          "",
		"missing column": "employee_id,date\nENG1,2026-12-01\n",
		"no rows":        "employee_id,date,status\n",
	} {
		if _, err := s.Import(context.Background(), a, "preview", strings.NewReader(body), "r"); err == nil || kind(t, err) != domerr.KindValidation {
			t.Errorf("%s: %v", name, err)
		}
	}
	var b strings.Builder
	b.WriteString("employee_id,date,status\n")
	for i := 0; i <= ImportMaxRows; i++ {
		b.WriteString("ENG1,2026-12-01,PRESENT\n")
	}
	if _, err := s.Import(context.Background(), a, "preview", strings.NewReader(b.String()), "r"); err == nil || kind(t, err) != domerr.KindValidation {
		t.Errorf("over the row cap: %v", err)
	}
	a.Role = RoleSupervisor
	if _, err := s.Import(context.Background(), a, "preview", strings.NewReader(sheet), "r"); kind(t, err) != domerr.KindForbidden {
		t.Errorf("non-admin: %v", err)
	}
	// BOM + CRLF sheets (Excel exports) are accepted
	a.Role = RoleCompanyAdmin
	bom := "\xef\xbb\xbfemployee_id,date,status\r\nENG1,2026-12-01,PRESENT\r\n"
	if res, err := s.Import(context.Background(), a, "preview", strings.NewReader(bom), "r1x"); err != nil || res.Valid != 1 {
		t.Errorf("BOM/CRLF: %+v %v", res, err)
	}
}

func TestImportClockOnlyNightShiftRollsToNextMorning(t *testing.T) {
	s, tx, a, e := adminFixture()
	night := "employee_id,date,status,in_time,out_time\nENG1,2026-12-01,PRESENT,22:00,06:00\n"
	if res, err := s.Import(context.Background(), a, "commit", strings.NewReader(night), "night shift"); err != nil || res.Added != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	d := tx.days[dayKey(e.ID, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))]
	if d.LastOut == nil || d.LastOut.Sub(*d.FirstIn) != 8*time.Hour {
		t.Fatalf("night shift: %+v", d)
	}
}
