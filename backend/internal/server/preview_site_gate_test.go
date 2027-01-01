package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/previewsite"
)

var previewSiteTestNow = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

type fakePreviewSites struct {
	site       *previewsite.Site
	state      previewsite.State
	opens      int
	attempts   map[string]int
	attemptErr error
}

func (f *fakePreviewSites) Get(context.Context, uuid.UUID) (*previewsite.Site, previewsite.State, error) {
	return f.site, f.state, nil
}

func (f *fakePreviewSites) Resolve(context.Context, string) (*previewsite.Site, previewsite.State, error) {
	return f.site, f.state, nil
}

func (f *fakePreviewSites) RecordOpen(context.Context, uuid.UUID) (bool, error) {
	f.opens++
	return f.opens == 1, nil
}

func newTestPreviewSiteGate(store previewSiteStore) *previewSiteGate {
	return &previewSiteGate{
		key:    previewKeyFor("test-secret", "hatamoto/preview-site"),
		store:  store,
		secure: func(*http.Request) bool { return false },
		now:    func() time.Time { return previewSiteTestNow },
		colsQuery: func(context.Context) ([]string, error) {
			return []string{"id", "status", "published_at", "updated_at"}, nil
		},
		siteName: func(context.Context) string { return "Acme" },
		loc:      func(context.Context) *time.Location { return time.UTC },
	}
}

func previewSiteRequest(cookie string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	if cookie != "" {
		r.AddCookie(&http.Cookie{Name: previewSiteCookie, Value: cookie})
	}
	return r
}

func TestPreviewSiteSignParse(t *testing.T) {
	g := newTestPreviewSiteGate(nil)
	id := uuid.New()
	exp := previewSiteTestNow.Add(time.Hour)
	tok := g.sign(id, exp)
	gotID, gotExp, ok := g.parse(tok)
	if !ok || gotID != id || !gotExp.Equal(exp) {
		t.Fatalf("round trip = %v %v %v", gotID, gotExp, ok)
	}
	enc, sig, _ := strings.Cut(tok, ".")
	// Swap a character for a different one: a fixed "AA" suffix equals the real
	// value about once in 4096 runs, which made this test flaky.
	flip := func(s string, i int) string {
		c := byte('A')
		if s[i] == c {
			c = 'B'
		}
		return s[:i] + string(c) + s[i+1:]
	}
	for name, bad := range map[string]string{
		"tampered mac":  enc + "." + flip(sig, 0),
		"tampered body": flip(enc, 0) + "." + sig,
		"expired":       g.sign(id, previewSiteTestNow.Add(-time.Second)),
		"no dot":        enc,
		"garbage":       "!!!.???",
		"empty":         "",
	} {
		if _, _, ok := g.parse(bad); ok {
			t.Errorf("%s: parsed", name)
		}
	}
}

func TestPreviewSiteVerify(t *testing.T) {
	g := newTestPreviewSiteGate(nil)
	if g.verify(previewSiteRequest("")) {
		t.Error("no cookie verified")
	}
	if !g.verify(previewSiteRequest(g.sign(uuid.New(), previewSiteTestNow.Add(time.Hour)))) {
		t.Error("valid cookie refused")
	}
	var nilGate *previewSiteGate
	if nilGate.verify(previewSiteRequest("x")) {
		t.Error("nil gate verified")
	}
}

func TestPreviewSitePresent(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.AddCookie(&http.Cookie{Name: "hm_theme_preview", Value: "x"})
	if previewSitePresent(r) {
		t.Error("theme preview cookie matched")
	}
	r.AddCookie(&http.Cookie{Name: previewSiteCookie, Value: "x"})
	if !previewSitePresent(r) {
		t.Error("cookie not found")
	}
	plain := httptest.NewRequest(http.MethodGet, "/", nil)
	plain.AddCookie(&http.Cookie{Name: "session", Value: "x"})
	if n := testing.AllocsPerRun(100, func() { previewSitePresent(plain) }); n != 0 {
		t.Errorf("allocs = %v", n)
	}
}

func TestPreviewSiteRequestSource(t *testing.T) {
	id := uuid.New()
	exp := previewSiteTestNow.Add(24 * time.Hour)
	store := &fakePreviewSites{site: &previewsite.Site{ID: id, Name: "Round one", ExpiresAt: exp, IncludeDrafts: true}, state: previewsite.Active}
	g := newTestPreviewSiteGate(store)
	cookie := g.sign(id, exp)

	src, bar, ended, ok := g.requestSource(previewSiteRequest(cookie))
	if !ok || ended || src.Relation("hatamoto_entities") == "" || bar.site != "Acme" || !bar.expires.Equal(exp) {
		t.Fatalf("active: %+v %+v %v %v", src, bar, ended, ok)
	}
	if bar.comments {
		t.Error("a site with comments off shows the Comment button")
	}
	if !src.ReadOnly() || len(src.Tables()) != 1 || src.Relation("hatamoto_pages") != "" {
		t.Errorf("source shape: %v %v", src.ReadOnly(), src.Tables())
	}
	if _, has := src.At(); has {
		t.Error("preview source is not a point in time")
	}

	store.site = &previewsite.Site{ID: id, Name: "Round one", ExpiresAt: exp, AllowComments: true}
	src, bar, _, ok = g.requestSource(previewSiteRequest(cookie))
	if !ok || !bar.comments || len(src.Tables()) != 0 || src.Relation("hatamoto_entities") != "" || !src.ReadOnly() {
		t.Errorf("no drafts: %+v %v", src, ok)
	}

	for _, st := range []previewsite.State{previewsite.Ended, previewsite.Unknown} {
		store.state = st
		if _, _, ended, ok := g.requestSource(previewSiteRequest(cookie)); !ended || ok {
			t.Errorf("state %v: ended=%v ok=%v", st, ended, ok)
		}
	}

	if _, _, ended, ok := g.requestSource(previewSiteRequest(cookie + "x")); ended || ok {
		t.Errorf("bad signature: ended=%v ok=%v", ended, ok)
	}
	if _, _, ended, ok := g.requestSource(previewSiteRequest("")); ended || ok {
		t.Errorf("no cookie: ended=%v ok=%v", ended, ok)
	}
	var nilGate *previewSiteGate
	if _, _, ended, ok := nilGate.requestSource(previewSiteRequest(cookie)); ended || ok {
		t.Errorf("nil gate: ended=%v ok=%v", ended, ok)
	}
}

func TestPreviewSiteCookies(t *testing.T) {
	g := newTestPreviewSiteGate(nil)
	exp := previewSiteTestNow.Add(time.Hour)
	w := httptest.NewRecorder()
	g.setCookie(w, previewSiteRequest(""), uuid.New(), exp)
	c := w.Result().Cookies()[0]
	if c.Name != previewSiteCookie || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || !c.Expires.Equal(exp) {
		t.Errorf("set cookie = %+v", c)
	}
	w = httptest.NewRecorder()
	g.clearCookie(w, previewSiteRequest(""))
	if c := w.Result().Cookies()[0]; c.MaxAge >= 0 {
		t.Errorf("clear cookie = %+v", c)
	}
}

func (f *fakePreviewSites) AllowPasswordAttempt(_ context.Context, token string) (bool, error) {
	if f.attemptErr != nil {
		return false, f.attemptErr
	}
	if f.attempts == nil {
		f.attempts = map[string]int{}
	}
	f.attempts[token]++
	return f.attempts[token] <= 10, nil
}
