//go:build integration

package pluginhost

import (
	"context"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/contentsource"
	"hatamoto.dev/sdk"
)

// While the site renders the past, db.query cannot change plugin storage, not even
// through a data-modifying statement that returns rows.
func TestPluginDBReadOnlyInPastView_Integration(t *testing.T) {
	r := newPGRig(t)
	ctx := context.Background()
	if err := r.db.Provision(ctx, "capa"); err != nil {
		t.Fatal(err)
	}
	migs, err := ReadMigrations(fsOf(map[string]string{
		"migrations/001_init.sql": "-- +goose Up\nCREATE TABLE items (id serial PRIMARY KEY, body text);\n-- +goose Down\nDROP TABLE items;\n",
	}), "migrations")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.db.Migrate(ctx, "capa", migs); err != nil {
		t.Fatal(err)
	}
	if _, err := r.db.Exec(ctx, "capa", `INSERT INTO items (body) VALUES ('seed')`); err != nil {
		t.Fatal(err)
	}
	r.load(t, func(m *sdk.Manifest) { m.SDK = "^0.32"; m.Permissions = []string{sdk.PermDB} })
	r.grant(t, sdk.PermDB)

	past := contentsource.With(ctx, readOnlySource{})
	o := r.doCtx(t, past, sdk.FnDBQuery, map[string]any{"sql": `UPDATE items SET body = 'x' RETURNING id`})
	if o.Code == "" {
		t.Fatalf("UPDATE in a past view succeeded: %+v", o)
	}
	if o := r.query(t, `SELECT body FROM items`); o.Code != "" || !strings.Contains(string(o.Result), "seed") {
		t.Fatalf("items after the past view: %+v", o)
	}
}
