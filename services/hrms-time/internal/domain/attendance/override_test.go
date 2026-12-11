package attendance

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
)

// overrideTx is an in-memory Tx for the manual-day tests.
type overrideTx struct {
	Tx
	row     *DailyRecord
	saved   []ManualDay
	worked  []int
	history []DailyHistoryEntry
}

func (o *overrideTx) DailyOn(context.Context, uuid.UUID, time.Time) (DailyRecord, error) {
	if o.row == nil {
		return DailyRecord{}, domain.ErrNoRows
	}
	return *o.row, nil
}
func (o *overrideTx) SaveManualDaily(_ context.Context, m ManualDay, w int) error {
	o.saved, o.worked = append(o.saved, m), append(o.worked, w)
	o.row = &DailyRecord{Status: m.Status, FirstIn: m.In, LastOut: m.Out, Source: m.Source}
	return nil
}
func (o *overrideTx) InsertDailyHistory(_ context.Context, h DailyHistoryEntry) error {
	o.history = append(o.history, h)
	return nil
}

func manual(status, source string, in, out *time.Time) ManualDay {
	return ManualDay{CompanyID: uuid.New(), EmployeeID: uuid.New(), ActorID: uuid.New(), BusinessDate: time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC),
		Status: status, Source: source, In: in, Out: out, Reason: "forgot to punch, confirmed on site"}
}

func TestRecordManualDayLogsEveryChange(t *testing.T) {
	in := time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)
	out := in.Add(8*time.Hour + 30*time.Minute)
	tx := &overrideTx{}

	// first entry for a day with no row -> ADD, worked minutes from the times
	act, err := RecordManualDay(context.Background(), tx, manual(DayPresent, SourceSupervisorEntry, &in, &out))
	if err != nil || act != HistoryAdd {
		t.Fatalf("first write: %q %v", act, err)
	}
	if tx.worked[0] != 510 {
		t.Fatalf("worked = %d, want 510", tx.worked[0])
	}
	if h := tx.history[0]; h.OldStatus != "" || h.NewStatus != DayPresent || h.NewSource != SourceSupervisorEntry || h.Reason == "" {
		t.Fatalf("add history wrong: %+v", h)
	}

	// same data again -> VERIFY (no change in status or times)
	m := manual(DayPresent, SourceSupervisorEntry, &in, &out)
	if act, _ = RecordManualDay(context.Background(), tx, m); act != HistoryVerify {
		t.Fatalf("repeat should be VERIFY, got %s", act)
	}

	// changed status by an admin -> OVERRIDE, old values kept in history
	if act, _ = RecordManualDay(context.Background(), tx, manual(DayAbsent, SourceAdminOverride, nil, nil)); act != HistoryOverride {
		t.Fatalf("admin change should be OVERRIDE, got %s", act)
	}
	last := tx.history[len(tx.history)-1]
	if last.OldStatus != DayPresent || last.OldSource != SourceSupervisorEntry || last.NewStatus != DayAbsent {
		t.Fatalf("override history lost the old values: %+v", last)
	}
	if len(tx.history) != 3 {
		t.Fatalf("every write must log history: %d", len(tx.history))
	}
}

func TestRecordManualDayFirstImportAndPunchOverwrite(t *testing.T) {
	tx := &overrideTx{}
	if act, err := RecordManualDay(context.Background(), tx, manual(DayWeekOff, SourceClientImport, nil, nil)); err != nil || act != HistoryImport {
		t.Fatalf("import: %q %v", act, err)
	}
	// a punch-derived row being overridden records EMPLOYEE_PUNCH as the old source
	tx = &overrideTx{row: &DailyRecord{Status: DayAbsent}}
	if _, err := RecordManualDay(context.Background(), tx, manual(DayHalfDay, SourceSupervisorEntry, nil, nil)); err != nil {
		t.Fatal(err)
	}
	if h := tx.history[0]; h.Action != HistoryUpdate || h.OldSource != SourcePunch || h.OldStatus != DayAbsent {
		t.Fatalf("history: %+v", h)
	}
}

func TestValidateManualDay(t *testing.T) {
	in := time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)
	before := in.Add(-time.Hour)
	cases := map[string]ManualDay{
		"status":   manual("LEAVE", SourceSupervisorEntry, nil, nil),
		"source":   manual(DayPresent, SourcePunch, nil, nil),
		"reason":   func() ManualDay { m := manual(DayPresent, SourceSupervisorEntry, nil, nil); m.Reason = "ok"; return m }(),
		"in_time":  manual(DayPresent, SourceSupervisorEntry, &in, nil),
		"out_time": manual(DayPresent, SourceSupervisorEntry, &in, &before),
	}
	for field, m := range cases {
		err := ValidateManualDay(m)
		if err == nil {
			t.Errorf("%s: expected a validation error", field)
		}
	}
	if err := ValidateManualDay(manual(DayWeekOff, SourceClientImport, nil, nil)); err != nil {
		t.Fatalf("valid week-off rejected: %v", err)
	}
	if err := ValidateManualDay(manual(DayAbsent, SourceAdminOverride, &in, &in)); err == nil {
		t.Fatal("ABSENT with times must be rejected")
	}
}

func TestDayViewKeepsPunchJSONUnchanged(t *testing.T) {
	v := dayView(DailyRecord{Status: DayPresent, Source: SourcePunch})
	if v.Source != "" || v.VerifiedBy != nil {
		t.Fatalf("punch rows must not expose provenance: %+v", v)
	}
	by := uuid.New()
	v = dayView(DailyRecord{Status: DayPresent, Source: SourceSupervisorEntry, VerifiedBy: &by, VerificationNote: "n"})
	if v.Source != SourceSupervisorEntry || v.VerifiedBy == nil || v.VerificationNote != "n" {
		t.Fatalf("manual rows must expose provenance: %+v", v)
	}
}
