package attendance

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/SandeepHemba/HRMS/shared/db"
)

func clock(h, m int) pgtype.Time {
	return pgtype.Time{Microseconds: int64(h*60+m) * int64(time.Minute/time.Microsecond), Valid: true}
}

// D11: an overnight shift (22:00-06:00) belongs to the date it STARTED.
func TestOvernightBusinessDateRollover(t *testing.T) {
	ist := time.FixedZone("IST", 5*3600+1800)
	yes := true
	night := &db.Shift{StartTime: clock(22, 0), EndTime: clock(6, 0), IsOvernight: &yes, GraceInMin: 10}
	day := &db.Shift{StartTime: clock(9, 0), EndTime: clock(18, 0), GraceInMin: 10}
	at := func(d, h, m int) time.Time { return time.Date(2026, 3, d, h, m, 0, 0, ist) }
	date := func(d int) time.Time { return time.Date(2026, 3, d, 0, 0, 0, 0, ist) }

	cases := []struct {
		name string
		now  time.Time
		sh   *db.Shift
		want time.Time
	}{
		{"22:30 start of night shift", at(10, 22, 30), night, date(10)},
		{"23:59 same shift", at(10, 23, 59), night, date(10)},
		{"00:00 after midnight rolls back", at(11, 0, 0), night, date(10)},
		{"01:00 after midnight rolls back", at(11, 1, 0), night, date(10)},
		{"05:59 last minute still yesterday", at(11, 5, 59), night, date(10)},
		{"06:00 shift over, new calendar day", at(11, 6, 0), night, date(11)},
		{"day shift never rolls back at 01:00", at(11, 1, 0), day, date(11)},
		{"no shift uses the calendar date", at(11, 1, 0), nil, date(11)},
	}
	for _, c := range cases {
		got := businessDate(c.now, ist, c.sh)
		if got.Format("2006-01-02") != c.want.Format("2006-01-02") {
			t.Errorf("%s: got %s want %s", c.name, got.Format("2006-01-02"), c.want.Format("2006-01-02"))
		}
	}
	// lateness is measured from the START of the shift on its business date, not the check-in's calendar day
	bd := businessDate(at(11, 1, 0), ist, night)
	if got := lateMinutes(at(11, 1, 0), ist, bd, night); got != 170 { // 22:00 -> 01:00 = 180, minus 10 grace
		t.Errorf("late minutes after midnight = %d, want 170", got)
	}
	if got := lateMinutes(at(10, 22, 5), ist, businessDate(at(10, 22, 5), ist, night), night); got != 0 {
		t.Errorf("within grace must not be late, got %d", got)
	}
}
