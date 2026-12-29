package admin

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

// schemaPickers is a Pickers that also searches one type's entries.
type schemaPickers struct {
	fakePickers
	bySchema map[string][]PickOption
}

func (f schemaPickers) SearchEntitiesOfSchema(_ context.Context, schema, q string, _ int) ([]PickOption, error) {
	return filterPicks(f.bySchema[schema], q), nil
}

func TestPickEntitiesBySchema(t *testing.T) {
	t.Parallel()

	all := []PickOption{{Value: "p1", Label: "About us"}, {Value: "g1", Label: "Ada"}, {Value: "g2", Label: "Alan"}, {Value: "g3", Label: "Grace"}}
	guests := []PickOption{all[1], all[2], all[3]}
	newPickRig := func(p Pickers) *rig {
		return newRig(t, func(d *Deps) { d.Growth.Pickers = p })
	}
	withSchema := newPickRig(schemaPickers{fakePickers: fakePickers{entities: all}, bySchema: map[string][]PickOption{"guest": guests}})
	plain := newPickRig(fakePickers{entities: all})

	get := func(g *rig, query string) (int, string) {
		rec := g.do(http.MethodGet, "/admin/pick/entities?"+query, "owner-token", nil, nil)
		return rec.Code, strings.TrimSpace(rec.Body.String())
	}
	if code, body := get(withSchema, "schema=guest&q=a"); code != 200 || !strings.Contains(body, "Ada") || !strings.Contains(body, "Alan") || !strings.Contains(body, "Grace") || strings.Contains(body, "About us") {
		t.Errorf("schema=guest&q=a: %d %s", code, body)
	}
	if code, body := get(withSchema, "schema=guest&q=ali"); code != 200 || body != "[]" {
		t.Errorf("no match: %d %s", code, body)
	}
	if code, body := get(withSchema, "schema=nope"); code != 200 || body != "[]" {
		t.Errorf("unknown schema must answer []: %d %s", code, body)
	}
	if code, body := get(plain, "schema=guest"); code != 200 || body != "[]" {
		t.Errorf("Pickers without SchemaPickers must answer []: %d %s", code, body)
	}
	if code, body := get(plain, "q=about"); code != 200 || !strings.Contains(body, "About us") {
		t.Errorf("no schema keeps searching every entity: %d %s", code, body)
	}
}
