//go:build integration

package siteconfig_test

import (
	"context"
	"testing"
	"time"

	"hatamoto.dev/core/internal/siteconfig"
)

func TestSetKeyTx(t *testing.T) {
	ctx := context.Background()
	_, db := scratchStoreDB(t)
	pool := db.Pool()
	if _, err := pool.Exec(ctx, `UPDATE hatamoto_site_config SET theme_extra = '{"colors":{"secondary":"#222"},"keep":true}'`); err != nil {
		t.Fatal(err)
	}
	updated := func() time.Time {
		var u time.Time
		if err := pool.QueryRow(ctx, `SELECT updated_at FROM hatamoto_site_config`).Scan(&u); err != nil {
			t.Fatal(err)
		}
		return u
	}
	set := func(path, val string, del bool) {
		t.Helper()
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if err := siteconfig.SetKeyTx(ctx, tx, path, []byte(val), del); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	read := func(path string) (string, bool) {
		t.Helper()
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		v, ok, err := siteconfig.KeyValueTx(ctx, tx, path)
		if err != nil {
			t.Fatal(err)
		}
		return string(v), ok
	}

	before := updated()
	set("primary_color", `"#ff0000"`, false)
	if v, ok := read("primary_color"); !ok || v != `"#ff0000"` {
		t.Fatalf("primary_color = %s, %v", v, ok)
	}
	if !updated().After(before) {
		t.Fatal("updated_at not bumped")
	}
	set("theme_extra.colors.accent", `"#00ff00"`, false)
	if v, ok := read("theme_extra.colors.accent"); !ok || v != `"#00ff00"` {
		t.Fatalf("accent = %s, %v", v, ok)
	}
	if v, _ := read("theme_extra.colors.secondary"); v != `"#222"` {
		t.Fatalf("secondary changed: %s", v)
	}
	set("theme_extra.colors.accent", ``, true)
	if _, ok := read("theme_extra.colors.accent"); ok {
		t.Fatal("accent still present after delete")
	}
	var keep bool
	if err := pool.QueryRow(ctx, `SELECT (theme_extra->>'keep')::bool FROM hatamoto_site_config`).Scan(&keep); err != nil || !keep {
		t.Fatalf("unrelated theme_extra key lost: %v %v", keep, err)
	}
	set("primary_color", ``, true)
	if v, _ := read("primary_color"); v != `""` {
		t.Fatalf("primary_color after delete = %s", v)
	}
}
