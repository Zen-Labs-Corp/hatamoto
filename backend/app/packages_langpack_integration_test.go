//go:build integration

package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/packages"
)

func TestPackageLanguagePack_Integration(t *testing.T) {
	dsn := scratchDSN(t)
	t.Setenv("DATABASE_URL", dsn)
	t.Setenv("PUBLIC_BASE_URL", "")
	t.Setenv("HATAMOTO_DEVELOPER_REGISTRY_URL", "off")
	key, err := packages.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HATAMOTO_TRUSTED_KEYS", key.Public)
	ctx := database.WithSuperadmin(context.Background())
	db, err := database.New(ctx, config.DatabaseConfig{URL: dsn, MaxConnections: 4, MinConnections: 1, MaxConnLifetime: time.Hour, MaxConnIdleTime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := migrateUp(ctx, db.Pool(), quietLogger()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.Pool().Exec(ctx, `DELETE FROM hatamoto_admin_audit WHERE target = 'language-pack:en-xa'`)
	})

	writePack := func(version string) string {
		pub := i18ntest.PackFile(i18n.Public(), i18n.ScopePublic, i18ntest.PseudoTag, i18ntest.Pseudo)
		files, err := i18ntest.Files(i18ntest.PseudoTag, version, i18n.FormatMax, &pub)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := packages.PackFiles(files, &key)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "en-xa.hmp")
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	logger := quietLogger()
	run := func(f func() error, out *bytes.Buffer) error { out.Reset(); return f() }
	var out bytes.Buffer
	for _, v := range []string{"1.0.0", "1.1.0"} {
		path := writePack(v)
		if err := run(func() error { return runPackageInstall(ctx, []string{path}, logger, &out) }, &out); err != nil {
			t.Fatalf("install %s: %v", v, err)
		}
		if want := "installed language-pack en-xa v" + v + "\n"; !strings.HasPrefix(out.String(), want) {
			t.Fatalf("install output = %q, want prefix %q", out.String(), want)
		}
		if got := out.String(); !strings.Contains(got, "a running server applies it") || strings.Contains(got, "takes effect once language packs are served") {
			t.Fatalf("install output makes a wrong claim about when a pack applies: %q", got)
		}
	}
	if err := run(func() error { return runPackageList(ctx, nil, &out) }, &out); err != nil || !strings.Contains(out.String(), "language-pack\ten-xa\t1.1.0") {
		t.Fatalf("list = %q, %v", out.String(), err)
	}
	if err := run(func() error { return runPackageRemove(ctx, []string{"language-pack", "en-XA"}, logger, &out) }, &out); err != nil || !strings.HasPrefix(out.String(), "removed language-pack en-xa\n") || !strings.Contains(out.String(), "a running server applies it") || strings.Contains(out.String(), "stored data") {
		t.Fatalf("remove = %q, %v", out.String(), err)
	}
	if err := run(func() error { return runPackageRemove(ctx, []string{"language-pack", "en-XA"}, logger, &out) }, &out); err == nil || !strings.Contains(err.Error(), "is not installed") {
		t.Fatalf("second remove: %v", err)
	}
	rows, err := db.Pool().Query(ctx, `SELECT action FROM hatamoto_admin_audit WHERE target = 'language-pack:en-xa' AND actor = 'cli' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var a string
		if err := rows.Scan(&a); err != nil {
			t.Fatal(err)
		}
		got = append(got, a)
	}
	if want := "package.install package.update package.uninstall"; strings.Join(got, " ") != want {
		t.Fatalf("audit = %v, want %s", got, want)
	}
}
