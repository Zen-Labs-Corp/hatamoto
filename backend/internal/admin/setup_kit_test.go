package admin

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/admin/a11y"
	"hatamoto.dev/core/internal/kit"
)

// The a11y tests below cover these pages (TestEveryPageTemplateIsExercised).
func init() {
	areaPages["setupkit"] = []string{"setup/kit", "setup/kit-review", "setup/kit-progress"}
}

func newSetupKitRig(t *testing.T, kits *fakeKits) *setupRig {
	t.Helper()
	g := newSetupRig(t)
	g.count.n = 1 // the owner exists: the later steps are for the signed-in owner
	g.a.deps.Kits = kits
	return g
}

// waitKitJob waits for the background apply to end, so the test reads settled state.
func waitKitJob(t *testing.T, g *setupRig) {
	t.Helper()
	g.a.kitJobs.mu.Lock()
	j := g.a.kitJobs.job
	g.a.kitJobs.mu.Unlock()
	if j == nil {
		t.Fatal("no kit job")
	}
	<-j.done
}

const kitProgressPath = "/admin/setup/kit/community/progress"

// finishKitApply posts the kit form, expects the answer to be the progress page, waits for the
// job and checks the progress page then moves on to Done.
func finishKitApply(t *testing.T, g *setupRig, form url.Values) {
	t.Helper()
	rec := g.do("POST", "/admin/setup/kit/community", "owner-token", form, nil)
	if rec.Code != 303 || rec.Header().Get("Location") != kitProgressPath {
		t.Fatalf("POST = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	waitKitJob(t, g)
	rec = g.do("GET", kitProgressPath, "owner-token", nil, nil)
	if rec.Code != 303 || rec.Header().Get("Location") != "/admin/setup/done" {
		t.Fatalf("progress = %d %q", rec.Code, rec.Header().Get("Location"))
	}
}

func contentRadios(body string) int { return strings.Count(body, `name="content"`) }

func TestSetupContentShowsKitCardWhenRegistryListsKits(t *testing.T) {
	t.Parallel()

	g := newSetupKitRig(t, kitsFixture())
	body := g.do("GET", "/admin/setup/content", "owner-token", nil, nil).Body.String()
	if n := contentRadios(body); n != 4 {
		t.Errorf("%d cards, want 4", n)
	}
	for _, want := range []string{"Start from a kit", ">Continue<", "Step 6 of 7"} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if strings.Contains(body, ">Finish setup<") {
		t.Error("the step still says Finish setup")
	}
}

func TestSetupContentHidesKitCardOffline(t *testing.T) {
	t.Parallel()

	f := kitsFixture()
	f.available, f.listErr = nil, errors.New("offline")
	for name, kits := range map[string]*fakeKits{"error": f, "empty": {}} {
		g := newSetupKitRig(t, kits)
		body := g.do("GET", "/admin/setup/content", "owner-token", nil, nil).Body.String()
		if n := contentRadios(body); n != 3 || !strings.Contains(body, ">Finish setup<") || strings.Contains(body, "Start from a kit") {
			t.Errorf("%s: %d cards, want 3 with Finish setup", name, n)
		}
		rec := g.do("POST", "/admin/setup/content", "owner-token", url.Values{"content": {"kit"}}, nil)
		if rec.Code != 422 || g.site.cfg.SetupCompletedAt != nil {
			t.Errorf("%s: kit chosen while hidden = %d (setup completed: %v)", name, rec.Code, g.site.cfg.SetupCompletedAt != nil)
		}
	}
}

func TestSetupContentKitChoiceKeepsSetupOpen(t *testing.T) {
	t.Parallel()

	g := newSetupKitRig(t, kitsFixture())
	rec := g.do("POST", "/admin/setup/content", "owner-token", url.Values{"content": {"kit"}}, nil)
	if rec.Code != 303 || rec.Header().Get("Location") != "/admin/setup/kit" {
		t.Fatalf("POST = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if g.site.cfg.SetupCompletedAt != nil || g.starter.calls != 0 {
		t.Error("choosing a kit completed setup or installed starter content")
	}
	rec = g.do("GET", "/admin/setup/kit", "owner-token", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("GET /setup/kit = %d: setup must still be open", rec.Code)
	}
	body := rec.Body.String()
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %v", issues)
	}
	for _, want := range []string{"Community site 1.0.0", "signed: first-party", "Journal 0.3.0", ">Continue<", "Step 6 of 7"} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	rec = g.do("POST", "/admin/setup/kit", "owner-token", url.Values{"kit": {"community"}}, nil)
	if rec.Code != 303 || rec.Header().Get("Location") != "/admin/setup/kit/community" {
		t.Errorf("pick = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if rec := g.do("POST", "/admin/setup/kit", "owner-token", url.Values{}, nil); rec.Code != 422 {
		t.Errorf("no pick = %d, want 422", rec.Code)
	}
}

func TestSetupKitReviewFreshSiteTicksOn(t *testing.T) {
	t.Parallel()

	f := kitsFixture()
	f.plan.Fresh = true
	g := newSetupKitRig(t, f)
	rec := g.do("GET", "/admin/setup/kit/community", "owner-token", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("GET = %d", rec.Code)
	}
	body := rec.Body.String()
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %v", issues)
	}
	for id, want := range map[string]bool{"kit-theme-0": true, "kit-homepage": true, "kit-comments-on": false} {
		i := strings.Index(body, `id="`+id+`"`)
		if i < 0 {
			t.Fatalf("no %s", id)
		}
		tag := body[strings.LastIndex(body[:i], "<input"):]
		if got := strings.Contains(tag[:strings.Index(tag, ">")], " checked"); got != want {
			t.Errorf("%s checked = %v, want %v", id, got, want)
		}
	}
	for _, want := range []string{"Step 6 of 7", ">Apply kit<", ">Cancel<", `href="/admin/setup/content"`, `action="/admin/setup/kit/community"`} {
		if !strings.Contains(body, want) {
			t.Errorf("review lacks %q", want)
		}
	}
}

func TestSetupKitApplyFinishesSetup(t *testing.T) {
	t.Parallel()

	f := kitsFixture()
	f.result = &kit.Result{Created: map[string]int{"plugins": 1}}
	g := newSetupKitRig(t, f)
	finishKitApply(t, g, url.Values{"homepage": {"1"}, "plan": {f.plan.Fingerprint()}})
	if len(f.applies) != 1 || !f.applies[0].A.Homepage {
		t.Errorf("applies = %+v", f.applies)
	}
	if g.site.cfg.SetupCompletedAt == nil {
		t.Error("setup was not completed after the kit")
	}
	if g.starter.named != 1 {
		t.Errorf("the seed home page was named %d times, want 1", g.starter.named)
	}
	if rec := g.do("GET", "/admin/setup/kit/community", "owner-token", nil, nil); rec.Code != 404 {
		t.Errorf("the kit flow after completion = %d, want 404", rec.Code)
	}
}

// Kit forms carry no recipient, so the review screen promises the site address; a fresh install
// has none, and the wizard sets it to the owner's address, but never overwrites one.
func TestSetupKitApplyDefaultsNotifyEmail(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		created map[string]int
		before  string
		want    string
	}{
		{"forms created, none set", map[string]int{"forms": 2}, "", "owner@example.com"},
		{"forms created, one already set", map[string]int{"forms": 2}, "office@example.org", "office@example.org"},
		{"no forms", map[string]int{"plugins": 1}, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := kitsFixture()
			f.result = &kit.Result{Created: tc.created}
			g := newSetupKitRig(t, f)
			g.site.cfg.NotificationEmail = tc.before
			finishKitApply(t, g, url.Values{"plan": {f.plan.Fingerprint()}})
			if got := g.site.cfg.NotificationEmail; got != tc.want {
				t.Errorf("NotificationEmail = %q, want %q", got, tc.want)
			}
		})
	}
}

// The Look step's untouched picker default must not reach the stored site config on the kit path:
// a stored colour would override the kit theme's own accent with an inline token.
func TestSetupKitPathKeepsThemeColour(t *testing.T) {
	t.Parallel()

	f := kitsFixture()
	f.result = &kit.Result{Created: map[string]int{"themes": 1}}
	g := newSetupKitRig(t, f)
	g.a.deps.Growth.Packages = &fakePackages{themes: []ThemeInfo{{Name: "default", Builtin: true, Active: true}}}
	if rec := g.do("POST", "/admin/setup/theme", "owner-token", url.Values{"colour": {"#0060df"}}, nil); rec.Code != 303 {
		t.Fatalf("look step = %d", rec.Code)
	}
	if rec := g.do("POST", "/admin/setup/content", "owner-token", url.Values{"content": {"kit"}}, nil); rec.Code != 303 {
		t.Fatalf("content step = %d", rec.Code)
	}
	finishKitApply(t, g, url.Values{"plan": {f.plan.Fingerprint()}})
	if got := g.site.cfg.PrimaryColor; got != "" {
		t.Fatalf("primary_color = %q, want empty so the kit theme's own accent applies", got)
	}
}

func TestSetupKitFailedApplyLeavesSetupOpen(t *testing.T) {
	t.Parallel()

	f := kitsFixture()
	f.applyErr = errors.New("boom")
	g := newSetupKitRig(t, f)
	rec := g.do("POST", "/admin/setup/kit/community", "owner-token", url.Values{"plan": {f.plan.Fingerprint()}}, nil)
	if rec.Code != 303 || rec.Header().Get("Location") != kitProgressPath {
		t.Fatalf("POST = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	waitKitJob(t, g)
	rec = g.do("GET", kitProgressPath, "owner-token", nil, nil)
	if body := rec.Body.String(); rec.Code != 200 || !strings.Contains(body, "safe to apply again") || !strings.Contains(body, "Try again") {
		t.Errorf("progress = %d %s", rec.Code, body)
	}
	if g.site.cfg.SetupCompletedAt != nil {
		t.Error("a failed apply completed setup")
	}
	if rec := g.do("GET", "/admin/setup/kit/community", "owner-token", nil, nil); rec.Code != 200 {
		t.Errorf("the review after a failure = %d, want 200", rec.Code)
	}
}

func TestSetupKitApplyPanicFailsTheJob(t *testing.T) {
	t.Parallel()

	f := kitsFixture()
	f.panicMsg = "installer exploded"
	g := newSetupKitRig(t, f)
	rec := g.do("POST", "/admin/setup/kit/community", "owner-token", url.Values{"plan": {f.plan.Fingerprint()}}, nil)
	if rec.Code != 303 || rec.Header().Get("Location") != kitProgressPath {
		t.Fatalf("POST = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	waitKitJob(t, g)
	rec = g.do("GET", kitProgressPath, "owner-token", nil, nil)
	if body := rec.Body.String(); rec.Code != 200 || !strings.Contains(body, "Try again") {
		t.Errorf("progress after a panic = %d %s", rec.Code, body)
	}
	if g.site.cfg.SetupCompletedAt != nil {
		t.Error("a panicking apply completed setup")
	}
}

func TestSetupKitRoutesRefuseEditor(t *testing.T) {
	t.Parallel()

	f := kitsFixture()
	g := newSetupKitRig(t, f)
	for _, rt := range []struct{ method, path string }{{"GET", "/admin/setup/kit"}, {"POST", "/admin/setup/kit"}, {"GET", "/admin/setup/kit/community"}, {"POST", "/admin/setup/kit/community"}, {"GET", kitProgressPath}} {
		if rec := g.do(rt.method, rt.path, "editor-token", url.Values{"kit": {"community"}}, nil); rec.Code != 403 {
			t.Errorf("editor %s %s = %d, want 403", rt.method, rt.path, rec.Code)
		}
	}
	if len(f.applies) != 0 {
		t.Error("an editor applied a kit")
	}
}

// blockedKitApply posts the kit form against a fake whose Apply replays steps and then waits for
// release; it returns once the job is at that wait, so the rows are settled.
func blockedKitApply(t *testing.T, f *fakeKits) (g *setupRig, release func()) {
	t.Helper()
	f.block, f.reached = make(chan struct{}), make(chan struct{})
	f.steps = []kit.ApplyStep{{Phase: kit.PhasePlugins}, {Phase: kit.PhasePlugins, Name: "community-plug"}}
	g = newSetupKitRig(t, f)
	start := time.Now()
	rec := g.do("POST", "/admin/setup/kit/community", "owner-token", url.Values{"plan": {f.plan.Fingerprint()}}, nil)
	if rec.Code != 303 || rec.Header().Get("Location") != kitProgressPath {
		t.Fatalf("POST = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if time.Since(start) > 5*time.Second {
		t.Errorf("POST took %s while the apply was still running", time.Since(start))
	}
	<-f.reached
	var once bool
	release = func() {
		if !once {
			once = true
			close(f.block)
		}
		waitKitJob(t, g)
	}
	t.Cleanup(release)
	return g, release
}

func TestSetupKitApplyAnswersBeforeTheApplyEnds(t *testing.T) {
	t.Parallel()

	f := kitsFixture()
	g, release := blockedKitApply(t, f)
	body := g.do("GET", kitProgressPath, "owner-token", nil, nil).Body.String()
	for _, want := range []string{"Step 6 of 7", `role="status"`, "every 3s", "0 of 2 steps", "community-plug", ">running<", ">waiting<", kitContentLabel} {
		if !strings.Contains(body, want) {
			t.Errorf("progress page lacks %q", want)
		}
	}
	release()
	rec := g.do("GET", kitProgressPath, "owner-token", nil, nil)
	if rec.Code != 303 || rec.Header().Get("Location") != "/admin/setup/done" {
		t.Errorf("progress after the apply = %d %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestSetupKitApplyTwiceAppliesOnce(t *testing.T) {
	t.Parallel()

	f := kitsFixture()
	g, release := blockedKitApply(t, f)
	form := url.Values{"plan": {f.plan.Fingerprint()}}
	if rec := g.do("POST", "/admin/setup/kit/community", "owner-token", form, nil); rec.Code != 303 || rec.Header().Get("Location") != kitProgressPath {
		t.Errorf("second POST = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if rec := g.do("GET", kitProgressPath, "owner-token", nil, nil); rec.Code != 200 {
		t.Errorf("reload = %d", rec.Code)
	}
	release()
	if rec := g.do("POST", "/admin/setup/kit/community", "owner-token", form, nil); rec.Code != 303 || rec.Header().Get("Location") != "/admin/setup/done" {
		t.Errorf("POST after completion = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.applies) != 1 || f.plans != 1 {
		t.Errorf("applies = %d, plans = %d, want 1 and 1", len(f.applies), f.plans)
	}
}

var kitHiddenInput = regexp.MustCompile(`<input type="hidden" name="([^"]+)" value="([^"]*)">`)

func TestSetupKitApplyFailureShowsStepAndRetries(t *testing.T) {
	t.Parallel()

	f := kitsFixture()
	f.steps = []kit.ApplyStep{{Phase: kit.PhasePlugins}, {Phase: kit.PhasePlugins, Name: "community-plug"}}
	f.applyErr = fmt.Errorf("installing plugin community-plug: %w", errors.New("checksum mismatch"))
	g := newSetupKitRig(t, f)
	form := url.Values{"plan": {f.plan.Fingerprint()}, "homepage": {"1"}}
	if rec := g.do("POST", "/admin/setup/kit/community", "owner-token", form, nil); rec.Code != 303 {
		t.Fatalf("POST = %d", rec.Code)
	}
	waitKitJob(t, g)
	body := g.do("GET", kitProgressPath, "owner-token", nil, nil).Body.String()
	for _, want := range []string{"community-plug could not be installed: checksum mismatch.", ">failed<", "Nothing is lost", "Try again", `name="plan"`} {
		if !strings.Contains(body, want) {
			t.Errorf("failed page lacks %q", want)
		}
	}
	if g.site.cfg.SetupCompletedAt != nil {
		t.Error("a failed apply completed setup")
	}
	retry := url.Values{}
	for _, m := range kitHiddenInput.FindAllStringSubmatch(body, -1) {
		if m[1] != "_csrf" {
			retry.Add(m[1], m[2])
		}
	}
	f.applyErr = nil
	finishKitApply(t, g, retry)
	if len(f.applies) != 2 || !f.applies[1].A.Homepage {
		t.Errorf("applies = %+v, want the retry to repeat the form", f.applies)
	}
}

func TestSetupKitProgressAfterCompletionGoesToDone(t *testing.T) {
	t.Parallel()

	f := kitsFixture()
	g := newSetupKitRig(t, f)
	finishKitApply(t, g, url.Values{"plan": {f.plan.Fingerprint()}})
	rec := g.do("GET", kitProgressPath+"?poll=running", "owner-token", nil, map[string]string{"HX-Request": "true"})
	if got := rec.Header().Get("HX-Redirect"); rec.Code != 204 || got != kitProgressPath {
		t.Errorf("htmx poll after success = %d HX-Redirect %q", rec.Code, got)
	}

	// With no job (a restart, another replica) a completed setup still lands on Done.
	f2 := kitsFixture()
	g2 := newSetupKitRig(t, f2)
	done := time.Now()
	g2.site.cfg.SetupCompletedAt = &done
	for _, rt := range []struct {
		method, path string
		form         url.Values
	}{{"GET", kitProgressPath, nil}, {"POST", "/admin/setup/kit/community", url.Values{"plan": {f2.plan.Fingerprint()}}}} {
		rec := g2.do(rt.method, rt.path, "owner-token", rt.form, nil)
		if rec.Code != 303 || rec.Header().Get("Location") != "/admin/setup/done" {
			t.Errorf("%s %s = %d %q, want 303 to Done", rt.method, rt.path, rec.Code, rec.Header().Get("Location"))
		}
	}
	if len(f2.applies) != 0 || f2.plans != 0 {
		t.Errorf("a completed setup planned %d and applied %d times", f2.plans, len(f2.applies))
	}
}
