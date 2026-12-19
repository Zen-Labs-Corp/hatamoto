package server

import (
	"bytes"
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/siteaccess"
)

const kitNoticeDoc = `<!doctype html><html><head><title>t</title></head><body>` +
	`<header><form role="search" action="/search"></form></header>` +
	`<main><section data-hm-section="s1" data-hm-type="contact"><form action="/forms/contact/submit"></form></section></main></body></html>`

func fetchPath(t *testing.T, src *staticSource, path string) (int, string) {
	t.Helper()
	var body bytes.Buffer
	resp, err := src.Fetch(context.Background(), path, &body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.Status, body.String()
}

func TestKitExportNoticeOnFormSection(t *testing.T) {
	f := newStaticRenderFixture(t, false)
	f.h.engine = staticPageEngine{doc: kitNoticeDoc}
	s := &Server{router: http.HandlerFunc(f.h.handleRenderCatchAll)}
	base, _ := url.Parse(testStaticSite)
	kit := &staticSource{s: s, base: base, notices: true}

	_, first := fetchPath(t, kit, "/about")
	if !strings.Contains(first, liveNoticeHTML+`<section data-hm-section="s1"`) {
		t.Fatalf("no notice before the section\n%s", first)
	}
	if n := strings.Count(first, "hm-export-notice\""); n != 1 {
		t.Errorf("notices = %d, want 1 (the header search form gets none)", n)
	}
	// The second fetch is a page-cache hit and must match the first.
	if _, second := fetchPath(t, kit, "/about"); second != first {
		t.Error("second kit fetch differs from the first")
	}
	// A plain export never carries a notice, and the cache holds none.
	if _, plain := fetchPath(t, &staticSource{s: s, base: base}, "/about"); strings.Contains(plain, "hm-export-notice") {
		t.Errorf("plain export has a notice\n%s", plain)
	}
}

func TestKitExportSearchNote(t *testing.T) {
	s := &Server{router: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><head></head><body><main>r</main></body></html>`))
	})}
	base, _ := url.Parse(testStaticSite)
	_, got := fetchPath(t, &staticSource{s: s, base: base, notices: true}, "/search")
	want := `<html><head>` + noticeStyle + `</head><body><main>` + searchNoticeHTML + `r</main></body></html>`
	if got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
}

func TestKitExportPassThrough(t *testing.T) {
	const page = `<main><form action="/f"></form></main>`
	for _, tc := range []struct {
		name, ct string
		status   int
	}{
		{"png", "image/png", http.StatusOK},
		{"not found", "text/html; charset=utf-8", http.StatusNotFound},
	} {
		s := &Server{router: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", tc.ct)
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(page))
		})}
		base, _ := url.Parse(testStaticSite)
		status, got := fetchPath(t, &staticSource{s: s, base: base, notices: true}, "/x")
		if status != tc.status || got != page {
			t.Errorf("%s: status %d body %q, want %d unchanged", tc.name, status, got, tc.status)
		}
	}
}

func TestKitExportSourceSiteInclude(t *testing.T) {
	s := &Server{cfg: &config.Config{}, accessSettings: func(context.Context) (siteaccess.Settings, error) {
		return siteaccess.Settings{Mode: siteaccess.ModeOpen}, nil
	}}
	s.cfg.PublicSite.BaseURL = "https://example.com"
	site, err := s.ExportSource(context.Background()).Site(context.Background())
	if err != nil || len(site.Include) != 0 {
		t.Fatalf("plain: include = %v, err = %v", site.Include, err)
	}
	site, err = s.KitExportSource(context.Background()).Site(context.Background())
	if err != nil || len(site.Include) != 1 || site.Include[0] != "/search" {
		t.Fatalf("kit: include = %v, err = %v", site.Include, err)
	}
}
