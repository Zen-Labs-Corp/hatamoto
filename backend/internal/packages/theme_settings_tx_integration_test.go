//go:build integration

package packages

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestPutThemeSettingsTxRollsBack(t *testing.T) {
	r := asOfRig(t)
	r.installVersioned("1.0.0")
	ctx := context.Background()
	r.saveAccent("#111111")

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := PutThemeSettingsTx(ctx, tx, "sunrise", []byte(`{"accent":"#222222"}`)); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	var accent string
	if err := r.pool.QueryRow(ctx, `SELECT settings->>'accent' FROM hatamoto_theme_settings WHERE theme = 'sunrise'`).Scan(&accent); err != nil && err != pgx.ErrNoRows {
		t.Fatal(err)
	}
	if accent != "#111111" {
		t.Fatalf("accent after rollback = %q, want #111111", accent)
	}
}

func TestValidateThemeSettingsRefusesBadValue(t *testing.T) {
	r := asOfRig(t)
	r.installVersioned("1.0.0")
	ctx := context.Background()
	if fields, err := r.mgr.ValidateThemeSettings(ctx, "sunrise", []byte(`{"accent":7}`)); err != nil || len(fields) == 0 {
		t.Fatalf("bad value: fields %v, err %v", fields, err)
	}
	if fields, err := r.mgr.ValidateThemeSettings(ctx, "sunrise", []byte(`{"accent":"rose"}`)); err != nil || len(fields) != 0 {
		t.Fatalf("good value: fields %v, err %v", fields, err)
	}
	var n int
	_ = r.pool.QueryRow(ctx, `SELECT count(*) FROM hatamoto_theme_settings WHERE settings->>'accent' = 'rose'`).Scan(&n)
	if n != 0 {
		t.Fatal("validate stored the value")
	}
}
