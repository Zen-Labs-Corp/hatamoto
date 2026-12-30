package server

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/render"
)

func TestAsOfWriter(t *testing.T) {
	for code, want := range map[int]int{301: 302, 308: 307, 302: 302, 200: 200, 404: 404} {
		rec := httptest.NewRecorder()
		w := newAsOfWriter(rec)
		w.WriteHeader(code)
		hd := rec.Header()
		if rec.Code != want || hd.Get("Cache-Control") != "no-store" || hd.Get("X-Robots-Tag") != "noindex" || hd.Get("Vary") != "Cookie" {
			t.Errorf("%d: code %d headers %v", code, rec.Code, hd)
		}
	}
	rec := httptest.NewRecorder()
	w := newAsOfWriter(rec)
	if _, err := w.Write([]byte("x")); err != nil || rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("implicit header: %d %v", rec.Code, rec.Header())
	}
}

func TestAsOfDecorate(t *testing.T) {
	a := newAsOfSource(time.Date(2026, 1, 2, 15, 4, 0, 0, time.UTC), time.Time{})
	a.themeNote = "Shown with the built-in theme: <x>"
	r := httptest.NewRequest("GET", "/shop/search?q=a&b=<c>", nil)
	doc := `<html><head><title>t</title></head><body class="home"><form action="/f" method=post><input></form></body></html>`
	out := string(a.decorate(r, []byte(doc)))

	if n := strings.Count(out, `class="hm-asof-bar"`); n != 1 {
		t.Fatalf("bar count = %d in %s", n, out)
	}
	if !strings.Contains(out, `<body class="home"><div class="hm-asof-bar"`) {
		t.Errorf("bar not right after <body>: %s", out)
	}
	for _, want := range []string{
		`role="region" aria-label="Past view"`,
		"2 Jan 2026, 15:04 (UTC)",
		`href="/-/as-of?` + asOfParam + `=off&amp;next=%2Fshop%2Fsearch%3Fq%3Da%26b%3D%3Cc%3E"`,
		"Shown with the built-in theme: &lt;x&gt;",
		"Search shows today's results.",
		"Forms and comments are off while viewing the past.",
		`<form inert data-hm-asof action="/f" method=post><p class="hm-asof-formnote">`,
		`<style data-hm-asof-style>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
	if strings.Index(out, "data-hm-asof-style") > strings.Index(out, "</head>") {
		t.Error("style is not in the head")
	}
	if strings.Contains(out, "History starts") {
		t.Error("clamp line without a clamp")
	}

	clamped := newAsOfSource(a.requested.Add(-48*time.Hour), a.requested.Add(-24*time.Hour))
	if out := string(clamped.decorate(httptest.NewRequest("GET", "/", nil), []byte("<body>x</body>"))); !strings.Contains(out, "History starts on 1 Jan 2026; showing the earliest recorded state.") {
		t.Errorf("clamp note missing: %s", out)
	}

	if got := a.decorate(r, []byte("no body here")); string(got) != "no body here" {
		t.Errorf("body-less document changed: %s", got)
	}
}

func TestAsOfDecoratePreviewPausedLine(t *testing.T) {
	a := newAsOfSource(time.Date(2026, 1, 2, 15, 4, 0, 0, time.UTC), time.Time{})
	doc := []byte(`<html><body></body></html>`)
	r := httptest.NewRequest("GET", "/", nil)
	if strings.Contains(string(a.decorate(r, doc)), "Preview paused") {
		t.Error("paused line without a preview cookie")
	}
	r.AddCookie(&http.Cookie{Name: previewSiteCookie, Value: "x"})
	if !strings.Contains(string(a.decorate(r, doc)), "<p>Preview paused while viewing a past date.</p>") {
		t.Error("no paused line with a preview cookie")
	}
}

func TestAsOfDecorateSteps(t *testing.T) {
	a := newAsOfSource(time.Date(2026, 1, 2, 15, 4, 30, 0, time.UTC), time.Time{})
	prev := time.Date(2026, 1, 2, 14, 0, 0, 123456789, time.UTC)
	next := time.Date(2026, 1, 3, 9, 30, 0, 0, time.UTC)
	a.prev, a.next = &prev, &next
	r := httptest.NewRequest("GET", "/shop?x=1", nil)
	out := string(a.decorate(r, []byte("<body>x</body>")))

	for _, want := range []string{
		"Viewing <strong>2 Jan 2026, 15:04:30 (UTC)</strong>",
		`<a href="/-/as-of?` + asOfParam + `=2026-01-02T14%3A00%3A00.123456789Z&amp;next=%2Fshop%3Fx%3D1">‹ Previous change</a>`,
		`<a href="/-/as-of?` + asOfParam + `=2026-01-03T09%3A30%3A00Z&amp;next=%2Fshop%3Fx%3D1">Next change ›</a>`,
		`">Back to today ×</a>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
	if n := strings.Count(out, `class="hm-asof-bar"`); n != 1 {
		t.Errorf("bar count = %d", n)
	}

	a.prev, a.next = nil, nil
	out = string(a.decorate(r, []byte("<body>x</body>")))
	for _, want := range []string{`<span aria-disabled="true">‹ Previous change</span>`, `<span aria-disabled="true">Next change ›</span>`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
	if strings.Contains(out, "Previous change</a>") || strings.Contains(out, "Next change ›</a>") {
		t.Errorf("step link without a change: %s", out)
	}
	if !strings.Contains(out, "Back to today ×</a>") {
		t.Errorf("back link missing: %s", out)
	}
}

// asOfFixture is a render fixture whose handlers have an as-of gate with one owner session.
func asOfFixture(t *testing.T) (*renderFixture, *http.Cookie, *http.Cookie) {
	t.Helper()
	f := newRenderFixture(t)
	owner := uuid.New()
	g := newTestAsOfGate(map[string]*auth.Claims{"owner": {UserID: owner, Role: "owner"}})
	at := asOfTestNow.Add(-24 * time.Hour)
	src := newAsOfSource(at, time.Time{})
	src.buildEngine = func(*asOfSource) (*render.Engine, error) { return render.New(render.Options{}) }
	g.sources = &asOfCache{now: g.now}
	g.sources.put(strconv.FormatInt(at.UnixNano(), 10)+"|"+defaultThemeKey, src)
	f.h.asOfGate = g
	return f,
		&http.Cookie{Name: asOfCookie, Value: g.sign(at, owner, asOfTestNow.Add(time.Hour))},
		&http.Cookie{Name: auth.SessionCookieName, Value: "owner"}
}

func TestAsOfForRequestLive(t *testing.T) {
	f, _, _ := asOfFixture(t)
	r := httptest.NewRequest("GET", "/about", nil)
	r.Header.Set("Cookie", "a=b")
	w := httptest.NewRecorder()
	h, w2, r2, done := f.h.forRequest(w, r)
	if done || h != f.h || w2 != http.ResponseWriter(w) || r2 != r {
		t.Fatal("a live request must pass through unchanged")
	}
	if n := testing.AllocsPerRun(100, func() { f.h.forRequest(w, r) }); n != 0 {
		t.Errorf("allocs = %v, want 0", n)
	}
}

func TestAsOfRender(t *testing.T) {
	f, asOf, sess := asOfFixture(t)
	f.next = okPage("About")
	w := f.get("/about", func(r *http.Request) { r.AddCookie(asOf); r.AddCookie(sess) })
	if w.Code != 200 || !strings.Contains(w.Body.String(), `class="hm-asof-bar"`) {
		t.Fatalf("status %d, no notice: %s", w.Code, w.Body.String())
	}
	if hd := w.Header(); hd.Get("Cache-Control") != "no-store" || hd.Get("X-Robots-Tag") != "noindex" {
		t.Errorf("headers %v", hd)
	}
	if len(f.cache.sets) != 0 {
		t.Errorf("as-of page was cached: %v", f.cache.sets)
	}

	f.next = func() (*routeResult, pageOutcome, error) {
		return &routeResult{NotFound: true}, pageOutcome{Status: 404}, nil
	}
	w = f.get("/missing", func(r *http.Request) { r.AddCookie(asOf); r.AddCookie(sess) })
	if w.Code != 404 || len(f.notFound) != 0 || len(f.cache.sets) != 0 {
		t.Errorf("404: status %d logged %v cached %v", w.Code, f.notFound, f.cache.sets)
	}

	// The same cookie without the owner session is a live request.
	f.next = okPage("About")
	w = f.get("/about", func(r *http.Request) { r.AddCookie(asOf) })
	if strings.Contains(w.Body.String(), "hm-asof-bar") || len(f.cache.sets) != 1 {
		t.Errorf("visitor with the cookie saw the past view (cache sets %v)", f.cache.sets)
	}
}

func TestAsOfForRequestCopy(t *testing.T) {
	f, asOf, sess := asOfFixture(t)
	r := httptest.NewRequest("GET", "/about", nil)
	r.AddCookie(asOf)
	r.AddCookie(sess)
	h, w, r2, done := f.h.forRequest(httptest.NewRecorder(), r)
	if done || h == f.h || !h.uncached || h.log404 != nil || h.asOfReq == nil {
		t.Fatalf("as-of copy = %+v", h)
	}
	if _, ok := w.(*asOfWriter); !ok || r2 == r {
		t.Error("writer or request not replaced")
	}
	if f.h.uncached || f.h.asOfReq != nil || f.h.log404 == nil {
		t.Error("the shared handlers were modified")
	}
	// A second pass (form page -> catch-all) keeps the copy.
	h2, w2, r3, _ := h.forRequest(w, r2)
	if h2 != h || w2 != w || r3 != r2 {
		t.Error("an as-of request was wrapped twice")
	}
}
