package server

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"hatamoto.dev/core/internal/entity"
)

func TestPermissionsTabListsKeptEntityFilterGrant(t *testing.T) {
	asked := []string{"kv"}
	if got := withKeptFilterGrant(asked, []string{"kv", "entities.filter"}); !slices.Equal(got, []string{"kv", "entities.filter"}) {
		t.Errorf("kept grant not listed: %v", got)
	}
	if len(asked) != 1 {
		t.Errorf("the input slice was changed: %v", asked)
	}
	if got := withKeptFilterGrant(asked, []string{"kv"}); !slices.Equal(got, asked) {
		t.Errorf("not granted: %v", got)
	}
	both := []string{"entities.filter", "kv"}
	if got := withKeptFilterGrant(both, []string{"entities.filter"}); !slices.Equal(got, both) {
		t.Errorf("asked and granted must not repeat: %v", got)
	}
}

func TestPickableSchema(t *testing.T) {
	boom := errors.New("connection reset")
	page := &entity.EntitySchema{Slug: "page"}
	block := &entity.EntitySchema{Slug: entity.BlockSchemaSlug, IsBuiltin: true}
	part := &entity.EntitySchema{Slug: entity.PartSchemaSlug, IsBuiltin: true}
	siteBlock := &entity.EntitySchema{Slug: entity.BlockSchemaSlug} // a site type that took the slug
	cases := []struct {
		name string
		sc   *entity.EntitySchema
		err  error
		ok   bool
		fail bool
	}{
		{"normal type", page, nil, true, false},
		{"unknown slug", nil, entity.ErrSchemaNotFound, false, false},
		{"wrapped unknown", nil, fmt.Errorf("get: %w", entity.ErrSchemaNotFound), false, false},
		{"database error", nil, boom, false, true},
		{"built-in block", block, nil, false, false},
		{"built-in part", part, nil, false, false},
		{"site type with the block slug", siteBlock, nil, true, false},
	}
	for _, c := range cases {
		ok, err := pickableSchema(c.sc, c.err)
		if ok != c.ok || (err != nil) != c.fail {
			t.Errorf("%s: ok=%v err=%v, want ok=%v fail=%v", c.name, ok, err, c.ok, c.fail)
		}
	}
}
