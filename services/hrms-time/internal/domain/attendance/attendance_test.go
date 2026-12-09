package attendance

import (
	"testing"
	"time"

	"github.com/SandeepHemba/HRMS/shared/domerr"
)

func clock(h, m int) int { return h*60 + m }

// D11: an overnight shift (22:00-06:00) belongs to the date it STARTED.
func TestOvernightBusinessDateRollover(t *testing.T) {
	ist := time.FixedZone("IST", 5*3600+1800)
	night := &Shift{StartMin: clock(22, 0), EndMin: clock(6, 0), Overnight: true, GraceInMin: 10}
	day := &Shift{StartMin: clock(9, 0), EndMin: clock(18, 0), GraceInMin: 10}
	at := func(d, h, m int) time.Time { return time.Date(2026, 3, d, h, m, 0, 0, ist) }
	date := func(d int) time.Time { return time.Date(2026, 3, d, 0, 0, 0, 0, ist) }

	cases := []struct {
		name string
		now  time.Time
		sh   *Shift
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
		if got.Format(DateLayout) != c.want.Format(DateLayout) {
			t.Errorf("%s: got %s want %s", c.name, got.Format(DateLayout), c.want.Format(DateLayout))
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

func TestDayStatusThresholds(t *testing.T) {
	cases := []struct {
		name string
		sum  DaySummary
		want string
	}{
		{"open session is provisionally present", DaySummary{HasOpen: true}, DayPresent},
		{"full day", DaySummary{WorkedMin: 480}, DayPresent},
		{"half day", DaySummary{WorkedMin: 300}, DayHalfDay},
		{"short day", DaySummary{WorkedMin: 60}, DayAbsent},
		{"nothing, auto-absent session", DaySummary{HasAutoAbsent: true}, DayAutoAbsent},
		{"nothing at all", DaySummary{}, DayAbsent},
	}
	for _, c := range cases {
		if got := dayStatus(c.sum, 480, 240); got != c.want {
			t.Errorf("%s: got %s want %s", c.name, got, c.want)
		}
	}
	if f, h := thresholds(nil); f != 480 || h != 240 {
		t.Errorf("no-shift defaults = %d/%d", f, h)
	}
}

func TestRange(t *testing.T) {
	now := time.Date(2026, 3, 31, 12, 0, 0, 0, time.UTC)
	f, e, err := Range("", "", now)
	if err != nil || e.Format(DateLayout) != "2026-03-31" || f.Format(DateLayout) != "2026-03-01" {
		t.Fatalf("defaults: %v %v %v", f, e, err)
	}
	for _, c := range [][2]string{{"x", ""}, {"", "x"}, {"2026-03-10", "2026-03-01"}, {"2026-01-01", "2026-06-01"}} {
		if _, _, err := Range(c[0], c[1], now); err == nil {
			t.Errorf("Range(%q,%q) accepted", c[0], c[1])
		} else if _, ok := domerr.As(err); !ok {
			t.Errorf("Range error is not typed: %v", err)
		}
	}
}

func TestRegularizationRules(t *testing.T) {
	ist := time.FixedZone("IST", 5*3600+1800)
	now := time.Date(2026, 3, 12, 12, 0, 0, 0, ist)
	at := func(d, h int) time.Time { return time.Date(2026, 3, d, h, 0, 0, 0, ist) }
	date := func(d int) time.Time { return time.Date(2026, 3, d, 0, 0, 0, 0, time.UTC) }
	back := func(days, h int) time.Time { return time.Date(2026, 3, 12-days, h, 0, 0, 0, ist) }
	doj := date(1)

	okIn := RegInput{BusinessDate: "2026-03-10", ReqIn: at(10, 9), ReqOut: at(10, 18), Reason: "forgot to punch"}
	if _, reason, err := okIn.validateRequest(); err != nil || reason != "forgot to punch" {
		t.Fatalf("valid request rejected: %v", err)
	}
	if err := okIn.checkWindow(date(10), ist, now, doj); err != nil {
		t.Fatalf("valid window rejected: %v", err)
	}

	shape := []struct {
		name string
		in   RegInput
		key  string
	}{
		{"bad date", RegInput{BusinessDate: "10/03/2026", ReqIn: at(10, 9), ReqOut: at(10, 18), Reason: "forgot to punch"}, "business_date"},
		{"short reason", RegInput{BusinessDate: "2026-03-10", ReqIn: at(10, 9), ReqOut: at(10, 18), Reason: "no"}, "reason"},
		{"out before in", RegInput{BusinessDate: "2026-03-10", ReqIn: at(10, 18), ReqOut: at(10, 9), Reason: "forgot to punch"}, "req_out"},
		{"over 24 hours", RegInput{BusinessDate: "2026-03-10", ReqIn: at(10, 1), ReqOut: at(11, 3), Reason: "forgot to punch"}, "req_out"},
	}
	for _, c := range shape {
		_, _, err := c.in.validateRequest()
		de, ok := domerr.As(err)
		if !ok || de.Details[c.key] == "" {
			t.Errorf("%s: expected %q validation error, got %v", c.name, c.key, err)
		}
	}

	window := []struct {
		name string
		in   RegInput
		bd   time.Time
		doj  time.Time
		key  string
	}{
		{"future date", RegInput{ReqIn: at(13, 9), ReqOut: at(13, 10)}, date(13), doj, "business_date"},
		{"older than 14 days", RegInput{ReqIn: back(15, 9), ReqOut: back(15, 18)}, date(12).AddDate(0, 0, -15), doj.AddDate(-1, 0, 0), "business_date"},
		{"req_in not on business date", RegInput{ReqIn: at(9, 9), ReqOut: at(9, 18)}, date(10), doj, "req_in"},
		{"punches in the future", RegInput{ReqIn: at(12, 9), ReqOut: at(12, 20)}, date(12), doj, "req_out"},
		{"before joining", RegInput{ReqIn: at(10, 9), ReqOut: at(10, 18)}, date(10), date(11), "business_date"},
	}
	for _, c := range window {
		err := c.in.checkWindow(c.bd, ist, now, c.doj)
		de, ok := domerr.As(err)
		if !ok || de.Details[c.key] == "" {
			t.Errorf("%s: expected %q validation error, got %v", c.name, c.key, err)
		}
	}
	// the 14-day boundary is inclusive
	edge := RegInput{ReqIn: back(14, 9), ReqOut: back(14, 18)}
	if err := edge.checkWindow(date(12).AddDate(0, 0, -14), ist, now, doj.AddDate(-1, 0, 0)); err != nil {
		t.Errorf("14 days back rejected: %v", err)
	}
}
