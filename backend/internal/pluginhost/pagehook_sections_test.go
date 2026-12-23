package pluginhost

import (
	"context"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/pluginhost/plugintest"
	"hatamoto.dev/core/internal/render"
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

// sectionBlocks is pathsBlocks with the secret block of the plugin's own type.
func sectionBlocks() []sdk.Block {
	return []sdk.Block{{ID: "intro", Type: "hero", Title: "Hi"}, {ID: "secret", Type: "note", Title: "Members only"}}
}

func applyBlocks(pf *PageFilter, path string, blocks []sdk.Block) sdk.PageContext {
	return pf.Apply(context.Background(), sdk.PageContext{Path: path, Blocks: blocks})
}

func TestRenderPageSectionOutsideScope(t *testing.T) {
	r := newCapaRig(t)
	mustLoadSections(t, r, "capa", nil, "note")
	pf := NewPageFilter(r.rt, r.engine)
	out := applyBlocks(pf, "/about", sectionBlocks())
	if len(out.Blocks) != 1 || len(out.SetCookies) != 1 {
		t.Fatalf("section page outside the scope: blocks=%+v cookies=%+v", out.Blocks, out.SetCookies)
	}
	if pf.Applies("/about") {
		t.Error("Applies is path-only: /about must stay false")
	}
}

func TestRenderPageSectionAbsent(t *testing.T) {
	r := newCapaRig(t)
	mustLoadSections(t, r, "capa", nil, "note")
	out := applyBlocks(NewPageFilter(r.rt, r.engine), "/about", []sdk.Block{{ID: "intro", Type: "hero"}, {ID: "secret", Type: "hero"}})
	if len(out.Blocks) != 2 || len(out.SetCookies) != 0 {
		t.Fatalf("page without the type: the plugin was called: blocks=%+v cookies=%+v", out.Blocks, out.SetCookies)
	}
}

func TestRenderPageSectionPathStillRuns(t *testing.T) {
	r := newCapaRig(t)
	mustLoadSections(t, r, "capa", nil, "note")
	out := applyBlocks(NewPageFilter(r.rt, r.engine), "/members", []sdk.Block{{ID: "intro", Type: "hero"}, {ID: "secret", Type: "hero"}})
	if len(out.Blocks) != 1 || len(out.SetCookies) != 1 {
		t.Fatalf("path scope without the type: blocks=%+v cookies=%+v", out.Blocks, out.SetCookies)
	}
}

func TestRenderPageSectionHiddenCounts(t *testing.T) {
	r := newCapaRig(t)
	mustLoadSections(t, r, "capa", nil, "note")
	blocks := []sdk.Block{{ID: "intro", Type: "hero"}, {ID: "secret", Type: "note", Hidden: true}}
	out := applyBlocks(NewPageFilter(r.rt, r.engine), "/about", blocks)
	if len(out.SetCookies) != 1 {
		t.Fatalf("a hidden section did not trigger: %+v", out)
	}
}

func TestPageSectionsIndex(t *testing.T) {
	r := newCapaRig(t)
	mustLoadSections(t, r, "capa", nil, "note")
	pf := NewPageFilter(r.rt, r.engine)
	if !pf.WantsSection("note") || pf.WantsSection("hero") || !pf.HasSectionTriggers() {
		t.Fatalf("WantsSection(note)=%v (hero)=%v HasSectionTriggers=%v", pf.WantsSection("note"), pf.WantsSection("hero"), pf.HasSectionTriggers())
	}
	r.rt.Unload(context.Background(), "capa")
	if pf.WantsSection("note") || pf.HasSectionTriggers() {
		t.Error("an unloaded plugin still triggers")
	}
	var none *PageFilter
	if none.WantsSection("note") || none.HasSectionTriggers() {
		t.Error("nil filter triggers")
	}
}

func TestPageSectionsNotShippedRefusedAtLoad(t *testing.T) {
	r := newCapaRig(t)
	m := capaManifest(func(m *sdk.Manifest) {
		m.SDK, m.PagePaths = "^0.32", []string{"/members"}
		m.RenderPage = &sdk.PageOptions{Sections: []string{"other"}}
	})
	st := r.rt.LoadWith(context.Background(), m, plugintest.Build(t, "capa"), Assets{Sections: map[string]string{"note": "<p>x</p>"}})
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
	mustLoadSections(t, r, "capa", func(m *sdk.Manifest) { m.PageQuery = []string{"day"} }, "note")
	mustLoadSections(t, r, "capa2", func(m *sdk.Manifest) { m.PagePaths, m.PageQuery = []string{"/other"}, []string{"p"} }, "promo")
	pf := NewPageFilter(r.rt, r.engine)
	out := pf.Apply(context.Background(), sdk.PageContext{
		Path:   "/echo-query",
		Blocks: []sdk.Block{{ID: "t", Type: "note"}},
		Query:  map[string]string{"p": "2", "day": "mon"},
	})
	if ids := blockIDs(out); len(ids) != 1 || ids[0] != "q:day" {
		t.Fatalf("blocks = %v, want only the triggered plugin's own key q:day", ids)
	}
}

// A declared type the serving theme defines is the theme's: the plugin's
// section is dead, so the declaration is refused at load.
func TestPageSectionsThemeTypeRefusedAtLoad(t *testing.T) {
	if _, err := render.New(render.Options{}); err != nil { // records the default theme's types
		t.Fatal(err)
	}
	if !render.ThemeDefinesSection("hero") {
		t.Fatal("fixture: the default theme must define hero")
	}
	r := newCapaRig(t)
	st := r.loadSections(t, "capa", nil, "hero")
	if st.Loaded || !strings.Contains(st.Error, `"hero"`) || !strings.Contains(st.Error, "theme") {
		t.Fatalf("Loaded=%v Error=%q", st.Loaded, st.Error)
	}
	if NewPageFilter(r.rt, r.engine).HasSectionTriggers() {
		t.Fatal("a refused plugin left a section trigger")
	}
}

// A type another plugin registered is refused for a second plugin, and the
// first keeps it.
func TestPageSectionsOtherPluginTypeRefusedAtLoad(t *testing.T) {
	r := newCapaRig(t)
	mustLoadSections(t, r, "capa", nil, "claimed")
	st := r.loadSections(t, "capa2", func(m *sdk.Manifest) { m.PagePaths = []string{"/other"} }, "claimed")
	if st.Loaded || !strings.Contains(st.Error, `"claimed"`) || !strings.Contains(st.Error, `"capa"`) {
		t.Fatalf("Loaded=%v Error=%q", st.Loaded, st.Error)
	}
	pf := NewPageFilter(r.rt, r.engine)
	if !pf.WantsSection("claimed") {
		t.Fatal("the owner lost its section trigger")
	}
	out := applyBlocks(pf, "/about", []sdk.Block{{ID: "x", Type: "claimed"}})
	if len(out.SetCookies) != 1 {
		t.Fatalf("only the owner may run: cookies=%+v", out.SetCookies)
	}
}

// Ownership is checked per request: when a type the plugin declared stops
// being its own (here its registration is dropped under it, as a theme that
// defines the type would do), the plugin neither triggers nor runs.
func TestPageSectionsOwnerCheckedAtRequest(t *testing.T) {
	r := newCapaRig(t)
	mustLoadSections(t, r, "capa", nil, "fleeting")
	pf := NewPageFilter(r.rt, r.engine)
	blocks := []sdk.Block{{ID: "x", Type: "fleeting"}}
	if !pf.WantsSection("fleeting") || len(applyBlocks(pf, "/about", blocks).SetCookies) != 1 {
		t.Fatal("the owner must trigger")
	}
	render.RemovePlugin("capa") // the registration is gone; the index still lists the type
	if pf.WantsSection("fleeting") {
		t.Fatal("a type the plugin no longer owns must not trigger")
	}
	if out := applyBlocks(pf, "/about", blocks); len(out.SetCookies) != 0 {
		t.Fatalf("the plugin ran on a type it does not own: %+v", out.SetCookies)
	}
}

// The claimant loads first and the rightful owner second. The manager tells
// the runtime another installed plugin ships the type, so the claimant is
// refused whatever the order, and the owner then registers and keeps the type.
func TestPageSectionsClaimantFirstOwnerSecond(t *testing.T) {
	r := newCapaRig(t)
	claimant := capaManifest(func(m *sdk.Manifest) {
		m.Name, m.SDK = "capa", "^0.32"
		m.PagePaths = []string{"/other"}
		m.RenderPage = &sdk.PageOptions{Sections: []string{"claimed"}}
	})
	shipped := map[string]string{"claimed": "<p>x</p>"}
	got := r.rt.LoadWith(context.Background(), claimant, plugintest.Build(t, "capa"),
		Assets{Sections: shipped, OtherSections: map[string]string{"claimed": "capa2"}})
	if got.Loaded || !strings.Contains(got.Error, `"claimed"`) || !strings.Contains(got.Error, `"capa2"`) {
		t.Fatalf("claimant Loaded=%v Error=%q", got.Loaded, got.Error)
	}
	// The owner ships the section and declares nothing; scoped away from /about.
	owner := capaManifest(func(m *sdk.Manifest) { m.Name, m.PagePaths = "capa2", []string{"/elsewhere"} })
	if st := r.rt.LoadWith(context.Background(), owner, plugintest.Build(t, "capa"), Assets{Sections: shipped}); !st.Loaded {
		t.Fatalf("owner not loaded: %s", st.Error)
	}
	pf := NewPageFilter(r.rt, r.engine)
	if pf.WantsSection("claimed") {
		t.Fatal("a plugin triggers on a type it does not own and did not declare")
	}
	out := applyBlocks(pf, "/about", []sdk.Block{{ID: "x", Type: "claimed"}})
	if len(out.SetCookies) != 0 {
		t.Fatalf("render.page ran on a page holding the type: %+v", out.SetCookies)
	}
}

func noPaths(m *sdk.Manifest) { m.PagePaths, m.PagePathPrefixes = nil, nil }

func TestRenderPageSectionsAlone(t *testing.T) {
	r := newCapaRig(t)
	mustLoadSections(t, r, "capa", noPaths, "note")
	pf := NewPageFilter(r.rt, r.engine)
	if idx := r.rt.pageIdx.Load(); idx == nil || idx.siteWide != 0 {
		t.Fatalf("sections-only plugin counted site-wide: %+v", idx)
	}
	for _, p := range []string{"/", "/anything", "/members"} {
		if pf.Applies(p) {
			t.Errorf("Applies(%q) = true", p)
		}
	}
	out := applyBlocks(pf, "/anything/deep", sectionBlocks())
	if len(out.Blocks) != 1 || len(out.SetCookies) != 1 {
		t.Fatalf("page holding the type: blocks=%+v cookies=%+v", out.Blocks, out.SetCookies)
	}
	out = applyBlocks(pf, "/anything", []sdk.Block{{ID: "intro", Type: "hero"}, {ID: "secret", Type: "hero"}})
	if len(out.Blocks) != 2 || len(out.SetCookies) != 0 {
		t.Fatalf("page without the type: blocks=%+v cookies=%+v", out.Blocks, out.SetCookies)
	}
	hidden := []sdk.Block{{ID: "intro", Type: "hero"}, {ID: "secret", Type: "note", Hidden: true}}
	if out := applyBlocks(pf, "/x", hidden); len(out.SetCookies) != 1 {
		t.Fatalf("a hidden section did not trigger: %+v", out)
	}
}

func TestPageFilterPagePlugin(t *testing.T) {
	r := newCapaRig(t)
	mustLoadSections(t, r, "capa", nil, "note")
	pf := NewPageFilter(r.rt, r.engine)
	if !pf.PagePlugin("capa") {
		t.Error("capa registered render.page")
	}
	if pf.PagePlugin("other") {
		t.Error("unknown plugin counted")
	}
	var nilPF *PageFilter
	if nilPF.PagePlugin("capa") {
		t.Error("nil filter")
	}
}

// A loaded plugin that ships section types but registers no render.page
// filter is not a page plugin.
func TestPageFilterPagePluginLoadedWithoutRenderPage(t *testing.T) {
	r := newCapaRig(t)
	mustLoadSections(t, r, "capa", nil, "note")
	st := r.rt.LoadWith(context.Background(), providerManifest("plain", "open", 1),
		plugintest.Build(t, "accessprovider"), Assets{Sections: map[string]string{"plain_box": "<p>x</p>"}})
	if !st.Loaded {
		t.Fatalf("plain not loaded: %s", st.Error)
	}
	pf := NewPageFilter(r.rt, r.engine)
	if pf.PagePlugin("plain") {
		t.Error("a loaded plugin without render.page counted as a page plugin")
	}
	if !pf.PagePlugin("capa") {
		t.Error("capa registered render.page")
	}
}
