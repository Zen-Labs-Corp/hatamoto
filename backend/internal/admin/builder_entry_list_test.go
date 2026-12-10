package admin

import (
	"encoding/json/jsontext"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/builder"
)

const entryListTestSchema = `{"type":"object","properties":{
	"schema":{"type":"string","title":"Content type"},
	"filterAttr":{"type":"string"},
	"filterValue":{"type":"string"},
	"limit":{"type":"integer","minimum":1,"maximum":24},
	"order":{"type":"string","enum":["newest","oldest","title","menu_order"]}}}`

const entryListPostSchema = `{"type":"object","properties":{
	"title":{"type":"string"},
	"featured":{"type":"boolean"},
	"features":{"type":"array","items":{"type":"string","enum":["wifi","pool"]}}}}`

func newEntryListRig(t *testing.T) *builderRenderRig {
	t.Helper()
	r := newBuilderRenderRig(t)
	r.a.deps.Content.Theme = func() []ThemeSection {
		return []ThemeSection{
			{Type: entryListType, Title: "Entry list", Schema: jsontext.Value(entryListTestSchema)},
			{Type: "hero", Title: "Hero", Schema: jsontext.Value(heroSchema)},
		}
	}
	r.ents.addSchema(201, "Posts", "post", entryListPostSchema, "{}", false)
	r.ents.addSchema(202, "Block", "block", `{"type":"object"}`, "{}", true)
	return r
}

func (r *builderRenderRig) entryListForm(t *testing.T, typ string, prev map[string]any) componentOut {
	t.Helper()
	code, out := r.component(t, url.Values{"type": {typ}, "node": {"e1"}, "mode": {"form"}, "prev": {rawJSON(t, prev)}})
	if code != 200 {
		t.Fatalf("form: %d", code)
	}
	return out
}

// selectOf returns the <select> element of the named control.
func selectOf(t *testing.T, frag, name string) string {
	t.Helper()
	for _, m := range selectRx.FindAllStringSubmatch(frag, -1) {
		if attr(m[1], "name") == name {
			return m[0]
		}
	}
	return ""
}

func TestEntryListFormOffersTypesAndAttrs(t *testing.T) {
	t.Parallel()
	r := newEntryListRig(t)
	out := r.entryListForm(t, entryListType, map[string]any{"schema": "post"})
	sel := selectOf(t, out.HTML, "n.e1.c.schema")
	if !strings.Contains(sel, `value="post" selected`) || strings.Contains(sel, `value="block"`) {
		t.Errorf("schema select: %s", sel)
	}
	attrs := selectOf(t, out.HTML, "n.e1.c.filterAttr")
	if !strings.Contains(attrs, `value="featured"`) || !strings.Contains(attrs, `value="features"`) {
		t.Errorf("filterAttr select: %s", attrs)
	}
	if !strings.Contains(sel, "Select a content type") || !strings.Contains(attrs, "Any attribute") || strings.Contains(attrs, "Select Only") {
		t.Errorf("placeholders: %s %s", sel, attrs)
	}
}

func TestEntryListFormUnknownTypeKeepsValues(t *testing.T) {
	t.Parallel()
	r := newEntryListRig(t)
	out := r.entryListForm(t, entryListType, map[string]any{"schema": "gone", "filterAttr": "old"})
	if sel := selectOf(t, out.HTML, "n.e1.c.schema"); !strings.Contains(sel, `value="gone" selected`) {
		t.Errorf("schema select: %s", sel)
	}
	if selectOf(t, out.HTML, "n.e1.c.filterAttr") != "" || !strings.Contains(out.HTML, `value="old"`) {
		t.Errorf("filterAttr should be a text input holding old: %s", out.HTML)
	}
}

func TestEntryListComponentRoundTrip(t *testing.T) {
	t.Parallel()
	r := newEntryListRig(t)
	content := map[string]any{"schema": "post", "filterAttr": "featured", "filterValue": "true", "order": "title"}
	prev := rawJSON(t, content)
	out := r.entryListForm(t, entryListType, content)
	form := fragmentValues(out.HTML)
	form.Set("type", entryListType)
	form.Set("node", "e1")
	form.Set("mode", "decode")
	form.Set("prev", prev)
	code, got := r.component(t, form)
	if code != 200 || len(got.Errors) > 0 || !reflect.DeepEqual(got.Content, content) {
		t.Fatalf("decode: %d %+v", code, got)
	}
}

func TestEntryListChoicesOnlyForEntryList(t *testing.T) {
	t.Parallel()
	r := newEntryListRig(t)
	out := r.entryListForm(t, "hero", map[string]any{"heading": "Hi"})
	if strings.Contains(out.HTML, `name="n.e1.c.schema"`) {
		t.Errorf("hero form changed: %s", out.HTML)
	}
	if got := r.a.componentChoices(t.Context(), ThemeSection{Type: "hero"}, nil); got != nil {
		t.Errorf("hero choices = %v", got)
	}
}

func (r *builderRenderRig) entryListDecode(t *testing.T, fields map[string]string) componentOut {
	t.Helper()
	form := url.Values{"type": {entryListType}, "node": {"e1"}, "mode": {"decode"}, "prev": {"{}"}}
	for k, v := range fields {
		form.Set("n.e1.c."+k, v)
	}
	code, out := r.component(t, form)
	if code != 200 {
		t.Fatalf("decode: %d", code)
	}
	return out
}

func TestEntryListMenuOrderRefused(t *testing.T) {
	t.Parallel()
	r := newEntryListRig(t)

	if out := r.entryListDecode(t, map[string]string{"schema": "post", "order": "menu_order"}); len(out.Errors) > 0 {
		t.Errorf("normal type refused: %+v", out.Errors)
	}
	for _, schema := range []string{"block", "gone", ""} {
		out := r.entryListDecode(t, map[string]string{"schema": schema, "order": "menu_order"})
		if len(out.Errors["order"]) != 1 || !strings.Contains(out.Errors["order"][0], "Menu order needs") {
			t.Errorf("schema %q: errors %+v", schema, out.Errors)
		}
		if !strings.Contains(out.HTML, "hm-field__error") {
			t.Errorf("schema %q: error not rendered: %s", schema, out.HTML)
		}
	}
	if out := r.entryListDecode(t, map[string]string{"schema": "gone", "order": "newest"}); len(out.Errors) > 0 {
		t.Errorf("newest refused: %+v", out.Errors)
	}
}

func TestEntryListMenuOrderStructuralPostSkipsCheck(t *testing.T) {
	t.Parallel()
	r := newEntryListRig(t)
	form := url.Values{"type": {entryListType}, "node": {"e1"}, "mode": {"decode"}, "prev": {"{}"},
		"n.e1.c.schema": {"block"}, "n.e1.c.order": {"menu_order"}, "_add.n.e1.c.items": {"1"}}
	_, out := r.component(t, form)
	if !out.Structural || len(out.Errors["order"]) > 0 {
		t.Errorf("structural post: %+v", out)
	}
}

func TestEntryListMenuOrderOutlineErrors(t *testing.T) {
	t.Parallel()
	r := newEntryListRig(t)
	doc, err := builder.Parse([]byte(`{"v":2,"nodes":[{"id":"e1","t":"component","p":{"type":"entry_list","content":{}}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	form := url.Values{"n.e1.c.schema": {"block"}, "n.e1.c.order": {"menu_order"}}
	st := r.a.applyOutlineValues(t.Context(), doc, form)
	if len(st.formErrs["e1"]["order"]) != 1 {
		t.Errorf("outline errors: %+v", st.formErrs)
	}
}

func TestEntryListDecodeSchemaChangeRerendersForm(t *testing.T) {
	t.Parallel()
	r := newEntryListRig(t)
	r.ents.addSchema(203, "News", "news", `{"type":"object","properties":{"headline":{"type":"string"}}}`, "{}", false)
	post := func(prev map[string]any, schema string) componentOut {
		form := url.Values{"type": {entryListType}, "node": {"e1"}, "mode": {"decode"}, "prev": {rawJSON(t, prev)},
			"n.e1.c.schema": {schema}, "n.e1.c.filterAttr": {"featured"}}
		code, out := r.component(t, form)
		if code != 200 {
			t.Fatalf("decode: %d", code)
		}
		return out
	}
	out := post(map[string]any{"schema": "post", "filterAttr": "featured"}, "news")
	attrs := selectOf(t, out.HTML, "n.e1.c.filterAttr")
	if !strings.Contains(attrs, `value="headline"`) || !strings.Contains(attrs, `value="featured" selected`) {
		t.Errorf("filterAttr after type change (kept value expected): %q", attrs)
	}
	if !out.Structural {
		t.Error("clean type change should be structural")
	}
	form := url.Values{"type": {entryListType}, "node": {"e1"}, "mode": {"decode"},
		"prev": {rawJSON(t, map[string]any{"schema": "post"})}, "n.e1.c.schema": {"news"}, "n.e1.c.limit": {"50"}}
	code, bad := r.component(t, form)
	if code != 200 || len(bad.Errors) == 0 || bad.Structural ||
		!strings.Contains(selectOf(t, bad.HTML, "n.e1.c.filterAttr"), `value="headline"`) {
		t.Errorf("type change with errors: code=%d structural=%v errors=%v", code, bad.Structural, bad.Errors)
	}
	if out := post(map[string]any{"schema": "post", "filterAttr": "featured"}, "post"); out.HTML != "" {
		t.Errorf("unchanged type should not re-render: %s", out.HTML)
	}
}
