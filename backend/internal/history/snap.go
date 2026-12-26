package history

import (
	"context"
	"fmt"
	"time"
)

// lastChangeSQL is the latest instant at or before $1 where a recorded state starts or ends
// (baselines included). The relations select valid_from <= T AND (valid_to IS NULL OR
// valid_to > T), so the content at T equals the content at that instant.
const lastChangeSQL = `SELECT GREATEST(
	(SELECT max(valid_from) FROM hatamoto_history WHERE valid_from <= $1),
	(SELECT max(valid_to) FROM hatamoto_history WHERE valid_to <= $1))`

// LastChange returns the last instant at or before at where any recorded state starts or
// ends; ok is false when nothing was recorded by at. Times between two changes share it.
func (s *Store) LastChange(ctx context.Context, at time.Time) (time.Time, bool, error) {
	t, err := s.queryTime(ctx, lastChangeSQL, at.Truncate(time.Microsecond))
	if err != nil {
		return time.Time{}, false, fmt.Errorf("history last change: %w", err)
	}
	if t == nil {
		return time.Time{}, false, nil
	}
	return t.UTC(), true, nil
}
