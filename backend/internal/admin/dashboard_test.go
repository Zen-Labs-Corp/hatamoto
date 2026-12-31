package admin

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/admin/a11y"
	"hatamoto.dev/core/internal/agents"
	"hatamoto.dev/core/internal/analytics"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/overview"
	"hatamoto.dev/core/internal/redirect"
)

func TestDashboardRunnerIsolatesFailures(t *testing.T) {
	t.Parallel()

	g := newRig(t)
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	ok := false
	start := time.Now()
	errs := g.a.runDash(ctx, []func(context.Context) error{
		func(context.Context) error { panic("boom") },
		func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() },
		func(context.Context) error { ok = true; return nil },
		func(context.Context) error { return errors.New("store down") },
		func(context.Context) error { time.Sleep(time.Second); return nil }, // ignores ctx
	})
	if took := time.Since(start); took > 600*time.Millisecond {
		t.Errorf("runner took %v, want about the 150ms timeout", took)
	}
	if errs[0] == nil || errs[1] == nil || errs[3] == nil || errs[4] == nil {
		t.Errorf("failing fns must report an error: %v", errs)
	}
	if errs[2] != nil || !ok {
		t.Errorf("the healthy fn was affected: %v ok=%v", errs[2], ok)
	}
}

// failingForms fails every submission read.
type failingForms struct{ *fakeForms }

func (failingForms) ListSubmissions(context.Context, uuid.UUID, *form.ListSubmissionsParams) ([]*form.FormSubmission, int, error) {
	return nil, 0, errors.New("db down")
}

// failingRedirects fails the 404 log read.
type failingRedirects struct{ *fakeRedirects }

func (failingRedirects) ListRecent404Entries(context.Context, time.Time, int) ([]*redirect.NotFoundEntry, error) {
	return nil, errors.New("db down")
}

type failingPages struct{ *fakeAgentStats }

func (failingPages) TopPages(context.Context, agents.Range, agents.Page) ([]agents.PageRow, int, error) {
	return nil, 0, errors.New("db down")
}

type failingReferrals struct{}

func (failingReferrals) AIReferrals(context.Context, time.Time, time.Time) ([]analytics.ReferralDay, error) {
	return nil, errors.New("db down")
}
func (failingReferrals) Pageviews(context.Context, time.Time, time.Time) ([]analytics.DayCount, error) {
	return nil, errors.New("db down")
}

// spyRedirects records that the 404 log was read.
type spyRedirects struct {
	*fakeRedirects
	reads *atomic.Int32
}

func (s spyRedirects) ListRecent404Entries(ctx context.Context, since time.Time, limit int) ([]*redirect.NotFoundEntry, error) {
	s.reads.Add(1)
	return s.fakeRedirects.ListRecent404Entries(ctx, since, limit)
}

type dashRig struct {
	*rig
	redirectReads *atomic.Int32
	updates       *fakeUpdates
}

// newDashRig wires every store the Overview reads, with data in each.
func newDashRig(t *testing.T) *dashRig {
	t.Helper()
	c := newContentRig(t)
	ff := newFakeForms()
	contact := ff.addForm("Contact", contactFields...)
	ff.addSub(contact, form.SubmissionStatusNew, time.Now().Add(-time.Hour), map[string]any{"name": "Ada"})
	fr := newFakeRedirects()
	fr.log[fid(1)] = &redirect.NotFoundEntry{ID: fid(1), Path: "/old-pricing", HitCount: 31, LastSeenAt: time.Now()}
	reads := &atomic.Int32{}
	fu := &fakeUpdates{state: UpdatesState{Running: "1.4.2", History: []UpdatesHistoryRow{{When: t0, To: "1.4.2", Phase: "success"}}}}
	fs := &fakeAgentStats{}
	g := newRig(t, func(d *Deps) {
		d.Content = ContentDeps{Entities: c.ents, Terms: c.terms, Media: c.media, Authors: c.authors}
		d.Growth.Forms, d.Growth.Redirects, d.Growth.Agents, d.Growth.Referrals = ff, spyRedirects{fr, reads}, fs, fakeReferrals{}
		d.Updates = fu
	})
	return &dashRig{rig: g, redirectReads: reads, updates: fu}
}

// dashGone are the markers of the cards the Overview no longer has.
var dashGone = []string{"hm-dash__kpis", "dash-activity", "dash-comments", "dash-pages", "dash-missing", "dash-submissions", "dash-health"}

func TestGardenPageOwner(t *testing.T) {
	t.Parallel()

	g := newDashRig(t)
	rec := g.do("GET", "/admin", "owner-token", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{`class="hm-garden"`, "Needs a decision", "When you have a minute", "tended</h1>", `data-variant="segmented"`,
		`aria-current="page">Inbox`, `href="/admin/?view=health"`, `data-hm-garden-key="forms:new"`, `class="hm-colophon"`} {
		if !strings.Contains(body, want) {
			t.Errorf("owner page lacks %q", want)
		}
	}
	for _, gone := range dashGone {
		if strings.Contains(body, gone) {
			t.Errorf("owner page still has %q", gone)
		}
	}
	if n := strings.Count(body, "<h1"); n != 1 {
		t.Errorf("%d h1 elements, want 1", n)
	}
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %v", issues)
	}
}

func TestGardenHealthTab(t *testing.T) {
	t.Parallel()

	g := newDashRig(t)
	body := g.do("GET", "/admin?view=health", "owner-token", nil, nil).Body.String()
	for _, want := range []string{"Site health", "checks pass</h1>", `class="hm-segbar"`, `aria-current="page">Health`, "hm-dash__rows"} {
		if !strings.Contains(body, want) {
			t.Errorf("health tab lacks %q", want)
		}
	}
	if strings.Contains(body, `class="hm-garden"`) || strings.Contains(body, "Needs a decision") {
		t.Error("the health tab shows the Inbox")
	}
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %v", issues)
	}
	editor := g.do("GET", "/admin?view=health", "editor-token", nil, nil).Body.String()
	if strings.Contains(editor, "Site health") || strings.Contains(editor, "data-variant=\"segmented\"") || !strings.Contains(editor, "When you have a minute") {
		t.Error("an editor has no Health tab and falls back to the Inbox")
	}
}

// A tick of today renders as a done row with a Reopen button.
func TestGardenPageShowsATickedItemAsDone(t *testing.T) {
	t.Parallel()

	g := newDashRig(t)
	marks := newFakeOverviewMarks()
	g.a.deps.Overview = marks
	ctx, v, u := gardenAs(g.rig, "owner")
	var fp string
	for _, it := range gardenAll(g.a.buildGarden(ctx, adminEnglish(), v, u, "inbox")) {
		if it.Key == "forms:new" {
			fp = it.Fingerprint
		}
	}
	if fp == "" {
		t.Fatal("no forms:new item")
	}
	row := func() string {
		body := g.do("GET", "/admin", "owner-token", nil, nil).Body.String()
		_, rest, _ := strings.Cut(body, `data-hm-garden-key="forms:new"`)
		row, _, _ := strings.Cut(rest, "</li>")
		return row
	}
	if r := row(); strings.Contains(r, "Reopen") {
		t.Fatalf("an untouched item is drawn as done: %s", r)
	}
	marks.marks[g.owner.ID] = map[string]overview.Mark{"forms:new": {UserID: g.owner.ID, Key: "forms:new", Fingerprint: fp, State: overview.StateDone, At: time.Now().UTC()}}
	body := g.do("GET", "/admin", "owner-token", nil, nil).Body.String()
	if !strings.Contains(body, `class="hm-gardenrow hm-gardenrow--done" data-hm-garden-key="forms:new"`) || !strings.Contains(row(), "Reopen") {
		t.Error("a ticked item is not drawn as done with a Reopen button")
	}
	if !strings.Contains(body, "hm-garden__plant--done") {
		t.Error("a ticked item has no flower")
	}
}

func TestDashboardEditorSeesContentOnly(t *testing.T) {
	t.Parallel()

	g := newDashRig(t)
	rec := g.do("GET", "/admin", "editor-token", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"When you have a minute", `data-hm-garden-key="forms:new"`} {
		if !strings.Contains(body, want) {
			t.Errorf("editor page lacks %q", want)
		}
	}
	for _, banned := range []string{"Missing pages", "missing pages", "old-pricing", "Site health", "Health ", "data-variant=\"segmented\"", "Update", "1.4.2", `data-hm-garden-snooze`} {
		if strings.Contains(body, banned) {
			t.Errorf("editor page contains owner data %q", banned)
		}
	}
	if n := g.redirectReads.Load(); n != 0 {
		t.Errorf("the 404 log was read %d times for an editor", n)
	}
}

func TestDashboardUnknownRoleKeepsLanding(t *testing.T) {
	t.Parallel()

	g := newRig(t)
	r := httptest.NewRequest("GET", "/admin", nil)
	r = r.WithContext(context.WithValue(r.Context(), userKey, &CurrentUser{Role: "viewer"}))
	w := httptest.NewRecorder()
	g.a.handleDashboard(w, r)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != landingPath {
		t.Fatalf("%d %q", w.Code, w.Header().Get("Location"))
	}
}

func TestGardenPageEmpty(t *testing.T) {
	t.Parallel()

	g := newRig(t, func(d *Deps) {
		d.Growth.Forms, d.Growth.Redirects = newFakeForms(), newFakeRedirects()
		hidden := newFakeSite("Acme Site")
		hidden.cfg.ThemeExtra = []byte(`{"launch_checklist_hidden":true}`)
		d.Site = hidden
	})
	body := g.do("GET", "/admin", "owner-token", nil, nil).Body.String()
	for _, want := range []string{"Nothing to tend", `class="hm-gardenrake"`} {
		if !strings.Contains(body, want) {
			t.Errorf("empty page lacks %q", want)
		}
	}
	if !slices.ContainsFunc(gardenKoans, func(k string) bool { return strings.Contains(body, template.HTMLEscapeString(adminEnglish().T(k))) }) {
		t.Error("the empty page shows no koan")
	}
	if strings.Contains(body, "Needs a decision") || strings.Contains(body, `class="hm-garden"`) {
		t.Error("an empty Overview shows groups or the garden")
	}
}

// The Overview's a11y check is TestDashboardOwnerPage.
func init() { areaPages["dashboard"] = []string{"dashboard/index"} }

type goldenStores struct {
	content   *contentRig
	forms     FormStore
	redirects RedirectStore
	agents    AgentStats
	referrals Referrals
	updates   UpdatesService
	audit     AuditReader
	site      *fakeSite // nil: the rig's default
}

// dashGoldenFixture is a site with data in every card, at a pinned clock.
func dashGoldenFixture(t *testing.T) goldenStores {
	t.Helper()
	stamp := time.Date(2026, 3, 4, 12, 0, 0, 0, time.UTC)
	analyticsNow = func() time.Time { return stamp }
	t.Cleanup(func() { analyticsNow = time.Now })
	ff := newFakeForms()
	contact := ff.addForm("Contact", contactFields...)
	delete(ff.forms, contact.ID)
	contact.ID = fixedID(3)
	ff.forms[contact.ID] = contact
	for i, name := range []string{"Ada", "Lee", "Kim"} {
		s := ff.addSub(contact, form.SubmissionStatusNew, stamp.Add(-time.Duration(i+1)*24*time.Hour), map[string]any{"name": name, "email": strings.ToLower(name) + "@example.com"})
		delete(ff.subs, s.ID)
		s.ID = fixedID(4 + i)
		ff.subs[s.ID] = s
	}
	fr := newFakeRedirects()
	fr.log[fid(1)] = &redirect.NotFoundEntry{ID: fid(1), Path: "/old-pricing", HitCount: 31, LastSeenAt: stamp.Add(-time.Hour)}
	fr.log[fid(2)] = &redirect.NotFoundEntry{ID: fid(2), Path: "/about-us.html", HitCount: 12, LastSeenAt: stamp.Add(-48 * time.Hour)}
	var hist []UpdatesHistoryRow
	for i, phase := range []string{"success", "success", "failed", "success"} {
		hist = append(hist, UpdatesHistoryRow{When: stamp.AddDate(0, 0, i-10), To: fmt.Sprintf("1.4.%d", i), Phase: phase})
	}
	audit := &fakeAuditLog{rows: []AuditRow{
		{ID: 3, At: stamp.Add(-2 * time.Hour), Actor: "owner@example.com", Action: "entity.publish", Target: "id-1", Detail: map[string]any{"name": "Pricing"}},
		{ID: 2, At: stamp.Add(-30 * time.Hour), Actor: "ed@example.com", Action: "entity.update", Target: "id-2", Detail: map[string]any{"name": "About"}},
		{ID: 1, At: stamp.Add(-9 * 24 * time.Hour), Actor: "owner@example.com", Action: "cache.clear", Target: "page-cache"},
	}}
	return goldenStores{content: newContentRig(t), forms: ff, redirects: fr, agents: &fakeAgentStats{}, referrals: fakeReferrals{},
		updates: &fakeUpdates{state: UpdatesState{Running: "1.4.2", History: hist}}, audit: audit}
}

func (s goldenStores) rig(t *testing.T) *rig {
	t.Helper()
	return newRig(t, func(d *Deps) {
		c := s.content
		d.Content = ContentDeps{Entities: c.ents, Terms: c.terms, Media: c.media, Authors: c.authors}
		d.Growth.Forms, d.Growth.Redirects, d.Growth.Agents, d.Growth.Referrals = s.forms, s.redirects, s.agents, s.referrals
		d.Updates = s.updates
		if s.audit != nil {
			d.AuditLog = s.audit
		}
		if s.site != nil {
			d.Site = s.site
		}
	})
}

// TestDashboardGoldens pins the Overview for an owner, an editor, a site with
// no data, a site where every store fails, one without analytics and one
// showing the launch checklist.
func TestDashboardGoldens(t *testing.T) {
	full := dashGoldenFixture(t)
	// Nothing pending: no failing check, the launch checklist hidden.
	hidden := newFakeSite("Acme Site")
	hidden.cfg.ThemeExtra = []byte(`{"launch_checklist_hidden":true}`)
	empty := goldenStores{content: &contentRig{ents: newFakeEntities(), terms: newFakeTerms(), media: newFakeMedia(), authors: full.content.authors},
		forms: newFakeForms(), redirects: newFakeRedirects(), updates: &fakeUpdates{}, site: hidden}
	failing := dashGoldenFixture(t)
	failing.content.ents.countErr = errors.New("db down")
	failing.forms, failing.redirects = failingForms{failing.forms.(*fakeForms)}, failingRedirects{failing.redirects.(*fakeRedirects)}
	failing.agents, failing.referrals = failingPages{&fakeAgentStats{}}, failingReferrals{}
	failing.updates = &fakeUpdates{viewErr: errors.New("down")}
	noAnalytics := dashGoldenFixture(t)
	noAnalytics.agents, noAnalytics.referrals = nil, nil
	// A site with unfinished items: the Overview shows the launch checklist.
	launch := dashGoldenFixture(t)
	launch.forms = newFakeForms()
	for _, tc := range []struct {
		name, token, path string
		s                 goldenStores
	}{
		{"owner", "owner-token", "/admin", full},
		{"editor", "editor-token", "/admin", full},
		{"empty", "owner-token", "/admin", empty},
		{"error", "owner-token", "/admin", failing},
		{"no-analytics", "owner-token", "/admin", noAnalytics},
		{"launch", "owner-token", "/admin", launch},
		{"health", "owner-token", "/admin?view=health", full},
	} {
		g := tc.s.rig(t)
		rec := g.do("GET", tc.path, tc.token, nil, nil)
		if rec.Code != 200 {
			t.Fatalf("%s: %d", tc.name, rec.Code)
		}
		body := normalizePage(rec.Body.String())
		compareGolden(t, "pages/dashboard-"+tc.name+".html", body)
		if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
			t.Errorf("%s a11y: %s", tc.name, strings.Join(issues, "; "))
		}
		for _, gone := range dashGone {
			if strings.Contains(body, gone) {
				t.Errorf("%s: the page still has %q", tc.name, gone)
			}
		}
	}
}

// The shared scan runs under the page build's context, not under the deadline
// of whichever source (the 3.5s health checks) asks first.
func TestDashboardSharedScanIgnoresTheFirstCallersDeadline(t *testing.T) {
	t.Parallel()

	g, ff, _ := newFormRig(t)
	ff.addForm("Contact", contactFields...)
	g.a.deps.Growth.Forms = ctxForms{ff}
	short, cancel := context.WithCancel(withDashMemos(context.Background()))
	cancel()
	if _, err := g.a.scanSubmissions(short); err != nil {
		t.Fatalf("scan under a cancelled caller context: %v", err)
	}
}

// ctxForms honours cancellation of the listing context.
type ctxForms struct{ *fakeForms }

func (c ctxForms) ListForms(ctx context.Context, q string) ([]*form.Form, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return c.fakeForms.ListForms(ctx, q)
}

// spyHome counts the launch checklist's home page lookups.
type spyHome struct {
	EntityStore
	reads atomic.Int32
}

func (s *spyHome) GetEntityBySlug(ctx context.Context, slug string) (*entity.Entity, error) {
	s.reads.Add(1)
	return s.EntityStore.GetEntityBySlug(ctx, slug)
}

// launchRig is an Overview with the stores the checklist reads; forms decides
// whether the Contact form item is done.
func launchRig(t *testing.T, site *fakeSite, withForm bool) (*rig, *spyHome) {
	t.Helper()
	c := newContentRig(t)
	ff := newFakeForms()
	if withForm {
		ff.addForm("Contact", contactFields...)
	}
	home := &spyHome{EntityStore: c.ents}
	return newRig(t, func(d *Deps) {
		d.Site = site
		d.Content = ContentDeps{Entities: home, Terms: c.terms, Media: c.media, Authors: c.authors}
		d.Growth.Forms = ff
	}), home
}

func TestDashboardLaunchChecklist(t *testing.T) {
	t.Parallel()

	g, home := launchRig(t, newFakeSite("Acme Site"), false)
	body := g.do("GET", "/admin", "owner-token", nil, nil).Body.String()
	if !strings.Contains(body, `data-hm-garden-key="launch:`) {
		t.Error("an owner sees no launch rows")
	}
	for _, gone := range []string{"Make it yours", "Run it properly", `id="dash-launch"`} {
		if strings.Contains(body, gone) {
			t.Errorf("the Overview still shows %q", gone)
		}
	}
	editor := g.do("GET", "/admin", "editor-token", nil, nil).Body.String()
	if strings.Contains(editor, `data-hm-garden-key="launch:`) {
		t.Error("an editor sees the launch checklist")
	}
	if n := home.reads.Load(); n != 1 {
		t.Errorf("the home page was read %d times, want 1 (the owner only)", n)
	}
}

func TestDashboardLaunchChecklistHiddenOrDone(t *testing.T) {
	t.Parallel()

	hidden := newFakeSite("Acme Site")
	hidden.cfg.ThemeExtra = []byte(`{"launch_checklist_hidden":true}`)
	g, _ := launchRig(t, hidden, false)
	if body := g.do("GET", "/admin", "owner-token", nil, nil).Body.String(); strings.Contains(body, `data-hm-garden-key="launch:`) {
		t.Error("a hidden checklist is still shown")
	}

	g, _ = launchRig(t, newFakeSite("Acme Site"), true)
	if body := g.do("GET", "/admin", "owner-token", nil, nil).Body.String(); strings.Contains(body, `data-hm-garden-key="launch:contact`) {
		t.Error("a done launch item is still shown")
	}
}
