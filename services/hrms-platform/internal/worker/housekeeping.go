package worker

import (
	"context"
	"time"

	"github.com/SandeepHemba/HRMS/services/hrms-platform/internal/domain/housekeeping"
)

// RunHousekeeping runs one clean-up pass per interval (the first pass happens after one interval).
func RunHousekeeping(ctx context.Context, s *housekeeping.Service, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		s.RunOnce(ctx)
	}
}
