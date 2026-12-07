//go:build integration

package changeset

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
)

func (f *fixture) accessOf(slug string) string {
	f.t.Helper()
	var a *string
	if err := f.db.Pool().QueryRow(f.ctx, `SELECT attributes->'access' FROM hatamoto_entities WHERE schema_id = $1 AND slug = $2`, f.schema.ID, slug).Scan(&a); err != nil {
		f.t.Fatal(err)
	}
	if a == nil {
		return ""
	}
	return *a
}

func (f *fixture) accessItem(key, slug string, attrs map[string]any, extra map[string]any) Item {
	it := f.localizedItem(key, slug, "en", extra)
	p := map[string]any{}
	_ = jsonx.Unmarshal(it.Payload, &p)
	p["attributes"] = attrs
	it.Payload = raw(p)
	return it
}

func TestChangesetAccess(t *testing.T) {
	f := newFixture(t)
	slug := "acc-" + f.tag

	cs := f.begin("")
	f.stage(cs, f.accessItem("ok-"+f.tag, slug, map[string]any{"content": "c", "access": map[string]any{"level": "tiers", "tiers": []string{"pro"}}}, nil))
	f.publish(cs)
	if got := f.accessOf(slug); !strings.Contains(got, `"pro"`) {
		t.Fatalf("stored access = %q", got)
	}

	// A malformed access lands nothing.
	for name, access := range map[string]any{"string": "members", "slug": map[string]any{"level": "tiers", "tiers": []string{"Pro"}}} {
		bad := f.begin("")
		f.stage(bad, f.accessItem("bad-"+name+f.tag, "bad-"+name+"-"+f.tag, map[string]any{"content": "c", "access": access}, nil))
		before := f.entities()
		if res, err := f.eng.Publish(f.ctx, bad); err == nil && res.Applied != 0 {
			t.Errorf("%s: malformed access applied: %+v", name, res)
		}
		if f.entities() != before {
			t.Errorf("%s: an entity landed", name)
		}
	}

	// A translation without access inherits the source's; one with its own keeps it.
	tr := f.begin("")
	srcKey := "ok-" + f.tag
	f.stage(tr, f.accessItem("tr-"+f.tag, "es-"+slug, map[string]any{"content": "c"}, map[string]any{"locale": "es", "translation_of": srcKey}))
	f.stage(tr, f.accessItem("tr2-"+f.tag, "fr-"+slug, map[string]any{"content": "c", "access": map[string]any{"level": "members"}}, map[string]any{"locale": "fr", "translation_of": srcKey}))
	f.publish(tr)
	if got := f.accessOf("es-" + slug); !strings.Contains(got, `"pro"`) {
		t.Errorf("translation access = %q, want the source's", got)
	}
	if got := f.accessOf("fr-" + slug); !strings.Contains(got, "members") || strings.Contains(got, "pro") {
		t.Errorf("translation with own access = %q", got)
	}
}
