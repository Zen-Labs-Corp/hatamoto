//go:build integration

package entity

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/jsonx"
)

func accessSearchRig(t *testing.T) (context.Context, *PostgresSchemaRepository, *PostgresPublicRepository, uuid.UUID, string) {
	t.Helper()
	ctx := context.Background()
	db := newIntegrationDB(t)
	schemas := NewPostgresSchemaRepository(db)
	sch := "tas-" + uuid.NewString()[:8]
	schema, err := schemas.Create(ctx, &CreateSchemaInput{Name: sch, Slug: sch, Schema: jsontext.Value(`{"type":"object","properties":{}}`)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = schemas.Delete(ctx, schema.ID) })
	return ctx, schemas, NewPostgresPublicRepository(db), schema.ID, sch
}

func searchHits(t *testing.T, ctx context.Context, repo *PostgresPublicRepository, sch, word string) int {
	t.Helper()
	_, total, err := repo.ListPublishedFiltered(ctx, ListFilter{SchemaSlugs: []string{sch}, Search: word}, 1, 10)
	if err != nil {
		t.Fatal(err)
	}
	return total
}

// The search index and TeaserHTML agree on which words of a gated body are public.
func TestAccessTeaser_SearchParity(t *testing.T) {
	ctx, schemas, repo, schemaID, sch := accessSearchRig(t)
	const (
		members = `{"level":"members"}`
		tiers   = `{"level":"tiers","tiers":["pro"]}`
	)
	cases := []struct {
		name, access, content string
		hasCut                bool
	}{
		{"cut", members, `<p>%[1]s</p><hr class="hm-cut"><p>%[2]s</p>`, true},
		{"selfclosed", members, `<p>%[1]s</p><hr class="hm-cut" /><p>%[2]s</p>`, true},
		{"selfclosed2", tiers, `<p>%[1]s</p><hr class="hm-cut"/><p>%[2]s</p>`, true},
		{"twocuts", tiers, `<p>%[1]s</p><hr class="hm-cut"><p>%[2]s</p><hr class="hm-cut"><p>x</p>`, true},
		{"nocut", members, `<p>%[1]s %[2]s</p>`, false},
		{"malformed", `"vip"`, `<p>%[1]s</p><hr class="hm-cut"><p>%[2]s</p>`, true},
		{"short-nocut", members, `<p>%[1]s %[2]s ` + strings.Repeat("w ", 28) + `</p>`, false},
		{"malformed-nocut", `{"level":42}`, `<p>%[1]s %[2]s</p>`, false},
		{"paid", `{"level":"paid"}`, `<p>%[1]s</p><hr class="hm-cut"><p>%[2]s</p>`, true},
		{"public", `{"level":"public"}`, `<p>%[1]s</p><hr class="hm-cut"><p>%[2]s</p>`, false},
		{"nullaccess", `null`, `<p>%[1]s %[2]s</p>`, false},
	}
	for _, c := range cases {
		pre, post := searchToken(), searchToken()
		content := fmt.Sprintf(c.content, pre, post)
		attrs := map[string]any{"content": content}
		attrs["access"] = jsontext.Value(c.access)
		raw, err := jsonx.Marshal(attrs)
		if err != nil {
			t.Fatal(err)
		}
		seedAttrs(t, ctx, schemas, schemaID, c.name, "name "+c.name, string(raw), "published")

		wantPre, wantPost := true, true // a public entry indexes everything
		if AccessOf(raw).Gated() {
			wantPre, wantPost = false, false
			if CountCuts(content) > 0 { // the display teaser of a cut entry is what is indexed
				teaser := TeaserHTML(map[string]any{"content": content})
				wantPre, wantPost = strings.Contains(teaser, pre), strings.Contains(teaser, post)
			}
		}
		if c.hasCut != (CountCuts(content) > 0) && c.name != "public" {
			t.Fatalf("%s: bad case table", c.name)
		}
		if got := searchHits(t, ctx, repo, sch, pre) == 1; got != wantPre {
			t.Errorf("%s: pre-cut word indexed = %v, want %v", c.name, got, wantPre)
		}
		if got := searchHits(t, ctx, repo, sch, post) == 1; got != wantPost {
			t.Errorf("%s: post-cut word indexed = %v, want %v", c.name, got, wantPost)
		}
	}
}

// A gated entry is found by its teaser and its excerpt, never by its body.
func TestAccessTeaser_SearchExcerpt(t *testing.T) {
	ctx, schemas, repo, schemaID, sch := accessSearchRig(t)
	pre, gated, ex := searchToken(), searchToken(), searchToken()
	attrs := fmt.Sprintf(`{"access":{"level":"members"},"excerpt":%q,"content":"<p>%s</p><hr class=\"hm-cut\"><p>%s</p>"}`, ex, pre, gated)
	seedAttrs(t, ctx, schemas, schemaID, "teased", "Teased", attrs, "published")
	if n := searchHits(t, ctx, repo, sch, gated); n != 0 {
		t.Errorf("a word past the cut finds %d entries", n)
	}
	if n := searchHits(t, ctx, repo, sch, pre); n != 1 {
		t.Errorf("a word before the cut finds %d entries, want 1", n)
	}
	if n := searchHits(t, ctx, repo, sch, ex); n != 1 {
		t.Errorf("the excerpt finds %d entries, want 1", n)
	}
}
