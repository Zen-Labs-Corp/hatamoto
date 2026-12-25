package server

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/agents"
	"hatamoto.dev/core/internal/entity"
)

const (
	uaGPT     = "GPTBot/1.1"
	uaFirefox = "Mozilla/5.0 (X11; Linux x86_64) Firefox/140.0"
)

// withCrawler turns the crawler gate on (or off) for the fixture. The sheet is
// "# <name>\n" so a test can tell it from the page.
func (f *renderFixture) withCrawler(on *bool) {
	f.h.crawler = &crawlerServe{
		on:    func(context.Context) bool { return *on },
		match: agents.Default().Match,
		build: func(_ *http.Request, e *entity.Entity) (string, error) { return "# " + e.Name + "\n", nil },
	}
}

// crawlerEntityPage is a stable page of the given schema whose switch is sw.
func crawlerEntityPage(name, schema string, sw bool) func() (*routeResult, pageOutcome, error) {
	attrs := `{"page_sections":[],"seo":{"crawler_version":false}}`
	if sw {
		attrs = `{"page_sections":[],"seo":{"crawler_version":true}}`
	}
	p := &PublicPageResponse{
		Entity: &entity.Entity{
			ID: uuid.New(), Name: name, Schema: &entity.EntitySchema{Slug: schema},
			Attributes: jsontext.Value(attrs),
		},
		Meta: PageMeta{Title: name},
	}
	return func() (*routeResult, pageOutcome, error) {
		return &routeResult{Page: p, Kind: resolveKindEntity}, pageOutcome{Status: 200}, nil
	}
}

func switchedPostPage(name string) func() (*routeResult, pageOutcome, error) {
	return crawlerEntityPage(name, "post", true)
}

func (f *renderFixture) crawlerGet(method, path, ua string, mut ...func(*http.Request)) *httptest.ResponseRecorder {
	return f.get(path, append([]func(*http.Request){func(r *http.Request) {
		r.Method = method
		r.Header.Set("User-Agent", ua)
	}}, mut...)...)
}

func hasVary(w *httptest.ResponseRecorder, token string) bool {
	for _, v := range w.Header().Values("Vary") {
		for _, p := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(p), token) {
				return true
			}
		}
	}
	return false
}

func assertSheet(t *testing.T, label string, w *httptest.ResponseRecorder, body string) {
	t.Helper()
	if w.Code != 200 {
		t.Fatalf("%s: status %d", label, w.Code)
	}
	hd := w.Header()
	if got := hd.Get("Content-Type"); got != "text/markdown; charset=utf-8" {
		t.Errorf("%s: Content-Type %q", label, got)
	}
	if got := hd.Get("Cache-Control"); got != cacheGated {
		t.Errorf("%s: Cache-Control %q", label, got)
	}
	if got := hd.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("%s: nosniff %q", label, got)
	}
	if !hasVary(w, "User-Agent") {
		t.Errorf("%s: Vary %q lacks User-Agent", label, hd.Values("Vary"))
	}
	if w.Body.String() != body {
		t.Errorf("%s: body %q, want %q", label, w.Body.String(), body)
	}
}

func assertPage(t *testing.T, label string, w *httptest.ResponseRecorder) {
	t.Helper()
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
		t.Errorf("%s: status %d type %q, want the HTML page", label, w.Code, w.Header().Get("Content-Type"))
	}
}

func TestCrawlerServesSheetToAICrawlers(t *testing.T) {
	on := true
	f := newRenderFixture(t)
	f.withCrawler(&on)
	f.next = switchedPostPage("Facts")

	for _, ua := range []string{uaGPT, "PerplexityBot/1.0", "ChatGPT-User/1.0"} {
		assertSheet(t, "GET "+ua, f.crawlerGet("GET", "/p", ua), "# Facts\n")
	}
	head := f.crawlerGet("HEAD", "/p", uaGPT)
	if head.Body.Len() != 0 {
		t.Errorf("HEAD body %q", head.Body.String())
	}
	assertSheet(t, "HEAD", head, "")
	if got := head.Header().Get("Content-Length"); got != "8" {
		t.Errorf("HEAD Content-Length %q, want 8", got)
	}
	if len(f.cache.sets) != 0 {
		t.Errorf("the sheet was stored: %v", f.cache.sets)
	}
}

func TestCrawlerOthersGetThePage(t *testing.T) {
	on := true
	f := newRenderFixture(t)
	f.withCrawler(&on)
	f.next = switchedPostPage("Facts")

	for _, tc := range []struct{ method, ua string }{
		{"GET", uaFirefox}, {"GET", "Googlebot/2.1"}, {"GET", "facebookexternalhit/1.1"},
		{"GET", ""}, {"POST", uaGPT},
	} {
		w := f.crawlerGet(tc.method, "/p", tc.ua)
		assertPage(t, tc.method+" "+tc.ua, w)
		if !hasVary(w, "User-Agent") {
			t.Errorf("%s %q: page of a switched post lacks Vary: User-Agent (%q)", tc.method, tc.ua, w.Header().Values("Vary"))
		}
	}
}

func TestCrawlerSheetNotServed(t *testing.T) {
	on := true
	f := newRenderFixture(t)
	f.withCrawler(&on)

	f.next = switchedPostPage("Facts")
	assertPage(t, "query", f.crawlerGet("GET", "/p?x=1", uaGPT))
	assertPage(t, "uncached request", f.crawlerGet("GET", "/p", uaGPT, func(r *http.Request) {
		*r = *r.WithContext(withUncachedRequest(r.Context()))
	}))
	assertSheet(t, "tracking query only", f.crawlerGet("GET", "/p?utm_source=x", uaGPT), "# Facts\n")

	f.next = crawlerEntityPage("Facts", "post", false)
	assertPage(t, "switch off", f.crawlerGet("GET", "/off", uaGPT))
	if hasVary(f.crawlerGet("GET", "/off", uaGPT), "User-Agent") {
		t.Error("a non-switched post varies by User-Agent")
	}

	f.next = crawlerEntityPage("Facts", "page", true)
	assertPage(t, "page schema", f.crawlerGet("GET", "/pg", uaGPT))

	f.next = switchedPostPage("Facts")
	on = false
	assertPage(t, "setting off", f.crawlerGet("GET", "/q", uaGPT))
	if hasVary(f.crawlerGet("GET", "/q", uaGPT), "User-Agent") {
		t.Error("Vary: User-Agent with the setting off")
	}
}

func TestCrawlerBuildErrorFallsBackToThePage(t *testing.T) {
	on := true
	f := newRenderFixture(t)
	f.withCrawler(&on)
	f.h.crawler.build = func(*http.Request, *entity.Entity) (string, error) { return "", errors.New("boom") }
	f.next = switchedPostPage("Facts")
	assertPage(t, "build error", f.crawlerGet("GET", "/p", uaGPT))
}

// With the setting off the gate changes nothing: same body, headers and stores
// as a handler that has no gate at all.
func TestCrawlerSettingOffIsByteIdentical(t *testing.T) {
	on := false
	next := switchedPostPage("Facts")
	with, without := newRenderFixture(t), newRenderFixture(t)
	with.withCrawler(&on)
	with.next, without.next = next, next

	for _, ua := range []string{uaFirefox, uaGPT} {
		a, b := with.crawlerGet("GET", "/p", ua), without.crawlerGet("GET", "/p", ua)
		if a.Code != b.Code || a.Body.String() != b.Body.String() {
			t.Fatalf("%s: status/body differ (%d vs %d)", ua, a.Code, b.Code)
		}
		if !reflect.DeepEqual(a.Header(), b.Header()) {
			t.Errorf("%s: headers differ:\n%v\n%v", ua, a.Header(), b.Header())
		}
	}
	if !reflect.DeepEqual(with.cache.sets, without.cache.sets) {
		t.Errorf("cache sets differ: %v vs %v", with.cache.sets, without.cache.sets)
	}
}

// A page that resolves to noindex (or nosnippet) never gets the sheet.
func TestCrawlerSheetNotServedToNoIndexPages(t *testing.T) {
	for name, attrs := range map[string]string{
		"no_index":  `{"page_sections":[],"no_index":true,"seo":{"crawler_version":true}}`,
		"noindex":   `{"page_sections":[],"seo":{"crawler_version":true,"robots":"noindex,follow"}}`,
		"nosnippet": `{"page_sections":[],"seo":{"crawler_version":true,"robots":"index, nosnippet"}}`,
		"type":      `{"page_sections":[],"seo":{"crawler_version":true}}`,
	} {
		t.Run(name, func(t *testing.T) {
			on := true
			f := newRenderFixture(t)
			f.withCrawler(&on)
			if name == "type" {
				f.h.crawler.noIndexType = func(_ context.Context, slug string) bool { return slug == "post" }
			}
			p := &PublicPageResponse{
				Entity: &entity.Entity{ID: uuid.New(), Name: "Facts", Schema: &entity.EntitySchema{Slug: "post"}, Attributes: jsontext.Value(attrs)},
				Meta:   PageMeta{Title: "Facts"},
			}
			f.next = func() (*routeResult, pageOutcome, error) {
				return &routeResult{Page: p, Kind: resolveKindEntity}, pageOutcome{Status: 200}, nil
			}
			assertPage(t, "GPTBot", f.crawlerGet("GET", "/p", uaGPT))
		})
	}
}
