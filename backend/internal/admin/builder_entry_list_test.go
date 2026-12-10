package admin

import (
	"encoding/json/jsontext"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

const entryListTestSchema = `{"type":"object","properties":{
	"schema":{"type":"string","title":"Content type"},
	"filterAttr":{"type":"string"},
	"filterValue":{"type":"string"},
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
