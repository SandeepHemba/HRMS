package timeutil

import (
	"testing"
	"time"
)

func TestTodayIsTheIndianDate(t *testing.T) {
	for at, want := range map[string]string{
		"2026-12-14T18:29:59Z": "2026-12-14",
		"2026-12-14T18:30:00Z": "2026-12-15", // midnight in India
		"2026-12-15T12:00:00Z": "2026-12-15",
		"2026-12-31T20:00:00Z": "2027-01-01",
	} {
		now, err := time.Parse(time.RFC3339, at)
		if err != nil {
			t.Fatal(err)
		}
		if got := Today(now).Format("2006-01-02"); got != want {
			t.Errorf("%s: got %s, want %s", at, got, want)
		}
	}
}
