package schemaform

import (
	"encoding/json/jsontext"
	"net/url"
	"strconv"
	"strings"
	"testing"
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
