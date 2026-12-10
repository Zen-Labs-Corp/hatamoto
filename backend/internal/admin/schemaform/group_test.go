package schemaform

import (
	"encoding/json/jsontext"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func renderGroups(t *testing.T, schema string) string {
	t.Helper()
	out, err := Render(jsontext.Value(schema), nil, Options{})
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestGroupHeadingsRenderOncePerGroupInOrder(t *testing.T) {
	html := renderGroups(t, `{"type":"object","x-hm-order":["a","b","c","d","e"],"properties":{
		"a":{"type":"string","x-hm-group":"Profile"},
		"b":{"type":"string","x-hm-group":"Links"},
		"c":{"type":"string","x-hm-group":"Profile"},
		"d":{"type":"string"},
		"e":{"type":"string","x-hm-group":"Links"}}}`)
	if n := strings.Count(html, `<h3 class="hm-sf-group">`); n != 2 {
		t.Fatalf("headings = %d, want 2:\n%s", n, html)
	}
	idx := func(s string) int { return strings.Index(html, s) }
	d, prof, links := idx(`id="sf-d"`), idx(">Profile</h3>"), idx(">Links</h3>")
	if !(d >= 0 && d < prof && prof < links) {
		t.Errorf("order wrong: ungrouped %d, Profile %d, Links %d", d, prof, links)
	}
	// a and c sit together under Profile, b and e under Links.
	if !(idx(`id="sf-a"`) > prof && idx(`id="sf-c"`) > idx(`id="sf-a"`) && idx(`id="sf-c"`) < links) {
		t.Errorf("Profile members not contiguous")
	}
	if !(idx(`id="sf-b"`) > links && idx(`id="sf-e"`) > idx(`id="sf-b"`)) {
		t.Errorf("Links members not contiguous")
	}
}

func TestUngroupedSchemaHasNoHeading(t *testing.T) {
	html := renderGroups(t, `{"type":"object","properties":{"a":{"type":"string"},"b":{"type":"string","x-hm-group":"  "}}}`)
	if strings.Contains(html, "hm-sf-group") {
		t.Errorf("unexpected heading:\n%s", html)
	}
}

func TestUnknownGroupKeyIgnored(t *testing.T) {
	html := renderGroups(t, `{"type":"object","properties":{"a":{"type":"string","x-hm-groupe":"Oops"}}}`)
	if strings.Contains(html, "Oops") || strings.Contains(html, "hm-sf-group") {
		t.Errorf("unknown key rendered:\n%s", html)
	}
}

const twoGroups = `{"type":"object","x-hm-order":["a","b","c"],"properties":{
	"a":{"type":"string","x-hm-group":"Profile"},
	"b":{"type":"string","x-hm-group":"Links"},
	"c":{"type":"string","x-hm-group":"Links"}}}`

func TestGroupsWrapInOneSectionEachWhenOptedIn(t *testing.T) {
	out, err := Render(jsontext.Value(twoGroups), nil, Options{Sections: true})
	if err != nil {
		t.Fatal(err)
	}
	html := string(out)
	if o, c := strings.Count(html, `<div class="hm-sf-section">`), strings.Count(html, `<div class="hm-sf-cols">`); o != 2 || c != 2 {
		t.Errorf("sections = %d, columns = %d, want 2 each:\n%s", o, c, html)
	}
	// Each section closes its columns and itself before the next opens.
	if !strings.Contains(html, "</div>\n</div>\n<div class=\"hm-sf-section\">") || !strings.HasSuffix(strings.TrimSpace(html), "</div>\n</div>") {
		t.Errorf("sections not closed in order:\n%s", html)
	}
	if strings.Contains(renderGroups(t, `{"type":"object","properties":{"a":{"type":"string"}}}`), "hm-sf-section") {
		t.Error("ungrouped schema gets a section wrapper")
	}
}

// Without Options.Sections a group is only a heading, as before sections existed.
func TestGroupsStayPlainHeadingsByDefault(t *testing.T) {
	html := renderGroups(t, twoGroups)
	if strings.Contains(html, "hm-sf-section") || strings.Contains(html, "hm-sf-cols") {
		t.Errorf("section wrapper without opt-in:\n%s", html)
	}
	if n := strings.Count(html, `<h3 class="hm-sf-group">`); n != 2 {
		t.Errorf("headings = %d, want 2", n)
	}
}

func TestRepeaterItemLabelNamesTheAddButton(t *testing.T) {
	html := renderGroups(t, `{"type":"object","properties":{
		"points":{"type":"array","title":"Contact points","x-hm-item-label":"contact point","items":{"type":"object","properties":{"n":{"type":"string"}}}},
		"faqs":{"type":"array","title":"Faqs","items":{"type":"object","properties":{"n":{"type":"string"}}}}}}`)
	if !strings.Contains(html, ">Add contact point</button>") || !strings.Contains(html, ">Add Faqs item</button>") {
		t.Errorf("Add buttons wrong:\n%s", html)
	}
}

func TestAddIconOnlyWhenGiven(t *testing.T) {
	schema := jsontext.Value(`{"type":"object","properties":{"points":{"type":"array","x-hm-item-label":"point","items":{"type":"object","properties":{"n":{"type":"string"}}}}}}`)
	plain, err := Render(schema, nil, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(plain), `formnovalidate>Add point</button>`) {
		t.Errorf("plain Add button changed:\n%s", plain)
	}
	withIcon, err := Render(schema, nil, Options{AddIcon: `<svg id="plus"></svg>`})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(withIcon), `formnovalidate><svg id="plus"></svg>Add point</button>`) {
		t.Errorf("icon missing:\n%s", withIcon)
	}
}

func TestKeepBlankKeepsPositionalItems(t *testing.T) {
	schema := jsontext.Value(`{"type":"object","properties":{
		"rows":{"type":"array","items":{"type":"object","properties":{
			"feature":{"type":"string"},
			"values":{"type":"array","x-hm-keep-blank":true,"items":{"type":"string","format":"textarea"}}}}},
		"tags":{"type":"array","items":{"type":"string","format":"textarea"}}}}`)
	form := url.Values{
		"_present.rows": {"1"}, "_present.rows.0.values": {"1"}, "_present.tags": {"1"},
		"rows.0.feature":  {"Sites"},
		"rows.0.values.0": {"1"}, "rows.0.values.1": {""}, "rows.0.values.2": {"Unlimited"},
		"tags.0": {"a"}, "tags.1": {""}, "tags.2": {"c"},
	}
	got, errs := Decode(schema, form, nil, Options{})
	if len(errs) != 0 {
		t.Fatalf("errors: %v", errs)
	}
	rows, _ := got["rows"].([]any)
	if len(rows) != 1 {
		t.Fatalf("rows = %v", got["rows"])
	}
	if v := rows[0].(map[string]any)["values"]; !reflect.DeepEqual(v, []any{"1", "", "Unlimited"}) {
		t.Errorf("values = %#v, want the blank cell kept in place", v)
	}
	if tags := got["tags"]; !reflect.DeepEqual(tags, []any{"a", "c"}) {
		t.Errorf("tags = %#v, other string arrays must still drop blanks", tags)
	}
}
