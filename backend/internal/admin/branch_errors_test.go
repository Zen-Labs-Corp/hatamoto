package admin

import (
	"fmt"
	"hatamoto.dev/core/internal/changeset"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/branch"
)

// branchContentRig is a content rig whose owner and editor sessions work on one branch.
func branchContentRig(t *testing.T) (*contentRig, *fakeBranches, *branch.Branch) {
	t.Helper()
	fake, b := newFakeBranches("QA branch")
	c := newContentRigWith(t, func(d *Deps) { d.Branches = fake })
	c.sessions.byToken["owner-token"].BranchID = &b.ID
	c.sessions.byToken["editor-token"].BranchID = &b.ID
	return c, fake, b
}

func TestBranchSecondWriterConflictHTTP(t *testing.T) {
	c, fake, b := branchContentRig(t)
	path := "/admin/entities/" + fid(14).String()
	form := func(name, token string) url.Values {
		return url.Values{"name": {name}, "slug": {"about"}, "status": {"published"}, branchItemField: {token}}
	}
	rec := c.do(http.MethodPost, path, "owner-token", form("About, by Olga", ""), nil)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("first save = %d, want 303: %s", rec.Code, rec.Body.String())
	}
	if rec = c.do(http.MethodPost, path, "owner-token", form("About, by Olga again", "1"), nil); rec.Code != http.StatusSeeOther {
		t.Fatalf("second save = %d, want 303: %s", rec.Code, rec.Body.String())
	}
	if len(fake.items[b.ID]) != 1 || fake.items[b.ID][0].Rev != 2 {
		t.Fatalf("branch items = %+v, want one item at revision 2", fake.items[b.ID])
	}
	// The editor opened the page at revision 1.
	rec = c.do(http.MethodPost, path, "editor-token", form("About, by Ed", "1"), nil)
	body := rec.Body.String()
	if rec.Code != http.StatusConflict || !strings.Contains(body, "Owner Olga saved this on the branch at") {
		t.Fatalf("stale save = %d, want 409 naming the first writer: %s", rec.Code, body)
	}
	if got := fake.items[b.ID][0].Rev; got != 2 {
		t.Errorf("the stale save changed the item (rev %d)", got)
	}
	if c.ents.ents[fid(14)].Name != "About us" {
		t.Error("the live entry changed")
	}
	// A fetch request gets the same answer as JSON.
	rec = c.do(http.MethodPost, path, "editor-token", form("About, by Ed", "1"), map[string]string{"X-Hm-Fetch": "1"})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"code":"conflict"`) {
		t.Errorf("fetch stale save = %d %s", rec.Code, rec.Body.String())
	}
}

func TestBranchSaveButtonLabel(t *testing.T) {
	c, _, _ := branchContentRig(t)
	body := c.do(http.MethodGet, "/admin/entities/"+fid(14).String(), "owner-token", nil, nil).Body.String()
	if !strings.Contains(body, "Save to branch") {
		t.Error("the editor on a branch lacks the Save to branch button")
	}
	live := newContentRig(t)
	if body := live.do(http.MethodGet, "/admin/entities/"+fid(14).String(), "owner-token", nil, nil).Body.String(); strings.Contains(body, "Save to branch") {
		t.Error("the editor off a branch shows Save to branch")
	}
}

func TestBranchScheduleHidden(t *testing.T) {
	c, _, _ := branchContentRig(t)
	path := "/admin/entities/" + fid(12).String()
	if body := c.do(http.MethodGet, path, "owner-token", nil, nil).Body.String(); strings.Contains(body, `name="schedule"`) {
		t.Error("the schedule field shows on a branch")
	}
	live := newContentRig(t)
	if body := live.do(http.MethodGet, path, "owner-token", nil, nil).Body.String(); !strings.Contains(body, `name="schedule"`) {
		t.Error("the schedule field is missing off a branch")
	}
}

func TestBranchAnswerClosedAndRemoved(t *testing.T) {
	g, _, _ := branchRig(t)
	r := httptest.NewRequest(http.MethodPost, "/admin/entities", nil)
	for _, err := range []error{changeset.ErrBranchClosed, branch.ErrNotOpen, fmt.Errorf("stage: %w", changeset.ErrBranchClosed)} {
		_, msg, ok := g.a.branchAnswer(r, err)
		if !ok || !strings.Contains(msg, "merged or discarded") {
			t.Errorf("branchAnswer(%v) = %q, %v; want the closed branch text", err, msg, ok)
		}
	}
	_, msg, ok := g.a.branchAnswer(r, &changeset.BranchStaleError{})
	if !ok || !strings.Contains(msg, "removed from the branch") || strings.Contains(msg, "0001") {
		t.Errorf("stale item without a time = %q, want the removed text without a date", msg)
	}
	var w = httptest.NewRecorder()
	if !g.a.branchRefused(w, r, changeset.ErrBranchClosed) || w.Code != http.StatusConflict {
		t.Errorf("closed branch = %d, want 409", w.Code)
	}
}
