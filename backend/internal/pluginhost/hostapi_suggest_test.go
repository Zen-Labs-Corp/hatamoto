package pluginhost

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestSuggestArgsValidation(t *testing.T) {
	a := runAPI(t, Services{})
	if err := a.grants.(*GrantStore).Set(context.Background(), "p", []sdk.Permission{sdk.PermEntitiesRead}); err != nil {
		t.Fatal(err)
	}
	rc := newRun(sdk.RunPhaseTransform)
	const id = "7f0c5a0e-5c1e-4c55-9a43-2d3f1a0b9c11"
	many := map[string]jsontext.Value{}
	for i := range sdk.MaxSuggestFields + 1 {
		many[fmt.Sprintf("f%d", i)] = jsontext.Value(`1`)
	}
	one := map[string]jsontext.Value{"title": jsontext.Value(`"x"`)}
	for name, c := range map[string]struct {
		fn   string
		args any
	}{
		"bad id":             {sdk.FnChangesetEntitySuggest, sdk.EntitySuggest{EntityID: "x", Fields: one}},
		"no fields":          {sdk.FnChangesetEntitySuggest, sdk.EntitySuggest{EntityID: id}},
		"too many fields":    {sdk.FnChangesetEntitySuggest, sdk.EntitySuggest{EntityID: id, Fields: many}},
		"bad field key":      {sdk.FnChangesetEntitySuggest, sdk.EntitySuggest{EntityID: id, Fields: map[string]jsontext.Value{"A.b": jsontext.Value(`1`)}}},
		"unknown member":     {sdk.FnChangesetEntitySuggest, map[string]any{"entity_id": id, "fields": one, "extra": 1}},
		"query empty":        {sdk.FnChangesetEntitySuggestions, sdk.SuggestionQuery{}},
		"query bad id":       {sdk.FnChangesetEntitySuggestions, sdk.SuggestionQuery{EntityIDs: []string{"x"}}},
		"query too many ids": {sdk.FnChangesetEntitySuggestions, sdk.SuggestionQuery{EntityIDs: make([]string, sdk.MaxSuggestionQuery+1)}},
	} {
		if _, he := callRun(t, a, rc, c.fn, c.args); he == nil || he.Code != sdk.ErrInvalidArgument {
			t.Errorf("%s: %v", name, he)
		}
	}
}

func TestSuggestNeedsEntitiesRead(t *testing.T) {
	a := runAPI(t, Services{})
	rc := newRun(sdk.RunPhaseTransform)
	for _, c := range []struct {
		fn   string
		args any
	}{
		{sdk.FnChangesetEntitySuggest, sdk.EntitySuggest{EntityID: strings.Repeat("0", 32), Fields: map[string]jsontext.Value{"a": jsontext.Value(`1`)}}},
		{sdk.FnChangesetEntitySuggestions, sdk.SuggestionQuery{EntityIDs: []string{strings.Repeat("0", 32)}}},
	} {
		_, he := callRun(t, a, rc, c.fn, c.args)
		if he == nil || he.Code != sdk.ErrCapabilityDenied || he.Capability != sdk.PermEntitiesRead {
			t.Errorf("%s: %v", c.fn, he)
		}
	}
}
