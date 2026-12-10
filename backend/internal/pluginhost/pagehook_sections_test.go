package pluginhost

import (
	"context"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/pluginhost/plugintest"
	"hatamoto.dev/sdk"
)

// loadSections loads a render.page plugin scoped to /members that declares
// types as render_page.sections and ships a section for each.
func (r *capaRig) loadSections(t *testing.T, name string, mutate func(*sdk.Manifest), types ...string) Status {
	t.Helper()
	shipped := map[string]string{}
	for _, typ := range types {
		shipped[typ] = "<p>x</p>"
	}
	m := capaManifest(func(m *sdk.Manifest) {
		m.Name, m.SDK = name, "^0.32"
		m.PagePaths = []string{"/members"}
		m.RenderPage = &sdk.PageOptions{Sections: types}
		if mutate != nil {
			mutate(m)
		}
	})
	return r.rt.LoadWith(context.Background(), m, plugintest.Build(t, "capa"), Assets{Sections: shipped})
}

func mustLoadSections(t *testing.T, r *capaRig, name string, mutate func(*sdk.Manifest), types ...string) {
	t.Helper()
	if st := r.loadSections(t, name, mutate, types...); !st.Loaded {
		t.Fatalf("%s not loaded: %s", name, st.Error)
	}
}

func applyBlocks(pf *PageFilter, path string, blocks []sdk.Block) sdk.PageContext {
	return pf.Apply(context.Background(), sdk.PageContext{Path: path, Blocks: blocks})
}

func TestRenderPageSectionOutsideScope(t *testing.T) {
	r := newCapaRig(t)
	mustLoadSections(t, r, "capa", nil, "text")
	pf := NewPageFilter(r.rt, r.engine)
	out := applyBlocks(pf, "/about", pathsBlocks())
	if len(out.Blocks) != 1 || len(out.SetCookies) != 1 {
		t.Fatalf("section page outside the scope: blocks=%+v cookies=%+v", out.Blocks, out.SetCookies)
	}
	if pf.Applies("/about") {
		t.Error("Applies is path-only: /about must stay false")
	}
}

func TestRenderPageSectionAbsent(t *testing.T) {
	r := newCapaRig(t)
	mustLoadSections(t, r, "capa", nil, "text")
	out := applyBlocks(NewPageFilter(r.rt, r.engine), "/about", []sdk.Block{{ID: "intro", Type: "hero"}, {ID: "secret", Type: "hero"}})
	if len(out.Blocks) != 2 || len(out.SetCookies) != 0 {
		t.Fatalf("page without the type: the plugin was called: blocks=%+v cookies=%+v", out.Blocks, out.SetCookies)
	}
}

func TestRenderPageSectionPathStillRuns(t *testing.T) {
	r := newCapaRig(t)
	mustLoadSections(t, r, "capa", nil, "text")
	out := applyBlocks(NewPageFilter(r.rt, r.engine), "/members", []sdk.Block{{ID: "intro", Type: "hero"}, {ID: "secret", Type: "hero"}})
	if len(out.Blocks) != 1 || len(out.SetCookies) != 1 {
		t.Fatalf("path scope without the type: blocks=%+v cookies=%+v", out.Blocks, out.SetCookies)
	}
}

func TestRenderPageSectionHiddenCounts(t *testing.T) {
	r := newCapaRig(t)
	mustLoadSections(t, r, "capa", nil, "text")
	blocks := []sdk.Block{{ID: "intro", Type: "hero"}, {ID: "secret", Type: "text", Hidden: true}}
	out := applyBlocks(NewPageFilter(r.rt, r.engine), "/about", blocks)
	if len(out.SetCookies) != 1 {
		t.Fatalf("a hidden section did not trigger: %+v", out)
	}
}

func TestPageSectionsIndex(t *testing.T) {
	r := newCapaRig(t)
	mustLoadSections(t, r, "capa", nil, "text")
	pf := NewPageFilter(r.rt, r.engine)
	if !pf.WantsSection("text") || pf.WantsSection("hero") || !pf.HasSectionTriggers() {
		t.Fatalf("WantsSection(text)=%v (hero)=%v HasSectionTriggers=%v", pf.WantsSection("text"), pf.WantsSection("hero"), pf.HasSectionTriggers())
	}
	r.rt.Unload(context.Background(), "capa")
	if pf.WantsSection("text") || pf.HasSectionTriggers() {
		t.Error("an unloaded plugin still triggers")
	}
	var none *PageFilter
	if none.WantsSection("text") || none.HasSectionTriggers() {
		t.Error("nil filter triggers")
	}
}

func TestPageSectionsNotShippedRefusedAtLoad(t *testing.T) {
	r := newCapaRig(t)
	m := capaManifest(func(m *sdk.Manifest) {
		m.SDK, m.PagePaths = "^0.32", []string{"/members"}
		m.RenderPage = &sdk.PageOptions{Sections: []string{"other"}}
	})
	st := r.rt.LoadWith(context.Background(), m, plugintest.Build(t, "capa"), Assets{Sections: map[string]string{"text": "<p>x</p>"}})
	if st.Loaded || !strings.Contains(st.Error, `"other"`) {
		t.Fatalf("Loaded=%v Error=%q", st.Loaded, st.Error)
	}
}

func TestPageSectionsRefusal(t *testing.T) {
	m := sdk.Manifest{Name: "p", RenderPage: &sdk.PageOptions{Sections: []string{"a", "b"}}}
	for _, tc := range []struct {
		name    string
		shipped func(string) bool
		ok      bool
	}{
		{"all shipped", func(string) bool { return true }, true},
		{"one missing", func(t string) bool { return t == "a" }, false},
	} {
		if err := PageSectionsRefusal(m, tc.shipped); (err == nil) != tc.ok {
			t.Errorf("%s: err=%v", tc.name, err)
		}
	}
	if err := PageSectionsRefusal(sdk.Manifest{Name: "p"}, func(string) bool { return false }); err != nil {
		t.Errorf("none declared: %v", err)
	}
}

func TestRenderPageSectionOwnQueryOnly(t *testing.T) {
	r := newCapaRig(t)
	mustLoadSections(t, r, "capa", func(m *sdk.Manifest) { m.PageQuery = []string{"day"} }, "text")
	mustLoadSections(t, r, "capa2", func(m *sdk.Manifest) { m.PagePaths, m.PageQuery = []string{"/other"}, []string{"p"} }, "promo")
	pf := NewPageFilter(r.rt, r.engine)
	out := pf.Apply(context.Background(), sdk.PageContext{
		Path:   "/echo-query",
		Blocks: []sdk.Block{{ID: "t", Type: "text"}},
		Query:  map[string]string{"p": "2", "day": "mon"},
	})
	if ids := blockIDs(out); len(ids) != 1 || ids[0] != "q:day" {
		t.Fatalf("blocks = %v, want only the triggered plugin's own key q:day", ids)
	}
}
