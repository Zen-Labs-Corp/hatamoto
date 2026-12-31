package admin

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/overview"
	"hatamoto.dev/core/internal/redirect"
)

// fakeOverviewMarks is an in-memory OverviewMarks.
type fakeOverviewMarks struct {
	mu        sync.Mutex
	marks     map[uuid.UUID]map[string]overview.Mark
	readErr   error
	deleteErr error
	puts      int
}

var _ OverviewMarks = (*fakeOverviewMarks)(nil)

func newFakeOverviewMarks() *fakeOverviewMarks {
	return &fakeOverviewMarks{marks: map[uuid.UUID]map[string]overview.Mark{}}
}

func (f *fakeOverviewMarks) Marks(ctx context.Context, id uuid.UUID) (map[string]overview.Mark, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.readErr != nil {
		return nil, f.readErr
	}
	out := map[string]overview.Mark{}
	for k, m := range f.marks[id] {
		out[k] = m
	}
	return out, nil
}

func (f *fakeOverviewMarks) Put(_ context.Context, m overview.Mark) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.marks[m.UserID] == nil {
		f.marks[m.UserID] = map[string]overview.Mark{}
	}
	f.marks[m.UserID][m.Key] = m
	f.puts++
	return nil
}

func (f *fakeOverviewMarks) Delete(_ context.Context, id uuid.UUID, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.marks[id], key)
	return nil
}

func (f *fakeOverviewMarks) DeleteKeys(_ context.Context, id uuid.UUID, keys []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.deleteErr != nil {
		return f.deleteErr
	}
	for _, k := range keys {
		delete(f.marks[id], k)
	}
	return nil
}

// gardenAs is ctx and viewer of one of the rig's users.
func gardenAs(g *rig, role string) (context.Context, viewer, *CurrentUser) {
	u := &CurrentUser{ID: g.owner.ID.String(), Name: "Owner Olga", Email: g.owner.Email, Role: role}
	if role != "owner" {
		u = &CurrentUser{ID: g.editor.ID.String(), Email: g.editor.Email, Role: role}
	}
	ctx := context.WithValue(context.Background(), userKey, u)
	return ctx, newViewer(ctx, g.a.logger(), u), u
}

func gardenAll(g *gardenView) []gardenItem { return append(slices.Clone(g.Decide), g.Minute...) }

func TestGardenSourceFailuresAreIndependent(t *testing.T) {
	t.Parallel()

	c := newContentRig(t)
	ff := newFakeForms()
	ff.addSub(ff.addForm("Contact", contactFields...), form.SubmissionStatusNew, time.Now().Add(-time.Hour), map[string]any{"name": "Ada"})
	fr := newFakeRedirects()
	fr.log[fid(1)] = &redirect.NotFoundEntry{ID: fid(1), Path: "/old", HitCount: 100, LastSeenAt: time.Now()}
	g := newRig(t, func(d *Deps) {
		d.Content = ContentDeps{Entities: c.ents, Terms: c.terms, Media: c.media, Authors: c.authors}
		d.Growth.Forms, d.Growth.Redirects = formsListDown{ff}, fr
	})
	ctx, v, u := gardenAs(g, "owner")
	got := gardenKeys(gardenAll(g.a.buildGarden(ctx, adminEnglish(), v, u, "inbox")))
	if slices.Contains(got, "forms:new") {
		t.Errorf("the failing forms source still produced an item: %v", got)
	}
	for _, want := range []string{"missing:pages", "content:drafts"} {
		if !slices.Contains(got, want) {
			t.Errorf("a healthy source lost its item %q: %v", want, got)
		}
	}
}

func TestGardenEditorGating(t *testing.T) {
	t.Parallel()

	g := newDashRig(t)
	ctx, v, u := gardenAs(g.rig, "editor")
	view := g.a.buildGarden(ctx, adminEnglish(), v, u, "health")
	for _, k := range gardenKeys(gardenAll(view)) {
		if strings.HasPrefix(k, "health:") || strings.HasPrefix(k, "missing:") || strings.HasPrefix(k, "csp:") {
			t.Errorf("an editor got the owner-only item %q", k)
		}
	}
	if n := g.redirectReads.Load(); n != 0 {
		t.Errorf("the 404 log was read %d times for an editor", n)
	}
	if view.Health != nil || view.Tabs != nil || view.View != "inbox" {
		t.Errorf("an editor has no Health tab: health=%v tabs=%v view=%q", view.Health, view.Tabs, view.View)
	}
	if !slices.Contains(gardenKeys(gardenAll(view)), "forms:new") {
		t.Error("an editor reads submissions and should see the new one")
	}
}

func TestGardenUsesMarks(t *testing.T) {
	t.Parallel()

	g := newDashRig(t)
	marks := newFakeOverviewMarks()
	g.a.deps.Overview = marks
	ctx, v, u := gardenAs(g.rig, "owner")
	find := func(view *gardenView, key string) *gardenItem {
		for _, it := range gardenAll(view) {
			if it.Key == key {
				return &it
			}
		}
		return nil
	}
	it := find(g.a.buildGarden(ctx, adminEnglish(), v, u, "inbox"), "forms:new")
	if it == nil || it.Done {
		t.Fatalf("forms:new should start open: %+v", it)
	}
	marks.marks[g.owner.ID] = map[string]overview.Mark{"forms:new": {UserID: g.owner.ID, Key: "forms:new", Fingerprint: it.Fingerprint, State: overview.StateDone, At: time.Now().UTC()}}
	view := g.a.buildGarden(ctx, adminEnglish(), v, u, "inbox")
	if got := find(view, "forms:new"); got == nil || !got.Done {
		t.Errorf("a tick of today should draw a flower: %+v", got)
	}
	if view.Tended != 1 || view.Open != view.Total-1 {
		t.Errorf("counts: tended %d open %d total %d", view.Tended, view.Open, view.Total)
	}
	// Another fingerprint (the facts changed) reopens it.
	marks.marks[g.owner.ID]["forms:new"] = overview.Mark{Fingerprint: "old", State: overview.StateDone, At: time.Now().UTC()}
	if got := find(g.a.buildGarden(ctx, adminEnglish(), v, u, "inbox"), "forms:new"); got == nil || got.Done {
		t.Errorf("changed facts should reopen the item: %+v", got)
	}
	// An unreadable table renders the page without marks.
	marks.readErr = errors.New("db down")
	if got := find(g.a.buildGarden(ctx, adminEnglish(), v, u, "inbox"), "forms:new"); got == nil || got.Done {
		t.Errorf("a failing marks read should leave the item open: %+v", got)
	}
}

func TestGardenWithoutStore(t *testing.T) {
	t.Parallel()

	g := newDashRig(t)
	ctx, v, u := gardenAs(g.rig, "owner")
	view := g.a.buildGarden(ctx, adminEnglish(), v, u, "inbox")
	if view.Total == 0 || view.Tended != 0 {
		t.Errorf("without a store items are open: total %d tended %d", view.Total, view.Tended)
	}
	if !strings.HasPrefix(view.Greeting, "Good ") || !strings.HasSuffix(view.Greeting, ", Owner") {
		t.Errorf("greeting %q", view.Greeting)
	}
}

func TestGardenDraftsUseTheStaleCutoff(t *testing.T) {
	t.Parallel()

	c := newContentRig(t)
	c.ents.addEntity(70, c.service, "Fresh draft", "fresh", entity.StatusDraft, `{}`, time.Now().Add(-13*24*time.Hour))
	g := newRig(t, func(d *Deps) {
		d.Content = ContentDeps{Entities: c.ents, Terms: c.terms, Media: c.media, Authors: c.authors}
	})
	out, err := g.a.gardenDrafts(context.Background())
	if err != nil || len(out.Items) != 1 {
		t.Fatalf("items %v err %v", out.Items, err)
	}
	if !strings.HasPrefix(out.Items[0].Title, "1 draft ") {
		t.Errorf("only the fixture's old draft is stale, the 13-day one is not: %q", out.Items[0].Title)
	}
}

// A snooze ends when the check recovers: the same failure later is a new
// event and must show again.
func TestGardenSnoozeLapsesWhenTheCheckRecovers(t *testing.T) {
	t.Parallel()

	g, marks := markRig(t)
	ctx, v, u := gardenAs(g.rig, "owner")
	has := func() bool {
		return slices.Contains(gardenKeys(gardenAll(g.a.buildGarden(ctx, adminEnglish(), v, u, "inbox"))), updateCheckKey)
	}
	if code := postMark(g, "owner-token", updateCheckKey, "snooze"); code != 303 {
		t.Fatalf("snooze: %d", code)
	}
	if has() {
		t.Fatal("a snoozed item must be hidden")
	}
	g.updates.state = UpdatesState{Running: "1.4.2", History: []UpdatesHistoryRow{{When: t0, To: "1.4.2", Phase: "success"}}}
	if has() {
		t.Fatal("the check recovered, the item is gone")
	}
	if _, ok := marks.marks[g.owner.ID][updateCheckKey]; ok {
		t.Error("the mark outlived the item it snoozed")
	}
	g.updates.state = UpdatesState{Running: "1.4.2", Mode: "off"}
	if !has() {
		t.Error("the same failure after a recovery stayed hidden")
	}
}

// A live dismissal and a turn-off outlive their item, so they can be restored
// from the profile page. A plain tick on a gone item is the control: it lapses.
func TestGardenLapseKeepsDismissedAndOff(t *testing.T) {
	t.Parallel()

	g, marks := markRig(t)
	g.updates.state = UpdatesState{Running: "1.4.2", History: []UpdatesHistoryRow{{When: t0, To: "1.4.2", Phase: "success"}}}
	now := analyticsNow()
	marks.marks[g.owner.ID] = map[string]overview.Mark{
		updateCheckKey:  {Key: updateCheckKey, Fingerprint: "x", State: overview.StateDismissed, At: now, Until: now.Add(time.Hour), Title: "Update check"},
		"forms:other":   {Key: "forms:other", Fingerprint: "x", State: overview.StateOff, At: now, Title: "Comments"},
		"forms:control": {Key: "forms:control", Fingerprint: "x", State: overview.StateDone, At: now},
	}
	ctx, v, u := gardenAs(g.rig, "owner")
	view := g.a.buildGarden(ctx, adminEnglish(), v, u, "inbox")
	if slices.Contains(gardenKeys(gardenAll(view)), updateCheckKey) {
		t.Fatal("the check recovered, the item should be gone")
	}
	got := marks.marks[g.owner.ID]
	for _, k := range []string{updateCheckKey, "forms:other"} {
		if _, ok := got[k]; !ok {
			t.Errorf("the mark on gone item %s was deleted", k)
		}
	}
	if _, ok := got["forms:control"]; ok {
		t.Error("a plain tick on a gone item should lapse (control)")
	}
}

func TestGardenLapseDropsExpiredDismissed(t *testing.T) {
	t.Parallel()

	g, marks := markRig(t)
	now := analyticsNow()
	past := now.Add(-time.Minute)
	marks.marks[g.owner.ID] = map[string]overview.Mark{
		updateCheckKey: {Key: updateCheckKey, Fingerprint: "x", State: overview.StateDismissed, At: now.Add(-91 * 24 * time.Hour), Until: past, Title: "Update check"}, // item present
		"forms:old":    {Key: "forms:old", Fingerprint: "x", State: overview.StateDismissed, At: now.Add(-91 * 24 * time.Hour), Until: past},                           // item gone
		"forms:keep":   {Key: "forms:keep", Fingerprint: "x", State: overview.StateDismissed, At: now, Until: now.Add(time.Hour)},                                      // live, item gone
	}
	ctx, v, u := gardenAs(g.rig, "owner")
	view := g.a.buildGarden(ctx, adminEnglish(), v, u, "inbox")
	got := marks.marks[g.owner.ID]
	for _, k := range []string{updateCheckKey, "forms:old"} {
		if _, ok := got[k]; ok {
			t.Errorf("the expired dismissal on %s was kept", k)
		}
	}
	if _, ok := got["forms:keep"]; !ok {
		t.Error("a live dismissal was deleted")
	}
	if !slices.Contains(gardenKeys(gardenAll(view)), updateCheckKey) {
		t.Error("an expired dismissal should show the item again")
	}
}

// gardenPlants counts the plants drawn across every bed.
func gardenPlants(g *gardenView) int {
	n := 0
	if g.Garden != nil {
		for _, r := range g.Garden.Rows {
			n += len(r.Plants)
		}
	}
	return n
}

// A hidden item leaves the Inbox counts and the buds, not the Health tab.
func TestGardenHiddenItemsLeaveCountsNotHealth(t *testing.T) {
	t.Parallel()

	g, marks := markRig(t)
	ctx, v, u := gardenAs(g.rig, "owner")
	base := g.a.buildGarden(ctx, adminEnglish(), v, u, "inbox")
	if base.Health == nil || base.HealthBad == 0 {
		t.Fatalf("baseline: health %v bad %d", base.Health, base.HealthBad)
	}
	now := analyticsNow()
	marks.marks[g.owner.ID] = map[string]overview.Mark{
		updateCheckKey: {Key: updateCheckKey, Fingerprint: "stale", State: overview.StateDismissed, At: now, Until: now.Add(time.Hour), Title: "Update check"},
	}
	view := g.a.buildGarden(ctx, adminEnglish(), v, u, "inbox")
	if view.Open != base.Open-1 || view.Total != base.Total-1 || gardenPlants(view) != gardenPlants(base)-1 {
		t.Errorf("open %d/%d total %d/%d plants %d/%d: want each one fewer", view.Open, base.Open, view.Total, base.Total, gardenPlants(view), gardenPlants(base))
	}
	if c := view.Tabs[0]["Count"]; c != view.Open {
		t.Errorf("Inbox tab count %v, want %d", c, view.Open)
	}
	if view.HealthBad != base.HealthBad {
		t.Errorf("HealthBad %d, want %d", view.HealthBad, base.HealthBad)
	}
	listed := false
	for _, grp := range view.Health.Groups {
		for _, c := range grp.Items {
			listed = listed || c.Label == "Update check"
		}
	}
	if !listed {
		t.Error("the Health tab lost the Update check")
	}
}

func TestGardenMenuIDsAreUnique(t *testing.T) {
	t.Parallel()

	g, _ := markRig(t)
	ctx, v, u := gardenAs(g.rig, "owner")
	seen := map[string]bool{}
	items := gardenAll(g.a.buildGarden(ctx, adminEnglish(), v, u, "inbox"))
	if len(items) < 2 {
		t.Fatalf("want several items, got %d", len(items))
	}
	for _, it := range items {
		if !strings.HasPrefix(it.MenuID, "garden-menu-") || seen[it.MenuID] {
			t.Errorf("menu id %q of %s is empty or repeated", it.MenuID, it.Key)
		}
		seen[it.MenuID] = true
	}
}

// formsListDown fails the list of forms, the first read of the submissions source.
type formsListDown struct{ *fakeForms }

func (formsListDown) ListForms(context.Context, string) ([]*form.Form, error) {
	return nil, errors.New("db down")
}

// A source that failed proves nothing, so it keeps its marks; a failing
// delete does not break the page.
func TestGardenFailedSourceKeepsItsMarks(t *testing.T) {
	t.Parallel()

	ff := newFakeForms()
	g := newRig(t, func(d *Deps) { d.Growth.Forms = formsListDown{ff} })
	marks := newFakeOverviewMarks()
	g.a.deps.Overview = marks
	marks.marks[g.owner.ID] = map[string]overview.Mark{
		"forms:new":           {Key: "forms:new", Fingerprint: "x", State: overview.StateDone, At: time.Now()},
		"launch:contact-form": {Key: "launch:contact-form", Fingerprint: "todo", State: overview.StateDone, At: time.Now()},
	}
	ctx, v, u := gardenAs(g, "owner")
	g.a.buildGarden(ctx, adminEnglish(), v, u, "inbox")
	for _, k := range []string{"forms:new", "launch:contact-form"} {
		if _, ok := marks.marks[g.owner.ID][k]; !ok {
			t.Errorf("a failed read deleted the mark %s", k)
		}
	}
	marks.deleteErr = errors.New("db down")
	g.a.buildGarden(ctx, adminEnglish(), v, u, "inbox") // must not panic or fail
}

// blockingRedirects never answers the 404 log until its context ends.
type blockingRedirects struct{ *fakeRedirects }

func (blockingRedirects) ListRecent404Entries(ctx context.Context, _ time.Time, _ int) ([]*redirect.NotFoundEntry, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

// A source that runs past the page deadline must not take the viewer's marks
// with it: the snoozed item stays hidden.
func TestGardenMarksSurviveASlowSource(t *testing.T) {
	t.Parallel()

	g, marks := markRig(t)
	ctx, v, u := gardenAs(g.rig, "owner")
	if code := postMark(g, "owner-token", updateCheckKey, "snooze"); code != 303 {
		t.Fatalf("snooze: %d", code)
	}
	if len(marks.marks[g.owner.ID]) != 1 {
		t.Fatalf("marks %v", marks.marks)
	}
	g.a.deps.Growth.Redirects = blockingRedirects{newFakeRedirects()}
	slow, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	view := g.a.buildGarden(slow, adminEnglish(), v, u, "inbox")
	if slices.Contains(gardenKeys(gardenAll(view)), updateCheckKey) {
		t.Error("the snoozed item came back because a source was slow")
	}
}

// When no health check could run, the Health tab says so instead of claiming
// that every check passes.
func TestGardenHealthTabWhenTheChecksCannotRun(t *testing.T) {
	t.Parallel()

	g := newRig(t, func(d *Deps) { d.Growth.Forms = formsListDown{newFakeForms()} })
	body := g.do("GET", "/admin?view=health", "owner-token", nil, nil).Body.String()
	for _, want := range []string{"Site health could not be checked", "Couldn&#39;t run the health checks."} {
		if !strings.Contains(body, want) {
			t.Errorf("failed health tab lacks %q", want)
		}
	}
	if strings.Contains(body, "Every check passes") || strings.Contains(body, "0 of 0 checks pass") {
		t.Error("the failed health tab still claims a result")
	}
}

// A source that failed is said so on the page, and the page does not claim
// that nothing is pending.
func TestGardenSaysWhenASourceFailed(t *testing.T) {
	t.Parallel()

	g := newRig(t, func(d *Deps) { d.Growth.Forms = formsListDown{newFakeForms()} })
	ctx, v, u := gardenAs(g, "editor")
	view := g.a.buildGarden(ctx, adminEnglish(), v, u, "inbox")
	if !slices.Equal(view.Failed, []string{"submissions"}) || view.EmptyBody != "" {
		t.Errorf("failed %v, empty body %q", view.Failed, view.EmptyBody)
	}
	body := g.do("GET", "/admin", "editor-token", nil, nil).Body.String()
	for _, want := range []string{"Some items could not be loaded.", "Reload to try again."} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	for _, bad := range []string{"Nothing to tend", "Everything is tended", "checks pass"} {
		if strings.Contains(body, bad) {
			t.Errorf("page still claims %q although a source failed", bad)
		}
	}
	healthy := newRig(t, func(d *Deps) { d.Growth.Forms = newFakeForms() })
	if body := healthy.do("GET", "/admin", "editor-token", nil, nil).Body.String(); strings.Contains(body, "could not be loaded") {
		t.Error("the callout shows although every source ran")
	}
}

// The "+" on the missing pages count is only for a read that hid pages that
// would count: 60 rows of few hits behind 3 hot ones is an exact 3.
func TestGardenMissingPlusOnlyWhenPagesWereHidden(t *testing.T) {
	t.Parallel()

	log := func(hot, cold int) *fakeRedirects {
		fr := newFakeRedirects()
		for i := range hot + cold {
			hits := 5
			if i < hot {
				hits = 100 + i
			}
			fr.log[fid(i+1)] = &redirect.NotFoundEntry{ID: fid(i + 1), Path: fmt.Sprintf("/p%03d", i), HitCount: hits, LastSeenAt: time.Now()}
		}
		return fr
	}
	for _, tc := range []struct {
		name      string
		hot, cold int
		want      string
	}{
		{"hot pages fit the read", 3, 60, "3 missing pages have no redirect"},
		{"hot pages fill it and more follow", 55, 0, "50+ missing pages have no redirect"},
	} {
		g := newRig(t, func(d *Deps) { d.Growth.Redirects = log(tc.hot, tc.cold) })
		out, err := g.a.gardenMissing(context.Background())
		if err != nil || len(out.Items) != 1 {
			t.Fatalf("%s: items %v err %v", tc.name, out.Items, err)
		}
		if out.Items[0].Title != tc.want {
			t.Errorf("%s: title %q, want %q", tc.name, out.Items[0].Title, tc.want)
		}
	}
}

func TestGardenEmptyBodyKoan(t *testing.T) {
	t.Parallel()

	if len(gardenKoans) != 72 {
		t.Errorf("%d koans, want 72", len(gardenKoans))
	}
	seen := map[string]bool{}
	for _, id := range gardenKoans {
		k := adminEnglish().T(id)
		if strings.TrimSpace(k) == "" || seen[k] {
			t.Errorf("empty or repeated koan %q", k)
		}
		seen[k] = true
	}
	for _, want := range []string{"Why are you still carrying her?", "If you meet the Buddha, kill the Buddha."} {
		if !seen[want] {
			t.Errorf("missing koan %q", want)
		}
	}
	if body := gardenEmptyBody(adminEnglish(), &gardenView{}); !seen[body] {
		t.Errorf("empty body %q is not a koan", body)
	}
	if body := gardenEmptyBody(adminEnglish(), &gardenView{Failed: []string{"forms"}}); body != "" {
		t.Errorf("a failed read still shows %q", body)
	}
}

func TestGardenRowMenuOnEveryRow(t *testing.T) {
	t.Parallel()

	g, _ := markRig(t)
	body := g.do("GET", "/admin", "owner-token", nil, nil).Body.String()
	rows := strings.Count(body, `data-hm-garden-key=`)
	if rows == 0 || strings.Count(body, `popovertarget="garden-menu-`) != rows {
		t.Errorf("%d rows, %d menu triggers", rows, strings.Count(body, `popovertarget="garden-menu-`))
	}
	if !strings.Contains(body, `aria-label="More for Update check"`) {
		t.Error("the menu button does not say which item it belongs to")
	}
	for _, want := range []string{`name="do" value="dismiss"`, `name="do" value="off"`, ">Dismiss 90 days<", ">Turn off for me<"} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	for _, bad := range []string{"data-hm-garden-snooze", ">Snooze<"} {
		if strings.Contains(body, bad) {
			t.Errorf("page still has %q", bad)
		}
	}
	if strings.Contains(body, "hm-dash__rows hm-dash__rows") {
		t.Error("duplicate class")
	}
}

// The Overview has no footer row: Health is its own tab, hidden items are
// restored from the profile page and stats live in Analytics.
func TestGardenNoFooterLinks(t *testing.T) {
	t.Parallel()

	g, marks := markRig(t)
	now := analyticsNow()
	marks.marks[g.owner.ID] = map[string]overview.Mark{
		updateCheckKey: {Key: updateCheckKey, State: overview.StateDismissed, At: now, Until: now.Add(time.Hour), Title: "Update check"},
	}
	for _, path := range []string{"/admin", "/admin?view=health"} {
		body := g.do("GET", path, "owner-token", nil, nil).Body.String()
		for _, gone := range []string{"hm-dash__foot", " hidden<", "Stats and activity are in Analytics", `href="/admin/profile#overview-items"`} {
			if strings.Contains(body, gone) {
				t.Errorf("%s still has %q", path, gone)
			}
		}
	}
}

// A launch row hidden only because a health item links to the same page still
// exists, so its tick stays.
func TestGardenHiddenLaunchRowKeepsItsMark(t *testing.T) {
	t.Parallel()

	g, _ := launchRig(t, newFakeSite("Acme Site"), true)
	g.a.deps.Backups = &fakeBackups{state: BackupsState{FreeBytes: 100 << 20}} // low disk, no backup
	marks := newFakeOverviewMarks()
	g.a.deps.Overview = marks
	marks.marks[g.owner.ID] = map[string]overview.Mark{
		"launch:backups": {Key: "launch:backups", Fingerprint: "warn", State: overview.StateDone, At: time.Now()},
	}
	ctx, v, u := gardenAs(g, "owner")
	view := g.a.buildGarden(ctx, adminEnglish(), v, u, "inbox")
	if slices.Contains(gardenKeys(gardenAll(view)), "launch:backups") {
		t.Fatal("the launch row should be hidden by the health item")
	}
	if _, ok := marks.marks[g.owner.ID]["launch:backups"]; !ok {
		t.Error("the de-duplicated launch row lost its tick")
	}
}
