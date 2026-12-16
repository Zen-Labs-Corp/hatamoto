package builder

import (
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
)

const propsBlockID = "11111111-2222-3333-4444-555555555555"

func TestPropDefsRejects(t *testing.T) {
	many := make([]PropDef, MaxPropDefs+1)
	for i := range many {
		many[i] = PropDef{Key: "k" + strings.Repeat("a", i%20) + string(rune('a'+i/20)), Type: PropText, Label: "L"}
	}
	bad := map[string][]PropDef{
		"bad key":     {{Key: "Title", Type: PropText, Label: "T"}},
		"empty key":   {{Key: "", Type: PropText, Label: "T"}},
		"duplicate":   {{Key: "a", Type: PropText, Label: "T"}, {Key: "a", Type: PropLink, Label: "U"}},
		"bad type":    {{Key: "a", Type: "number", Label: "T"}},
		"empty label": {{Key: "a", Type: PropText, Label: "  "}},
		"long label":  {{Key: "a", Type: PropText, Label: strings.Repeat("é", 81)}},
		"control":     {{Key: "a", Type: PropText, Label: "a\nb"}},
		"too many":    many,
	}
	for name, defs := range bad {
		err := (&Doc{V: 2, Props: defs}).Validate()
		if !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
	ok := []PropDef{{Key: "title", Type: PropText, Label: "Title"}, {Key: "on", Type: PropToggle, Label: strings.Repeat("é", 80)}}
	if err := (&Doc{V: 2, Props: ok}).Validate(); err != nil {
		t.Errorf("valid defs: %v", err)
	}
}

func refPropsDoc(props string) string {
	return `{"v":2,"nodes":[{"id":"a","t":"ref","p":{"block":"` + propsBlockID + `","props":` + props + `}}]}`
}

func TestRefPropsSchema(t *testing.T) {
	keys33 := make([]string, 33)
	for i := range keys33 {
		keys33[i] = `"k` + strings.Repeat("a", i%10) + string(rune('a'+i/10)) + `":"x"`
	}
	bad := map[string]string{
		"number":   `{"title":5}`,
		"nested":   `{"title":{"a":1}}`,
		"null":     `{"title":null}`,
		"bad key":  `{"Title":"x"}`,
		"33 keys":  `{` + strings.Join(keys33, ",") + `}`,
		"array":    `["x"]`,
		"too long": `{"title":"` + strings.Repeat("x", maxText+1) + `"}`,
	}
	for name, p := range bad {
		if err := ValidateRaw([]byte(refPropsDoc(p))); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
	if err := ValidateRaw([]byte(refPropsDoc(`{"title":"x","featured":true}`))); err != nil {
		t.Errorf("valid props: %v", err)
	}
}

func TestDocPropsRoundTrip(t *testing.T) {
	plain := `{"v":2,"nodes":[{"id":"a","t":"heading","p":{"text":"Hi"}}]}`
	for _, in := range []string{plain, `{"v":2,"props":[],"nodes":[{"id":"a","t":"heading","p":{"text":"Hi"}}]}`} {
		d, err := ParseExact([]byte(in))
		if err != nil {
			t.Fatal(err)
		}
		out, err := jsonx.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		if string(out) != plain {
			t.Errorf("round trip of %s = %s, want %s", in, out, plain)
		}
	}
	with := `{"v":2,"props":[{"key":"title","type":"text","label":"Title"}],"nodes":[]}`
	d, err := ParseExact([]byte(with))
	if err != nil {
		t.Fatal(err)
	}
	if out, _ := jsonx.Marshal(d); string(out) != with {
		t.Errorf("round trip = %s, want %s", out, with)
	}
}

func TestToSectionsRefusesProps(t *testing.T) {
	d := &Doc{V: 2, Props: []PropDef{{Key: "a", Type: PropText, Label: "A"}}}
	if _, ok := ToSections(d); ok {
		t.Error("ToSections accepted a doc with props")
	}
	if _, ok := ToSections(&Doc{V: 2}); !ok {
		t.Error("ToSections refused an empty props-free doc")
	}
}

const propsBlockDoc = `{"v":2,"props":[
	{"key":"title","type":"text","label":"Title"},
	{"key":"link","type":"link","label":"Link"},
	{"key":"pic","type":"image","label":"Picture"},
	{"key":"feat","type":"toggle","label":"Featured"}],"nodes":[
	{"id":"h","t":"heading","p":{"text":"Basic","html":"<b>Basic</b>"},"b":{"text":"prop.title"}},
	{"id":"b","t":"button","p":{"text":"Go","href":"/go"},"b":{"href":"prop.link"}},
	{"id":"i","t":"image","p":{"src":"/a.png","alt":"a"},"b":{"src":"prop.pic"}},
	{"id":"w","t":"container","c":[
		{"id":"badge","t":"text","p":{"text":"Hot"},"b":{"hidden":"prop.feat"}},
		{"id":"fixed","t":"text","p":{"text":"Fixed"},"b":{"text":"entity.name"}}]}]}`

func propsBlock(t *testing.T) *Doc {
	t.Helper()
	d, err := ParseExact([]byte(propsBlockDoc))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func nodeByID(t *testing.T, ns []*Node, id string) *Node {
	t.Helper()
	n, _ := (&Doc{Nodes: ns}).Find(id)
	if n == nil {
		t.Fatalf("no node %s", id)
	}
	return n
}

func TestApplyProps(t *testing.T) {
	d := propsBlock(t)
	vals := map[string]any{"title": "Pro", "link": "/pro", "pic": "/b.png", "feat": false}
	out := CopyWithProps(d.Nodes, d.Props, vals)
	if got := nodeByID(t, out, "h"); got.P["text"] != "Pro" || got.P["html"] != nil || got.B != nil {
		t.Errorf("heading = %+v", got)
	}
	if got := nodeByID(t, out, "b"); got.P["href"] != "/pro" || got.P["text"] != "Go" || got.B != nil {
		t.Errorf("button = %+v", got)
	}
	if got := nodeByID(t, out, "i"); got.P["src"] != "/b.png" || got.P["alt"] != "a" {
		t.Errorf("image = %+v", got)
	}
	if got := nodeByID(t, out, "badge"); got.P["hidden"] != true || got.B != nil {
		t.Errorf("badge off = %+v", got)
	}
	if got := nodeByID(t, out, "fixed"); got.B["text"] != "entity.name" {
		t.Errorf("a vocabulary binding was touched: %+v", got)
	}
	if err := (&Doc{V: 2, Nodes: out}).Validate(); err != nil {
		t.Errorf("result does not validate: %v", err)
	}

	// Toggle on clears a master-hidden literal.
	on := propsBlock(t)
	on.Nodes[3].C[0].P["hidden"] = true
	out = CopyWithProps(on.Nodes, on.Props, map[string]any{"feat": true})
	if got := nodeByID(t, out, "badge"); got.P["hidden"] != nil {
		t.Errorf("badge on = %+v", got)
	}
}

func TestApplyPropsKeepsLiterals(t *testing.T) {
	d := propsBlock(t)
	for name, vals := range map[string]any{
		"nil":          nil,
		"not a map":    "x",
		"wrong type":   map[string]any{"title": true, "feat": "yes", "link": 5.0},
		"unknown key":  map[string]any{"nope": "x"},
		"empty":        map[string]any{},
		"typed number": map[string]any{"pic": 1},
	} {
		out := CopyWithProps(d.Nodes, d.Props, vals)
		if got := nodeByID(t, out, "h"); got.P["text"] != "Basic" || got.B != nil {
			t.Errorf("%s: heading = %+v", name, got)
		}
		if got := nodeByID(t, out, "b"); got.P["href"] != "/go" {
			t.Errorf("%s: button = %+v", name, got)
		}
		if got := nodeByID(t, out, "badge"); got.P["hidden"] != nil {
			t.Errorf("%s: badge = %+v", name, got)
		}
	}
	// A binding to an undeclared prop is dropped, its literal stays.
	ns := []*Node{{ID: "x", T: "heading", P: map[string]any{"text": "Lit"}, B: map[string]string{"text": "prop.gone"}}}
	ApplyProps(ns, nil, map[string]any{"gone": "v"})
	if ns[0].P["text"] != "Lit" || ns[0].B != nil {
		t.Errorf("undeclared = %+v", ns[0])
	}
}

func TestApplyPropsLeavesNestedRefProps(t *testing.T) {
	ns := []*Node{{ID: "r", T: "ref", P: map[string]any{"block": propsBlockID, "props": map[string]any{"title": "Inner"}}}}
	ApplyProps(ns, []PropDef{{Key: "title", Type: PropText, Label: "T"}}, map[string]any{"title": "Outer"})
	if got := ns[0].P["props"].(map[string]any)["title"]; got != "Inner" {
		t.Errorf("nested ref props = %v", got)
	}
}

func TestCopyWithPropsDoesNotMutateInput(t *testing.T) {
	d := propsBlock(t)
	before, _ := jsonx.Marshal(d)
	CopyWithProps(d.Nodes, d.Props, map[string]any{"title": "Pro", "feat": false, "link": "/x"})
	after, _ := jsonx.Marshal(d)
	if string(before) != string(after) {
		t.Errorf("input changed:\n%s\n%s", before, after)
	}
}

func TestPropDefaults(t *testing.T) {
	d := propsBlock(t)
	d.Nodes[3].C[0].P["hidden"] = true
	got := PropDefaults(d)
	want := map[string]any{"title": "Basic", "link": "/go", "pic": "/a.png", "feat": false}
	if len(got) != len(want) {
		t.Fatalf("defaults = %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("default %s = %v, want %v", k, got[k], v)
		}
	}
	// First binding in document order wins; an unbound def gets the type's zero.
	d = &Doc{V: 2, Props: []PropDef{{Key: "a", Type: PropText, Label: "A"}, {Key: "t", Type: PropToggle, Label: "T"}, {Key: "z", Type: PropText, Label: "Z"}},
		Nodes: []*Node{
			{ID: "1", T: "heading", P: map[string]any{"text": "first"}, B: map[string]string{"text": "prop.a"}},
			{ID: "2", T: "heading", P: map[string]any{"text": "second"}, B: map[string]string{"text": "prop.a"}}}}
	got = PropDefaults(d)
	if got["a"] != "first" || got["t"] != true || got["z"] != "" {
		t.Errorf("defaults = %v", got)
	}
}

func TestDropPropBinds(t *testing.T) {
	d := propsBlock(t)
	DropPropBinds(d.Nodes)
	if h := nodeByID(t, d.Nodes, "h"); h.B != nil || h.P["text"] != "Basic" {
		t.Errorf("heading = %+v", h)
	}
	if f := nodeByID(t, d.Nodes, "fixed"); f.B["text"] != "entity.name" {
		t.Errorf("vocabulary binding dropped: %+v", f)
	}
}
