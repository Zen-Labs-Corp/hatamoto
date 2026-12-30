package schemaform

import (
	"encoding/json/jsontext"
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
