package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/contentsource"
	"hatamoto.dev/core/internal/render"
)

func TestExportAsOfFromEmpty(t *testing.T) {
	if exportAsOfFrom(context.Background()) != nil {
		t.Fatal("background context carries an as-of source")
	}
}

func TestAsOfExportForcedByContext(t *testing.T) {
	f, _, _ := asOfFixture(t)
	src := newAsOfSource(asOfTestNow.Add(-24*time.Hour), time.Time{})
	src.buildEngine = func(*asOfSource) (*render.Engine, error) { return render.New(render.Options{}) }

	// Cookies, headers and the query naming as-of never force the export branch.
	r := httptest.NewRequest("GET", "/about?as_of=2026-01-01&when=2026-01-01", nil)
	r.Header.Set("Hatamoto-As-Of", "2026-01-01")
	r.AddCookie(&http.Cookie{Name: asOfCookie, Value: "x"})
	w := httptest.NewRecorder()
	h, w2, r2, done := f.h.forRequest(w, r)
	if done || h != f.h || w2 != http.ResponseWriter(w) || r2 != r {
		t.Fatal("a request without the context key must pass through unchanged")
	}

	r = httptest.NewRequest("GET", "/about", nil)
	r = r.WithContext(context.WithValue(r.Context(), exportAsOfKey{}, src))
	h, w3, r3, done := f.h.forRequest(httptest.NewRecorder(), r)
	if done || h == f.h || !h.uncached || h.log404 != nil || h.asOfReq != src || !h.asOfPlain {
		t.Fatalf("forced copy = %+v", h)
	}
	if _, ok := w3.(*asOfWriter); !ok || contentsource.From(r3.Context()) != contentsource.Source(src) {
		t.Error("writer or content source not set")
	}
	if f.h.asOfPlain || f.h.asOfReq != nil {
		t.Error("the shared handlers were modified")
	}
}

func TestAsOfExportEngineFailure(t *testing.T) {
	f, _, _ := asOfFixture(t)
	src := newAsOfSource(asOfTestNow.Add(-time.Hour), time.Time{})
	src.buildEngine = func(*asOfSource) (*render.Engine, error) { return nil, context.Canceled }
	r := httptest.NewRequest("GET", "/about", nil)
	r = r.WithContext(context.WithValue(r.Context(), exportAsOfKey{}, src))
	w := httptest.NewRecorder()
	if _, _, _, done := f.h.forRequest(w, r); !done || w.Code != http.StatusInternalServerError {
		t.Fatalf("done/status = %v/%d, want a 500 and no live fallback", done, w.Code)
	}
}

func TestAsOfSeedPaths(t *testing.T) {
	got := asOfSeedPaths("https://example.test", []string{
		"https://example.test/pricing",
		"https://example.test/about?x=1",
		"https://other.test/elsewhere",
	})
	for _, want := range []string{"/pricing", "/"} {
		if !slices.Contains(got, want) {
			t.Errorf("seeds %v lack %s", got, want)
		}
	}
	for _, p := range got {
		switch p {
		case "/robots.txt", "/sitemap.xml", "/llms.txt", "/feed.xml", "/elsewhere", "/about":
			t.Errorf("seeds contain %s", p)
		}
		if strings.Contains(p, "?") {
			t.Errorf("seed with a query: %s", p)
		}
	}
}

func TestBeforeRetention(t *testing.T) {
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	one := 1
	if !beforeRetention(now, now.AddDate(-3, 0, 0), &one) {
		t.Error("three years back is outside a one-year retention")
	}
	if beforeRetention(now, now.AddDate(0, -6, 0), &one) {
		t.Error("six months back is inside a one-year retention")
	}
	if beforeRetention(now, now.AddDate(-30, 0, 0), nil) {
		t.Error("nil retention keeps everything")
	}
}

func TestIsGeneratedSiteFile(t *testing.T) {
	for _, p := range []string{"/robots.txt", "/sitemap.xml", "/sitemap-page.xml", "/llms.txt", "/feed.xml"} {
		if !isGeneratedSiteFile(p) {
			t.Errorf("%s is a generated file", p)
		}
	}
	for _, p := range []string{"/", "/pricing", "/sitemap", "/sitemap-guide"} {
		if isGeneratedSiteFile(p) {
			t.Errorf("%s is a page", p)
		}
	}
}
