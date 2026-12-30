package admin

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/authztest"
	"hatamoto.dev/core/internal/entity"
)

const factSchema = `{"type":"object","properties":{"name":{"type":"string"},"body":{"type":"string","x-hm-field":"richtext"},
 "hours":{"type":"object","properties":{"friday":{"type":"string","title":"Friday"}}}}}`

// factRig builds an admin with one published entry the fact picker can read.
func factRig(t *testing.T, status entity.EntityStatus) (*rig, string) {
	t.Helper()
	ents := newFakeEntities()
	sc := ents.addSchema(1, "Location", "location", factSchema, `{}`, false)
	e := ents.addEntity(1, sc, "Harbour", "harbour", status, `{"name":"Harbour","body":"<p>x</p>","hours":{"friday":"9-17"}}`, t0)
	e.Locale = "en"
	return newRig(t, func(d *Deps) { d.Content.Entities = ents }), e.ID.String()
}

// TestPickFactFields checks the allowed answer lists leaves with values and skips rich text.
func TestPickFactFields(t *testing.T) {
	t.Parallel()
	g, id := factRig(t, entity.StatusPublished)
	rec := g.do("GET", "/admin/pick/fact-fields?entry="+id, "owner-token", nil, nil)
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Type"), "json") {
		t.Fatalf("status %d %s", rec.Code, body)
	}
	for _, want := range []string{`"path":"hours.friday"`, `"value":"9-17"`, `"label":"Hours › Friday"`, `"label":"Harbour"`, `"locale":"en"`} {
		if !strings.Contains(body, want) {
			t.Errorf("body lacks %s: %s", want, body)
		}
	}
	if strings.Contains(body, `"path":"body"`) {
		t.Errorf("rich text offered: %s", body)
	}
}

// TestPickFactFieldsNotFound checks a bad uuid and an unknown entry are 404.
func TestPickFactFieldsNotFound(t *testing.T) {
	t.Parallel()
	g, _ := factRig(t, entity.StatusPublished)
	for _, q := range []string{"", "?entry=nope", "?entry=00000000-0000-0000-0000-000000000099"} {
		if rec := g.do("GET", "/admin/pick/fact-fields"+q, "owner-token", nil, nil); rec.Code != http.StatusNotFound {
			t.Errorf("%q: status %d, want 404", q, rec.Code)
		}
	}
	if rec := g.do("GET", "/admin/pick/fact-fields?entry=x", "", nil, nil); rec.Code == 200 {
		t.Error("needs a session")
	}
}

// TestPickFactFieldsReadRefused checks an entry the user may not read is a 404 with no values.
// The authorizer is process-wide, so this test is not parallel.
func TestPickFactFieldsReadRefused(t *testing.T) {
	g, id := factRig(t, entity.StatusDraft)
	authztest.Use(t, authztest.Func(func(ctx context.Context, s authz.Subject, a authz.Action, o authz.Object) (bool, error) {
		if a == authz.ActionEntityRead && o.Status == string(entity.StatusDraft) {
			return false, nil
		}
		return authz.Default().Can(ctx, s, a, o)
	}))
	rec := g.do("GET", "/admin/pick/fact-fields?entry="+id, "owner-token", nil, nil)
	if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "9-17") {
		t.Errorf("status %d, body %s", rec.Code, rec.Body.String())
	}
}
