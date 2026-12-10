package schemaform

import (
	"encoding/json/jsontext"
	"reflect"
	"strings"
	"testing"
)

const choiceSchema = `{"type":"object","properties":{"schema":{"type":"string","title":"Content type"}}}`

var testChoices = map[string][]Choice{"schema": {{"post", "Posts"}, {"page", "Pages"}}}

func renderChoice(t *testing.T, schema string, vals map[string]any, ch map[string][]Choice) string {
	t.Helper()
	out, err := Render(jsontext.Value(schema), vals, Options{Prefix: "n.", Choices: ch})
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestChoicesSelect(t *testing.T) {
	t.Parallel()
	out := renderChoice(t, choiceSchema, map[string]any{"schema": "post"}, testChoices)
	for _, want := range []string{"<select", `value="post" selected`, ">Posts<", ">Pages<"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
	if strings.Index(out, "Select Content type") > strings.Index(out, ">Posts<") || !strings.Contains(out, "Select Content type") {
		t.Errorf("placeholder option not first: %s", out)
	}
}

func TestChoicesKeepStoredValue(t *testing.T) {
	t.Parallel()
	out := renderChoice(t, choiceSchema, map[string]any{"schema": "gone"}, testChoices)
	if !strings.Contains(out, `value="gone" selected`) {
		t.Errorf("stored value not kept as selected option: %s", out)
	}
}

func TestChoicesAbsentStaysText(t *testing.T) {
	t.Parallel()
	for _, ch := range []map[string][]Choice{nil, {"schema": {}}} {
		out := renderChoice(t, choiceSchema, map[string]any{"schema": "post"}, ch)
		if strings.Contains(out, "<select") || !strings.Contains(out, `type="text"`) {
			t.Errorf("want a text input: %s", out)
		}
	}
}

func TestChoicesRoundTrip(t *testing.T) {
	t.Parallel()
	out := renderChoice(t, choiceSchema, map[string]any{"schema": "post"}, testChoices)
	got, errs := Decode(jsontext.Value(choiceSchema), formFromHTML(t, out), nil, Options{Prefix: "n."})
	if len(errs) != 0 || !reflect.DeepEqual(got, map[string]any{"schema": "post"}) {
		t.Fatalf("got %v, %v", got, errs)
	}
}

func TestChoicesIgnoredForEnum(t *testing.T) {
	t.Parallel()
	schema := `{"type":"object","properties":{"schema":{"type":"string","enum":["a","b"]}}}`
	out := renderChoice(t, schema, map[string]any{"schema": "a"}, testChoices)
	if !strings.Contains(out, `value="b"`) || strings.Contains(out, ">Posts<") {
		t.Errorf("enum options expected, choices ignored: %s", out)
	}
}
