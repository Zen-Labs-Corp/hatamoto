//go:build integration

package packages

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"testing"

	"github.com/google/uuid"
)

func themeRefTargets(t *testing.T, st *Store, theme string) []string {
	t.Helper()
	rows, err := st.pool.Query(context.Background(),
		`SELECT field_path || ':' || target_entity_id::text FROM hatamoto_entry_refs WHERE user_kind = 'theme_setting' AND user_id = $1 ORDER BY 1`, theme)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

func TestEntryRefs_ThemeSettings(t *testing.T) {
	pool := scratchDB(t)
	st := NewStore(pool)
	ctx := context.Background()

	key := newKey(t)
	raw, err := PackFiles(map[string][]byte{ThemeManifest: []byte(`{"name":"sunrise","version":"1.0.0","settings_schema":{"type":"object","properties":{"footer_fact":{"type":"array","items":{"type":"string"},"x-entity-schema":"fact"}}}}`)}, &key)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Parse(raw, DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.put(ctx, pool, p, SourceRegistry, true, "a2V5LWJ5dGVz"); err != nil {
		t.Fatal(err)
	}

	a, b := uuid.New(), uuid.New()
	put := func(id uuid.UUID) {
		t.Helper()
		if err := st.PutThemeSettings(ctx, "sunrise", jsontext.Value(fmt.Sprintf(`{"footer_fact":[%q]}`, id))); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want uuid.UUID) {
		t.Helper()
		got := themeRefTargets(t, st, "sunrise")
		if len(got) != 1 || got[0] != "footer_fact:"+want.String() {
			t.Fatalf("theme refs = %v, want footer_fact:%s", got, want)
		}
	}
	put(a)
	check(a)
	put(b)
	check(b)

	if err := st.Delete(ctx, KindTheme, "sunrise"); err != nil {
		t.Fatal(err)
	}
	if got := themeRefTargets(t, st, "sunrise"); len(got) != 0 {
		t.Fatalf("theme refs after delete = %v, want none", got)
	}
}
