package admin

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin/a11y"
	"hatamoto.dev/core/internal/branch"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/user"
)

func TestBranchSwitchSetsSessionBranch(t *testing.T) {
	fake, _ := newFakeBranches("Existing")
	g := newRig(t, func(d *Deps) { d.Branches = fake })
	sess := g.sessions.byToken["editor-token"].ID

	rec := g.do(http.MethodPost, "/admin/branches", "editor-token", url.Values{"name": {"Spring sale"}, "next": {"/admin/entities"}}, nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/entities" {
		t.Fatalf("create = %d to %q, want 303 to /admin/entities", rec.Code, rec.Header().Get("Location"))
	}
	if len(fake.creates) != 1 || fake.creates[0] != "Spring sale" {
		t.Fatalf("creates = %v", fake.creates)
	}
	if len(fake.sets) != 1 || fake.sets[0].Session != sess || fake.sets[0].Branch == nil || fake.branches[*fake.sets[0].Branch].Name != "Spring sale" {
		t.Fatalf("create did not move the session to the new branch: %+v", fake.sets)
	}

	var existing uuid.UUID
	for id, b := range fake.branches {
		if b.Name == "Existing" {
			existing = id
		}
	}
	rec = g.do(http.MethodPost, "/admin/branches/switch", "editor-token", url.Values{"branch": {existing.String()}, "next": {"/admin/media"}}, nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/media" {
		t.Fatalf("switch = %d to %q", rec.Code, rec.Header().Get("Location"))
	}
	if last := fake.sets[len(fake.sets)-1]; last.Branch == nil || *last.Branch != existing {
		t.Errorf("switch stored %+v, want branch %s", last, existing)
	}

	rec = g.do(http.MethodPost, "/admin/branches/switch", "editor-token", url.Values{"branch": {"live"}, "next": {"https://evil.example/x"}}, nil)
	if rec.Code != http.StatusSeeOther || strings.Contains(rec.Header().Get("Location"), "evil") {
		t.Fatalf("live switch = %d to %q, want a same-admin redirect", rec.Code, rec.Header().Get("Location"))
	}
	if last := fake.sets[len(fake.sets)-1]; last.Branch != nil || last.Session != sess {
		t.Errorf("live switch stored %+v, want nil", last)
	}

	fake.branches[existing].Status = branch.StatusMerged
	n := len(fake.sets)
	g.do(http.MethodPost, "/admin/branches/switch", "editor-token", url.Values{"branch": {existing.String()}}, nil)
	if len(fake.sets) != n {
		t.Errorf("a merged branch was switched to")
	}
}

func TestBranchPermission(t *testing.T) {
	fake, _ := newFakeBranches("Existing")
	author := &user.User{ID: uuid.New(), Email: "au@example.com", Role: user.RoleAuthor}
	reader := &user.User{ID: uuid.New(), Email: "ro@example.com", Role: user.RoleReadOnly}
	g := newRig(t, func(d *Deps) {
		d.Branches = fake
		d.Users.(fakeUsers)[author.ID] = author
		d.Users.(fakeUsers)[reader.ID] = reader
	})
	for name, token := range map[string]string{"author": g.freshToken(author.ID), "read-only": g.freshToken(reader.ID)} {
		if rec := g.do(http.MethodGet, "/admin/branches", token, nil, nil); rec.Code != http.StatusForbidden {
			t.Errorf("%s GET /branches = %d, want 403", name, rec.Code)
		}
		if rec := g.do(http.MethodPost, "/admin/branches", token, url.Values{"name": {"x"}}, nil); rec.Code != http.StatusForbidden {
			t.Errorf("%s POST /branches = %d, want 403", name, rec.Code)
		}
		if rec := g.do(http.MethodPost, "/admin/branches/switch", token, url.Values{"branch": {"live"}}, nil); rec.Code != http.StatusForbidden {
			t.Errorf("%s POST /branches/switch = %d, want 403", name, rec.Code)
		}
	}
	if len(fake.creates) != 0 || len(fake.sets) != 0 {
		t.Errorf("a refused user wrote: creates %v sets %v", fake.creates, fake.sets)
	}
	for _, token := range []string{"editor-token", "owner-token"} {
		if rec := g.do(http.MethodGet, "/admin/branches", token, nil, nil); rec.Code != http.StatusOK {
			t.Errorf("GET /branches = %d, want 200", rec.Code)
		}
		if rec := g.do(http.MethodPost, "/admin/branches", token, url.Values{"name": {"By " + token}}, nil); rec.Code != http.StatusSeeOther {
			t.Errorf("POST /branches = %d, want 303", rec.Code)
		}
	}
}

func TestBranchCreateCap(t *testing.T) {
	fake, _ := newFakeBranches("Existing")
	fake.createErr = fmt.Errorf("%w: at most %d open branches", branch.ErrCapReached, branch.MaxOpen)
	g := newRig(t, func(d *Deps) { d.Branches = fake })
	rec := g.do(http.MethodPost, "/admin/branches", "editor-token", url.Values{"name": {"One more"}}, nil)
	body := rec.Body.String()
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(body, "You have 20 open branches, the most a site can have.") {
		t.Fatalf("cap = %d, body lacks the message", rec.Code)
	}
	if len(fake.sets) != 0 {
		t.Errorf("the session moved after a refused create")
	}
}

func TestBranchPagesGolden(t *testing.T) {
	fake, b := newFakeBranches("Spring sale")
	b.ID = uuid.MustParse("00000000-0000-4000-8000-0000000000b1")
	b.OwnerName = "Owner Olga"
	b.Changes = 2
	b.CreatedAt = time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	// A second branch waits for review; it shows in the list.
	rv := &branch.Branch{ID: uuid.MustParse("00000000-0000-4000-8000-0000000000b2"), Name: "Autumn menu", OwnerName: "Editor Ed", Status: branch.StatusInReview, ChangesetID: 2, Changes: 1,
		CreatedAt: time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)}
	fake.branches = map[uuid.UUID]*branch.Branch{b.ID: b, rv.ID: rv}
	owner := uuid.MustParse("00000000-0000-4000-8000-0000000000a1")
	fake.items[b.ID] = []changeset.BranchItem{
		{ID: 1, Kind: changeset.KindEntity, Op: changeset.OpUpsert, TargetID: "00000000-0000-4000-8000-0000000000e1", Payload: []byte(`{"name":"About us"}`), Rev: 2, SavedBy: &owner, SavedAt: time.Date(2026, 12, 30, 11, 30, 0, 0, time.UTC)},
		{ID: 2, Kind: changeset.KindEntity, Op: changeset.OpUpsert, SourceKey: "branch:00000000-0000-4000-8000-0000000000e2", Payload: []byte(`{"name":"Spring landing"}`), Rev: 1, SavedAt: time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)},
	}
	g := newRig(t, func(d *Deps) { d.Branches = fake })
	// A second rig has preview sites on and the editor owns the branch, so its Branch page offers Share preview link.
	shared := newRig(t, func(d *Deps) { d.Branches = fake; d.PreviewSites = &fakeSites{} })
	b.OwnerID = shared.sessions.byToken["editor-token"].UserID

	for _, c := range []struct{ path, golden string }{{"/admin/branches", "pages/branches.html"}, {"/admin/branches/" + b.ID.String(), "pages/branch.html"}} {
		rig, token := g, "editor-token"
		if c.golden == "pages/branch.html" {
			rig, token = shared, "owner-token"
		}
		rec := rig.do(http.MethodGet, c.path, token, nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d", c.path, rec.Code)
		}
		body := rec.Body.String()
		if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
			t.Errorf("%s a11y: %v", c.path, issues)
		}
		compareGolden(t, c.golden, normalizePage(body))
	}
	// One live-changed conflict on the first item turns the page's merge reason, its chip and its item card.
	based := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	fake.items[b.ID][0].BasedAt = &based
	fake.conflicts[b.ID] = []changeset.BranchConflict{{ItemID: 1, Kind: changeset.KindEntity, Key: "00000000-0000-4000-8000-0000000000e1", Reasons: []changeset.ConflictReason{changeset.ConflictLiveChanged}, LiveToken: "v5"}}
	rec := shared.do(http.MethodGet, "/admin/branches/"+b.ID.String(), "owner-token", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET conflicts page = %d", rec.Code)
	}
	if issues := a11y.Check(rec.Body.String(), a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("conflicts page a11y: %v", issues)
	}
	compareGolden(t, "pages/branch-conflicts.html", normalizePage(rec.Body.String()))
	fake.conflicts[b.ID] = nil

	// A merged, a discarded and an in-review branch: read-only pages with their notes and the buttons that remain.
	shared.a.clock = func() time.Time { return time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC) }
	merged := time.Date(2026, 12, 30, 15, 0, 0, 0, time.UTC)
	mergedBy := uuid.MustParse("00000000-0000-4000-8000-0000000000a2")
	reviewBy := uuid.MustParse("00000000-0000-4000-8000-0000000000a3")
	for _, c := range []struct {
		golden string
		set    func()
	}{
		{"pages/branch-merged.html", func() {
			b.Status, b.MergedAt, b.MergedBy, b.MergedByName = branch.StatusMerged, &merged, &mergedBy, "Owner Olga"
		}},
		{"pages/branch-discarded.html", func() {
			b.Status, b.MergedAt, b.MergedBy, b.MergedByName = branch.StatusDiscarded, nil, nil, ""
		}},
		{"pages/branch-in-review.html", func() {
			b.Status = branch.StatusInReview
			fake.reviewState = changeset.BranchReviewRow{Requester: reviewBy.String(), Stages: []changeset.StageSpec{{Name: "Review", Group: "reviewers"}, {Name: "Sign-off", Group: "reviewers"}}}
		}},
	} {
		c.set()
		rec := shared.do(http.MethodGet, "/admin/branches/"+b.ID.String(), "owner-token", nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d", c.golden, rec.Code)
		}
		if issues := a11y.Check(rec.Body.String(), a11y.Options{Page: true}); len(issues) > 0 {
			t.Errorf("%s a11y: %v", c.golden, issues)
		}
		compareGolden(t, c.golden, normalizePage(rec.Body.String()))
	}
	if rec := g.do(http.MethodGet, "/admin/branches/"+uuid.NewString(), "editor-token", nil, nil); rec.Code != http.StatusNotFound {
		t.Errorf("unknown branch = %d, want 404", rec.Code)
	}
	if rec := newRig(t).do(http.MethodGet, "/admin/branches", "owner-token", nil, nil); rec.Code != http.StatusNotFound {
		t.Errorf("branches off = %d, want 404", rec.Code)
	}
}

func TestBranchSwitchClearsBranchView(t *testing.T) {
	fake, _ := newFakeBranches("Existing")
	g := newRig(t, func(d *Deps) { d.Branches = fake })
	var existing uuid.UUID
	for id := range fake.branches {
		existing = id
	}
	for _, want := range []string{"live", existing.String()} {
		rec := g.do(http.MethodPost, "/admin/branches/switch", "editor-token", url.Values{"branch": {want}}, nil)
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("switch to %s = %d", want, rec.Code)
		}
		var found bool
		for _, c := range rec.Result().Cookies() {
			if c.Name == "hm_branch" {
				found = c.MaxAge < 0 && c.Value == "" && c.Path == "/"
			}
		}
		if !found {
			t.Errorf("switch to %s did not expire hm_branch: %v", want, rec.Result().Cookies())
		}
	}
}

// The branch view cookie is cleared with the same Secure rule as the other admin cookies.
func TestBranchSwitchClearsViewCookieSecure(t *testing.T) {
	fake, _ := newFakeBranches("Existing")
	g := newRig(t, func(d *Deps) { d.Branches = fake })
	g.a.deps.CookieSecure = true
	rec := g.do(http.MethodPost, "/admin/branches/switch", "editor-token", url.Values{"branch": {"live"}}, nil)
	for _, c := range rec.Result().Cookies() {
		if c.Name == branchViewCookie {
			if !c.Secure {
				t.Errorf("cleared %s cookie is not Secure", c.Name)
			}
			return
		}
	}
	t.Fatal("no branch view cookie cleared")
}

func TestBranchChangesGroupedByKind(t *testing.T) {
	c, fake, b, _, _ := branchGrowthRig(t)
	fake.items[b.ID] = pageItems(t)
	body := c.do(http.MethodGet, "/admin/branches/"+b.ID.String(), "owner-token", nil, nil).Body.String()
	prev := -1
	for _, h := range []string{"Pages (2)", "Menus (1)", "Terms (0)", "Redirects (1)", "Media (0)", "Theme settings (1)", "Site settings (1)"} {
		at := strings.Index(body, h)
		if at <= prev {
			t.Fatalf("heading %q at %d, after %d: groups are missing or out of order", h, at, prev)
		}
		prev = at
	}
	// Each page item shows a Live and a Branch column.
	if n := strings.Count(body, `>Live</th><th scope="col">Branch</th>`); n < 3 {
		t.Errorf("%d Live | Branch tables, want one per entity, redirect and settings item", n)
	}
	has(t, body, `href="/admin/settings/general/identity"`, `href="/admin/theme/themes/sunrise/settings"`)
}

func TestBranchMergeDisabledWithReason(t *testing.T) {
	c, fake, b, _, _ := branchGrowthRig(t)
	fake.items[b.ID] = pageItems(t)
	page := func() string {
		return c.do(http.MethodGet, "/admin/branches/"+b.ID.String(), "owner-token", nil, nil).Body.String()
	}
	body := page()
	has(t, body, `data-hm-open="branch-merge"`, `action="/admin/branches/`+b.ID.String()+`/merge"`)
	if strings.Contains(body, "Merging comes in the next release") || strings.Contains(body, `aria-describedby="branch-merge-reason"`) {
		t.Error("an owner with no conflicts sees a disabled Merge button")
	}
	fake.conflicts[b.ID] = []changeset.BranchConflict{{ItemID: 1, Kind: changeset.KindEntity, Key: fid(12).String(), Reasons: []changeset.ConflictReason{changeset.ConflictLiveChanged}}}
	has(t, page(), `aria-describedby="branch-merge-reason"`, `disabled="disabled"`, `Resolve 1 conflict first`, `Keep branch`, `Take live`)
}

// listWithConflicts is a fake with branches A (1 conflict), B (none) and C (merged, with a conflict set that must never be read).
func listWithConflicts() (fake *fakeBranches, a, b, c *branch.Branch) {
	fake, a = newFakeBranches("Alpha")
	b = &branch.Branch{ID: uuid.New(), Name: "Bravo", Status: branch.StatusOpen, ChangesetID: 2}
	c = &branch.Branch{ID: uuid.New(), Name: "Charlie", Status: branch.StatusMerged, ChangesetID: 3}
	fake.branches[b.ID], fake.branches[c.ID] = b, c
	one := []changeset.BranchConflict{{ItemID: 1, Kind: changeset.KindEntity, Reasons: []changeset.ConflictReason{changeset.ConflictLiveChanged}}}
	fake.conflicts[a.ID], fake.conflicts[c.ID] = one, one
	return fake, a, b, c
}

func TestBranchListConflictCount(t *testing.T) {
	fake, a, b, c := listWithConflicts()
	g := newRig(t, func(d *Deps) { d.Branches = fake })
	list, _ := fake.List(context.Background(), true)
	got := g.a.branchConflictCounts(context.Background(), list)
	if got[a.ID] != "1" || got[b.ID] != "0" {
		t.Errorf("counts = %v, want Alpha 1 and Bravo 0", got)
	}
	if _, ok := got[c.ID]; ok {
		t.Error("a merged branch has a count")
	}
	for _, id := range fake.conflictCalls {
		if id == c.ID {
			t.Error("Conflicts was called for a merged branch")
		}
	}
	body := g.do(http.MethodGet, "/admin/branches?closed=1", "editor-token", nil, nil).Body.String()
	has(t, body, `<a href="/admin/branches/`+a.ID.String()+`">1</a>`, ">Conflicts<")
}

func TestBranchListConflictBudget(t *testing.T) {
	fake, a, _, _ := listWithConflicts()
	fake.conflictDelay = 2 * time.Second
	g := newRig(t, func(d *Deps) { d.Branches = fake })
	start := time.Now()
	rec := g.do(http.MethodGet, "/admin/branches", "editor-token", nil, nil)
	if took := time.Since(start); took > 1500*time.Millisecond {
		t.Errorf("the list took %v, want it to stop waiting after the 500 ms budget", took)
	}
	has(t, rec.Body.String(), `<a href="/admin/branches/`+a.ID.String()+`">?</a>`)
}

func TestBranchInReviewPageShowsDiffsWithoutConflictActions(t *testing.T) {
	c, fake, b, _, _ := branchGrowthRig(t)
	fake.items[b.ID] = pageItems(t)
	fake.branches[b.ID].Status = branch.StatusInReview
	c.sessions.byToken["owner-token"].BranchID = nil
	fake.conflicts[b.ID] = []changeset.BranchConflict{{ItemID: 1, Kind: changeset.KindEntity, Key: fid(12).String(), Reasons: []changeset.ConflictReason{changeset.ConflictLiveChanged}}}
	body := c.do(http.MethodGet, "/admin/branches/"+b.ID.String(), "owner-token", nil, nil).Body.String()
	has(t, body, `>Live</th><th scope="col">Branch</th>`, "In review", "Resolve 1 conflict first")
	if strings.Contains(body, ">Keep branch<") || strings.Contains(body, ">Take live<") {
		t.Error("an in-review branch offers Keep branch or Take live")
	}
}
