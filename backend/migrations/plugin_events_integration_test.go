//go:build integration

package migrations_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

const pluginEventsVersion = 202612161000

func TestPluginEvents_Schema(t *testing.T) {
	ctx := context.Background()
	db, _ := scratchDB(t)
	p := provider(t, db)
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}

	for _, tbl := range []string{"hatamoto_plugin_events", "hatamoto_plugin_event_deliveries", "hatamoto_plugin_event_links_off"} {
		var n int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM `+tbl).Scan(&n); err != nil {
			t.Fatalf("table %s: %v", tbl, err)
		}
	}
	var def bool
	if err := db.QueryRowContext(ctx, `SELECT column_default = 'false' FROM information_schema.columns
		WHERE table_name = 'hatamoto_webhooks' AND column_name = 'include_personal'`).Scan(&def); err != nil || !def {
		t.Fatalf("include_personal column default false: %v %v", def, err)
	}

	insert := func(key any) error {
		_, err := db.ExecContext(ctx, `INSERT INTO hatamoto_plugin_events (id, emitter, name, idem_key, payload)
			VALUES ($1, 'emitter', 'emitter.done', $2, '{}')`, uuid.NewString(), key)
		return err
	}
	if err := insert("k1"); err != nil {
		t.Fatal(err)
	}
	if err := insert("k1"); err == nil {
		t.Error("the same (emitter, name, idem_key) must be refused")
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO hatamoto_plugin_events (id, emitter, name, idem_key, payload)
		VALUES ($1, 'emitter', 'emitter.other', 'k1', '{}')`, uuid.NewString()); err != nil {
		t.Errorf("another event name may reuse the key, got %v", err)
	}
	if err := insert(nil); err != nil {
		t.Fatal(err)
	}
	if err := insert(nil); err != nil {
		t.Errorf("NULL keys are distinct, got %v", err)
	}

	var eventID string
	if err := db.QueryRowContext(ctx, `SELECT id FROM hatamoto_plugin_events LIMIT 1`).Scan(&eventID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO hatamoto_plugin_event_deliveries (id, event_id, subscriber, status)
		VALUES ($1, $2, 'receiver', 'failed')`, uuid.NewString(), eventID); err == nil {
		t.Error("status 'failed' must be refused by the check")
	}
}

func TestPluginEvents_Down(t *testing.T) {
	ctx := context.Background()
	db, _ := scratchDB(t)
	p := provider(t, db)
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	if _, err := p.DownTo(ctx, pluginEventsVersion-1); err != nil {
		t.Fatalf("down: %v", err)
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_name LIKE 'hatamoto_plugin_event%'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("tables left after down: %d %v", n, err)
	}
}
