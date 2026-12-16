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
