package admin

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/overview"
)

const updateCheckKey = "health:Site/Update check"

// markRig is a dashboard rig whose update policy is off, so the owner has one
// health-backed item and one ticked item (the new submission).
func markRig(t *testing.T) (*dashRig, *fakeOverviewMarks) {
	t.Helper()
	g := newDashRig(t)
	g.updates.state = UpdatesState{Running: "1.4.2", Mode: "off"}
	marks := newFakeOverviewMarks()
	g.a.deps.Overview = marks
	return g, marks
}

func postMark(g *dashRig, token, key, do string) int {
	return g.do("POST", "/admin/overview/mark", token, url.Values{"key": {key}, "do": {do}}, nil).Code
}

func TestGardenMarkRejectsUnseenKey(t *testing.T) {
	t.Parallel()

	g, marks := markRig(t)
	for _, c := range []struct{ key, do string }{
		{updateCheckKey, "snooze"}, // owner-only source: not derived for an editor
		{updateCheckKey, "off"},
		{updateCheckKey, "dismiss"},
		{"missing:pages", "done"},
		{"forms:gone", "done"}, // no such item
		{"nonsense", "done"},
		{"", "done"},
	} {
		if code := postMark(g, "editor-token", c.key, c.do); code != http.StatusSeeOther {
			t.Errorf("%q %s: status %d, want 303 back to the Overview", c.key, c.do, code)
		}
	}
	if marks.puts != 0 {
		t.Errorf("an editor stored %d marks for items they cannot see", marks.puts)
	}
}

func TestGardenMarkSnoozeOnlyAuto(t *testing.T) {
	t.Parallel()

	g, marks := markRig(t)
	if code := postMark(g, "owner-token", "forms:new", "snooze"); code != http.StatusBadRequest {
		t.Errorf("snoozing a tick item: status %d, want 400", code)
	}
	if code := postMark(g, "owner-token", updateCheckKey, "done"); code != http.StatusBadRequest {
		t.Errorf("ticking a health item: status %d, want 400", code)
	}
	if code := postMark(g, "owner-token", "forms:new", "bogus"); code != http.StatusBadRequest {
		t.Errorf("unknown action: status %d, want 400", code)
	}
	if marks.puts != 0 {
		t.Fatalf("%d marks stored by refused requests", marks.puts)
	}

	if code := postMark(g, "owner-token", "forms:new", "done"); code != http.StatusSeeOther {
		t.Fatalf("tick: status %d", code)
	}
	if code := postMark(g, "owner-token", updateCheckKey, "snooze"); code != http.StatusSeeOther {
		t.Fatalf("snooze: status %d", code)
	}
	got := marks.marks[g.owner.ID]
	if m := got["forms:new"]; m.State != overview.StateDone || m.Fingerprint == "" || m.At.IsZero() {
		t.Errorf("tick mark %+v", m)
	}
	if m := got[updateCheckKey]; m.State != overview.StateSnoozed || m.Fingerprint == "" {
		t.Errorf("snooze mark %+v", m)
	}

	if code := postMark(g, "owner-token", "forms:new", "reopen"); code != http.StatusSeeOther {
		t.Fatalf("reopen: status %d", code)
	}
	if _, ok := marks.marks[g.owner.ID]["forms:new"]; ok {
		t.Error("reopen should delete the mark")
	}
}

func TestGardenMarkDismissAndOff(t *testing.T) { // not parallel: pins analyticsNow
	g, marks := markRig(t)
	stamp := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	restore := analyticsNow
	analyticsNow = func() time.Time { return stamp }
	t.Cleanup(func() { analyticsNow = restore })
	ctx, v, u := gardenAs(g.rig, "owner")
	titles := map[string]string{}
	for _, it := range gardenAll(g.a.buildGarden(ctx, adminEnglish(), v, u, "inbox")) {
		titles[it.Key] = it.Title
	}
	for _, key := range []string{updateCheckKey, "forms:new"} {
		if titles[key] == "" {
			t.Fatalf("no item %s in %v", key, titles)
		}
		if code := postMark(g, "owner-token", key, "dismiss"); code != http.StatusSeeOther {
			t.Fatalf("dismiss %s: status %d", key, code)
		}
		m := marks.marks[g.owner.ID][key]
		if m.State != overview.StateDismissed || !m.Until.Equal(stamp.Add(90*24*time.Hour)) || m.Title != titles[key] || m.Fingerprint == "" {
			t.Errorf("dismiss %s stored %+v", key, m)
		}
		if code := postMark(g, "owner-token", key, "off"); code != http.StatusSeeOther {
			t.Fatalf("off %s: status %d", key, code)
		}
		m = marks.marks[g.owner.ID][key]
		if m.State != overview.StateOff || !m.Until.IsZero() || m.Title != titles[key] {
			t.Errorf("off %s stored %+v", key, m)
		}
	}
	if code := postMark(g, "owner-token", "forms:new", "hide"); code != http.StatusBadRequest {
		t.Errorf("unknown action: status %d, want 400", code)
	}
}

func TestGardenMarkNoStore(t *testing.T) {
	t.Parallel()

	g := newDashRig(t) // Deps.Overview is nil
	if code := postMark(g, "owner-token", "forms:new", "done"); code != http.StatusServiceUnavailable {
		t.Errorf("status %d, want 503 without a store", code)
	}
}

// A failed write logs the server's own item key, never the submitted form
// values (go/log-injection).
func TestGardenMarkFailureLogsServerKey(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	g, marks := markRig(t)
	g.a.deps.Logger = slog.New(slog.NewTextHandler(&buf, nil))
	g.a.deps.Overview = failingDelete{marks}

	const do = "reopen\nforged=1"
	if code := postMark(g, "owner-token", "forms:new", "reopen"); code != http.StatusInternalServerError {
		t.Fatalf("status %d, want 500", code)
	}
	postMark(g, "owner-token", "forms:new\nforged=1", do) // unmatched: must not be logged
	out := buf.String()
	if !strings.Contains(out, "key=forms:new") {
		t.Errorf("log lacks the item key: %q", out)
	}
	if strings.Contains(out, "do=") || strings.Contains(out, "forged") {
		t.Errorf("request value reached the log: %q", out)
	}
}

// failingDelete is a mark store whose Delete always fails.
type failingDelete struct{ *fakeOverviewMarks }

func (failingDelete) Delete(context.Context, uuid.UUID, string) error { return errors.New("boom") }
