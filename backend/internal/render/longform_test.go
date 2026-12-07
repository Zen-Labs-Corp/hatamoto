package render

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// longformFixtures are the five canonical block fixtures the entity package
// pins through the sanitiser, in the order the golden shows them.
var longformFixtures = []string{"footnotes", "pullquote", "gallery", "audio", "file"}

func TestLongformRender_NoJS(t *testing.T) {
	nowFunc = func() time.Time { return time.Date(2031, 6, 1, 0, 0, 0, 0, time.UTC) }
	defer func() { nowFunc = time.Now }()

	var fixtures []string
	for _, name := range longformFixtures {
		b, err := os.ReadFile(filepath.Join("..", "entity", "testdata", "longform", name+".html"))
		if err != nil {
			t.Fatal(err)
		}
		fixtures = append(fixtures, strings.TrimSpace(string(b)))
	}

	e := hierarchyEngine(t)
	v := hierarchyView()
	v.EntityID, v.SchemaSlug, v.Kind = "e1", "post", KindSingle
	v.Entity = &EntityView{
		ID: "e1", Title: "Long-form", Slug: "long-form", Schema: "post", URL: "/blog/long-form",
		PublishedAt: time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC),
	}
	v.Attrs = map[string]any{"content": strings.Join(fixtures, "")}
	main := mainInner(t, renderToString(t, e, v))

	for i, f := range fixtures {
		if !strings.Contains(main, f) {
			t.Errorf("%s block changed on the way through the template:\n%s", longformFixtures[i], main)
		}
	}
	if strings.Contains(main, "<script") {
		t.Errorf("the long-form blocks need no script, but <main> has one:\n%s", main)
	}
	compareGolden(t, "tpl-single-longform", main)

	css, _, _ := buildBundle(e.current().theme)
	for _, class := range []string{".hm-footnotes", ".hm-pullquote", ".hm-gallery", ".hm-audio", ".hm-file"} {
		if !bytes.Contains(css, []byte(class)) {
			t.Errorf("the default theme CSS has no %s rule", class)
		}
	}
}
