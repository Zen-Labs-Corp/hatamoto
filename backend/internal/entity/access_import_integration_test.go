//go:build integration

package entity

import (
	"context"
	"encoding/json/jsontext"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/jsonx"
)

func TestImportAccess(t *testing.T) {
	svc, schemaID, _ := localeFixture(t, `{}`) // the schema declares no access property
	ctx := context.Background()
	schema, err := svc.GetSchema(ctx, schemaID)
	if err != nil {
		t.Fatal(err)
	}
	pfx := "acc-" + uuid.NewString()[:8]
	ids := map[string]uuid.UUID{}
	run := func(key string, partial bool, attrs string) *ImportItemResult {
		t.Helper()
		it := ImportItem{Key: pfx + key, SchemaSlug: schema.Slug, Name: key, Slug: pfx + key, Partial: partial, Attributes: jsontext.Value(attrs)}
		res, err := svc.Import(ctx, nil, ImportBatch{Source: "test", Items: []ImportItem{it}})
		if err != nil {
			t.Fatal(err)
		}
		if res.Items[0].Err == nil {
			ids[key] = res.Items[0].ID
		}
		return &res.Items[0]
	}
	stored := func(key string) string {
		t.Helper()
		e, err := svc.GetEntity(ctx, ids[key])
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]jsontext.Value
		if err := jsonx.Unmarshal(e.Attributes, &m, jsonx.StoredLoose); err != nil {
			t.Fatal(err)
		}
		return string(m["access"])
	}

	if r := run("ok", false, `{"access":{"level":"tiers","tiers":["pro","founding"]},"content":"a"}`); r.Err != nil {
		t.Fatalf("valid access: %v", r.Err)
	}
	if got := stored("ok"); !strings.Contains(got, `"founding"`) {
		t.Fatalf("stored access = %s", got)
	}
	for name, attrs := range map[string]string{
		"bad-string": `{"access":"members"}`,
		"bad-level":  `{"access":{"level":"vip"}}`,
		"bad-upper":  `{"access":{"level":"tiers","tiers":["Pro"]}}`,
		"bad-under":  `{"access":{"level":"tiers","tiers":["pro_x"]}}`,
		"bad-empty":  `{"access":{"level":"tiers","tiers":[]}}`,
		"two-cuts":   `{"content":"a<hr class=\"hm-cut\">b<hr class=\"hm-cut\"/>c"}`,
	} {
		if r := run(name, false, attrs); r.Err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	if r := run("one-cut", false, `{"access":{"level":"members"},"content":"a<hr class=\"hm-cut\">b"}`); r.Err != nil {
		t.Errorf("one cut: %v", r.Err)
	}

	// A partial update replaces the access object whole: no old tier survives.
	if r := run("ok", true, `{"access":{"level":"tiers","tiers":["gold"]}}`); r.Err != nil {
		t.Fatalf("partial: %v", r.Err)
	}
	got := stored("ok")
	if !strings.Contains(got, `"gold"`) || strings.Contains(got, "pro") || strings.Contains(got, "founding") {
		t.Errorf("partial update left access = %s", got)
	}
	// A partial update to another level drops the stored tiers.
	if r := run("ok", true, `{"access":{"level":"paid"}}`); r.Err != nil {
		t.Fatalf("partial paid: %v", r.Err)
	}
	if got := stored("ok"); strings.Contains(got, "tiers") {
		t.Errorf("tiers survived a level change: %s", got)
	}
}
