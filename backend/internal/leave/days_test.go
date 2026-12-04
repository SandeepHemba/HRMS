package leave

import (
	"testing"
	"time"

	"github.com/SandeepHemba/HRMS/backend/internal/db"
)

func d(s string) time.Time { t, _ := time.Parse("2006-01-02", s); return t }

func TestCountDays(t *testing.T) {
	sun := []int16{0}
	hol := map[time.Time]bool{d("2026-03-04"): true} // Wednesday holiday
	cases := []struct {
		name     string
		from, to string
		half     db.LeaveHalf
		off      []int16
		holidays map[time.Time]bool
		sandwich bool
		want     float64
		wantErr  bool
	}{
		{"single weekday", "2026-03-03", "2026-03-03", db.LeaveHalfNONE, sun, nil, false, 1, false},
		{"Mon-Fri no holiday", "2026-03-02", "2026-03-06", db.LeaveHalfNONE, sun, nil, false, 5, false},
		{"holiday inside is free", "2026-03-02", "2026-03-06", db.LeaveHalfNONE, sun, hol, false, 4, false},
		{"week spanning Sunday, no sandwich", "2026-03-06", "2026-03-09", db.LeaveHalfNONE, sun, nil, false, 3, false},
		{"week spanning Sunday, sandwich counts it", "2026-03-06", "2026-03-09", db.LeaveHalfNONE, sun, nil, true, 4, false},
		{"trailing Sunday never counts", "2026-03-07", "2026-03-08", db.LeaveHalfNONE, sun, nil, true, 1, false},
		{"leading Saturday+Sunday off", "2026-03-07", "2026-03-09", db.LeaveHalfNONE, []int16{0, 6}, nil, true, 1, false},
		{"only a Sunday", "2026-03-08", "2026-03-08", db.LeaveHalfNONE, sun, nil, false, 0, true},
		{"only a holiday", "2026-03-04", "2026-03-04", db.LeaveHalfNONE, sun, hol, false, 0, true},
		{"half day", "2026-03-03", "2026-03-03", db.LeaveHalfFIRST, sun, nil, false, 0.5, false},
		{"half day on holiday", "2026-03-04", "2026-03-04", db.LeaveHalfSECOND, sun, hol, false, 0, true},
		{"holiday between sandwiched offs", "2026-03-06", "2026-03-10", db.LeaveHalfNONE, sun, map[time.Time]bool{d("2026-03-09"): true}, true, 4, false},
	}
	for _, c := range cases {
		got, err := CountDays(d(c.from), d(c.to), c.half, c.off, c.holidays, c.sandwich)
		if (err != nil) != c.wantErr {
			t.Errorf("%s: err=%v", c.name, err)
			continue
		}
		if err == nil && (got.Days != c.want || float64(len(got.Dates)) != c.want && c.half == db.LeaveHalfNONE) {
			t.Errorf("%s: got %v dates=%v want %v", c.name, got.Days, got.Dates, c.want)
		}
	}
}
