package server

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/render"
)

func TestRenderTrackingQueryShareCache(t *testing.T) {
	f := newRenderFixture(t)
	f.next = stablePage("About")
	f.advance(2 * time.Second)

	bare := f.get("/about")
	etag := bare.Header().Get("ETag")
	if bare.Code != 200 || etag == "" {
		t.Fatalf("bare: %d ETag=%q", bare.Code, etag)
	}
	w := f.get("/about?utm_source=a&utm_medium=b")
	if f.resolves != 1 || len(f.cache.sets) != 1 {
		t.Fatalf("resolves=%d sets=%v, want a cache hit", f.resolves, f.cache.sets)
	}
	if w.Body.String() != bare.Body.String() {
		t.Error("body differs from the bare page")
	}
	if got := w.Header().Get("ETag"); got != etag {
		t.Errorf("ETag = %q, want %q", got, etag)
	}
	cond := f.conditionalGet(http.MethodGet, "/about?UTM_Source=x&gclid=1", map[string]string{
		"If-None-Match": strings.TrimPrefix(etag, "W/"),
	})
	if cond.Code != http.StatusNotModified {
		t.Errorf("conditional status = %d, want 304", cond.Code)
	}
}

func TestRenderTrackingQueryMixed(t *testing.T) {
	f := newRenderFixture(t)
	f.next = okPage("About")
	f.get("/about?q=foo&utm_source=x")
	f.get("/about?foo=1&utm_source=x")
	if len(f.cache.sets) != 0 {
		t.Errorf("real query params were stored: %v", f.cache.sets)
	}

	p := pagedFixture(t, true)
	p.get("/news?utm_source=x&page=2")
	if len(p.cache.sets) != 1 || !strings.HasSuffix(p.cache.sets[0], ":/news?page=2") {
		t.Fatalf("sets = %v", p.cache.sets)
	}
	p.get("/news?page=2")
	if p.resolves != 1 {
		t.Errorf("?page=2 must hit the entry stored via utm (resolves=%d)", p.resolves)
	}

	n := pagedFixture(t, false)
	n.get("/about?utm_source=x&page=2")
	if len(n.cache.sets) != 0 {
		t.Errorf("a page without a paged loop was stored: %v", n.cache.sets)
	}
}

func TestRenderTrackingQueryNoEcho(t *testing.T) {
	srv, _ := newTypesServer(t, &form.Form{Name: "Enquire", Fields: []form.FormField{
		{ID: "c", Type: form.FieldTypeText, Name: "campaign", Label: "Campaign", Position: 1,
			Prefill: &form.PrefillSpec{Param: "utm_campaign"}},
	}})
	f := newRenderFixture(t)
	f.next = okPage("Enquire")
	f.h.buildView = func(ctx context.Context, r *http.Request, rr *routeResult) (*render.PageView, error) {
		v := pageViewFromRoute(rr, "https://x.io", requestPath(r))
		v.Site = render.SiteView{Name: "Fixture Site"}
		v.Params = withoutTracking(r.URL.Query())
		v.Sections = []render.Section{{Type: "contact_form", Content: map[string]any{"form_slug": "t"}}}
		v.Forms = srv.formsForSections(ctx, v.Sections, v.Params)
		return v, nil
	}

	w := f.get("/enquire?utm_campaign=spring")
	if strings.Contains(w.Body.String(), "spring") {
		t.Error("response echoes the tracking value")
	}
	if len(f.cache.sets) != 1 {
		t.Fatalf("sets = %v, want 1", f.cache.sets)
	}
	for k, b := range f.cache.data {
		if bytes.Contains(b, []byte("spring")) {
			t.Errorf("stored entry %s has the tracking value", k)
		}
	}
	bare := f.get("/enquire")
	if f.resolves != 1 || bare.Body.String() != w.Body.String() {
		t.Errorf("bare request must hit with the same body (resolves=%d)", f.resolves)
	}
}

func TestRenderTrackingQueryPrefillStillUncached(t *testing.T) {
	srv, _ := newTypesServer(t, &form.Form{Name: "Enquire", Fields: []form.FormField{
		{ID: "d", Type: form.FieldTypeDate, Name: "date", Label: "Date", Position: 1,
			Prefill: &form.PrefillSpec{Param: "date"}},
	}})
	f := newRenderFixture(t)
	f.next = okPage("Enquire")
	f.h.buildView = func(ctx context.Context, r *http.Request, rr *routeResult) (*render.PageView, error) {
		v := pageViewFromRoute(rr, "https://x.io", requestPath(r))
		v.Site = render.SiteView{Name: "Fixture Site"}
		v.Params = withoutTracking(r.URL.Query())
		v.Sections = []render.Section{{Type: "contact_form", Content: map[string]any{"form_slug": "t"}}}
		v.Forms = srv.formsForSections(ctx, v.Sections, v.Params)
		return v, nil
	}
	w := f.get("/enquire?date=2027-05-01&utm_source=x")
	if !strings.Contains(w.Body.String(), `value="2027-05-01"`) || len(f.cache.sets) != 0 {
		t.Errorf("date prefill: sets=%v", f.cache.sets)
	}
}

func TestRenderTrackingQueryGated(t *testing.T) {
	chk := &fakeChecker{}
	f := accessFixture(t, chk, accessProviderInfo)
	bare := f.get(accessGatedPage)
	a := f.get(accessGatedPage + "?utm_source=x")
	b := f.get(accessGatedPage + "?utm_source=x")
	if f.resolves != 3 || len(f.cache.sets) != 0 {
		t.Fatalf("resolves=%d sets=%v, want 3 and none", f.resolves, f.cache.sets)
	}
	want := bare.Header().Get("Cache-Control")
	if a.Header().Get("Cache-Control") != want || b.Header().Get("Cache-Control") != want {
		t.Errorf("Cache-Control %q / %q, want %q", a.Header().Get("Cache-Control"), b.Header().Get("Cache-Control"), want)
	}
}

func TestRenderTrackingQueryRedirectKeepsQuery(t *testing.T) {
	f := newRenderFixture(t)
	f.next = func() (*routeResult, pageOutcome, error) {
		return &routeResult{Redirect: &redirectHit{Target: "/new", Status: 301, KeepQuery: true}}, pageOutcome{Status: 200}, nil
	}
	w := f.get("/old?utm_source=x&a=1")
	if w.Code != 301 || w.Header().Get("Location") != "/new?utm_source=x&a=1" {
		t.Fatalf("got %d %q", w.Code, w.Header().Get("Location"))
	}
}
