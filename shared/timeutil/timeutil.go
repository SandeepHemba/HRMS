// Package timeutil holds small time helpers shared by services.
package timeutil

import (
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

// ClockMinutes returns minutes since midnight of a pgtype.Time.
func ClockMinutes(t pgtype.Time) int {
	return int(t.Microseconds / int64(time.Minute/time.Microsecond))
}
