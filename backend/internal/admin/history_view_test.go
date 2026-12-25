package admin

import (
	"net/url"
	"testing"
	"time"
)

func TestViewOnDate(t *testing.T) {
	t.Parallel()

	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Skip("no tzdata")
	}
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name, day, clock string
		want             time.Time
		ok               bool
	}{
		{"day and time", "2026-03-14", "09:30", time.Date(2026, 3, 14, 8, 30, 0, 0, time.UTC), true},
		{"empty time is end of day", "2026-03-14", "", time.Date(2026, 3, 14, 22, 59, 0, 0, time.UTC), true},
		{"future is now", "2026-07-01", "10:00", now, true},
		{"bad day", "nope", "", time.Time{}, false},
		{"bad time", "2026-03-14", "25:00", time.Time{}, false},
	} {
		got, ok := viewOnDate(c.day, c.clock, paris, now)
		if ok != c.ok || (ok && !got.Equal(c.want)) {
			t.Errorf("%s: got %v %v, want %v %v", c.name, got, ok, c.want, c.ok)
		}
	}
}

func TestHistoryViewEntry(t *testing.T) {
	t.Parallel()

	link := func(at time.Time, next string) string {
		return "/-/as-of?when=" + url.QueryEscape(at.UTC().Format(time.RFC3339)) + "&next=" + url.QueryEscape(next)
	}
	g := newRig(t, func(d *Deps) { d.AsOfLink = link })
	g.a.deps.Site.(*fakeSite).cfg.Timezone = "Europe/Paris"

	rec := g.do("GET", "/admin/history/view?date=2026-03-14&time=09:30", "owner-token", nil, nil)
	if rec.Code != 303 {
		t.Fatalf("owner = %d", rec.Code)
	}
	if got, want := rec.Header().Get("Location"), link(time.Date(2026, 3, 14, 8, 30, 0, 0, time.UTC), "/"); got != want {
		t.Errorf("Location = %q, want %q", got, want)
	}
	if rec := g.do("GET", "/admin/history/view?date=nope", "owner-token", nil, nil); rec.Code != 400 {
		t.Errorf("bad date = %d, want 400", rec.Code)
	}
	if rec := g.do("GET", "/admin/history/view?date=2026-03-14", "editor-token", nil, nil); rec.Code != 403 {
		t.Errorf("editor = %d, want 403", rec.Code)
	}

	bare := newRig(t)
	if rec := bare.do("GET", "/admin/history/view?date=2026-03-14", "owner-token", nil, nil); rec.Code != 404 {
		t.Errorf("no AsOfLink = %d, want 404", rec.Code)
	}
}
