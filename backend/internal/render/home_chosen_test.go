package render

import (
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
)

// homeTheme is a theme layered over the built-in one with its own home layout
// and a single layout that marks the pages it draws.
func homeTheme(home string) []fs.FS {
	return []fs.FS{fstest.MapFS{
		"theme.json":          mapFile(`{"name":"home-test","version":"1.0.0","settings_schema":{"type":"object","properties":{"home_sections":{"type":"boolean","default":false}}}}`),
		"layouts/home.html":   mapFile(`{{define "content"}}` + home + `{{end}}`),
		"layouts/single.html": mapFile(`{{define "content"}}<article class="page-layout">{{template "page-body" .}}</article>{{end}}`),
	}, DefaultFS()}
}

func homeView(chosen bool, body string) *PageView {
	v := minimalView()
	v.Kind, v.Path, v.EntityID, v.SchemaSlug, v.ChosenHome = KindHome, "/", "home-1", "page", chosen
	v.Attrs = map[string]any{"title": "Home", "content": body}
	return v
}

// The homepage the owner chose is shown at "/" whatever the theme: a theme
// whose home layout lists the latest posts gives way to the page layouts, as
// WordPress does for "Your homepage displays: A static page". On a site with
// no chosen homepage, and on an empty page, the theme's home layout stays. A
// home layout that prints the page keeps "/", also when it does so only
// because of one of its settings.
func TestChosenHomeShowsThePage(t *testing.T) {
	const body = "<p>Gutters fixed right the first time</p>"
	blog := `<section class="blog-front">Latest stories</section>`
	showsPage := `{{if or .Blocks .Body}}<div class="home-page">{{template "page-body" .}}</div>{{else}}` + blog + `{{end}}`
	bySetting := blog + `{{if .Settings.home_sections}}<div class="home-blocks">{{template "page-body" .}}</div>{{end}}`

	for _, tc := range []struct {
		name, home string
		settings   map[string]any
		chosen     bool
		body       string
		want, not  []string
	}{
		{"blog home gives way to the chosen page", blog, nil, true, body,
			[]string{`<article class="page-layout">`, "Gutters fixed right"}, []string{"blog-front"}},
		{"no chosen homepage keeps the theme's home", blog, nil, false, body,
			[]string{"blog-front"}, []string{"page-layout", "Gutters fixed right"}},
		{"an empty chosen page keeps the theme's home", blog, nil, true, "",
			[]string{"blog-front"}, []string{"page-layout"}},
		{"a home layout that prints the sections keeps it", blog + `{{range .Blocks}}{{template "section" .}}{{end}}`, nil, true, body,
			[]string{"blog-front"}, []string{"page-layout"}},
		{"a home layout that prints the page keeps it", showsPage, nil, true, body,
			[]string{`<div class="home-page">`, "Gutters fixed right"}, []string{"page-layout", "blog-front"}},
		{"a setting that keeps the page out gives way", bySetting, map[string]any{"home_sections": false}, true, body,
			[]string{`<article class="page-layout">`, "Gutters fixed right"}, []string{"blog-front"}},
		{"a setting that prints the page keeps the home", bySetting, map[string]any{"home_sections": true}, true, body,
			[]string{"blog-front", `<div class="home-blocks">`, "Gutters fixed right"}, []string{"page-layout"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newTestEngine(t, Options{Layers: homeTheme(tc.home), Settings: tc.settings})
			out := mainInner(t, renderToString(t, e, homeView(tc.chosen, tc.body)))
			for _, w := range tc.want {
				if !strings.Contains(out, w) {
					t.Errorf("lacks %q:\n%s", w, out)
				}
			}
			for _, w := range tc.not {
				if strings.Contains(out, w) {
					t.Errorf("has %q:\n%s", w, out)
				}
			}
		})
	}
}

// The probe's answer is kept per theme settings: saving the setting that
// prints the page brings the theme's home back without a restart.
func TestChosenHomeFollowsThemeSettings(t *testing.T) {
	bySetting := `<section class="blog-front">Latest</section>{{if .Settings.home_sections}}{{template "page-body" .}}{{end}}`
	e := newTestEngine(t, Options{Layers: homeTheme(bySetting), Settings: map[string]any{"home_sections": false}})
	v := homeView(true, "<p>Our page</p>")
	if out := mainInner(t, renderToString(t, e, v)); strings.Contains(out, "blog-front") {
		t.Fatalf("home_sections off: the theme's home is still shown:\n%s", out)
	}
	e.SetSettings(map[string]any{"home_sections": true})
	if out := mainInner(t, renderToString(t, e, homeView(true, "<p>Our page</p>"))); !strings.Contains(out, "blog-front") || !strings.Contains(out, "Our page") {
		t.Errorf("home_sections on: want the theme's home with the page:\n%s", out)
	}
}

// The built-in theme's home layout prints the page: nothing changes for it.
func TestChosenHomeDefaultTheme(t *testing.T) {
	e := newTestEngine(t, Options{})
	v := homeView(true, "<p>Welcome in</p>")
	out := renderToString(t, e, v)
	if !strings.Contains(out, "Welcome in") || v.Kind != KindHome {
		t.Errorf("default theme: kind %q, page shown %v", v.Kind, strings.Contains(out, "Welcome in"))
	}
}
