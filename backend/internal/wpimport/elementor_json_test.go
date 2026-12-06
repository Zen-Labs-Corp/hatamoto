package wpimport

import (
	"os"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/builder"
)

func TestParseWXRKeepsLargeElementorData(t *testing.T) {
	f, err := os.Open("testdata/elementor/elementor.wxr.xml")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	d, err := ParseWXR(f, WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	var got string
	for _, it := range d.Items {
		if it.ID == "101" {
			got = it.Meta[elementorDataKey]
		}
	}
	if len(got) <= 2048 {
		t.Fatalf("_elementor_data kept %d bytes, want > 2048", len(got))
	}
	els, err := parseElementorData(got)
	if err != nil || len(els) != 2 {
		t.Fatalf("parse fixture data: %d elements, err %v", len(els), err)
	}
	if els[1].Settings != nil && len(els[1].Settings) != 0 {
		t.Errorf("settings [] should be empty, got %v", els[1].Settings)
	}
}

func nestedJSON(depth int) string {
	return strings.Repeat("[", depth) + strings.Repeat("]", depth)
}

func manyElements(n int) string {
	return "[" + strings.TrimSuffix(strings.Repeat(`{"id":"a","elType":"widget","widgetType":"divider"},`, n), ",") + "]"
}

func TestParseElementorData(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		wantLen int
		wantErr bool
		check   func(t *testing.T, els []elElement)
	}{
		{name: "classic", in: `[{"id":"s1","elType":"section","settings":{"background_color":"#fff"},"elements":[{"id":"c1","elType":"column","settings":{"_column_size":100},"elements":[{"id":"w1","elType":"widget","widgetType":"heading","settings":{"title":"Hi"},"elements":[]}]}]}]`, wantLen: 1,
			check: func(t *testing.T, els []elElement) {
				w := els[0].Elements[0].Elements[0]
				if w.WidgetType != "heading" || w.Settings["title"] != "Hi" {
					t.Errorf("widget = %+v", w)
				}
			}},
		{name: "containers", in: `[{"id":"k1","elType":"container","isInner":false,"settings":{"flex_direction":"row"},"elements":[{"id":"k2","elType":"container","isInner":true,"settings":[],"elements":[]}]}]`, wantLen: 1,
			check: func(t *testing.T, els []elElement) {
				if els[0].ElType != "container" || !els[0].Elements[0].IsInner {
					t.Errorf("tree = %+v", els)
				}
			}},
		{name: "settings empty array", in: `[{"id":"a","elType":"section","settings":[],"elements":[]}]`, wantLen: 1,
			check: func(t *testing.T, els []elElement) {
				if len(els[0].Settings) != 0 {
					t.Errorf("settings = %v", els[0].Settings)
				}
			}},
		{name: "settings empty object", in: `[{"id":"a","elType":"section","settings":{},"elements":[]}]`, wantLen: 1},
		{name: "settings filled array", in: `[{"id":"a","settings":[1]}]`, wantErr: true},
		{name: "settings scalar", in: `[{"id":"a","settings":"x"}]`, wantErr: true},
		{name: "slashed", in: `[{"id":"a","elType":"widget","widgetType":"image","settings":{"u":"https:\/\/x.test\/a.png"}}]`, wantLen: 1,
			check: func(t *testing.T, els []elElement) {
				if els[0].Settings["u"] != "https://x.test/a.png" {
					t.Errorf("u = %v", els[0].Settings["u"])
				}
			}},
		{name: "empty", in: ""},
		{name: "empty list", in: "[]"},
		{name: "blank", in: "  \n"},
		{name: "not json", in: "a:1:{s:1:\"a\";}", wantErr: true},
		{name: "object not list", in: `{"id":"a"}`, wantErr: true},
		{name: "depth 64 ok", in: `[` + strings.Repeat(`{"elements":[`, 31) + strings.Repeat(`]}`, 31) + `]`, wantLen: 1},
		{name: "depth 65", in: nestedJSON(65), wantErr: true},
		{name: "5000 elements", in: manyElements(5000), wantLen: 5000},
		{name: "5001 elements", in: manyElements(5001), wantErr: true},
		{name: "too big", in: `["` + strings.Repeat("a", maxElementorDataBytes) + `"]`, wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			els, err := parseElementorData(tc.in)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("want error, got %d elements", len(els))
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(els) != tc.wantLen {
				t.Fatalf("got %d elements, want %d", len(els), tc.wantLen)
			}
			if tc.check != nil {
				tc.check(t, els)
			}
		})
	}
}

func TestJSONDepth(t *testing.T) {
	if d := jsonDepth([]byte(`{"a":"[[[","b":["\"]]"]}`)); d != 2 {
		t.Errorf("depth = %d, want 2 (brackets in strings do not count)", d)
	}
	if d := jsonDepth([]byte(nestedJSON(1000))); d != maxElementorDepth+1 {
		t.Errorf("depth = %d, want early exit at %d", d, maxElementorDepth+1)
	}
}

func TestSnapSpace(t *testing.T) {
	tests := []struct {
		px   float64
		want string
	}{
		{0, "space-0"}, {4, "space-1"}, {16, "space-4"}, {17.5, "space-4"}, {40, "space-8"}, {41, "space-8"},
		{96, "space-12"}, {27, "27px"}, {100, "100px"}, {29.456, "29.46px"}, {9999, "9999px"},
		{-1, ""}, {10000, ""}, {1e12, ""},
	}
	for _, tc := range tests {
		if got := snapSpace(tc.px); got != tc.want {
			t.Errorf("snapSpace(%v) = %q, want %q", tc.px, got, tc.want)
		}
	}
	nan := 0.0
	nan /= nan
	if got := snapSpace(nan); got != "" {
		t.Errorf("snapSpace(NaN) = %q", got)
	}
}

func TestSnapColor(t *testing.T) {
	pal := map[string]string{"#0f172a": "text", "#c8102e": "accent"}
	tests := []struct{ in, want string }{
		{"#0F172A", "text"}, {"#0f172a", "text"}, {"#fff", "#ffffff"}, {"#AABBCC", "#aabbcc"},
		{"#aabbcc80", "#aabbcc80"}, {"rgb(200, 16, 46)", "accent"}, {"rgb(1,2,3)", "#010203"},
		{"rgba(15,23,42,1)", "text"}, {"rgba(0,0,0,0.5)", "#00000080"}, {"rgba(0 0 0 / 50%)", "#00000080"},
		{"red", ""}, {"", ""}, {"#12", ""}, {"#ggg", ""}, {"rgb(300,0,0)", ""}, {"rgb(1,2)", ""}, {"rgba(1,2,3,x)", ""}, {"rgb(1,2,3", ""},
	}
	for _, tc := range tests {
		if got := snapColor(tc.in, pal); got != tc.want {
			t.Errorf("snapColor(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestLayoutIDs(t *testing.T) {
	var a layoutIDs
	got := []string{a.take("el-", "ab3"), a.take("el-", "ab3"), a.take("el-", "ab3"), a.take("el-", "a b/c"), a.take("el-", ""), a.take("el-", strings.Repeat("x", 100))}
	want := []string{"el-ab3", "el-ab3-2", "el-ab3-3", "el-abc", "el-1", "el-" + strings.Repeat("x", 53)}
	seen := map[string]bool{}
	for i, g := range got {
		if g != want[i] {
			t.Errorf("id %d = %q, want %q", i, g, want[i])
		}
		if !builder.ValidID(g) || seen[g] {
			t.Errorf("id %q invalid or repeated", g)
		}
		seen[g] = true
	}
}

func TestFinishLayout(t *testing.T) {
	ok := []*builder.Node{{ID: "a", T: "container", C: []*builder.Node{{ID: "b", T: "heading", P: map[string]any{"text": "Hi", "level": 2}}}}}
	if doc, note := finishLayout(ok); doc == nil || note != "" {
		t.Fatalf("valid doc: doc %v note %q", doc, note)
	}
	many := make([]*builder.Node, 1001)
	for i := range many {
		many[i] = &builder.Node{ID: "n" + strconv.Itoa(i), T: "divider"}
	}
	if doc, note := finishLayout(many); doc != nil || !strings.Contains(note, "too large") {
		t.Errorf("1001 nodes: doc %v note %q", doc, note)
	}
	bad := []*builder.Node{{ID: "x", T: "heading", P: map[string]any{"nope": true}}}
	if doc, note := finishLayout(bad); doc != nil || !strings.Contains(note, "could not be read") {
		t.Errorf("bad prop: doc %v note %q", doc, note)
	}
}
