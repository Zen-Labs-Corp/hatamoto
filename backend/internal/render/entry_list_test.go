package render

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

func renderEntryList(t *testing.T, ds DataSource, content map[string]any) string {
	t.Helper()
	e, err := New(Options{Data: ds})
	if err != nil {
		t.Fatal(err)
	}
	v := minimalView()
	v.Sections = []Section{{ID: "sec-el", Type: "entry_list", Content: content}}
	var buf bytes.Buffer
	if err := e.RenderPage(&buf, v); err != nil {
		t.Fatal(err)
	}
	return mainInner(t, buf.String())
}

// onlySpec returns the one query the section asked for. The page render runs a
// section more than once, so identical repeats are accepted, a different
// second query is not.
func onlySpec(t *testing.T, d *loopData) QuerySpec {
	t.Helper()
	if len(d.specs) == 0 {
		t.Fatal("no query")
	}
	for _, s := range d.specs[1:] {
		if !reflect.DeepEqual(s, d.specs[0]) {
			t.Fatalf("the section asked for different queries: %+v", d.specs)
		}
	}
	return d.specs[0]
}

func TestEntryListGolden(t *testing.T) {
	d := &loopData{n: 3}
	got := renderEntryList(t, d, map[string]any{"heading": "Latest news", "schema": "post",
		"filterAttr": "featured", "filterValue": "true", "limit": float64(3), "display": "cards", "moreUrl": "/blog"})
	compareGolden(t, "entry_list-cards", got)
	s := onlySpec(t, d)
	if s.Schema != "post" || s.Attr != "featured" || s.Eq != "true" || !s.EqSet || s.Order != "-published_at" || s.Limit != 3 {
		t.Fatalf("unexpected spec %+v", s)
	}

	rows := renderEntryList(t, &loopData{n: 2}, map[string]any{"schema": "post", "display": "rows", "showDate": true, "showImage": false})
	compareGolden(t, "entry_list-rows", rows)
}

// variantLoop serves image variants on top of the scripted loopData.
type variantLoop struct {
	*loopData
	vs []ImageVariant
}

func (d variantLoop) ImageVariants(string) []ImageVariant { return d.vs }

func TestEntryListImageIsResponsive(t *testing.T) {
	ds := variantLoop{loopData: &loopData{n: 1}, vs: concatVariants(jpgs, webps)}
	out := renderEntryList(t, ds, map[string]any{"schema": "post"})
	for _, want := range []string{"<picture>", `type="image/webp"`, ` srcset="/media/a_medium.jpg 300w`, ` sizes="(min-width: 60rem) 24rem`} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in\n%s", want, out)
		}
	}
	rows := renderEntryList(t, ds, map[string]any{"schema": "post", "display": "rows"})
	if !strings.Contains(rows, ` sizes="12rem"`) {
		t.Fatalf("rows lack their sizes:\n%s", rows)
	}
}

func TestEntryListQueryMapping(t *testing.T) {
	post := func(kv ...any) map[string]any {
		m := map[string]any{"schema": "post"}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i].(string)] = kv[i+1]
		}
		return m
	}
	const newest = "-published_at"
	for _, tc := range []struct {
		name         string
		c            map[string]any
		order        string
		limit        int
		attr, eq, tm string
		eqSet        bool
	}{
		{"defaults", post(), newest, 6, "", "", "", false},
		{"oldest", post("order", "oldest"), "published_at", 6, "", "", "", false},
		{"title", post("order", "title"), "name", 6, "", "", "", false},
		{"menu order", post("order", "menu_order"), "manual", 6, "", "", "", false},
		{"junk order", post("order", "popular_7"), newest, 6, "", "", "", false},
		{"numeric order", post("order", float64(3)), newest, 6, "", "", "", false},
		{"limit 25", post("limit", float64(25)), newest, 24, "", "", "", false},
		{"limit 3", post("limit", float64(3)), newest, 3, "", "", "", false},
		{"limit 0", post("limit", float64(0)), newest, 6, "", "", "", false},
		{"limit -4", post("limit", float64(-4)), newest, 6, "", "", "", false},
		{"limit string", post("limit", "7"), newest, 7, "", "", "", false},
		{"attr without value", post("filterAttr", "featured"), newest, 6, "", "", "", false},
		{"value without attr", post("filterValue", "x"), newest, 6, "", "", "", false},
		{"blank value", post("filterAttr", "featured", "filterValue", "  "), newest, 6, "", "", "", false},
		{"bool value", post("filterAttr", "featured", "filterValue", "false"), newest, 6, "featured", "false", "", true},
		{"bool false value", post("filterAttr", "featured", "filterValue", false), newest, 6, "featured", "false", "", true},
		{"term", post("term", "category:news"), newest, 6, "", "", "category:news", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &loopData{n: 1}
			renderEntryList(t, d, tc.c)
			s := onlySpec(t, d)
			if s.Schema != "post" || s.Order != tc.order || s.Limit != tc.limit || s.Attr != tc.attr || s.Eq != tc.eq || s.EqSet != tc.eqSet || s.Term != tc.tm {
				t.Fatalf("got %+v", s)
			}
		})
	}
}

func TestEntryListEmptyAndNoData(t *testing.T) {
	got := renderEntryList(t, nil, map[string]any{"schema": "post", "emptyText": "No posts yet."})
	if !strings.Contains(got, "No posts yet.") {
		t.Fatalf("empty text missing:\n%s", got)
	}
	got = renderEntryList(t, nil, map[string]any{"schema": "post"})
	if !strings.Contains(got, "Nothing to show yet.") {
		t.Fatalf("theme empty string missing:\n%s", got)
	}

	all := renderEntryList(t, &loopData{n: 1}, map[string]any{"schema": "post", "moreUrl": "javascript:alert(1)"})
	if strings.Contains(all, "javascript:") {
		t.Fatalf("unsafe link kept:\n%s", all)
	}
	if !strings.Contains(all, "Intro &lt;b&gt;") || !strings.Contains(all, "<img") || strings.Contains(all, "<time") {
		t.Fatalf("defaults wrong (escaped excerpt, image, no date):\n%s", all)
	}
	bare := renderEntryList(t, &loopData{n: 1}, map[string]any{"schema": "post", "showImage": false, "showExcerpt": false})
	if strings.Contains(bare, "<img") || strings.Contains(bare, "Intro") {
		t.Fatalf("image or excerpt not hidden:\n%s", bare)
	}
}
