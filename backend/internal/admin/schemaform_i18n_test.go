package admin

import (
	"context"
	"encoding/json/jsontext"
	"html/template"
	"net/url"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/admin/schemaform"
	"hatamoto.dev/core/internal/i18n"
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

func TestSchemaformErrorsFollowAdminLanguage(t *testing.T) {
	a := &Admin{deps: Deps{AdminLanguages: shippedLanguages(t)}}
	l := a.adminLocalizerFor(context.Background(), nil, i18ntest.PseudoTag)
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	schema := jsontext.Value(`{"type":"object","properties":{
		"n":{"type":"integer"},"pick":{"type":"string","enum":["a","b"]},
		"start":{"type":"string","format":"date-time"},
		"many":{"type":"array","x-entity-schema":"guest","items":{"type":"string"}}}}`)
	var gap string
	for d := 1; d <= 31 && gap == ""; d++ {
		typed := time.Date(2099, time.March, d, 2, 30, 0, 0, time.UTC).Format("2006-01-02T15:04")
		if at, _ := time.ParseInLocation("2006-01-02T15:04", typed, ny); at.Format("2006-01-02T15:04") != typed {
			gap = typed
		}
	}
	form := url.Values{"n": {"x"}, "pick": {"zzz"}, "start": {gap}, "_present.many": {"1"}, "many": {"nope"}}
	_, errs := schemaform.Decode(schema, form, nil, schemaform.Options{Localizer: l, Location: ny})
	for path, want := range map[string]string{
		"n":     i18ntest.Pseudo("Enter a whole number"),
		"pick":  i18ntest.Pseudo("Choose one of the options"),
		"many":  i18ntest.Pseudo("Enter valid entity IDs"),
		"start": i18n.Format(i18ntest.Pseudo("That time does not exist in {zone} (the clocks change then). Pick another"), i18n.A("zone", "America/New_York")),
	} {
		if got := errs[path]; len(got) != 1 || got[0] != want {
			t.Errorf("%s: errors = %q, want %q", path, got, want)
		}
	}

	tags := schemaform.MaxItems + 1
	var list []string
	for i := 0; i < tags; i++ {
		list = append(list, "t"+string(rune('a'+i%26))+string(rune('a'+i/26%26))+string(rune('a'+i/676)))
	}
	_, errs = schemaform.Decode(jsontext.Value(`{"type":"object","properties":{"tags":{"type":"array","items":{"type":"string"}}}}`),
		url.Values{"_present.tags": {"1"}, "tags": list}, nil, schemaform.Options{Localizer: l})
	if want := i18n.Format(i18ntest.Pseudo("Add at most {n} items"), i18n.N(schemaform.MaxItems)); len(errs["tags"]) != 1 || errs["tags"][0] != want {
		t.Errorf("tags: errors = %q, want %q", errs["tags"], want)
	}
}

func TestSchemaformValidateFollowsAdminLanguage(t *testing.T) {
	a := &Admin{deps: Deps{AdminLanguages: shippedLanguages(t)}}
	l := a.adminLocalizerFor(context.Background(), nil, i18ntest.PseudoTag)
	p := i18ntest.Pseudo
	schema := jsontext.Value(`{"type":"object","required":["title","anon"],"properties":{
		"title":{"type":"string","title":"Title"},
		"anon":{"type":"string"},
		"age":{"type":"number","title":"Age","minimum":2.5},
		"tags":{"type":"array","title":"Tags","minItems":2,"items":{"type":"string"}},
		"few":{"type":"array","title":"Few","minItems":1,"items":{"type":"string"}}}}`)
	errs := schemaform.Validate(l, schema, jsontext.Value(`{"age":1,"tags":["a"],"few":[]}`))
	for path, want := range map[string]string{
		"title": i18n.Format(p("{label} is required"), i18n.A("label", "Title")),
		"anon":  i18n.Format(p("{label} is required"), i18n.A("label", "Anon")),
		"age":   i18n.Format(p("Enter a number of at least {min}"), i18n.A("min", "2.5")),
		"tags":  i18n.Format(p("Add at least {n} items"), i18n.N(2)),
		"few":   i18n.Format(p("Add at least {n} item"), i18n.N(1)),
	} {
		if got := errs[path]; len(got) != 1 || got[0] != want {
			t.Errorf("%s: errors = %q, want %q", path, got, want)
		}
	}
	rootErrs := schemaform.Validate(l, jsontext.Value(`{"type":"string","pattern":"^a$"}`), jsontext.Value(`"b"`))
	if got := rootErrs[""]; len(got) != 1 || got[0] != p("This field is not in the expected format") {
		t.Errorf("root pattern: errors = %q", got)
	}
}
