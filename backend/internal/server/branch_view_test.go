package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/branch"
	"hatamoto.dev/core/internal/contentsource"
	"hatamoto.dev/core/internal/previewsite"
)

// countingBranches counts the reads of a fake branch store.
type countingBranches struct {
	fakeBranches
	gets int
}

// Get counts the read, then answers like the fake store.
func (c *countingBranches) Get(ctx context.Context, id uuid.UUID) (*branch.Branch, error) {
	c.gets++
	return c.fakeBranches.Get(ctx, id)
}

// branchViewFixture is a render fixture whose handlers carry a branch gate with one open
// branch, plus the cookies of an editor who views it.
type branchViewFixture struct {
	*renderFixture
	gate    branchTestGate
	reads   *countingBranches
	branch  *branch.Branch
	cookies []*http.Cookie
}

// newBranchViewFixture builds the fixture; the clock of the gate is branchTestNow.
func newBranchViewFixture(t *testing.T) *branchViewFixture {
	t.Helper()
	f := newRenderFixture(t)
	editor := uuid.New()
	b := &branch.Branch{ID: uuid.New(), Name: "Spring <b>", Status: branch.StatusOpen, ChangesetID: 7}
	reads := &countingBranches{fakeBranches: fakeBranches{b.ID: b}}
	g := newTestBranchGate(map[string]*auth.Claims{"editor": {UserID: editor, Role: "editor"}}, nil)
	g.branches = reads
	f.h.branchView = g.branchGate
	return &branchViewFixture{renderFixture: f, gate: g, reads: reads, branch: b, cookies: []*http.Cookie{
		{Name: branchCookie, Value: g.sign(b.ID, editor, branchTestNow.Add(time.Hour))},
		{Name: auth.SessionCookieName, Value: "editor"},
	}}
}

func TestBranchViewForRequestOrderAsOfWins(t *testing.T) {
	f := newBranchViewFixture(t)
	_, siteCookie, _ := previewSiteFixture(t)
	g := newTestPreviewSiteGate(&fakePreviewSites{site: &previewsite.Site{}, state: previewsite.Active})
	f.h.previewSites = g
	pv := &http.Cookie{Name: previewSiteCookie, Value: siteCookie.Value}

	// hm_preview only: the preview-site copy.
	r := httptest.NewRequest("GET", "/about", nil)
	r.AddCookie(pv)
	site := &fakePreviewSites{site: &previewsite.Site{ID: uuid.New(), Name: "Round", ExpiresAt: previewSiteTestNow.Add(time.Hour)}, state: previewsite.Active}
	f.h.previewSites = newTestPreviewSiteGate(site)
	pv.Value = f.h.previewSites.sign(site.site.ID, site.site.ExpiresAt)
	h, _, r2, done := f.h.forRequest(httptest.NewRecorder(), r)
	if _, isBranch := contentsource.From(r2.Context()).(*branchSource); done || h == f.h || isBranch || contentsource.From(r2.Context()) == nil {
		t.Fatalf("preview only: done=%v branch=%v", done, isBranch)
	}

	// hm_branch + hm_preview: the branch wins.
	r = httptest.NewRequest("GET", "/about", nil)
	r.AddCookie(pv)
	for _, c := range f.cookies {
		r.AddCookie(c)
	}
	h, _, r2, done = f.h.forRequest(httptest.NewRecorder(), r)
	if _, isBranch := contentsource.From(r2.Context()).(*branchSource); done || h == f.h || !isBranch {
		t.Fatalf("branch + preview: done=%v branch=%v", done, isBranch)
	}

	// hm_as_of (verified) + hm_branch: the as-of copy, the branch block is never reached.
	af, asOf, sess := asOfFixture(t)
	af.h.branchView = f.h.branchView
	f.reads.gets = 0
	r = httptest.NewRequest("GET", "/about", nil)
	r.AddCookie(asOf)
	r.AddCookie(sess)
	r.AddCookie(f.cookies[0])
	h, _, _, done = af.h.forRequest(httptest.NewRecorder(), r)
	if done || h.asOfReq == nil || h.siteBar != nil || f.reads.gets != 0 {
		t.Errorf("as-of must win: done=%v asOfReq=%v siteBar=%v branch reads=%d", done, h.asOfReq != nil, h.siteBar != nil, f.reads.gets)
	}
}

// A cookie that no longer renders a branch (here: no session) is cleared on the live response.
func TestBranchViewStaleCookieCleared(t *testing.T) {
	f := newBranchViewFixture(t)
	r := httptest.NewRequest("GET", "/about", nil)
	r.AddCookie(f.cookies[0])
	rec := httptest.NewRecorder()
	h, _, _, done := f.h.forRequest(rec, r)
	cs := rec.Result().Cookies()
	if done || h != f.h || len(cs) != 1 || cs[0].Name != branchCookie || cs[0].MaxAge != -1 {
		t.Errorf("stale cookie: done=%v live=%v cookies=%+v", done, h == f.h, cs)
	}
}

func TestBranchViewUncached(t *testing.T) {
	f := newBranchViewFixture(t)
	r := httptest.NewRequest("GET", "/about", nil)
	for _, c := range f.cookies {
		r.AddCookie(c)
	}
	h, w, r2, done := f.h.forRequest(httptest.NewRecorder(), r)
	if done || h == f.h || !h.uncached || h.log404 != nil || h.siteBar == nil || h.asOfReq != nil {
		t.Fatalf("branch copy = %+v", h)
	}
	if _, ok := w.(*asOfWriter); !ok {
		t.Error("writer not wrapped")
	}
	if f.h.uncached || f.h.siteBar != nil || f.h.log404 == nil {
		t.Error("the shared handlers were modified")
	}
	if h2, _, _, _ := h.forRequest(w, r2); h2 != h {
		t.Error("a branch request was wrapped twice")
	}

	f.next = okPage("About")
	rec := f.get("/about", func(r *http.Request) {
		for _, c := range f.cookies {
			r.AddCookie(c)
		}
	})
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, `aria-label="Branch view"`) || !strings.Contains(body, "Spring &lt;b&gt;") {
		t.Fatalf("status %d, no bar: %s", rec.Code, body)
	}
	hd := rec.Header()
	if hd.Get("Cache-Control") != "no-store" || hd.Get("X-Robots-Tag") != "noindex" || !strings.Contains(strings.Join(hd.Values("Vary"), ","), "Cookie") {
		t.Errorf("headers %v", hd)
	}
	if len(f.cache.sets) != 0 || len(f.cache.data) != 0 {
		t.Errorf("branch page was cached: %v", f.cache.sets)
	}
	f.next = func() (*routeResult, pageOutcome, error) {
		return &routeResult{NotFound: true}, pageOutcome{Status: 404, NotFound: true}, nil
	}
	f.get("/missing", func(r *http.Request) {
		for _, c := range f.cookies {
			r.AddCookie(c)
		}
	})
	if len(f.notFound) != 0 || len(f.cache.sets) != 0 {
		t.Errorf("404 logged or cached: %v %v", f.notFound, f.cache.sets)
	}
}

func TestBranchPreviewLinkSetsBranchSource(t *testing.T) {
	f := newBranchViewFixture(t)
	bid := f.branch.ID
	id := uuid.New()
	exp := previewSiteTestNow.Add(time.Hour)
	store := &fakePreviewSites{site: &previewsite.Site{ID: id, Name: "Round", ExpiresAt: exp, BranchID: &bid}, state: previewsite.Active}
	g := newTestPreviewSiteGate(store)
	f.h.previewSites = g
	cookie := &http.Cookie{Name: previewSiteCookie, Value: g.sign(id, exp)}

	r := httptest.NewRequest("GET", "/about", nil)
	r.AddCookie(cookie)
	h, _, r2, done := f.h.forRequest(httptest.NewRecorder(), r)
	if _, ok := contentsource.From(r2.Context()).(*branchSource); done || h == f.h || !ok || !h.uncached {
		t.Fatalf("link copy: done=%v branchSource=%v", done, ok)
	}
	bar := string(h.siteBar(r, []byte(`<html><body><p>x</p></body></html>`)))
	if !strings.Contains(bar, "Branch: <strong>Spring &lt;b&gt;</strong>") || strings.Contains(bar, "/branches/") || !strings.Contains(bar, "/preview/exit") {
		t.Errorf("bar = %s", bar)
	}

	f.branch.Status = branch.StatusMerged
	rec := httptest.NewRecorder()
	r = httptest.NewRequest("GET", "/about", nil)
	r.AddCookie(cookie)
	if _, _, _, done := f.h.forRequest(rec, r); !done || rec.Code != http.StatusGone || !strings.Contains(rec.Body.String(), "This preview has ended") {
		t.Errorf("closed branch: done=%v status=%d", done, rec.Code)
	}

	f.h.branchView = nil
	f.branch.Status = branch.StatusOpen
	rec = httptest.NewRecorder()
	if _, _, _, done := f.h.forRequest(rec, r); !done || rec.Code != http.StatusGone {
		t.Errorf("nil branch gate: done=%v status=%d, want 410", done, rec.Code)
	}
}

func TestBranchViewNoCookieNoGateWork(t *testing.T) {
	f := newBranchViewFixture(t)
	r := httptest.NewRequest("GET", "/about", nil)
	r.Header.Set("Cookie", "a=b; "+auth.SessionCookieName+"=editor")
	h, w, r2, done := f.h.forRequest(httptest.NewRecorder(), r)
	if done || h != f.h || r2 != r || w == nil {
		t.Fatal("a request without the branch cookie must pass through")
	}
	if *f.gate.validations != 0 || f.reads.gets != 0 {
		t.Errorf("gate work without a cookie: sessions=%d reads=%d", *f.gate.validations, f.reads.gets)
	}
}
