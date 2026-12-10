package server

import (
	"context"
	"encoding/json/jsontext"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/clientkey"
	"hatamoto.dev/core/internal/pluginhost"
	"hatamoto.dev/core/internal/pluginhost/plugintest"
	"hatamoto.dev/core/internal/render"
	"hatamoto.dev/core/internal/staticexport"
	"hatamoto.dev/core/internal/statichost"
	"hatamoto.dev/sdk"
)

// sectionsRuntime loads a render.page plugin scoped to /elsewhere that also
// declares the given section types (each shipped as a section of its own).
func sectionsRuntime(t *testing.T, s *Server, types ...string) *pluginhost.Runtime {
	t.Helper()
	return sectionsRuntimePaths(t, s, []string{"/elsewhere"}, types...)
}

// sectionsRuntimePaths is sectionsRuntime with the plugin's page_paths given
// (nil: the plugin declares render_page.sections alone).
func sectionsRuntimePaths(t *testing.T, s *Server, paths []string, types ...string) *pluginhost.Runtime {
	t.Helper()
	rt, err := pluginhost.NewRuntime(slog.New(slog.NewTextHandler(io.Discard, nil)), s.hooks, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rt.Close(context.Background()) })
	rt.Configure(pluginhost.Config{ClientKeys: clientkey.New("test-secret")})
	m := capaManifest()
	m.SDK = "^0.32"
	m.PagePaths = paths
	m.RenderPage = &sdk.PageOptions{Sections: types}
	assets := pluginhost.Assets{Sections: map[string]string{}}
	for _, typ := range types {
		assets.Sections[typ] = `{{define "section-` + typ + `"}}<div>{{.Title}}</div>{{end}}`
	}
	if st := rt.LoadWith(context.Background(), m, plugintest.Build(t, "capa"), assets); !st.Loaded {
		t.Fatalf("load: %s", st.Error)
	}
	s.plugins = rt
	return rt
}

func sectionFixture(t *testing.T) (*renderFixture, *pluginhost.Runtime) {
	t.Helper()
	f := newRenderFixture(t)
	_, s := bootRoutes(t)
	rt := sectionsRuntime(t, s, "member_note")
	f.h.pageFilter = pluginhost.NewPageFilter(rt, s.hooks)
	return f, rt
}

func sectionsAloneFixture(t *testing.T) *renderFixture {
	t.Helper()
	f := newRenderFixture(t)
	_, s := bootRoutes(t)
	rt := sectionsRuntimePaths(t, s, nil, "member_note")
	f.h.pageFilter = pluginhost.NewPageFilter(rt, s.hooks)
	return f
}

// membersNotePage is a page with a visible intro block and a secret one, both
// of the section type the plugin ships.
func membersNotePage() (*routeResult, pageOutcome, error) {
	p := pageResponse("Members")
	p.Entity.Attributes = jsontext.Value(`{"page_sections":[
		{"id":"intro","type":"member_note","title":"INTRO-VISIBLE","content":{}},
		{"id":"secret","type":"member_note","title":"SECRET-BLOCK","content":{}}]}`)
	return &routeResult{Page: p, Kind: resolveKindEntity}, pageOutcome{Status: 200}, nil
}

func exportCtx(r *http.Request) { *r = *r.WithContext(statichost.WithExport(context.Background())) }

func TestPageSectionTriggersRenderPage(t *testing.T) {
	f, _ := sectionFixture(t)
	f.next = membersNotePage
	for i := 1; i <= 2; i++ {
		w := f.get("/members")
		body := w.Body.String()
		if w.Code != 200 || !strings.Contains(body, "INTRO-VISIBLE") || strings.Contains(body, "SECRET-BLOCK") {
			t.Fatalf("request %d: hook did not run: %d\n%s", i, w.Code, body)
		}
		if strings.Contains(body, render.SectionFailedMarker) {
			t.Fatalf("request %d: a section failed to render", i)
		}
		if cc := w.Header().Get("Cache-Control"); !strings.Contains(cc, "no-store") || w.Header().Get("Vary") != "Cookie" {
			t.Fatalf("request %d: Cache-Control=%q Vary=%q", i, cc, w.Header().Get("Vary"))
		}
		if len(f.cache.sets) != 0 {
			t.Fatalf("request %d: the page was cached", i)
		}
		if f.resolves != i {
			t.Fatalf("request %d: resolves = %d, want a fresh render each time", i, f.resolves)
		}
	}
}

func TestPageSectionAbsentStaysCached(t *testing.T) {
	f, _ := sectionFixture(t)
	f.next = okPage("About")
	w := f.get("/about")
	if cc := w.Header().Get("Cache-Control"); cc != "public, max-age=60, s-maxage=300" {
		t.Fatalf("Cache-Control = %q", cc)
	}
	if len(f.cache.sets) != 1 {
		t.Fatalf("cache sets = %d, want 1", len(f.cache.sets))
	}
}

func TestPageSectionsAloneTriggersRenderPage(t *testing.T) {
	f := sectionsAloneFixture(t)
	f.next = membersNotePage
	w := f.get("/members")
	if body := w.Body.String(); w.Code != 200 || !strings.Contains(body, "INTRO-VISIBLE") || strings.Contains(body, "SECRET-BLOCK") {
		t.Fatalf("hook did not run: %d\n%s", w.Code, body)
	}
	if cc := w.Header().Get("Cache-Control"); !strings.Contains(cc, "no-store") || w.Header().Get("Vary") != "Cookie" {
		t.Fatalf("Cache-Control=%q Vary=%q", cc, w.Header().Get("Vary"))
	}
	if len(f.cache.sets) != 0 {
		t.Fatal("the page was cached")
	}
}

func TestPageSectionsAloneAbsentStaysCached(t *testing.T) {
	f := sectionsAloneFixture(t)
	f.next = okPage("About")
	w := f.get("/about")
	if cc := w.Header().Get("Cache-Control"); cc != "public, max-age=60, s-maxage=300" {
		t.Fatalf("Cache-Control = %q", cc)
	}
	if len(f.cache.sets) != 1 {
		t.Fatalf("cache sets = %d, want 1", len(f.cache.sets))
	}
}

func TestPageSectionPathScopeUnchanged(t *testing.T) {
	f, _ := sectionFixture(t)
	f.next = okPage("Elsewhere")
	w := f.get("/elsewhere")
	if cc := w.Header().Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Fatalf("Cache-Control = %q", cc)
	}
	if len(f.cache.sets) != 0 {
		t.Fatal("a path-scoped page was cached")
	}
}

func TestPageSectionUnloadRestoresCache(t *testing.T) {
	f, rt := sectionFixture(t)
	f.next = membersNotePage
	rt.Unload(context.Background(), "capa")
	w := f.get("/members")
	if cc := w.Header().Get("Cache-Control"); !strings.HasPrefix(cc, "public") {
		t.Fatalf("Cache-Control = %q, want public", cc)
	}
	if len(f.cache.sets) != 1 {
		t.Fatalf("cache sets = %d, want 1", len(f.cache.sets))
	}
}

func TestPageSectionExportMarker(t *testing.T) {
	f, _ := sectionFixture(t)
	f.next = membersNotePage
	if got := f.get("/members", exportCtx).Header().Get(staticexport.RenderPageHeader); got != "1" {
		t.Fatalf("export marker = %q, want 1", got)
	}
	if got := f.get("/members").Header().Get(staticexport.RenderPageHeader); got != "" {
		t.Fatalf("public response carries the marker %q", got)
	}
	f.next = okPage("About")
	if got := f.get("/about", exportCtx).Header().Get(staticexport.RenderPageHeader); got != "" {
		t.Fatalf("unmatched page carries the marker %q", got)
	}
}

func TestPageSectionNoPluginNoCost(t *testing.T) {
	v := &render.PageView{Sections: []render.Section{{Type: "member_note"}}}
	h := &renderHandlers{}
	if h.sectionFiltered(v) {
		t.Fatal("a nil filter must not match")
	}
	if n := testing.AllocsPerRun(100, func() { h.sectionFiltered(v) }); n != 0 {
		t.Fatalf("allocs = %v, want 0", n)
	}
	_, s := bootRoutes(t)
	rt := capaRuntime(t, s)
	h.pageFilter = pluginhost.NewPageFilter(rt, s.hooks)
	if h.sectionFiltered(v) {
		t.Fatal("a filter without declared sections must not match")
	}
	if n := testing.AllocsPerRun(100, func() { h.sectionFiltered(v) }); n != 0 {
		t.Fatalf("allocs = %v, want 0", n)
	}
}
