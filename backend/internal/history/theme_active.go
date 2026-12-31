package history

import (
	"context"
	"fmt"
	"time"
)

// ThemeLastActive is when the theme package name with archive sha256 sha last
// stopped being the site's theme: the latest end of a closed theme_active state
// with that name and sha256. ok is false when no closed state records it.
func (s *Store) ThemeLastActive(ctx context.Context, name, sha string) (at time.Time, ok bool, err error) {
	t, err := s.queryTime(ctx, `SELECT max(valid_to) FROM hatamoto_history
		WHERE kind = $1 AND object_id = $2 AND valid_to IS NOT NULL
		  AND snapshot->>'name' = $3 AND snapshot->>'sha256' = $4`,
		string(KindThemeActive), SiteObject, name, sha)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("history theme last active: %w", err)
	}
	if t == nil {
		return time.Time{}, false, nil
	}
	return *t, true, nil
}
