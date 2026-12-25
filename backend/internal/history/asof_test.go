package history

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestParseAsOf(t *testing.T) {
	sthlm, err := time.LoadLocation("Europe/Stockholm")
	if err != nil {
		t.Skip("no tzdata:", err)
	}
	utc := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339Nano, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	cases := []struct {
		name string
		in   string
		loc  *time.Location
		want time.Time
	}{
		{"rfc3339 Z", "2026-03-14T08:30:00Z", sthlm, utc("2026-03-14T08:30:00Z")},
		{"rfc3339 offset", "2026-03-14T09:30:00+01:00", nil, utc("2026-03-14T08:30:00Z")},
		{"rfc3339 negative offset", "2026-03-14T03:30:00-05:00", nil, utc("2026-03-14T08:30:00Z")},
		{"local minute", "2026-03-14T09:30", sthlm, utc("2026-03-14T08:30:00Z")},
		{"local second", "2026-03-14T09:30:15", sthlm, utc("2026-03-14T08:30:15Z")},
		{"date is end of day", "2026-03-14", sthlm, utc("2026-03-14T22:59:59.999999Z")},
		{"date on DST start", "2026-03-29", sthlm, utc("2026-03-29T21:59:59.999999Z")},
		{"date on DST end", "2026-10-25", sthlm, utc("2026-10-25T22:59:59.999999Z")},
		{"nil loc date", "2026-03-14", nil, utc("2026-03-14T23:59:59.999999Z")},
		{"nil loc local", "2026-03-14T09:30", nil, utc("2026-03-14T09:30:00Z")},
		{"spaces", "  2026-03-14T09:30  ", nil, utc("2026-03-14T09:30:00Z")},
		{"nanoseconds truncated", "2026-03-14T08:30:00.123456789Z", nil, utc("2026-03-14T08:30:00.123456Z")},
	}
	for _, c := range cases {
		got, err := ParseAsOf(c.in, c.loc)
		if err != nil || !got.Equal(c.want) || got.Location() != time.UTC {
			t.Errorf("%s: ParseAsOf(%q) = %v, %v; want %v", c.name, c.in, got, err, c.want)
		}
	}
}

func TestParseAsOfRejects(t *testing.T) {
	for _, in := range []string{"", "  ", "garbage", "2026-13-01", "2026-03-14T25:00", "2026-03-14 09:30",
		strings.Repeat("2", 41), "2026-3-4", "yesterday"} {
		if _, err := ParseAsOf(in, nil); !errors.Is(err, ErrAsOfFormat) {
			t.Errorf("ParseAsOf(%q) err = %v, want ErrAsOfFormat", in, err)
		}
	}
}

func TestRetentionFloor(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	if f, capped := RetentionFloor(now, nil); capped || !f.IsZero() {
		t.Errorf("nil years = %v, %v", f, capped)
	}
	five := 5
	f, capped := RetentionFloor(now, &five)
	if !capped || !f.Equal(time.Date(2021, 6, 1, 12, 0, 0, 0, time.UTC)) {
		t.Errorf("5 years = %v, %v", f, capped)
	}
}
