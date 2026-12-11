//go:build integration

package pluginhost

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/sdk"
)

// A run that may read its own storage reads it and can change nothing, not
// through RETURNING and not through a sequence.
func TestRunStoreReadsAreReadOnly_Integration(t *testing.T) {
	r := newPGRig(t)
	ctx := context.Background()
	if err := r.db.Provision(ctx, "capa"); err != nil {
		t.Fatal(err)
	}
	migs, err := ReadMigrations(fsOf(map[string]string{
		"migrations/001_init.sql": "-- +goose Up\nCREATE TABLE items (id serial PRIMARY KEY, body text);\nCREATE SEQUENCE ticket;\n-- +goose Down\nDROP TABLE items;\nDROP SEQUENCE ticket;\n",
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
	r.load(t, func(m *sdk.Manifest) { m.SDK = "^0.32"; m.Permissions = []string{sdk.PermDB, sdk.PermKV} })
	r.grant(t, sdk.PermDB, sdk.PermKV)
	if o := r.do(t, sdk.FnKVSet, map[string]any{"key": "k", "value": 1}); o.Code != "" {
		t.Fatalf("kv.set outside a run: %+v", o)
	}

	run := WithRun(ctx, RunCtx{RunID: uuid.New(), Plugin: "capa", Name: "r", Phase: sdk.RunPhaseTransform, ReadStore: true})
	q := func(sql string) outcome {
		t.Helper()
		return r.doCtx(t, run, sdk.FnDBQuery, map[string]any{"sql": sql})
	}
	if o := q(`SELECT body FROM items`); o.Code != "" || !strings.Contains(string(o.Result), "seed") {
		t.Fatalf("SELECT in a run: %+v", o)
	}
	if o := r.doCtx(t, run, sdk.FnKVGet, map[string]any{"key": "k"}); o.Code != "" || !strings.Contains(string(o.Result), `"found":true`) {
		t.Fatalf("kv.get in a run: %+v", o)
	}
	if o := r.doCtx(t, run, sdk.FnKVList, map[string]any{}); o.Code != "" || !strings.Contains(string(o.Result), `"k"`) {
		t.Fatalf("kv.list in a run: %+v", o)
	}
	for _, sql := range []string{
		`UPDATE items SET body = 'x' RETURNING id`,
		`INSERT INTO items (body) VALUES ('y') RETURNING id`,
		`SELECT nextval('ticket')`,
	} {
		if o := q(sql); o.Code != sdk.ErrBlocked {
			t.Errorf("%s in a run: %+v, want blocked", sql, o)
		}
	}
	// Outside a run nothing changed and the sequence was never advanced.
	if o := r.query(t, `SELECT count(*) AS n, max(body) AS b FROM items`); o.Code != "" ||
		!strings.Contains(string(o.Result), `"seed"`) || !strings.Contains(string(o.Result), `1`) {
		t.Fatalf("items after the run: %+v", o)
	}
	if o := r.query(t, `SELECT nextval('ticket') AS n`); o.Code != "" || !strings.Contains(string(o.Result), `1`) {
		t.Fatalf("sequence after the run: %+v", o)
	}
}
