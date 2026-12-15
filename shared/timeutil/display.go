package timeutil

import "time"

// What people read is in the Indian format: DD-MM-YYYY and a 12-hour clock. APIs and storage keep ISO.
const (
	DisplayDateLayout     = "02-01-2006"
	DisplayTimeLayout     = "03:04 PM"
	DisplayDateTimeLayout = DisplayDateLayout + " " + DisplayTimeLayout
)

// DisplayDate formats t as DD-MM-YYYY.
func DisplayDate(t time.Time) string { return t.Format(DisplayDateLayout) }

// DisplayClock formats minutes after midnight as hh:mm AM/PM.
func DisplayClock(min int) string {
	return time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(min) * time.Minute).Format(DisplayTimeLayout)
}

// DisplayISODate turns an ISO YYYY-MM-DD date into DD-MM-YYYY; anything else is returned unchanged.
func DisplayISODate(s string) string {
	if t, err := time.Parse(time.DateOnly, s); err == nil {
		return DisplayDate(t)
	}
	return s
}

var ist = time.FixedZone("IST", 5*3600+1800)

// Today is the calendar date in India at t, as midnight UTC so that it compares with a parsed YYYY-MM-DD. The servers run
// in UTC, which is still on the previous day until 05:30 IST.
func Today(t time.Time) time.Time {
	y, m, d := t.In(ist).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// DisplayDateIST formats the calendar date of an instant in India. Use it for timestamps; DisplayDate is for dates
// that carry no time (a parsed YYYY-MM-DD), which must not be shifted.
func DisplayDateIST(t time.Time) string { return t.In(ist).Format(DisplayDateLayout) }

// DisplayDateTime formats an instant as DD-MM-YYYY hh:mm AM/PM in Indian Standard Time.
func DisplayDateTime(t time.Time) string { return t.In(ist).Format(DisplayDateTimeLayout) + " IST" }

// ParseDate reads a date a person wrote in an import file: DD-MM-YYYY, DD/MM/YYYY or ISO YYYY-MM-DD.
func ParseDate(s string) (t time.Time, err error) {
	for _, layout := range []string{time.DateOnly, DisplayDateLayout, "02/01/2006"} {
		if t, err = time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return t, err
}

// DisplayInstant turns an RFC 3339 timestamp into the display format; anything else is returned unchanged.
func DisplayInstant(s string) string {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return DisplayDateTime(t)
	}
	return s
}
