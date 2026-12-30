package schemaform

import (
	"encoding/json/jsontext"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
)

func TestRenderZeroLocalizerIsEnglish(t *testing.T) {
	schema := jsontext.Value(`{"type":"object","required":["body","faqs"],"properties":{
		"body":{"type":"string","title":"Body","maxLength":900,"x-hm-widget":"richtext"},
		"api_key":{"type":"string","title":"API key","writeOnly":true},
		"faqs":{"type":"array","title":"Faqs","items":{"type":"object","properties":{"q":{"type":"string"}}}}}}`)
	vals := map[string]any{"faqs": []any{map[string]any{"q": "a"}, map[string]any{"q": "b"}}}
	out, err := Render(schema, vals, Options{Unreadable: map[string]bool{"api_key": true}})
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, want := range []string{
		`(</span>Required<span`, `(2 items)`, `aria-label="Move Faqs item 1 up"`, `aria-label="Remove Faqs item 2"`,
		`>Move down<`, `Add Faqs item`, `The stored value cannot be read (the server's secret changed).`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("output lacks %q", want)
		}
	}
	if strings.Contains(s, "server&#39;s") {
		t.Error("the apostrophe was escaped: trText lost its English branch")
	}
}

func TestDecodeZeroLocalizerIsEnglish(t *testing.T) {
	schema := jsontext.Value(`{"type":"object","properties":{
		"n":{"type":"integer"},"f":{"type":"number"},
		"pick":{"type":"string","enum":["a","b"]},
		"tags":{"type":"array","items":{"type":"string"}},
		"one":{"type":"array","x-entity-schema":"guest","x-multiple":false,"items":{"type":"string"}},
		"many":{"type":"array","x-entity-schema":"guest","items":{"type":"string"}}}}`)
	var tags []string
	for i := 0; i <= MaxItems; i++ {
		tags = append(tags, "t"+strconv.Itoa(i))
	}
	form := url.Values{
		"_present.tags": {"1"}, "_present.one": {"1"}, "_present.many": {"1"},
		"n": {"x"}, "f": {"y"}, "pick": {"zzz"}, "tags": tags,
		"one": {refID1 + "," + refID2}, "many": {"not-an-id"},
	}
	_, errs := Decode(schema, form, nil, Options{})
	for path, want := range map[string]string{
		"n":    "Enter a whole number",
		"f":    "Enter a number",
		"pick": "Choose one of the options",
		"tags": "Add at most 500 items",
		"one":  "Choose only one",
		"many": "Enter valid entity IDs",
	} {
		if got := errs[path]; len(got) != 1 || got[0] != want {
			t.Errorf("%s: errors = %q, want %q", path, got, want)
		}
	}
}

func TestValidateZeroLocalizerIsEnglish(t *testing.T) {
	schema := jsontext.Value(`{"type":"object","required":["title","anon"],"properties":{
		"title":{"type":"string","title":"Title","minLength":1,"maxLength":3,"pattern":"^[a-z]*$"},
		"short":{"type":"string","minLength":1},
		"mail":{"type":"string","format":"email"},"site":{"type":"string","format":"uri"},
		"day":{"type":"string","format":"date"},"hour":{"type":"string","format":"time"},
		"age":{"type":"number","minimum":2.5,"maximum":9},
		"kind":{"type":"string","enum":["a"]},
		"int":{"type":"integer"},"num":{"type":"number"},"flag":{"type":"boolean"},
		"list":{"type":"array","items":{"type":"string"}},"obj":{"type":"object"},
		"one":{"type":"array","minItems":1,"items":{"type":"string"}},
		"two":{"type":"array","minItems":2,"items":{"type":"string"}},
		"cap":{"type":"array","maxItems":1,"items":{"type":"string"}}}}`)
	attrs := jsontext.Value(`{"title":"ABCD","short":"","mail":"x","site":"x","day":"x","hour":"x","age":1,"kind":"z",
		"int":"x","num":"x","flag":"x","list":"x","obj":"x","one":[],"two":["a"],"cap":["a","b"]}`)
	errs := Validate(i18n.Localizer{}, schema, attrs)
	for path, want := range map[string]string{
		"anon":  "anon is required",
		"short": "Use at least 1 characters",
		"mail":  "Enter a valid email address",
		"site":  "Enter a valid URL",
		"day":   "Enter a valid date",
		"hour":  "Enter a valid time",
		"age":   "Enter a number of at least 2.5",
		"kind":  "Choose one of the options",
		"int":   "Enter a whole number",
		"num":   "Enter a number",
		"flag":  "Choose yes or no",
		"list":  "Enter a list",
		"obj":   "Enter an object",
		"one":   "Add at least 1 item",
		"two":   "Add at least 2 items",
		"cap":   "Add at most 1",
	} {
		if got := errs[path]; len(got) == 0 || got[0] != want {
			t.Errorf("%s: errors = %q, want %q", path, got, want)
		}
	}
	got := errs["title"]
	for _, want := range []string{"Use at most 3 characters", "Title is not in the expected format"} {
		if !slices.Contains(got, want) {
			t.Errorf("title: errors = %q, want %q among them", got, want)
		}
	}
	if got := Validate(i18n.Localizer{}, jsontext.Value(`{"type":"string","pattern":"^a$"}`), jsontext.Value(`"b"`)); got[""][0] != "This field is not in the expected format" {
		t.Errorf("root pattern: %v", got)
	}
	if got := Validate(i18n.Localizer{}, jsontext.Value(`{"type":"object","additionalProperties":false,"properties":{}}`), jsontext.Value(`{"x":1}`)); len(got) == 0 {
		t.Error("a library-only failure reported nothing")
	}
}
