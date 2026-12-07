//go:build integration

package migrations_test

import (
	"context"
	"testing"
)

const entitySearchTeaserVersion = 202612061200

// The search vector indexes the teaser of a gated entry only, goes down to the
// full-content vector and comes back.
func TestEntitySearchTeaser_UpDownUp(t *testing.T) {
	ctx := context.Background()
	db, _ := scratchDB(t)
	p := provider(t, db)
	if _, err := p.UpTo(ctx, entitySearchTeaserVersion-1); err != nil {
		t.Fatalf("up to %d: %v", entitySearchTeaserVersion-1, err)
	}
	var schema string
	if err := db.QueryRowContext(ctx, `INSERT INTO hatamoto_entity_schemas (name, slug, schema, settings)
		VALUES ('Teaser post', 'teaser-post', '{"type":"object"}', '{}') RETURNING id::text`).Scan(&schema); err != nil {
		t.Fatal(err)
	}
	for _, r := range []struct{ slug, attrs string }{
		{"gated", `{"access":{"level":"members"},"content":"<p>freeword</p><hr class=\"hm-cut\"><p>secretword</p>"}`},
		{"nocut", `{"access":{"level":"paid"},"content":"<p>bodyonly</p>","excerpt":"exword"}`},
		{"public", `{"content":"<p>freeword secretword</p>"}`},
		{"cjk", `{"access":{"level":"members"},"content":"<p>南房総ジャズ</p><hr class=\"hm-cut\"/><p>hidden</p>"}`},
	} {
		if _, err := db.ExecContext(ctx, `INSERT INTO hatamoto_entities (schema_id, name, slug, attributes) VALUES ($1, $2, $2, $3::jsonb)`,
			schema, r.slug, r.attrs); err != nil {
			t.Fatal(err)
		}
	}
	count := func(slug, q string) int {
		t.Helper()
		var n int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM hatamoto_entities WHERE slug = $1 AND search_vector @@ to_tsquery('simple', $2)`, slug, q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	const bigram = `'ジャ' <-> 'ャズ' <-> 'ズ':*`
	if count("gated", "secretword") != 1 || count("gated", "freeword") != 1 {
		t.Fatal("before: the vector does not index the whole content")
	}
	if _, err := p.UpTo(ctx, entitySearchTeaserVersion); err != nil {
		t.Fatalf("up: %v", err)
	}
	for _, c := range []struct {
		slug, q string
		want    int
	}{
		{"gated", "freeword", 1}, {"gated", "secretword", 0},
		{"nocut", "bodyonly", 0}, {"nocut", "exword", 1},
		{"public", "freeword", 1}, {"public", "secretword", 1},
		{"cjk", bigram, 1}, {"cjk", "hidden", 0},
	} {
		if got := count(c.slug, c.q); got != c.want {
			t.Errorf("after up: %s matches %s = %d, want %d", c.slug, c.q, got, c.want)
		}
	}
	if _, err := p.DownTo(ctx, entitySearchTeaserVersion-1); err != nil {
		t.Fatalf("down: %v", err)
	}
	if count("gated", "secretword") != 1 || count("gated", "freeword") != 1 || count("nocut", "bodyonly") != 1 || count("cjk", bigram) != 1 {
		t.Error("after down: the full content is not indexed again")
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("second up: %v", err)
	}
	if count("gated", "secretword") != 0 || count("gated", "freeword") != 1 {
		t.Error("after the second up: the teaser-only vector is missing")
	}
}
