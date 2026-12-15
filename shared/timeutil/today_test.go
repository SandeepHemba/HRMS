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

func TestDisplayDateISTShiftsAnInstantButNotADate(t *testing.T) {
	at := time.Date(2026, 12, 2, 20, 30, 0, 0, time.UTC) // 02:00 AM on the 3rd in India
	if got := DisplayDateIST(at); got != "03-12-2026" {
		t.Errorf("instant: got %s", got)
	}
	if got := DisplayISODate("2026-12-02"); got != "02-12-2026" {
		t.Errorf("a date without a time must stay as it is: got %s", got)
	}
}
