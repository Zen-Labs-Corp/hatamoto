//go:build integration

package siteconfig_test

import (
	"context"
	"testing"
	"time"

	"hatamoto.dev/core/internal/contentsource"
	"hatamoto.dev/core/internal/themestrings"
)

// shadowSource stands a fixed site config row in for hatamoto_site_config.
type shadowSource struct{ rel string }

func (*shadowSource) At() (time.Time, bool) { return time.Time{}, true }
func (*shadowSource) ReadOnly() bool        { return true }
func (s *shadowSource) Relation(table string) string {
	if table == "hatamoto_site_config" {
		return s.rel
	}
	return ""
}
func (*shadowSource) Tables() []string { return []string{"hatamoto_site_config"} }
func (*shadowSource) Memo(_ string, build func() (any, error)) (any, error) {
	return build()
}

// TestGetAsOfShadowsThemeStrings proves theme string overrides, which live in
// theme_extra, follow the as-of date like the other site settings.
func TestGetAsOfShadowsThemeStrings(t *testing.T) {
	ctx := context.Background()
	s, db := scratchStoreDB(t)
	if _, err := db.Pool().Exec(ctx, `UPDATE hatamoto_site_config SET theme_extra =
		'{"themeStrings":{"classic":{"en":{"read_more":"Now"}}}}'`); err != nil {
		t.Fatal(err)
	}
	past := &shadowSource{rel: `SELECT r.* FROM public.hatamoto_site_config c
		CROSS JOIN LATERAL pg_catalog.jsonb_populate_record(c,
		'{"theme_extra":{"themeStrings":{"classic":{"en":{"read_more":"Then"}}}}}'::jsonb) r`}

	readMore := func(ctx context.Context) string {
		t.Helper()
		cfg, err := s.Get(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return themestrings.ParseOverrides(cfg.ThemeExtra).For("classic", "en")["read_more"]
	}
	if got := readMore(contentsource.With(ctx, past)); got != "Then" {
		t.Fatalf("as-of read_more = %q, want Then", got)
	}
	if got := readMore(ctx); got != "Now" {
		t.Fatalf("live read_more = %q, want Now", got)
	}
}
