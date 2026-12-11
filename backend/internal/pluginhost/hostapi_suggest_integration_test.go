//go:build integration

package pluginhost

import (
	"context"
	"encoding/json/jsontext"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/sdk"
)

// publishOwnerEntry makes an owner entry of the rig's schema and returns its id.
func (r *csRig) publishOwnerEntry(name string) string {
	r.t.Helper()
	ctx := context.Background()
	cs, err := r.eng.Begin(ctx, r.rc.RunID, "")
	if err != nil {
		r.t.Fatal(err)
	}
	if err := r.eng.Stage(ctx, cs, changeset.Item{Kind: changeset.KindEntity, Op: changeset.OpUpsert,
		Payload: jsontext.Value(`{"schema":"` + r.schema + `","name":"` + name + `","slug":"` + r.key(name) + `","status":"published","attributes":{"content":"old","other":"o"}}`)}); err != nil {
		r.t.Fatal(err)
	}
	if _, err := r.eng.Publish(ctx, cs); err != nil {
		r.t.Fatal(err)
	}
	var id string
	if err := r.runs.DB.Pool().QueryRow(ctx, `SELECT id::text FROM hatamoto_entities WHERE slug = $1`, r.key(name)).Scan(&id); err != nil {
		r.t.Fatal(err)
	}
	return id
}

func (r *csRig) suggestionState(id string) string {
	r.t.Helper()
	var out sdk.SuggestionStates
	res := r.mustCall(sdk.FnChangesetEntitySuggestions, sdk.SuggestionQuery{EntityIDs: []string{id}})
	if err := jsonx.UnmarshalPinned(res, &out); err != nil || len(out.States) != 1 || out.States[0].EntityID != id {
		r.t.Fatalf("suggestions: %s %v", res, err)
	}
	return out.States[0].State
}

func TestSuggestFns(t *testing.T) {
	r := newCSRig(t)
	if err := r.a.grants.(*GrantStore).Set(context.Background(), r.rc.Plugin, []sdk.Permission{sdk.PermEntitiesRead}); err != nil {
		t.Fatal(err)
	}
	id := r.publishOwnerEntry("owned")
	fields := func(k string) map[string]jsontext.Value { return map[string]jsontext.Value{k: jsontext.Value(`"new"`)} }

	// No suggests declared: refused.
	if _, he := r.call(sdk.FnChangesetEntitySuggest, sdk.EntitySuggest{EntityID: id, Fields: fields("content")}); he == nil || he.Code != sdk.ErrInvalidArgument {
		t.Fatalf("undeclared: %v", he)
	}
	r.rc.Suggests = []sdk.Suggest{{Schema: r.schema, Fields: []string{"content"}}}
	if got := r.suggestionState(id); got != sdk.SuggestionNone {
		t.Fatalf("before: %s", got)
	}
	res := r.mustCall(sdk.FnChangesetEntitySuggest, sdk.EntitySuggest{EntityID: id, Fields: fields("content")})
	var up sdk.UpsertResult
	if err := jsonx.UnmarshalPinned(res, &up); err != nil || up.SourceKey != "suggest:"+id {
		t.Fatalf("result %s %v", res, err)
	}
	if got := r.suggestionState(id); got != sdk.SuggestionOpen {
		t.Fatalf("after stage: %s", got)
	}
	if n := r.count(`SELECT count(*) FROM hatamoto_changeset_items WHERE changeset_id = $1 AND suggested_by IS NOT NULL`, r.cs); n != 1 {
		t.Fatalf("suggested items %d", n)
	}

	// A field outside the allowlist.
	if _, he := r.call(sdk.FnChangesetEntitySuggest, sdk.EntitySuggest{EntityID: id, Fields: fields("other")}); he == nil || he.Code != sdk.ErrInvalidArgument {
		t.Fatalf("field outside allowlist: %v", he)
	}
	// A schema the run does not list.
	r.rc.Suggests = []sdk.Suggest{{Schema: "unlisted", Fields: []string{"content"}}}
	if _, he := r.call(sdk.FnChangesetEntitySuggest, sdk.EntitySuggest{EntityID: id, Fields: fields("content")}); he == nil || he.Code != sdk.ErrNotOwned {
		t.Fatalf("unlisted schema: %v", he)
	}
	// An entry that does not exist.
	r.rc.Suggests = []sdk.Suggest{{Schema: r.schema, Fields: []string{"content"}}}
	if _, he := r.call(sdk.FnChangesetEntitySuggest, sdk.EntitySuggest{EntityID: "7f0c5a0e-5c1e-4c55-9a43-2d3f1a0b9c11", Fields: fields("content")}); he == nil || he.Code != sdk.ErrNotFound {
		t.Fatalf("missing entry: %v", he)
	}
	// A run reads only published entries: a draft is not found.
	if _, err := r.runs.DB.Pool().Exec(context.Background(), `UPDATE hatamoto_entities SET status = 'draft' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if _, he := r.call(sdk.FnChangesetEntitySuggest, sdk.EntitySuggest{EntityID: id, Fields: fields("content")}); he == nil || he.Code != sdk.ErrNotFound {
		t.Fatalf("draft entry: %v", he)
	}
	if _, err := r.runs.DB.Pool().Exec(context.Background(), `UPDATE hatamoto_entities SET status = 'published' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	// The plugin's own entry goes through changeset.entity.upsert. It publishes in
	// a changeset of its own: a plain publish refuses one that holds a suggestion.
	r.newChangeset()
	r.mustCall(sdk.FnChangesetEntityUpsert, sdk.EntityUpsert{SourceKey: r.key("mine"), Schema: r.schema, Slug: r.key("mine"), Name: "Mine", Status: "published"})
	r.publish()
	var own string
	if err := r.runs.DB.Pool().QueryRow(context.Background(), `SELECT id::text FROM hatamoto_entities WHERE slug = $1`, r.key("mine")).Scan(&own); err != nil {
		t.Fatal(err)
	}
	r.newChangeset()
	if _, he := r.call(sdk.FnChangesetEntitySuggest, sdk.EntitySuggest{EntityID: own, Fields: fields("content")}); he == nil || he.Code != sdk.ErrInvalidArgument || !strings.Contains(he.Message, sdk.FnChangesetEntityUpsert) {
		t.Fatalf("own entry: %v", he)
	}
}
