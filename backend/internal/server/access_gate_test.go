package server

import (
	"context"
	"encoding/json/jsontext"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/pluginhost"
	"hatamoto.dev/core/internal/render"
	"hatamoto.dev/sdk"
)

// The checker the server is built with must give gate data, or newEntryAccess
// silently serves the plain gate.
var _ gateAsker = (*pluginhost.AccessChecker)(nil)

// gateSentinel sits in the gated part of the body; it must reach no refused
// response. Search coverage lives in internal/entity/access_search_integration_test.go.
const gateSentinel = "Zanzibarquux"

const gateSection = `{{define "section-club_gate"}}<aside class="club-gate" data-min="{{.Content.remainder_minutes}}">{{.Content}}|{{range .Content.plans}}[{{.id}}:{{.monthly_major}}]{{end}}|{{.Content.viewer_plan}}</aside>{{end}}`

// fakeGateAsker answers every Gate call with answer, counts calls and records the
// cookies it was given. With block it waits for the context first.
type fakeGateAsker struct {
	mu     sync.Mutex
	calls  int
	got    map[string]string
	answer sdk.AccessGateValue
	ok     bool
	block  bool
}

func (g *fakeGateAsker) Gate(ctx context.Context, cookies map[string]string, _ sdk.EntityRef, _ sdk.AccessRequirement) (sdk.AccessGateValue, bool) {
	g.mu.Lock()
	g.calls++
	g.got = cookies
	g.mu.Unlock()
	if g.block {
		<-ctx.Done()
	}
	return g.answer, g.ok
}

func (g *fakeGateAsker) count() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.calls
}

// gateChecker implements both interfaces, as the plugin host's checker does.
type gateChecker struct{ fakeChecker }

func (*gateChecker) Gate(context.Context, map[string]string, sdk.EntityRef, sdk.AccessRequirement) (sdk.AccessGateValue, bool) {
	return sdk.AccessGateValue{}, false
}

func gateAnswer() sdk.AccessGateValue {
	nine := int64(900)
	return sdk.AccessGateValue{
		Plans:      []sdk.GatePlan{{ID: "pro", Name: "Pro", Currency: "EUR", Monthly: &nine}},
		ViewerPlan: "free",
	}
}

// entryGateFixture is accessFixture with a gate section that prints the whole
// content, and a gated entry whose post-cut body is ~450 words with the sentinel.
func entryGateFixture(t *testing.T, chk accessChecker, g gateAsker) *renderFixture {
	t.Helper()
	f := accessFixture(t, chk, accessProviderInfo)
	theme := fstest.MapFS{
		"theme.json":              {Data: []byte(`{"name":"acc","version":"1.0.0"}`)},
		"layouts/base.html":       {Data: []byte(accessLayout)},
		"sections/club_gate.html": {Data: []byte(gateSection)},
	}
	engine, err := render.New(render.Options{Layers: []fs.FS{theme}})
	if err != nil {
		t.Fatal(err)
	}
	f.h.engine = engine
	f.h.entryAccess = &entryAccess{check: chk, gate: g, provider: accessProviderInfo}
	id := uuid.New() // one entity: the same id on every view
	f.next = func() (*routeResult, pageOutcome, error) {
		attrs := gateAttrs()
		e := &entity.Entity{ID: id, Name: "Gated", Attributes: jsontext.Value(attrs)}
		return &routeResult{Page: &PublicPageResponse{Entity: e}, Kind: resolveKindEntity}, pageOutcome{Status: 200}, nil
	}
	return f
}

func gateAttrs() string {
	rest := strings.Repeat("word ", 449) + gateSentinel
	return `{"access":{"level":"paid"},"content":"<p>` + accessTeaserText + `</p><hr class=\"hm-cut\"><p>` + rest + `</p>"}`
}

func assertRefused(t *testing.T, out string) {
	t.Helper()
	if strings.Contains(out, gateSentinel) || strings.Contains(out, accessGatedText) || !strings.Contains(out, accessTeaserText) || !strings.Contains(out, "club-gate") {
		t.Fatalf("not a clean teaser: %s", out)
	}
}

func assertPlainGate(t *testing.T, out string) {
	t.Helper()
	assertRefused(t, out)
	for _, want := range []string{"entity_id", "level", "remainder_minutes"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q: %s", want, out)
		}
	}
	for _, bad := range []string{"plans", "viewer_plan", "signed_in"} {
		if strings.Contains(out, bad) {
			t.Errorf("unexpected %q: %s", bad, out)
		}
	}
}

func TestAccessGate_Anonymous(t *testing.T) {
	chk, g := &fakeChecker{}, &fakeGateAsker{answer: gateAnswer(), ok: true}
	f := entryGateFixture(t, chk, g)
	w := f.get(accessGatedPage)
	out := w.Body.String()
	assertRefused(t, out)
	for _, want := range []string{"[pro:9]", `data-min="3"`, "entity_id", "level"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q: %s", want, out)
		}
	}
	if g.count() != 1 || len(g.got) != 0 || chk.count() != 0 {
		t.Errorf("gate calls %d cookies %v checker calls %d", g.count(), g.got, chk.count())
	}
	assertGatedHeaders(t, "anonymous", w.Header())
}

func TestAccessGate_SignedInFree(t *testing.T) {
	chk, g := &fakeChecker{}, &fakeGateAsker{answer: gateAnswer(), ok: true}
	f := entryGateFixture(t, chk, g)
	out := f.get(accessGatedPage, withCookies("hmp_club_s=free")).Body.String()
	assertRefused(t, out)
	if !strings.Contains(out, "|free</aside>") || g.count() != 1 {
		t.Errorf("gate calls %d: %s", g.count(), out)
	}
}

func TestAccessGate_PaidGranted(t *testing.T) {
	chk, g := &fakeChecker{}, &fakeGateAsker{answer: gateAnswer(), ok: true}
	f := entryGateFixture(t, chk, g)
	out := f.get(accessGatedPage, withCookies("hmp_club_s=ok")).Body.String()
	if !strings.Contains(out, gateSentinel) || strings.Contains(out, "club-gate") || g.count() != 0 {
		t.Errorf("gate calls %d: %s", g.count(), out)
	}
}

func TestAccessGate_NoGateAsker(t *testing.T) {
	f := entryGateFixture(t, &fakeChecker{}, nil)
	assertPlainGate(t, f.get(accessGatedPage).Body.String())
}

func TestAccessGate_GateRefuses(t *testing.T) {
	g := &fakeGateAsker{answer: gateAnswer(), ok: false}
	f := entryGateFixture(t, &fakeChecker{}, g)
	assertPlainGate(t, f.get(accessGatedPage).Body.String())
	if g.count() != 1 {
		t.Errorf("gate calls %d", g.count())
	}
}

func TestAccessGate_GateTimeout(t *testing.T) {
	g := &fakeGateAsker{answer: gateAnswer(), ok: true, block: true}
	f := entryGateFixture(t, &fakeChecker{}, g)
	start := time.Now()
	out := f.get(accessGatedPage).Body.String()
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("took %s", d)
	}
	assertPlainGate(t, out)
}

func TestAccessGate_OnlyProviderCookies(t *testing.T) {
	g := &fakeGateAsker{answer: gateAnswer(), ok: true}
	f := entryGateFixture(t, &fakeChecker{}, g)
	f.get(accessGatedPage, withCookies("hmp_club_s=free", "hmp_club_ref=x", "other=y"))
	if g.got["hmp_club_s"] != "free" || g.got["hmp_club_ref"] != "x" {
		t.Errorf("provider cookies missing: %v", g.got)
	}
	for k := range g.got {
		if !strings.HasPrefix(k, "hmp_club_") {
			t.Errorf("foreign cookie %q passed to the provider", k)
		}
	}
}

func TestAccessGate_NewEntryAccessPicksGate(t *testing.T) {
	if newEntryAccess(&gateChecker{}, nil).gate == nil {
		t.Error("gate asker not picked up")
	}
	if newEntryAccess(&fakeChecker{}, nil).gate != nil {
		t.Error("plain checker must leave gate nil")
	}
}

// TestAccessGate_NoLeak: the post-cut sentinel is absent from every refused
// response and from every other surface that renders a gated entity.
func TestAccessGate_NoLeak(t *testing.T) {
	g := &fakeGateAsker{answer: gateAnswer(), ok: true}
	f := entryGateFixture(t, &fakeChecker{}, g)
	for name, mut := range map[string][]func(*http.Request){
		"anonymous": nil, "free": {withCookies("hmp_club_s=free")},
		"markdown": nil, "json": nil,
	} {
		path := accessGatedPage
		switch name {
		case "markdown":
			path += "?format=md"
		case "json":
			path += "?format=json"
		}
		if out := f.get(path, mut...).Body.String(); strings.Contains(out, gateSentinel) {
			t.Errorf("%s leaks the sentinel", name)
		}
	}

	e := gatedEntity("s", gateAttrs())
	posts := []*entity.Entity{e}
	items := feedItems(posts, "https://x.io", func(e *entity.Entity) string { return "/blog/" + e.Slug }, nil, nil, nil)
	meta, _ := feedFixture()
	b, err := jsonx.Marshal(newContentItem(e, "post", "https://example.com/s/", nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	for name, out := range map[string]string{
		"rss":      string(buildRSS(meta, items)),
		"atom":     string(buildAtom(meta, items)),
		"describe": describeEntity(e, nil).desc,
		"llms":     llmsBody(e, "https://x.io", nil),
		"json":     string(b),
		"listing":  listItem(e, "/blog/s").Excerpt,
	} {
		if strings.Contains(out, gateSentinel) {
			t.Errorf("%s leaks the sentinel", name)
		}
	}
}

func TestAccessGate_AnonymousMemoised(t *testing.T) {
	g := &fakeGateAsker{answer: gateAnswer(), ok: true}
	f := entryGateFixture(t, &fakeChecker{}, g)
	now := time.Now()
	f.h.entryAccess.anon.now = func() time.Time { return now }
	for range 3 {
		if out := f.get(accessGatedPage).Body.String(); !strings.Contains(out, "[pro:9]") {
			t.Fatalf("answer missing: %s", out)
		}
	}
	if g.count() != 1 {
		t.Fatalf("anonymous views made %d gate calls, want 1", g.count())
	}
	now = now.Add(gateCacheTTL + time.Second)
	f.get(accessGatedPage)
	if g.count() != 2 {
		t.Errorf("expired answer not refreshed: %d calls", g.count())
	}
}

func TestAccessGate_FailureMemoised(t *testing.T) {
	g := &fakeGateAsker{answer: gateAnswer(), ok: false}
	f := entryGateFixture(t, &fakeChecker{}, g)
	for range 3 {
		assertPlainGate(t, f.get(accessGatedPage).Body.String())
	}
	if g.count() != 1 {
		t.Errorf("failing provider called %d times, want 1", g.count())
	}
}

func TestAccessGate_CookieViewsNeverMemoised(t *testing.T) {
	g := &fakeGateAsker{answer: gateAnswer(), ok: true}
	f := entryGateFixture(t, &fakeChecker{}, g)
	for range 3 {
		f.get(accessGatedPage, withCookies("hmp_club_s=free"))
	}
	if g.count() != 3 {
		t.Errorf("signed-in views made %d gate calls, want 3", g.count())
	}
	f.get(accessGatedPage) // an anonymous view does not reuse a signed-in answer
	if g.count() != 4 {
		t.Errorf("anonymous view after cookie views: %d calls, want 4", g.count())
	}
}

func TestGateCache_Bounded(t *testing.T) {
	var c gateCache
	for i := range 3 * gateCacheMax {
		c.put(gateCacheKey("club", sdk.EntityRef{ID: strconv.Itoa(i)}, sdk.AccessRequirement{Level: "paid"}), sdk.AccessGateValue{}, true)
	}
	if len(c.m) > gateCacheMax {
		t.Errorf("cache holds %d entries, max %d", len(c.m), gateCacheMax)
	}
}

// TestAccessGate_MemoisedPerLocale: a shared entity is shown to the provider
// per request locale, so one locale's answer is not served under another.
func TestAccessGate_MemoisedPerLocale(t *testing.T) {
	g := &fakeGateAsker{answer: gateAnswer(), ok: true}
	a := &entryAccess{check: &fakeChecker{}, gate: g, provider: accessProviderInfo}
	id := uuid.New().String()
	view := func(locale string) {
		v := &render.PageView{EntityID: id, Locale: locale}
		a.apply(context.Background(), httptest.NewRequest("GET", "/x", nil), v, []byte(gateAttrs()), false)
	}
	view("en")
	view("fr")
	if g.count() != 2 {
		t.Fatalf("two locales made %d gate calls, want 2", g.count())
	}
	view("en")
	view("fr")
	if g.count() != 2 {
		t.Errorf("repeat views made %d gate calls, want 2", g.count())
	}
}

// TestAccessGate_UndeclaredCookieStaysAnonymous: a junk hmp_<provider>_* cookie
// the provider did not declare neither bypasses the cache nor reaches the
// provider, while declared cookies (session, referral) are never cached.
func TestAccessGate_UndeclaredCookieStaysAnonymous(t *testing.T) {
	g := &fakeGateAsker{answer: gateAnswer(), ok: true}
	f := entryGateFixture(t, &fakeChecker{}, g)
	for range 3 {
		f.get(accessGatedPage, withCookies("hmp_club_zz=1"))
	}
	f.get(accessGatedPage)
	if g.count() != 1 || len(g.got) != 0 {
		t.Fatalf("junk cookie made %d gate calls with cookies %v, want 1 call, none", g.count(), g.got)
	}
	f.get(accessGatedPage, withCookies("hmp_club_s=free", "hmp_club_zz=1"))
	f.get(accessGatedPage, withCookies("hmp_club_s=free"))
	f.get(accessGatedPage, withCookies("hmp_club_ref=x"))
	if g.count() != 4 {
		t.Errorf("declared-cookie views made %d gate calls in total, want 4", g.count())
	}
	f.get(accessGatedPage, withCookies("hmp_club_s="))
	if g.count() != 4 {
		t.Errorf("an empty session cookie must stay anonymous: %d calls", g.count())
	}
}

// panicGate panics on every call.
type panicGate struct{ fakeGateAsker }

func (*panicGate) Gate(context.Context, map[string]string, sdk.EntityRef, sdk.AccessRequirement) (sdk.AccessGateValue, bool) {
	panic("gate asker bug")
}

// TestAccessGate_PanicInSharedCallFallsBack: a panic in the shared anonymous
// call must not crash the process; the page renders the plain gate.
func TestAccessGate_PanicInSharedCallFallsBack(t *testing.T) {
	f := entryGateFixture(t, &fakeChecker{}, &panicGate{})
	assertPlainGate(t, f.get(accessGatedPage).Body.String())
}

// slowGate blocks every call until release is closed.
type slowGate struct {
	fakeGateAsker
	release chan struct{}
}

func (s *slowGate) Gate(ctx context.Context, c map[string]string, e sdk.EntityRef, r sdk.AccessRequirement) (sdk.AccessGateValue, bool) {
	s.fakeGateAsker.Gate(ctx, c, e, r)
	<-s.release
	return s.answer, s.ok
}

// TestAccessGate_ConcurrentMissesShareOneCall: anonymous views that miss at the
// same time make one provider call.
func TestAccessGate_ConcurrentMissesShareOneCall(t *testing.T) {
	g := &slowGate{fakeGateAsker: fakeGateAsker{answer: gateAnswer(), ok: true}, release: make(chan struct{})}
	a := &entryAccess{check: &fakeChecker{}, gate: g, provider: accessProviderInfo}
	id := uuid.New().String()
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v := &render.PageView{EntityID: id, Locale: "en"}
			a.apply(context.Background(), httptest.NewRequest("GET", "/x", nil), v, []byte(gateAttrs()), false)
		}()
	}
	deadline := time.Now().Add(2 * time.Second)
	for g.count() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond) // let the others reach the shared call
	close(g.release)
	wg.Wait()
	if g.count() != 1 {
		t.Errorf("8 concurrent misses made %d provider calls, want 1", g.count())
	}
}

// applyGate runs one anonymous gated view and returns its gate content.
func applyGate(ctx context.Context, a *entryAccess, id string) map[string]any {
	v := &render.PageView{EntityID: id, Locale: "en"}
	a.apply(ctx, httptest.NewRequest("GET", "/x", nil), v, []byte(gateAttrs()), false)
	return v.EntryAccess.GateContent
}

// A leader whose request ends must not fail the callers that joined its flight.
func TestAccessGate_LeaderCancelledWaiterStillGetsPlans(t *testing.T) {
	g := &slowGate{fakeGateAsker: fakeGateAsker{answer: gateAnswer(), ok: true}, release: make(chan struct{})}
	a := &entryAccess{check: &fakeChecker{}, gate: g, provider: accessProviderInfo}
	id := uuid.New().String()
	lctx, cancelLeader := context.WithCancel(context.Background())
	leaderDone := make(chan struct{})
	go func() { defer close(leaderDone); applyGate(lctx, a, id) }()
	for g.count() == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	waiter := make(chan map[string]any, 1)
	go func() { waiter <- applyGate(context.Background(), a, id) }()
	time.Sleep(100 * time.Millisecond) // let the waiter join the flight
	cancelLeader()
	var once sync.Once
	release := func() { once.Do(func() { close(g.release) }) }
	defer release()
	select {
	case <-leaderDone:
	case <-time.After(2 * time.Second):
		t.Fatal("cancelled leader kept waiting")
	}
	release()
	select {
	case c := <-waiter:
		if _, ok := c["plans"]; !ok {
			t.Errorf("waiter lost the plans after the leader left: %v", c)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("waiter never returned")
	}
}

// A waiter whose own request ends stops waiting and gets the plain gate.
func TestAccessGate_CancelledWaiterReturnsPromptly(t *testing.T) {
	g := &slowGate{fakeGateAsker: fakeGateAsker{answer: gateAnswer(), ok: true}, release: make(chan struct{})}
	defer close(g.release)
	a := &entryAccess{check: &fakeChecker{}, gate: g, provider: accessProviderInfo}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan map[string]any, 1)
	go func() { done <- applyGate(ctx, a, uuid.New().String()) }()
	for g.count() == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	select {
	case c := <-done:
		if _, ok := c["plans"]; ok {
			t.Errorf("a cancelled waiter got plans: %v", c)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("cancelled waiter kept waiting for the provider")
	}
}
