package attendance

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// History actions.
const (
	HistoryAdd      = "ADD"
	HistoryUpdate   = "UPDATE"
	HistoryVerify   = "VERIFY"
	HistoryOverride = "OVERRIDE"
	HistoryImport   = "IMPORT"
)

var manualStatuses = map[string]bool{DayPresent: true, DayHalfDay: true, DayAbsent: true, DayWeekOff: true}
var manualSources = map[string]bool{SourceSupervisorEntry: true, SourceClientImport: true, SourceAdminOverride: true}

// ValidateManualDay checks a manual entry; it returns field errors keyed by field name.
func ValidateManualDay(m ManualDay) error {
	f := map[string]string{}
	if !manualStatuses[m.Status] {
		f["status"] = "must be PRESENT, HALF_DAY, ABSENT or WEEK_OFF"
	}
	if !manualSources[m.Source] {
		f["source"] = "must be SUPERVISOR_ENTRY, CLIENT_IMPORT or ADMIN_OVERRIDE"
	}
	if n := len(strings.TrimSpace(m.Reason)); n < 3 || n > 500 {
		f["reason"] = "a reason of 3 to 500 characters is required"
	}
	if len(m.ClientReference) > 200 {
		f["client_reference"] = "at most 200 characters"
	}
	if (m.In == nil) != (m.Out == nil) {
		f["in_time"] = "give both in and out times, or neither"
	} else if m.In != nil && !m.Out.After(*m.In) {
		f["out_time"] = "must be after the in time"
	}
	if (m.Status == DayAbsent || m.Status == DayWeekOff) && m.In != nil {
		f["in_time"] = "not allowed for " + m.Status
	}
	if len(f) > 0 {
		return domerr.Validation(f)
	}
	return nil
}

// manualAction names the history entry for a write over `old` (nil when the day had no row).
func manualAction(old *DailyRecord, m ManualDay) string {
	switch {
	case old == nil && m.Source == SourceClientImport:
		return HistoryImport
	case old == nil:
		return HistoryAdd
	case old.Status == m.Status && sameTime(old.FirstIn, m.In) && sameTime(old.LastOut, m.Out):
		return HistoryVerify
	case m.Source == SourceAdminOverride:
		return HistoryOverride
	case m.Source == SourceClientImport:
		return HistoryImport
	default:
		return HistoryUpdate
	}
}

func sameTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

// RecordManualDay writes a verified manual day and appends its history entry in the caller's
// transaction (so both commit or neither does). It returns the history action performed.
// Authorization, windows and payroll side effects are the caller's concern.
func RecordManualDay(ctx context.Context, tx Tx, m ManualDay) (string, error) {
	if err := ValidateManualDay(m); err != nil {
		return "", err
	}
	m.Reason = strings.TrimSpace(m.Reason)
	var old *DailyRecord
	cur, err := tx.DailyOn(ctx, m.EmployeeID, m.BusinessDate)
	switch {
	case err == nil:
		old = &cur
	case !errors.Is(err, domain.ErrNoRows):
		return "", err
	}
	worked := 0
	switch {
	case m.In != nil && m.Out != nil:
		worked = int(m.Out.Sub(*m.In) / time.Minute)
	case m.Status == DayPresent:
		worked = 0 // a bare PRESENT carries no punch times; it counts as a full paid day
	}
	action := manualAction(old, m)
	if err := tx.SaveManualDaily(ctx, m, worked); err != nil {
		return "", err
	}
	h := DailyHistoryEntry{CompanyID: m.CompanyID, EmployeeID: m.EmployeeID, BusinessDate: m.BusinessDate, Action: action,
		NewStatus: m.Status, NewSource: m.Source, NewFirstIn: m.In, NewLastOut: m.Out, Reason: m.Reason,
		ClientReference: m.ClientReference, ActorID: m.ActorID}
	if old != nil {
		h.OldStatus, h.OldSource, h.OldFirstIn, h.OldLastOut = old.Status, old.Source, old.FirstIn, old.LastOut
		if h.OldSource == "" {
			h.OldSource = SourcePunch
		}
	}
	return action, tx.InsertDailyHistory(ctx, h)
}
