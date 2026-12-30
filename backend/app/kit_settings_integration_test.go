//go:build integration

package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
)

func TestKitApplySettings_Integration(t *testing.T) {
	dsn := scratchDSN(t)
	t.Setenv("DATABASE_URL", dsn)
	t.Setenv("PUBLIC_BASE_URL", "")
	t.Setenv("HATAMOTO_SECRET", strings.Repeat("s", 40))
	kitRegistry(t)
	ctx := database.WithSuperadmin(context.Background())
	db, err := database.New(ctx, config.DatabaseConfig{URL: dsn, MaxConnections: 4, MinConnections: 1, MaxConnLifetime: time.Hour, MaxConnIdleTime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := migrateUp(ctx, db.Pool(), quietLogger()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool().Exec(ctx, `INSERT INTO hatamoto_site_config (company_name, language) VALUES ('Example', 'en') ON CONFLICT (id) DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	query := func(q string) (s string) {
		t.Helper()
		if err := db.Pool().QueryRow(ctx, q).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	const greeting = `SELECT settings->>'greeting' FROM hatamoto_plugin_settings WHERE plugin = 'community-plug'`
	need := func(out string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(out, w) {
				t.Errorf("output lacks %q:\n%s", w, out)
			}
		}
	}

	out, err := kitCLI(t, "apply", "community-settings")
	if err != nil {
		t.Fatalf("apply: %v\n%s", err, out)
	}
	need(out, "Plugin settings applied: community-plug (2 values).", "Theme settings applied: community-look (1 value).")
	if got := query(greeting); got != "Hello" {
		t.Fatalf("greeting = %q", got)
	}
	if got := query(`SELECT settings->>'per_page' FROM hatamoto_plugin_settings WHERE plugin = 'community-plug'`); got != "20" {
		t.Fatalf("per_page = %q", got)
	}

	out, err = kitCLI(t, "apply", "community-settings")
	if err != nil {
		t.Fatalf("second apply: %v\n%s", err, out)
	}
	need(out, "Plugin settings unchanged: community-plug.", "Theme settings unchanged: community-look.", "is already applied: nothing to change")

	if _, err := db.Pool().Exec(ctx, `UPDATE hatamoto_plugin_settings SET settings = jsonb_set(settings, '{greeting}', '"Hi"') WHERE plugin = 'community-plug'`); err != nil {
		t.Fatal(err)
	}
	out, err = kitCLI(t, "apply", "community-settings")
	if err != nil {
		t.Fatalf("third apply: %v\n%s", err, out)
	}
	need(out, "kept the site's value of greeting")
	if got := query(greeting); got != "Hi" {
		t.Fatalf("greeting after owner edit = %q", got)
	}
	if sum := query(`SELECT summary::text FROM hatamoto_applied_kits WHERE name = 'community-settings'`); strings.Contains(sum, "Hello") || !strings.Contains(sum, "plugin:community-plug") {
		t.Fatalf("summary = %s", sum)
	}
}
