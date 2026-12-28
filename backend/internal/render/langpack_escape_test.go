package render

import (
	"bytes"
	"io/fs"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/jsonx"
)

var scriptBlock = regexp.MustCompile(`(?s)<script.*?</script>`)

// Pack text may hold &. It prints exactly once escaped in HTML text, in an
// attribute and in <title>, and decodes once in JSON-LD.
func TestPackTextEscapedOnce(t *testing.T) {
	t.Parallel()
	f := &i18n.PackFile{Format: i18n.FileFormat, Scope: i18n.ScopePublic, Locale: "en-XA", Entries: []i18n.PackEntry{
		{ID: idPageNotFound, Text: "Lost & found"},
		{ID: idPagerLabel, Text: "Body & soul"},
		{ID: idGalleryNext, Text: "Next & more"},
	}}
	packs := i18n.CompilePacks(i18n.Public(), nil, []*i18n.PackFile{f})
	l := i18n.NewPackResolver(i18n.Public(), nil, packs).For("en-XA")
	var outputs []string

	// <title> of the default theme, and body text through the tr function.
	e := newTestEngine(t, Options{})
	v := minimalView()
	v.Page.Title = ""
	v.Localizer = l
	var b bytes.Buffer
	if err := e.RenderNotFound(&b, v); err != nil {
		t.Fatal(err)
	}
	if o := b.String(); !strings.Contains(o, "<title>Lost &amp; found | Test Site</title>") {
		t.Errorf("title:\n%s", o)
	}
	outputs = append(outputs, b.String())

	body := fstest.MapFS{
		"theme.json":        mapFile(`{"name":"ct","version":"1.0.0"}`),
		"layouts/base.html": mapFile(`<p {{if trData . "core.pager.label"}}data-x="{{trData . "core.pager.label"}}"{{end}}>{{tr . "core.pager.label"}}</p>`),
	}
	ce, err := New(Options{Layers: []fs.FS{body, DefaultFS()}})
	if err != nil {
		t.Fatal(err)
	}
	b.Reset()
	bv := minimalView()
	bv.Localizer = l
	if err := ce.RenderPage(&b, bv); err != nil {
		t.Fatal(err)
	}
	if o := b.String(); !strings.Contains(o, ">Body &amp; soul</p>") || !strings.Contains(o, `data-x="Body &amp; soul"`) {
		t.Errorf("body text:\n%s", o)
	}
	outputs = append(outputs, b.String())

	// Attribute written by hand (island tag).
	attrs := islandStrings(lightboxKind, l)
	if !strings.Contains(attrs, `="Next &amp; more"`) {
		t.Errorf("island attribute: %s", attrs)
	}
	outputs = append(outputs, attrs)

	// JSON-LD: the home crumb label from a pack theme string.
	jv := minimalView()
	jv.Breadcrumb = []Crumb{{Name: "Home", URL: "/"}, {Name: "Events", URL: "/events"}}
	jv.HomeCrumbDefault = true
	jv.StringOverrides = map[string]string{"breadcrumb_home": "Home & away"}
	page := renderToString(t, e, jv)
	m := regexp.MustCompile(`(?s)<script type="application/ld\+json">(.*?)</script>`).FindAllStringSubmatch(page, -1)
	found := false
	for _, sm := range m {
		var doc struct {
			Type  string `json:"@type"`
			Items []struct {
				Name string `json:"name"`
			} `json:"itemListElement"`
		}
		if jsonx.Unmarshal([]byte(sm[1]), &doc, jsonx.StoredLoose) == nil && doc.Type == "BreadcrumbList" {
			found = true
			if len(doc.Items) == 0 || doc.Items[0].Name != "Home & away" {
				t.Errorf("JSON-LD home crumb = %+v", doc.Items)
			}
		}
	}
	if !found {
		t.Errorf("no BreadcrumbList JSON-LD:\n%s", page)
	}
	outputs = append(outputs, page)

	for _, o := range outputs {
		if strings.Contains(o, "&amp;amp;") || strings.Contains(o, `\u0026amp;`) {
			t.Errorf("double escaping in:\n%s", o)
		}
		if html := scriptBlock.ReplaceAllString(o, ""); regexp.MustCompile(`&[^a-z#]`).MatchString(html) {
			t.Errorf("bare & in HTML:\n%s", html)
		}
	}
}
