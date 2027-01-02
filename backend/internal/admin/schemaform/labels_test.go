package schemaform

import (
	"strings"
	"testing"
)

const labelsSchema = `{"type":"object","properties":{
"a":{"type":"string","title":"Title A"},
"k":{"type":"string","enum":["x","y"],"title":"Title K"},
"o":{"type":"object","title":"Title O","properties":{"s":{"type":"string","title":"Title S"}}},
"list":{"type":"array","title":"Title List","items":{"type":"object","properties":{"q":{"type":"string","title":"Title Q"}}}},
"tags":{"type":"array","title":"Title Tags","items":{"type":"string","format":"uri"}},
"key":{"type":"string","title":"Title Key","writeOnly":true}}}`

func TestRenderLabels(t *testing.T) {
	t.Parallel()

	values := map[string]any{"list": []any{map[string]any{"q": "one"}}, "tags": []any{"https://example.com"}}
	render := func(t *testing.T, labels map[string]string) string {
		t.Helper()
		out, err := Render([]byte(labelsSchema), values, Options{Labels: labels})
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	check := func(t *testing.T, out string, want []string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(out, w) {
				t.Errorf("missing %q in:\n%s", w, out)
			}
		}
	}

	t.Run("override", func(t *testing.T) {
		t.Parallel()
		out := render(t, map[string]string{"a": "Alpha", "k": "Kind", "o": "Obj", "o.s": "Sub", "list": "Rows", "list.q": "Question", "tags": "Links", "key": "Secret"})
		check(t, out, []string{
			`for="sf-a">Alpha<`, `placeholder="Enter Alpha"`,
			`<option value="">Select Kind</option>`,
			`<legend class="hm-field__label">Obj</legend>`, `for="sf-o-s">Sub<`,
			`for="sf-list-0-q">Question<`, `aria-label="Move Rows item 1 up"`,
			`Links 1`, `placeholder="Enter Secret"`,
		})
		if strings.Contains(out, "Title A") || strings.Contains(out, "Title Q") {
			t.Error("a title survived its override")
		}
	})

	for name, labels := range map[string]map[string]string{"nil": nil, "empty entry": {"a": ""}} {
		t.Run("control "+name, func(t *testing.T) {
			t.Parallel()
			check(t, render(t, labels), []string{`for="sf-a">Title A<`, `placeholder="Enter Title A"`, `<option value="">Select Title K</option>`, `for="sf-list-0-q">Title Q<`})
		})
	}
}
