package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/contentsource"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/previewsite"
	"hatamoto.dev/core/internal/render"
)

func TestPreviewSiteBarDecorate(t *testing.T) {
	b := previewBar{site: `Acme <b>`, expires: time.Date(2026, 3, 9, 23, 0, 0, 0, time.UTC), loc: time.UTC}
	r := httptest.NewRequest("GET", "/shop", nil)
	doc := `<html><head><title>t</title></head><body class="home"><form action="/f" method=post><input></form></body></html>`
	out := string(b.decorate(r, []byte(doc)))
	for _, want := range []string{
		`<body class="home"><div class="hm-pvsite-bar" role="region" aria-label="Preview">`,
		`Preview of <strong>Acme &lt;b&gt;</strong>, expires 9 Mar 2026`,
		`<a href="/preview/exit">Exit preview</a>`,
		`<style data-hm-pvsite-style>`,
		`<form inert data-hm-pvsite action="/f" method=post><p class="hm-pvsite-formnote">`,
		`Forms are off in this preview.`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
	if strings.Index(out, "<style") > strings.Index(out, "</head>") {
		t.Error("style is not before </head>")
	}
	if strings.Contains(out, "live results") {
		t.Error("search notice on a normal page")
	}
	search := string(b.decorate(httptest.NewRequest("GET", "/search?q=a", nil), []byte(doc)))
	if !strings.Contains(search, "Search shows live results.") {
		t.Error("no search notice")
	}
	if bare := `<p>no body</p>`; string(b.decorate(r, []byte(bare))) != bare {
		t.Error("a document without a body changed")
	}
}

func TestPreviewSiteBarComments(t *testing.T) {
	b := previewBar{site: "Acme", expires: time.Date(2026, 3, 9, 23, 0, 0, 0, time.UTC), loc: time.UTC}
	r := httptest.NewRequest("GET", "/shop", nil)
	doc := []byte(`<html><head></head><body><p>x</p></body></html>`)
	off := string(b.decorate(r, doc))
	if strings.Contains(off, "data-hm-pin-toggle") || strings.Contains(off, "/-/preview/pin.js") {
		t.Errorf("comments off still shows the pin layer: %s", off)
	}
	b.comments = true
	on := string(b.decorate(r, doc))
	for _, want := range []string{
		`<button type="button" data-hm-pin-toggle aria-pressed="false">Comment</button>`,
		`<script src="/-/preview/pin.js" defer></script>`,
	} {
		if !strings.Contains(on, want) {
			t.Errorf("missing %q in %s", want, on)
		}
	}
}

func TestPreviewSiteWriteEnded(t *testing.T) {
	g := newTestPreviewSiteGate(nil)
	w := httptest.NewRecorder()
	g.writeEnded(w, httptest.NewRequest("GET", "/", nil))
	hd := w.Header()
	if w.Code != 410 || hd.Get("Cache-Control") != "no-store" || hd.Get("X-Robots-Tag") != "noindex" || hd.Get("Referrer-Policy") != "no-referrer" {
		t.Errorf("status %d headers %v", w.Code, hd)
	}
	for _, want := range []string{"<title>This preview has ended</title>", `<meta name="robots" content="noindex">`, "<h1>This preview has ended</h1>", "Ask the person who shared the link for a new one."} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("missing %q", want)
		}
	}
	if c := w.Result().Cookies(); len(c) != 1 || c[0].Name != previewSiteCookie || c[0].MaxAge >= 0 {
		t.Errorf("cookie not cleared: %v", c)
	}
}

// previewSiteFixture is a render fixture whose handlers have a preview gate with one active site.
func previewSiteFixture(t *testing.T) (*renderFixture, *http.Cookie, *fakePreviewSites) {
	t.Helper()
	f := newRenderFixture(t)
	id := uuid.New()
	exp := previewSiteTestNow.Add(24 * time.Hour)
	store := &fakePreviewSites{site: &previewsite.Site{ID: id, Name: "Round one", ExpiresAt: exp, IncludeDrafts: true}, state: previewsite.Active}
	g := newTestPreviewSiteGate(store)
	f.h.previewSites = g
	return f, &http.Cookie{Name: previewSiteCookie, Value: g.sign(id, exp)}, store
}

func TestPreviewSiteForRequestCopy(t *testing.T) {
	f, cookie, store := previewSiteFixture(t)
	r := httptest.NewRequest("GET", "/about", nil)
	r.AddCookie(cookie)
	h, w, r2, done := f.h.forRequest(httptest.NewRecorder(), r)
	if done || h == f.h || !h.uncached || h.log404 != nil || h.siteBar == nil || h.asOfReq != nil {
		t.Fatalf("preview copy = %+v", h)
	}
	if _, ok := w.(*asOfWriter); !ok || contentsource.From(r2.Context()) == nil || !contentsource.ReadOnly(r2.Context()) {
		t.Error("writer or content source not set")
	}
	if f.h.uncached || f.h.siteBar != nil || f.h.log404 == nil {
		t.Error("the shared handlers were modified")
	}
	// A second pass (form page -> catch-all) keeps the copy.
	if h2, _, _, _ := h.forRequest(w, r2); h2 != h {
		t.Error("a preview request was wrapped twice")
	}

	store.state = previewsite.Ended
	rec := httptest.NewRecorder()
	r = httptest.NewRequest("GET", "/about", nil)
	r.AddCookie(cookie)
	if _, _, _, done := f.h.forRequest(rec, r); !done || rec.Code != http.StatusGone {
		t.Errorf("ended: done=%v status=%d", done, rec.Code)
	}
}

func TestPreviewSiteRender(t *testing.T) {
	f, cookie, _ := previewSiteFixture(t)
	f.next = okPage("About")
	w := f.get("/about", func(r *http.Request) { r.AddCookie(cookie) })
	if w.Code != 200 || !strings.Contains(w.Body.String(), `class="hm-pvsite-bar"`) {
		t.Fatalf("status %d, no bar: %s", w.Code, w.Body.String())
	}
	hd := w.Header()
	if hd.Get("Cache-Control") != "no-store" || hd.Get("X-Robots-Tag") != "noindex" || !strings.Contains(strings.Join(hd.Values("Vary"), ","), "Cookie") {
		t.Errorf("headers %v", hd)
	}
	if len(f.cache.sets) != 0 {
		t.Errorf("preview page was cached: %v", f.cache.sets)
	}
}

func TestPreviewSiteAsOfWins(t *testing.T) {
	f, asOf, sess := asOfFixture(t)
	_, cookie, _ := previewSiteFixture(t)
	g := newTestPreviewSiteGate(&fakePreviewSites{site: &previewsite.Site{AllowComments: true}, state: previewsite.Active})
	f.h.previewSites = g
	f.next = okPage("About")
	w := f.get("/about", func(r *http.Request) { r.AddCookie(asOf); r.AddCookie(sess); r.AddCookie(cookie) })
	body := w.Body.String()
	if !strings.Contains(body, `class="hm-asof-bar"`) || strings.Contains(body, "hm-pvsite-bar") ||
		strings.Contains(body, "data-hm-pin-toggle") || strings.Contains(body, "/-/preview/pin.js") {
		t.Fatalf("as-of must win: %s", body)
	}
	if !strings.Contains(body, "Preview paused while viewing a past date.") {
		t.Errorf("no paused line: %s", body)
	}
}

func TestPreviewSiteDraftRenderWithoutTracking(t *testing.T) {
	render.SetConsent(func(context.Context, string) (render.ConsentConfig, bool) {
		return render.ConsentConfig{Version: "test", Title: "Consent"}, true
	})
	render.SetTags(func(context.Context) (render.TagsConfig, bool) {
		return render.TagsConfig{Noscript: `<iframe src="https://www.googletagmanager.com/ns.html?id=GTM-TEST"></iframe>`}, true
	})
	t.Cleanup(func() { render.SetConsent(nil); render.SetTags(nil) })
	f, cookie, _ := previewSiteFixture(t)
	f.next = func() (*routeResult, pageOutcome, error) {
		page := pageResponse("Draft page")
		page.Entity.Status = entity.StatusDraft
		return &routeResult{Page: page, Kind: resolveKindEntity}, pageOutcome{Status: 200}, nil
	}
	// Shared previews render drafts through the public renderer, without the editor Preview flag.
	for _, path := range []string{"/draft-page", "/missing"} {
		if path == "/missing" {
			f.next = func() (*routeResult, pageOutcome, error) {
				return &routeResult{NotFound: true}, pageOutcome{Status: 404, NotFound: true}, nil
			}
		}
		w := f.get(path, func(r *http.Request) { r.AddCookie(cookie) })
		wantStatus := 200
		if path == "/missing" {
			wantStatus = 404
		}
		if w.Code != wantStatus {
			t.Fatalf("status %d", w.Code)
		}
		for _, tag := range []string{"hm-track.js", "hm-consent.js", "hm-tags.js", "ns.html"} {
			if strings.Contains(w.Body.String(), tag) {
				t.Errorf("%s carries %s", path, tag)
			}
		}
	}
}
