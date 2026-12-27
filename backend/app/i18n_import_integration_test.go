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
)

func TestI18nImportWritesRows_Integration(t *testing.T) {
	dsn := scratchDSN(t)
	ctx := database.WithSuperadmin(context.Background())
	db, err := database.New(ctx, config.DatabaseConfig{URL: dsn, MaxConnections: 4, MinConnections: 1, MaxConnLifetime: time.Hour, MaxConnIdleTime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := migrateUp(ctx, db.Pool(), quietLogger()); err != nil {
		t.Fatal(err)
	}

	file := filepath.Join(t.TempDir(), "fr.json")
	body := `{"format":1,"scope":"public","locale":"fr","entries":[{"id":"core.consent.accept","text":"[fr] Accept all"}]}`
	if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if err := runI18nImport(ctx, dsn, []string{"--locale", "fr", file}, &out, &errOut); err != nil {
		t.Fatalf("import: %v\n%s", err, errOut.String())
	}
	if !strings.Contains(out.String(), "imported 1 strings for fr") {
		t.Errorf("out = %q", out.String())
	}
	var got string
	if err := db.Pool().QueryRow(ctx, `SELECT text FROM hatamoto_i18n_overrides WHERE locale='fr' AND string_id='core.consent.accept'`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != "[fr] Accept all" {
		t.Errorf("text = %q", got)
	}
}
