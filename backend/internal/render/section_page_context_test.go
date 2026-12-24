package render

import (
	"bytes"
	"io/fs"
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

const bandSection = `{{define "section-band"}}<b>{{.Page.Site.Name}}|{{range .Page.Site.Nav}}[{{.Label}}={{.Href}}]{{end}}|{{.Page.Site.Tagline}}|kind={{.Page.Kind}}</b>{{end}}`

func bandEngine(t *testing.T) *Engine {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, dir, "sections/band.html", bandSection)
	writeFile(t, dir, "schemas/band.json", `{"x-hm-section":{"title":"Band"},"type":"object","properties":{"x":{"type":"string","x-hm-field":"plaintext"}}}`)
	return newTestEngine(t, Options{Layers: []fs.FS{os.DirFS(dir), DefaultFS()}})
}

func bandView() *PageView {
	v := minimalView()
	v.Site.Name = "Acme"
	v.Site.Tagline = "Anvils"
	v.Site.Nav = []NavItem{{Label: "Home", Href: "/"}, {Label: "About", Href: "/about"}}
	v.Sections = []Section{{ID: "b1", Type: "band", Content: map[string]any{"x": "y"}}}
	return v
}

func TestSectionPageSiteAndKind(t *testing.T) {
	t.Parallel()
	e := bandEngine(t)
	v := bandView()
	out := renderToString(t, e, v)
	for _, want := range []string{"Acme|", "[Home=/]", "[About=/about]", "|Anvils|", "kind=page"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	v.EntityID = "e1"
	if out := renderToString(t, e, v); !strings.Contains(out, "kind=single") {
		t.Errorf("want kind=single in:\n%s", out)
	}
}

func TestPrepareBlockSectionPageContext(t *testing.T) {
	t.Parallel()
	c := bandEngine(t).current()
	for _, tc := range []struct{ kind, entity, want string }{
		{"", "", KindPage},
		{KindPage, "", KindPage},
		{"", "e1", KindSingle},
		{KindArchive, "", KindArchive},
	} {
		v := bandView()
		v.Kind, v.EntityID = tc.kind, tc.entity
		p, ok := prepareBlock(c, v, Section{ID: "b1", Type: "band", Content: map[string]any{"x": "y"}}, true, nil)
		if !ok {
			t.Fatalf("kind %q: section not prepared", tc.kind)
		}
		if p.Page.Site.Name != "Acme" || len(p.Page.Site.Nav) != 2 {
			t.Errorf("kind %q: site = %+v", tc.kind, p.Page.Site)
		}
		if p.Page.Kind != tc.want {
			t.Errorf("kind %q entity %q: Page.Kind = %q, want %q", tc.kind, tc.entity, p.Page.Kind, tc.want)
		}
	}
}

func TestRenderAccessSectionSeesNoMenu(t *testing.T) {
	t.Parallel()
	theme := fstest.MapFS{
		"theme.json":                 mapFile(`{"name":"ea","version":"1.0.0"}`),
		"layouts/base.html":          mapFile(`[{{.Body}}]`),
		"layouts/coming-soon.html":   mapFile(`{{define "content"}}[{{.Body}}]{{end}}`),
		"sections/members_gate.html": mapFile(`{{define "section-members_gate"}}gate:{{range .Page.Site.Nav}}{{.Label}}{{end}}:{{.Page.Kind}}{{end}}`),
	}
	e := newTestEngine(t, Options{Layers: []fs.FS{theme, DefaultFS()}})
	v := accessView(accessBefore+accessCut+accessAfter, gateView(false))
	v.Site.Nav = []NavItem{{Label: "Hidden Menu", Href: "/x"}}
	v.Access = &AccessView{Mode: "coming-soon"}

	var b bytes.Buffer
	if err := e.RenderAccess(&b, v, 200); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	if !strings.Contains(out, "gate:") || !strings.Contains(out, ":page") {
		t.Errorf("gate section did not render with page kind:\n%s", out)
	}
	if strings.Contains(out, "Hidden Menu") {
		t.Errorf("menu leaked into the access notice:\n%s", out)
	}
	if out := renderToString(t, e, v); !strings.Contains(out, "gate:Hidden Menu") {
		t.Errorf("contrast: RenderPage should print the menu:\n%s", out)
	}
}
