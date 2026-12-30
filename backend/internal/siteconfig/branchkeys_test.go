package siteconfig

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
)

func TestBranchSiteSettingsAllowlist(t *testing.T) {
	t.Parallel()
	for _, p := range []string{
		"company_name", "tagline", "logo_url", "favicon_url", "primary_color",
		"theme_extra.colors.accent", "theme_extra.themeStrings.classic.pt-BR.read_more",
	} {
		if !BranchKeyAllowed(p) {
			t.Errorf("%q refused, want allowed", p)
		}
	}
	for _, p := range []string{
		"site_access_password_hash", "notification_email", "admin_path", "language", "timezone",
		"custom_domain", "public_base_url", "homepage_entity_id", "theme_extra.additional_css",
		"theme_extra.builder.tokens.x.y", "theme_extra.themeStrings.classic.en.Bad.Key",
		"", "theme_extra", "company_name.x",
	} {
		if BranchKeyAllowed(p) {
			t.Errorf("%q allowed, want refused", p)
		}
	}
}

func TestBranchKeysClassifyEveryColumn(t *testing.T) {
	t.Parallel()
	src, err := os.ReadFile("siteconfig.go")
	if err != nil {
		t.Fatal(err)
	}
	text := string(src)
	text = text[strings.Index(text, "func (s *Store) load("):]
	start := strings.Index(text, "SELECT ") + len("SELECT ")
	end := strings.Index(text, "FROM hatamoto_site_config")
	sel := regexp.MustCompile(`COALESCE\((\w+), ''\)`).ReplaceAllString(text[start:end], "$1")
	cols := strings.Split(sel, ",")
	if len(cols) < 40 {
		t.Fatalf("parsed %d columns from load, want many", len(cols))
	}
	for _, c := range cols {
		c = strings.TrimSpace(c)
		if _, ok := branchColumns[c]; !ok && !slices.Contains(liveOnlyColumns, c) {
			t.Errorf("column %q is neither in branchColumns nor liveOnlyColumns: decide", c)
		}
	}
}

func TestWithKeyRoundTrip(t *testing.T) {
	t.Parallel()
	cfg := Config{CompanyName: "Acme", ThemeExtra: []byte(`{"colors":{"accent":"#111"},"other":1}`)}

	got, err := WithKey(cfg, "tagline", []byte(`"Hello"`), false)
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := KeyValue(&got, "tagline"); !ok || string(v) != `"Hello"` {
		t.Fatalf("tagline = %s, %v", v, ok)
	}
	if got, err = WithKey(got, "theme_extra.colors.secondary", []byte(`"#222"`), false); err != nil {
		t.Fatal(err)
	}
	if v, ok := KeyValue(&got, "theme_extra.colors.secondary"); !ok || string(v) != `"#222"` {
		t.Fatalf("secondary = %s, %v", v, ok)
	}
	if v, _ := KeyValue(&got, "theme_extra.colors.accent"); string(v) != `"#111"` {
		t.Fatalf("accent lost: %s", v)
	}
	const ts = "theme_extra.themeStrings.classic.pt-BR.read_more"
	if got, err = WithKey(got, ts, []byte(`"Ler mais"`), false); err != nil {
		t.Fatal(err)
	}
	if v, ok := KeyValue(&got, ts); !ok || string(v) != `"Ler mais"` {
		t.Fatalf("theme string = %s, %v", v, ok)
	}
	if got, err = WithKey(got, ts, nil, true); err != nil {
		t.Fatal(err)
	}
	if _, ok := KeyValue(&got, ts); ok {
		t.Fatal("deleted theme string still present")
	}
	var m map[string]any
	if err := jsonx.Unmarshal(got.ThemeExtra, &m, jsonx.Stored); err != nil {
		t.Fatal(err)
	}
	if _, ok := m["themeStrings"]; ok {
		t.Fatalf("empty parents not pruned: %s", got.ThemeExtra)
	}
	if _, err := WithKey(cfg, "language", []byte(`"fr"`), false); err == nil {
		t.Fatal("language accepted")
	}
	if cfg.Tagline != "" {
		t.Fatal("WithKey mutated its input")
	}
}
