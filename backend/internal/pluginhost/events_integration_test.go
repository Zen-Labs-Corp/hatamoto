//go:build integration

package pluginhost

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/pluginevents"
	"hatamoto.dev/core/internal/pluginhost/plugintest"
	"hatamoto.dev/sdk"
)

const pingSchema = `{"type":"object","required":["count"],"properties":{
  "email":{"type":"string","x-personal":true},"count":{"type":"integer"}}}`

// queueRig runs the real queue, service and deliverer with the Runtime as the
// directory and the target, over the emitter and receiver test plugins.
type queueRig struct {
	*pgRig
	repo *pluginevents.Repo
	del  *pluginevents.Deliverer
	db   *database.DB
}

func emitterManifest() sdk.Manifest {
	return sdk.Manifest{Name: "emitter", Version: "0.1.0", SDK: "^0.35",
		Emits: []sdk.EventDecl{{Name: "emitter.ping", Schema: jsontext.Value(pingSchema)}}}
}

func receiverManifest(mutate func(*sdk.Manifest)) sdk.Manifest {
	m := sdk.Manifest{Name: "receiver", Version: "0.1.0", SDK: "^0.35",
		Permissions: []sdk.Permission{sdk.PermKV, sdk.PermEventsPersonal}, Subscribes: []string{"emitter.ping"}}
	if mutate != nil {
		mutate(&m)
	}
	return m
}

func newQueueRig(t *testing.T) *queueRig {
	t.Helper()
	r := newPGRig(t)
	cc := r.pool.Config().ConnConfig
	url := fmt.Sprintf("postgres://%s:%s@%s:%d/%s?sslmode=disable", cc.User, cc.Password, cc.Host, cc.Port, cc.Database)
	db, err := database.New(context.Background(), config.DatabaseConfig{URL: url, MaxConnections: 4, MinConnections: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	repo := pluginevents.NewRepo(db)
	svc := r.rt.caps.api.svc
	svc.Events = pluginevents.NewService(repo, r.rt, nil, nil, quiet())
	r.rt.Configure(Config{Services: svc, Grants: r.grants, Scheduler: r.sched})
	e := &queueRig{pgRig: r, repo: repo, db: db, del: pluginevents.NewDeliverer(repo, r.rt, quiet())}
	if st := r.rt.Load(context.Background(), emitterManifest(), plugintest.Build(t, "emitter")); !st.Loaded {
		t.Fatalf("emitter not loaded: %s", st.Error)
	}
	e.loadReceiver(t)
	return e
}

func (e *queueRig) loadReceiver(t *testing.T) {
	t.Helper()
	st := e.rt.Load(context.Background(), receiverManifest(nil), plugintest.Build(t, "receiver"))
	if !st.Loaded {
		t.Fatalf("receiver not loaded: %s", st.Error)
	}
	if _, err := e.rt.Grant(context.Background(), "receiver", []sdk.Permission{sdk.PermKV}); err != nil {
		t.Fatal(err)
	}
}

// create runs the emitter's entity.created handler for an entity of that name;
// the slug is the event key.
func (e *queueRig) create(t *testing.T, slug, name string) error {
	t.Helper()
	in, err := jsonx.MarshalPinned(sdk.EntityEvent{Slug: slug, Name: name})
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.rt.call(context.Background(), "emitter", sdk.EntityCreated.Export(), in)
	return err
}

func (e *queueRig) run(t *testing.T) {
	t.Helper()
	if err := e.del.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (e *queueRig) last(t *testing.T) string {
	t.Helper()
	v, found, err := e.rt.caps.db.KVGet(context.Background(), "receiver", "last")
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		return ""
	}
	return string(v)
}

func (e *queueRig) count(t *testing.T, q string, args ...any) int {
	t.Helper()
	var n int
	if err := e.db.Pool().QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestEventsDeliveryStripsPersonalWithoutGrant(t *testing.T) {
	e := newQueueRig(t)
	if err := e.create(t, "one", "ok"); err != nil {
		t.Fatal(err)
	}
	e.run(t)
	got := e.last(t)
	if !strings.Contains(got, `"count"`) || strings.Contains(got, "email") {
		t.Fatalf("without the grant the receiver got %s", got)
	}

	if _, err := e.rt.Grant(context.Background(), "receiver", []sdk.Permission{sdk.PermKV, sdk.PermEventsPersonal}); err != nil {
		t.Fatal(err)
	}
	if err := e.create(t, "two", "ok"); err != nil {
		t.Fatal(err)
	}
	e.run(t)
	if got := e.last(t); !strings.Contains(got, "a@example.com") {
		t.Fatalf("with events.personal the receiver got %s", got)
	}
	if n := e.count(t, `SELECT count(*) FROM hatamoto_plugin_event_deliveries WHERE status = 'delivered'`); n != 2 {
		t.Fatalf("delivered = %d, want 2", n)
	}
}

func TestEventsFailedDeliveryIsRetriedLater(t *testing.T) {
	e := newQueueRig(t)
	if err := e.rt.caps.db.Provision(context.Background(), "receiver"); err != nil {
		t.Fatal(err)
	}
	if err := e.rt.caps.db.KVSet(context.Background(), "receiver", "fail", jsontext.Value(`true`), 0); err != nil {
		t.Fatal(err)
	}
	if err := e.create(t, "one", "ok"); err != nil {
		t.Fatal(err)
	}
	e.run(t)
	var attempts int
	var status string
	var next time.Time
	if err := e.db.Pool().QueryRow(context.Background(),
		`SELECT attempts, status, next_attempt_at FROM hatamoto_plugin_event_deliveries`).Scan(&attempts, &status, &next); err != nil {
		t.Fatal(err)
	}
	if attempts != 1 || status != "pending" || !next.After(time.Now().Add(30*time.Second)) {
		t.Fatalf("attempts=%d status=%s next=%s, want one try, pending, retry later", attempts, status, next)
	}
	if got := e.last(t); got != "" {
		t.Fatalf("a failing receiver stored %s", got)
	}
}

func TestEventsUnloadedSubscriberIsSkipped(t *testing.T) {
	e := newQueueRig(t)
	if err := e.create(t, "one", "ok"); err != nil {
		t.Fatal(err)
	}
	e.rt.Unload(context.Background(), "receiver")
	e.run(t)
	if n := e.count(t, `SELECT count(*) FROM hatamoto_plugin_event_deliveries WHERE status = 'skipped'`); n != 1 {
		t.Fatalf("skipped = %d, want 1", n)
	}
	if subs := e.rt.SubscribersOf("emitter.ping"); len(subs) != 0 {
		t.Fatalf("an unloaded plugin is still a subscriber: %v", subs)
	}
}

// A receiver updated to a manifest that no longer subscribes leaves its pending
// deliveries skipped, not retried against a handler that is gone.
func TestEventsUnsubscribedReceiverIsSkipped(t *testing.T) {
	e := newQueueRig(t)
	if err := e.create(t, "one", "ok"); err != nil {
		t.Fatal(err)
	}
	st := e.rt.Load(context.Background(), receiverManifest(func(m *sdk.Manifest) {
		m.Subscribes = nil
		m.Permissions = []sdk.Permission{sdk.PermKV}
	}), plugintest.Build(t, "receiver"))
	if !st.Loaded {
		t.Fatalf("receiver not reloaded: %s", st.Error)
	}
	e.run(t)
	if n := e.count(t, `SELECT count(*) FROM hatamoto_plugin_event_deliveries WHERE status = 'skipped'`); n != 1 {
		t.Fatalf("skipped = %d, want 1", n)
	}
	if n := e.count(t, `SELECT count(*) FROM hatamoto_plugin_event_deliveries WHERE attempts > 0`); n != 0 {
		t.Fatalf("%d deliveries were tried against a missing handler", n)
	}
}

func TestEventsFailingHookStoresNothing(t *testing.T) {
	e := newQueueRig(t)
	if err := e.create(t, "one", "fail"); err == nil {
		t.Fatal("the hook must fail")
	}
	if n := e.count(t, `SELECT count(*) FROM hatamoto_plugin_events`); n != 0 {
		t.Fatalf("a failed hook left %d events", n)
	}
}

func TestEventsSubscriberNeedsItsExport(t *testing.T) {
	e := newQueueRig(t)
	st := e.rt.Load(context.Background(), receiverManifest(func(m *sdk.Manifest) {
		m.Name = "receiver-two"
		m.Subscribes = []string{"emitter.other"}
	}), plugintest.Build(t, "receiver"))
	if st.Loaded || !strings.Contains(st.Error, "on_event_emitter_other") {
		t.Fatalf("loaded=%v error=%q, want a refusal naming the export", st.Loaded, st.Error)
	}
}

func TestEventsSubscribersOfNeedsLoadedEmitter(t *testing.T) {
	e := newQueueRig(t)
	if subs := e.rt.SubscribersOf("emitter.ping"); len(subs) != 1 || subs[0] != "receiver" {
		t.Fatalf("subscribers = %v", subs)
	}
	e.rt.Unload(context.Background(), "emitter")
	if subs := e.rt.SubscribersOf("emitter.ping"); len(subs) != 0 {
		t.Fatalf("subscribers without the emitter = %v", subs)
	}
}
