package history

import (
	"errors"
	"strings"
	"time"
)

// ErrAsOfFormat reports an as_of value that is not RFC 3339 or a site-local date/time.
var ErrAsOfFormat = errors.New("as_of must be RFC 3339, YYYY-MM-DD or YYYY-MM-DDTHH:MM")

const maxAsOfLen = 40

// ParseAsOf reads an as-of time. RFC 3339 (with zone) is taken as is; "2006-01-02T15:04" and
// "2006-01-02T15:04:05" are wall times in loc; "2006-01-02" is the end of that day in loc
// (23:59:59.999999). The result is UTC, truncated to microseconds (history precision).
// A nil loc means UTC. Rejecting a time in the future is the caller's job.
func ParseAsOf(s string, loc *time.Location) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > maxAsOfLen {
		return time.Time{}, ErrAsOfFormat
	}
	if loc == nil {
		loc = time.UTC
	}
	var t time.Time
	var err error
	switch {
	case strings.Contains(s, "T") && (strings.HasSuffix(s, "Z") || hasZoneOffset(s)):
		t, err = time.Parse(time.RFC3339, s)
	case len(s) == len("2006-01-02"):
		t, err = time.ParseInLocation("2006-01-02", s, loc)
		if err == nil {
			t = t.AddDate(0, 0, 1).Add(-time.Microsecond)
		}
	case len(s) == len("2006-01-02T15:04"):
		t, err = time.ParseInLocation("2006-01-02T15:04", s, loc)
	default:
		t, err = time.ParseInLocation("2006-01-02T15:04:05", s, loc)
	}
	if err != nil {
		return time.Time{}, ErrAsOfFormat
	}
	return t.UTC().Truncate(time.Microsecond), nil
}

// hasZoneOffset reports whether s ends in a numeric zone offset (+hh:mm or -hh:mm).
func hasZoneOffset(s string) bool {
	if len(s) < 6 {
		return false
	}
	tail := s[len(s)-6:]
	return (tail[0] == '+' || tail[0] == '-') && tail[3] == ':'
}

// RetentionFloor is the oldest instant kept history still answers for: now minus the owner's
// cap in years. capped is false when history is kept forever (years nil).
func RetentionFloor(now time.Time, years *int) (floor time.Time, capped bool) {
	if years == nil {
		return time.Time{}, false
	}
	return now.UTC().AddDate(-*years, 0, 0), true
}
