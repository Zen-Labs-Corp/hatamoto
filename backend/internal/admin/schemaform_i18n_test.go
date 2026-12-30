package admin

import (
	"context"
	"encoding/json/jsontext"
	"html/template"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/admin/schemaform"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

func TestSchemaformFollowsAdminLanguage(t *testing.T) {
	a := &Admin{deps: Deps{AdminLanguages: shippedLanguages(t)}}
	l := a.adminLocalizerFor(context.Background(), nil, i18ntest.PseudoTag)
	schema := jsontext.Value(`{"type":"object","required":["body","faqs"],"properties":{
		"body":{"type":"string","title":"Body","maxLength":900,"x-hm-widget":"richtext"},
		"api_key":{"type":"string","title":"API key","writeOnly":true},
		"faqs":{"type":"array","title":"Faqs","items":{"type":"object","properties":{"q":{"type":"string"}}}}}}`)
	vals := map[string]any{"faqs": []any{map[string]any{"q": "a"}}}
	out, err := schemaform.Render(schema, vals, schemaform.Options{Localizer: l, Unreadable: map[string]bool{"api_key": true}})
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, en := range []string{"Required", "Move up", "Remove", "Move down"} {
		if !strings.Contains(s, i18ntest.Pseudo(en)) {
			t.Errorf("missing pseudo %q", en)
		}
	}
	lost := "The stored value cannot be read (the server's secret changed). Enter it again to use this plugin."
	if !strings.Contains(s, template.HTMLEscapeString(i18ntest.Pseudo(lost))) {
		t.Error("missing the pseudo stored-secret notice")
	}
	if strings.Contains(s, ">Required<") {
		t.Error("English Required leaked under a pack")
	}
}
