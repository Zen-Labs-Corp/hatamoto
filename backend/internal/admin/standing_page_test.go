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
)

type fakeStanding struct {
	rule     StandingRule
	active   *StandingApproval
	waiting  []StandingWaiting
	paused   *StandingPaused
	digest   []StandingDigestRow
	approved []string // plugin/run of each Approve
	off      []string // plugin of each TurnOff
}

func (f *fakeStanding) Rule(context.Context, string) (StandingRule, bool) {
	return f.rule, f.rule.Run != ""
}
func (f *fakeStanding) Active(context.Context, string, string) (*StandingApproval, error) {
	return f.active, nil
}
func (f *fakeStanding) Approve(_ context.Context, plugin, run, _, version, hash string) error {
	if version != f.rule.Version || hash != f.rule.Hash {
		return ErrStandingChanged
	}
	f.approved = append(f.approved, plugin+"/"+run)
	return nil
}
func (f *fakeStanding) TurnOff(_ context.Context, plugin string) error {
	f.off = append(f.off, plugin)
	return nil
}
func (f *fakeStanding) Waiting(context.Context, string) ([]StandingWaiting, error) {
	return f.waiting, nil
}
func (f *fakeStanding) Digest(context.Context, time.Time) ([]StandingDigestRow, error) {
	return f.digest, nil
}
func (f *fakeStanding) Paused(context.Context, string, string) (*StandingPaused, error) {
	return f.paused, nil
}

var standingPlugin = PluginInfo{
	Name: "shop-sync", Version: "1.2.4", Loaded: true, Package: &PackageMeta{Enabled: true}, Standing: true,
	Runs: []RunDecl{{Name: "prices", Title: "Price sync"}},
}

var standingRule = StandingRule{Version: "1.2.4", Hash: "rulehash1", Run: "prices", Fields: []string{"price", "stock"}, Schemas: []string{"products"}, MaxPerHour: 200}

func newStandingRig(t *testing.T, fs *fakeStanding, plugins ...PluginInfo) *rig {
	t.Helper()
	if len(plugins) == 0 {
		plugins = []PluginInfo{standingPlugin}
	}
	return newRig(t, func(d *Deps) {
		d.Growth.Plugins = &fakePlugins{settings: map[string]map[string]any{}, list: plugins}
		d.Growth.Standing = fs
	})
}

const standingPath = "/admin/plugins/shop-sync/automatic"

func TestStandingTab(t *testing.T) {
	t.Parallel()

	fs := &fakeStanding{rule: standingRule, waiting: []StandingWaiting{{RunID: uuid.New(), Run: "prices", ChangesetID: 44, Items: 15, At: time.Now()}}}
	g := newStandingRig(t, fs)
	rec := g.do("GET", standingPath, "owner-token", nil, nil)
	body := rec.Body.String()
	if rec.Code != 200 {
		t.Fatalf("tab: %d", rec.Code)
	}
	for _, want := range []string{
		"Option 1: no approval needed", "plugin_shop_sync_&lt;function&gt;", "Option 2: standing approval",
		`class="hm-permlist"`, "May change price and stock", "Only on products it created", "Up to 200 changes an hour", "Never text, links",
		`action="` + standingPath + `"`, `name="run" value="prices"`, `name="version" value="1.2.4"`, `name="rule" value="rulehash1"`, "Sign in again and allow", "Not now",
		"When a run steps outside the rule", "Price sync run #44 is waiting for you.", "15 changes staged.", `href="/admin/plugins/shop-sync/changesets/44"`, ">Review</a>",
		`aria-current="page">Automatic updates`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("tab lacks %q", want)
		}
	}
	if strings.Contains(body, "Reads its own saved data") {
		t.Error("a rule without read_store lists the read line")
	}
	if strings.Contains(body, `name="fields"`) || strings.Contains(body, `name="max_per_hour"`) {
		t.Error("the form must carry no rule values")
	}
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %s", strings.Join(issues, "; "))
	}
	compareGolden(t, "pages/plugins-automatic.html", normalizePage(body))

	// Allowed: the rule shows without a form.
	fs.active = &StandingApproval{By: "owner@example.com", At: time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)}
	fs.waiting = nil
	body = g.do("GET", standingPath, "owner-token", nil, nil).Body.String()
	for _, want := range []string{"Automatic updates are on.", "Allowed by owner@example.com on 2 Nov 2026.", "No run is waiting for you."} {
		if !strings.Contains(body, want) {
			t.Errorf("allowed tab lacks %q", want)
		}
	}
	if strings.Contains(body, "Sign in again and allow") {
		t.Error("an allowed rule offers no second approval")
	}
}

// A rule that also creates says so on its own line before the Never line, and
// the daily summary lists the new entries in a section of their own.
func TestStandingTabWithCreate(t *testing.T) {
	t.Parallel()

	rule := standingRule
	rule.CreateSchemas, rule.CreateMaxPerHour = []string{"events", "products"}, 20
	rule.LinkFieldLabels = []string{"Ticket link", "Online link"}
	rule.ReadStore = true
	fs := &fakeStanding{rule: rule, digest: []StandingDigestRow{
		{Plugin: "shop-sync", Changes: 3, Created: 2, Hosts: map[string]int{"tickets.example": 2, "meet.example": 1}},
		{Plugin: "shop-sync", Changes: 1},
	}}
	g := newStandingRig(t, fs)
	rec := g.do("GET", standingPath, "owner-token", nil, nil)
	body := rec.Body.String()
	if rec.Code != 200 {
		t.Fatalf("tab: %d", rec.Code)
	}
	create := "May publish new events and products entries on its own, up to 20 an hour"
	never := "Never deletes, redirects, menus, media, other sources\u2019 content or other content types"
	links := "New entries may carry web links in: Ticket link, Online link"
	readStore := "Reads its own saved data while it runs"
	for _, want := range []string{create, links, readStore, never, "New entries published automatically", "Linked hosts", "tickets.example 2, meet.example 1"} {
		if !strings.Contains(body, want) {
			t.Errorf("tab lacks %q", want)
		}
	}
	if !(strings.Index(body, create) < strings.Index(body, links) && strings.Index(body, links) < strings.Index(body, readStore) && strings.Index(body, readStore) < strings.Index(body, never)) {
		t.Error("the lines are not in the order create, links, read store, never")
	}
	if strings.Contains(body, "Never text, links") {
		t.Error("the short Never line stays for rules without create")
	}
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %s", strings.Join(issues, "; "))
	}
	// The summary is dated by the wall clock, and this test runs in parallel so
	// it cannot pin pluginsNow; freeze the date text for the golden instead.
	today := fmtDate(time.Now().In(time.UTC))
	frozen := strings.ReplaceAll(body, "Daily summary, "+today, "Daily summary, 10 Nov 2026")
	compareGolden(t, "pages/plugins-automatic-create.html", normalizePage(frozen))

	fs.digest = []StandingDigestRow{{Plugin: "shop-sync", Changes: 3}}
	if body = g.do("GET", standingPath, "owner-token", nil, nil).Body.String(); strings.Contains(body, "New entries published automatically") {
		t.Error("no creates, no section")
	}
}

// An active approval is worded from what it stores: one made before the host
// knew link fields carries none, so the tab must not promise links.
func TestStandingTabLinkLineFollowsApproval(t *testing.T) {
	t.Parallel()

	rule := standingRule
	rule.CreateSchemas, rule.CreateMaxPerHour = []string{"events"}, 20
	rule.LinkFieldLabels = []string{"Ticket link"}
	fs := &fakeStanding{rule: rule, active: &StandingApproval{By: "owner@example.com", At: time.Now()}}
	g := newStandingRig(t, fs)
	if body := g.do("GET", standingPath, "owner-token", nil, nil).Body.String(); strings.Contains(body, "may carry web links") {
		t.Error("the stored approval carries no link fields, yet the tab lists them")
	}
	fs.active.LinkFieldLabels = []string{"Ticket link"}
	if body := g.do("GET", standingPath, "owner-token", nil, nil).Body.String(); !strings.Contains(body, "New entries may carry web links in: Ticket link") {
		t.Error("the stored approval carries link fields, yet the tab lacks them")
	}
}

func TestStandingTabReadStoreFollowsApproval(t *testing.T) {
	t.Parallel()

	rule := standingRule
	rule.ReadStore = true
	fs := &fakeStanding{rule: rule, active: &StandingApproval{By: "owner@example.com", At: time.Now()}}
	g := newStandingRig(t, fs)
	if body := g.do("GET", standingPath, "owner-token", nil, nil).Body.String(); strings.Contains(body, "Reads its own saved data while it runs") {
		t.Error("the stored approval carries no read_store, yet the tab lists it")
	}
	fs.active.ReadStore = true
	if body := g.do("GET", standingPath, "owner-token", nil, nil).Body.String(); !strings.Contains(body, "Reads its own saved data while it runs") {
		t.Error("the stored approval carries read_store, yet the tab lacks it")
	}
}

func TestHostListCapsAndOrders(t *testing.T) {
	t.Parallel()

	if got, want := hostList(map[string]int{"b.example": 2, "a.example": 2, "c.example": 5}), "c.example 5, a.example 2, b.example 2"; got != want {
		t.Errorf("hostList = %q, want %q", got, want)
	}
	m := map[string]int{}
	for i := range 11 {
		m[fmt.Sprintf("h%02d.example", i)] = 1
	}
	if got := hostList(m); !strings.HasSuffix(got, ", and 1 more") || strings.Contains(got, "h10.example") {
		t.Errorf("hostList of 11 = %q", got)
	}
}

func TestStandingTabVisibility(t *testing.T) {
	t.Parallel()

	fs := &fakeStanding{rule: standingRule}
	g := newStandingRig(t, fs)
	if body := g.do("GET", "/admin/plugins/shop-sync/settings", "owner-token", nil, nil).Body.String(); !strings.Contains(body, "Automatic updates") {
		t.Error("the owner sees the tab on a plugin that declares a rule")
	}
	if rec := g.do("GET", standingPath, "editor-token", nil, nil); rec.Code != 403 {
		t.Errorf("editor: %d, want 403", rec.Code)
	}
	plain := PluginInfo{Name: "hello", Version: "1.0.0", Loaded: true, Package: &PackageMeta{Enabled: true}}
	g2 := newStandingRig(t, fs, plain)
	if body := g2.do("GET", "/admin/plugins/hello/settings", "owner-token", nil, nil).Body.String(); strings.Contains(body, "Automatic updates") {
		t.Error("no tab for a plugin without a rule")
	}
	if rec := g2.do("GET", "/admin/plugins/hello/automatic", "owner-token", nil, nil); rec.Code != 404 {
		t.Errorf("no rule: %d, want 404", rec.Code)
	}
	if rec := g.do("GET", "/admin/plugins/ghost/automatic", "owner-token", nil, nil); rec.Code != 404 {
		t.Errorf("unknown plugin: %d, want 404", rec.Code)
	}
	g3 := newRig(t, func(d *Deps) {
		d.Growth.Plugins = &fakePlugins{settings: map[string]map[string]any{}, list: []PluginInfo{standingPlugin}}
	})
	if body := g3.do("GET", "/admin/plugins/shop-sync/settings", "owner-token", nil, nil).Body.String(); strings.Contains(body, "Automatic updates") {
		t.Error("no tab when the service is not wired")
	}
	if rec := g3.do("GET", standingPath, "owner-token", nil, nil); rec.Code != 503 {
		t.Errorf("not wired: %d, want 503", rec.Code)
	}
}

// TestStandingApprovalSaveNeedsSudo pins ADR 0004 invariant 2: allowing a rule
// is a POST behind the password page; without it nothing is saved and the
// request is not replayed.
func TestStandingApprovalSaveNeedsSudo(t *testing.T) {
	t.Parallel()

	fs := &fakeStanding{rule: standingRule}
	g := newStandingRig(t, fs)
	form := url.Values{"run": {"prices"}, "version": {"1.2.4"}, "rule": {"rulehash1"}}
	rec := g.do("POST", standingPath, "owner-token", form, map[string]string{"Referer": "http://example.com" + standingPath})
	if rec.Code != http.StatusSeeOther || !strings.HasPrefix(rec.Header().Get("Location"), g.a.sudoPath()) || len(fs.approved) != 0 {
		t.Fatalf("no sudo: %d %s, %d approvals", rec.Code, rec.Header().Get("Location"), len(fs.approved))
	}
	grantSudo(g)
	// The server reads the rule itself: a form naming another run saves nothing.
	if rec := g.do("POST", standingPath, "owner-token", url.Values{"run": {"other"}}, nil); rec.Code != http.StatusBadRequest || len(fs.approved) != 0 {
		t.Fatalf("wrong run: %d, %d approvals", rec.Code, len(fs.approved))
	}
	rec = g.do("POST", standingPath, "owner-token", form, nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != standingPath || len(fs.approved) != 1 || fs.approved[0] != "shop-sync/prices" {
		t.Fatalf("sudo: %d %s %v", rec.Code, rec.Header().Get("Location"), fs.approved)
	}
	if rec := g.do("POST", standingPath, "editor-token", form, nil); rec.Code != 403 {
		t.Errorf("editor: %d, want 403", rec.Code)
	}
}

// The owner approves what the tab showed: a form read from an older release
// (the plugin updated in between) allows nothing.
func TestStandingApproveRefusesWhatWasNotRead(t *testing.T) {
	t.Parallel()

	fs := &fakeStanding{rule: standingRule}
	g := newStandingRig(t, fs)
	grantSudo(g)
	for name, form := range map[string]url.Values{
		"old version": {"run": {"prices"}, "version": {"1.2.3"}, "rule": {"rulehash1"}},
		"old rule":    {"run": {"prices"}, "version": {"1.2.4"}, "rule": {"oldhash"}},
		"no fields":   {"run": {"prices"}},
	} {
		rec := g.do("POST", standingPath, "owner-token", form, nil)
		if rec.Code != http.StatusSeeOther || len(fs.approved) != 0 {
			t.Fatalf("%s: %d, %d approvals", name, rec.Code, len(fs.approved))
		}
		req := httptestReq("GET", standingPath, "owner-token")
		for _, c := range rec.Result().Cookies() {
			req.AddCookie(c)
		}
		if body := serve(g.h, req, nil).Body.String(); !strings.Contains(body, "The plugin changed; review the rule again.") {
			t.Fatalf("%s: the owner is not told to review again", name)
		}
	}
}

// Turning off is owner-only and needs no password: it only narrows access.
func TestStandingTurnOff(t *testing.T) {
	t.Parallel()

	fs := &fakeStanding{rule: standingRule, active: &StandingApproval{By: "owner@example.com", At: time.Now()}}
	g := newStandingRig(t, fs)
	body := g.do("GET", standingPath, "owner-token", nil, nil).Body.String()
	if !strings.Contains(body, `action="`+standingPath+`/off"`) || !strings.Contains(body, "Turn off automatic updates") {
		t.Fatalf("the approved tab has no turn off button:\n%s", body)
	}
	fs.active = nil
	if body := g.do("GET", standingPath, "owner-token", nil, nil).Body.String(); strings.Contains(body, "Turn off automatic updates") {
		t.Error("nothing to turn off before an approval")
	}
	if rec := g.do("POST", standingPath+"/off", "editor-token", url.Values{}, nil); rec.Code != 403 || len(fs.off) != 0 {
		t.Fatalf("editor: %d, %v", rec.Code, fs.off)
	}
	// No sudo session is granted: the owner can still turn it off.
	rec := g.do("POST", standingPath+"/off", "owner-token", url.Values{}, nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != standingPath || len(fs.off) != 1 || fs.off[0] != "shop-sync" {
		t.Fatalf("turn off: %d %s %v", rec.Code, rec.Header().Get("Location"), fs.off)
	}
}

// The paused title says what ended the approval for every reason a void has.
func TestStandingPausedTitles(t *testing.T) {
	t.Parallel()

	fs := &fakeStanding{rule: standingRule}
	g := newStandingRig(t, fs)
	for reason, want := range map[string]string{
		"plugin updated":     "shop-sync was updated to 1.2.4.",
		"schema changed":     "A content type shop-sync updates was changed.",
		"turned off":         "Automatic updates for shop-sync are turned off.",
		"plugin uninstalled": "shop-sync was installed again.",
	} {
		fs.paused = &StandingPaused{At: time.Now(), Reason: reason}
		body := g.do("GET", standingPath, "owner-token", nil, nil).Body.String()
		if !strings.Contains(body, want) {
			t.Errorf("%s: title lacks %q", reason, want)
		}
		if reason != "plugin updated" && strings.Contains(body, "was updated to") {
			t.Errorf("%s: worded as an update", reason)
		}
	}
}

func TestStandingTabPausedState(t *testing.T) {
	stamp := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	pluginsNow = func() time.Time { return stamp }
	t.Cleanup(func() { pluginsNow = time.Now })
	fs := &fakeStanding{rule: standingRule, paused: &StandingPaused{At: stamp, Reason: "plugin updated"},
		digest: []StandingDigestRow{{Plugin: "shop-sync", Changes: 300}, {Plugin: "shop-sync", Changes: 11}, {Plugin: "event-feed", Changes: 12}}}
	g := newStandingRig(t, fs)
	if body := g.do("GET", standingPath, "owner-token", nil, nil).Body.String(); strings.Contains(body, "waiting for your review") {
		t.Error("no run is waiting, so the paused notice says nothing about runs")
	}
	fs.waiting = []StandingWaiting{{RunID: uuid.New(), Run: "prices", ChangesetID: 44, Items: 15, At: stamp}}
	body := g.do("GET", standingPath, "owner-token", nil, nil).Body.String()
	if !strings.Contains(body, `1 run waiting for your review.</a>`) || !strings.Contains(body, `href="/admin/plugins/shop-sync/changesets/44">1 run`) {
		t.Errorf("a paused tab names the run that waits:\n%s", body)
	}
	for _, want := range []string{
		"Updated", "shop-sync was updated to 1.2.4. Its automatic updates are paused.", "Review and allow again", `href="` + standingPath + `?review=1#opt2"`,
		"Keep paused", `href="/admin/plugins/shop-sync/settings"`,
		"Daily summary, 2 Nov 2026", "Automatic runs", "<td", ">311<", ">12<", "See runs",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("paused tab lacks %q", want)
		}
	}
	for _, gone := range []string{"Sign in again and allow", "Option 1", "Option 2", "When a run steps outside"} {
		if strings.Contains(body, gone) {
			t.Errorf("a paused tab shows only the notice and the summary, found %q", gone)
		}
	}
	if strings.Count(body, `>See runs<`) != 2 {
		t.Errorf("want one See runs per plugin, got %d", strings.Count(body, `>See runs<`))
	}
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %s", strings.Join(issues, "; "))
	}
	compareGolden(t, "pages/plugins-automatic-paused.html", normalizePage(body))

	// Review and allow again brings the rule back, and the notice goes.
	body = g.do("GET", standingPath+"?review=1", "owner-token", nil, nil).Body.String()
	for _, want := range []string{"Option 2: standing approval", "Sign in again and allow"} {
		if !strings.Contains(body, want) {
			t.Errorf("review lacks %q", want)
		}
	}
	if strings.Contains(body, "Review and allow again") {
		t.Error("the review shows the rule, not the paused notice")
	}

	fs.paused.Reason = "schema changed"
	if body := g.do("GET", standingPath, "owner-token", nil, nil).Body.String(); !strings.Contains(body, "A content type shop-sync updates was changed.") {
		t.Error("a schema change is worded as one")
	}
	// Allowed again: the paused callout and badge are gone.
	fs.active = &StandingApproval{By: "owner@example.com", At: stamp}
	body = g.do("GET", standingPath, "owner-token", nil, nil).Body.String()
	if strings.Contains(body, "Review and allow again") || strings.Contains(body, "paused") {
		t.Error("an active approval shows no paused notice")
	}
	// Never approved and nothing published: no notice, no summary.
	g2 := newStandingRig(t, &fakeStanding{rule: standingRule})
	body = g2.do("GET", standingPath, "owner-token", nil, nil).Body.String()
	if strings.Contains(body, "Review and allow again") || strings.Contains(body, "Daily summary") {
		t.Error("the fresh state shows neither the paused notice nor the summary")
	}
}
