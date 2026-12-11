package pluginhost

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"maps"
	"regexp"
	"slices"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/sdk"
)

// suggestFieldPattern is the shape of a top-level attribute key.
var suggestFieldPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

func init() {
	hostFns[sdk.FnChangesetEntitySuggest] = hostFn{run: fnChangesetEntitySuggest, perm: sdk.PermEntitiesRead}
	hostFns[sdk.FnChangesetEntitySuggestions] = hostFn{run: fnChangesetEntitySuggestions, perm: sdk.PermEntitiesRead}
}

// fnChangesetEntitySuggest stages new values for top-level attributes of an
// entry the plugin does not own. The run must list the entry's schema and the
// fields in "suggests"; the owner decides on the review screen, so a
// suggestion never publishes by itself.
func fnChangesetEntitySuggest(ctx context.Context, a *API, e *callEnv, raw jsontext.Value) (any, error) {
	in, err := decodeArgs[sdk.EntitySuggest](raw)
	if err != nil {
		return nil, err
	}
	id, ok := parseUUID(in.EntityID)
	if !ok {
		return nil, invalid("entity_id is not an id")
	}
	if n := len(in.Fields); n == 0 || n > sdk.MaxSuggestFields {
		return nil, invalid("fields has %d keys, want 1..%d", n, sdk.MaxSuggestFields)
	}
	for k := range in.Fields {
		if !suggestFieldPattern.MatchString(k) {
			return nil, invalid("field %q is not a top-level attribute key", k)
		}
	}
	s, err := a.stager(ctx, e.plugin)
	if err != nil {
		return nil, err
	}
	if len(s.rc.Suggests) == 0 {
		return nil, invalid("run %q did not declare that it suggests edits", s.rc.Name)
	}
	if a.svc.Entities == nil {
		return nil, unavailable("entities")
	}
	ent, err := a.svc.Entities.GetEntity(ctx, id)
	if err != nil {
		return nil, err
	}
	// A run reads only published entries: a draft is as good as missing.
	if runSeesOnlyPublished(ctx, ent.Status) {
		return nil, herr(sdk.ErrNotFound, "entity not found")
	}
	sc, err := a.svc.Entities.GetSchema(ctx, ent.SchemaID)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(s.rc.Suggests, func(d sdk.Suggest) bool { return d.Schema == sc.Slug })
	if i < 0 {
		return nil, herr(sdk.ErrNotOwned, "entry %s is not of a schema the run suggests edits to", id)
	}
	for k := range in.Fields {
		if !slices.Contains(s.rc.Suggests[i].Fields, k) {
			return nil, invalid("field %q is not one the run suggests edits to", k)
		}
	}
	pl, err := payload(map[string]any{"schema": sc.Slug, "attributes": in.Fields, "fields": slices.Sorted(maps.Keys(in.Fields))})
	if err != nil {
		return nil, err
	}
	err = a.svc.Changesets.Stage(ctx, s.csID, changeset.Item{Kind: changeset.KindEntity, Op: changeset.OpUpsert,
		TargetID: id.String(), Suggested: true, Payload: pl})
	switch {
	case errors.Is(err, changeset.ErrNotOwned):
		return nil, herr(sdk.ErrNotOwned, "entry %s is not of a schema the run suggests edits to", id)
	case errors.Is(err, changeset.ErrSuggestOwn):
		return nil, herr(sdk.ErrInvalidArgument, "entry %s belongs to the plugin; use %s", id, sdk.FnChangesetEntityUpsert)
	case errors.Is(err, changeset.ErrInvalidItem):
		return nil, herr(sdk.ErrInvalidArgument, "%v", err)
	case err != nil:
		return nil, err
	}
	return sdk.UpsertResult{SourceKey: "suggest:" + id.String()}, nil
}

// fnChangesetEntitySuggestions reports where the plugin's latest suggestion
// for each entry stands, in the order asked.
func fnChangesetEntitySuggestions(ctx context.Context, a *API, e *callEnv, raw jsontext.Value) (any, error) {
	in, err := decodeArgs[sdk.SuggestionQuery](raw)
	if err != nil {
		return nil, err
	}
	if n := len(in.EntityIDs); n == 0 || n > sdk.MaxSuggestionQuery {
		return nil, invalid("entity_ids has %d ids, want 1..%d", n, sdk.MaxSuggestionQuery)
	}
	ids := make([]string, len(in.EntityIDs))
	for i, s := range in.EntityIDs {
		id, err := uuid.Parse(s)
		if err != nil {
			return nil, invalid("entity_ids[%d] is not an id", i)
		}
		ids[i] = id.String()
	}
	if a.svc.Changesets == nil {
		return nil, unavailable("changesets")
	}
	states, err := a.svc.Changesets.SuggestionStates(ctx, e.plugin, ids)
	if err != nil {
		return nil, err
	}
	out := sdk.SuggestionStates{States: make([]sdk.SuggestionState, len(ids))}
	for i, id := range ids {
		out.States[i] = sdk.SuggestionState{EntityID: id, State: states[id]}
	}
	return out, nil
}
