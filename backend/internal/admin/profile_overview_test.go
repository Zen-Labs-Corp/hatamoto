package admin

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/admin/a11y"
	"hatamoto.dev/core/internal/overview"
)

func overviewProfileRig(t *testing.T) (*ownerRig, *fakeOverviewMarks) {
	t.Helper()
	g := newOwnerRig(t, true)
	g.a.deps.People = newFakePeople()
	marks := newFakeOverviewMarks()
	g.a.deps.Overview = marks
	return g, marks
}

func TestProfileOverviewItemsListed(t *testing.T) {
	t.Parallel()

	g, marks := overviewProfileRig(t)
	now := analyticsNow()
	day := 24 * time.Hour
	marks.marks[g.editor.ID] = map[string]overview.Mark{
		"forms:late":  {Key: "forms:late", State: overview.StateDismissed, At: now, Until: now.Add(30 * day), Title: "Late form"},
		"forms:soon":  {Key: "forms:soon", State: overview.StateDismissed, At: now, Until: now.Add(2 * day), Title: "Soon form"},
		"forms:old":   {Key: "forms:old", State: overview.StateDismissed, At: now.Add(-100 * day), Until: now.Add(-day), Title: "Expired form"},
		"health:a":    {Key: "health:a", State: overview.StateOff, At: now.Add(-3 * day), Title: "Older check"},
		"health:b":    {Key: "health:b", State: overview.StateOff, At: now.Add(-day), Title: "Newer check"},
		"forms:ticks": {Key: "forms:ticks", State: overview.StateDone, At: now, Title: "Ticked"},
	}
	body := g.do("GET", "/admin/profile", "editor-token", nil, nil).Body.String()
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %v", issues)
	}
	pos := -1
	for _, want := range []string{"Soon form", "Late form", "Newer check", "Older check"} {
		i := strings.Index(body, ">"+want+"<")
		if i < 0 || i < pos {
			t.Fatalf("%q missing or out of order (at %d, after %d)", want, i, pos)
		}
		pos = i
	}
	// The rig site has no time zone set, so the page prints dates in UTC.
	for _, want := range []string{"Dismissed until " + now.Add(2*day).UTC().Format("2 Jan"), "Turned off", ">Restore<", ">Turn on<", `aria-label="Restore: Soon form"`} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	for _, bad := range []string{"Expired form", "Ticked"} {
		if strings.Contains(body, bad) {
			t.Errorf("page lists %q", bad)
		}
	}
}

func TestProfileOverviewCardStates(t *testing.T) {
	t.Parallel()

	g, marks := overviewProfileRig(t)
	if body := g.do("GET", "/admin/profile", "editor-token", nil, nil).Body.String(); !strings.Contains(body, `id="overview-items"`) || !strings.Contains(body, "Nothing hidden") {
		t.Error("an empty card should say nothing is hidden")
	}
	marks.marks[g.editor.ID] = map[string]overview.Mark{"health:a": {Key: "health:a", State: overview.StateOff, At: analyticsNow(), Title: "A check"}}
	bad := url.Values{"current": {"not-my-password"}, "password": {"a-long-enough-pw-1"}, "confirm": {"a-long-enough-pw-1"}}
	rec := g.do("POST", "/admin/profile/password", "editor-token", bad, nil)
	if rec.Code != 422 || !strings.Contains(rec.Body.String(), `id="overview-items"`) || !strings.Contains(rec.Body.String(), "A check") {
		t.Errorf("a failed save must keep the card: %d", rec.Code)
	}
	if body := g.do("GET", "/admin/profile/complete", "editor-token", nil, nil).Body.String(); strings.Contains(body, `id="overview-items"`) {
		t.Error("the complete-profile step shows the card")
	}
	g.a.deps.Overview = nil
	if body := g.do("GET", "/admin/profile", "editor-token", nil, nil).Body.String(); strings.Contains(body, `id="overview-items"`) {
		t.Error("the card shows without an Overview store")
	}
}

func TestProfileOverviewRestore(t *testing.T) {
	t.Parallel()

	g, marks := overviewProfileRig(t)
	now := analyticsNow()
	// Neither item exists any more: restore must not need to re-derive it.
	marks.marks[g.editor.ID] = map[string]overview.Mark{"forms:gone": {Key: "forms:gone", State: overview.StateOff, At: now, Title: "Gone"}}
	marks.marks[g.owner.ID] = map[string]overview.Mark{"forms:gone": {Key: "forms:gone", State: overview.StateOff, At: now, Title: "Gone"}}
	rec := g.do("POST", "/admin/profile/overview/restore", "editor-token", url.Values{"key": {"forms:gone"}}, nil)
	if rec.Code != 303 || rec.Header().Get("Location") != "/admin/profile#overview-items" {
		t.Fatalf("restore: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if _, ok := marks.marks[g.editor.ID]["forms:gone"]; ok {
		t.Error("the caller's mark is still stored")
	}
	if _, ok := marks.marks[g.owner.ID]["forms:gone"]; !ok {
		t.Error("another user's mark was deleted")
	}
	if rec := g.do("POST", "/admin/profile/overview/restore", "editor-token", url.Values{"key": {""}}, nil); rec.Code != 400 {
		t.Errorf("empty key: %d", rec.Code)
	}
	g.a.deps.Overview = nil
	if rec := g.do("POST", "/admin/profile/overview/restore", "editor-token", url.Values{"key": {"x"}}, nil); rec.Code != 503 {
		t.Errorf("no store: %d", rec.Code)
	}
}
