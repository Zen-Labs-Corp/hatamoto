//go:build integration

package pluginevents

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/migrations"
)

// testDB returns a handle on a scratch database migrated to head, dropped when
// the test ends, so tests share no rows.
func testDB(t *testing.T) *database.DB {
	t.Helper()
	base := os.Getenv("DATABASE_URL")
	if base == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	name := "hm_pevents_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:10]
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	sqlDB := stdlib.OpenDBFromPool(pool)
	prov, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.FS, goose.WithAllowOutofOrder(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := prov.Up(ctx); err != nil {
		t.Fatal(err)
	}
	sqlDB.Close()
	pool.Close()
	db, err := database.New(ctx, config.DatabaseConfig{URL: u.String(), MaxConnections: 8, MinConnections: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Close()
		_, _ = admin.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)")
		admin.Close(ctx)
	})
	return db
}

func testRepo(t *testing.T) (*Repo, *database.DB) {
	t.Helper()
	db := testDB(t)
	return NewRepo(db), db
}

func sql(t *testing.T, db *database.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Pool().Exec(context.Background(), q, args...); err != nil {
		t.Fatal(err)
	}
}

func count(t *testing.T, db *database.DB, q string, args ...any) int {
	t.Helper()
	var n int
	if err := db.Pool().QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func emitted(key string) Emitted {
	return Emitted{Emitter: "emitter", Name: "emitter.done", Key: key, Payload: []byte(`{"id":"a"}`)}
}

func TestPublishDedupesByKey(t *testing.T) {
	repo, db := testRepo(t)
	ctx := context.Background()
	subs := []string{"one", "two"}
	if _, stored, err := repo.Publish(ctx, emitted("k1"), subs); err != nil || !stored {
		t.Fatalf("first: stored=%v err=%v", stored, err)
	}
	if _, stored, err := repo.Publish(ctx, emitted("k1"), subs); err != nil || stored {
		t.Fatalf("repeat: stored=%v err=%v", stored, err)
	}
	if n := count(t, db, `SELECT count(*) FROM hatamoto_plugin_events`); n != 1 {
		t.Errorf("events = %d, want 1", n)
	}
	if n := count(t, db, `SELECT count(*) FROM hatamoto_plugin_event_deliveries`); n != 2 {
		t.Errorf("deliveries = %d, want one per subscriber", n)
	}
	// Another event name from the same emitter may reuse the key.
	named := emitted("k1")
	named.Name = "emitter.other"
	if _, stored, err := repo.Publish(ctx, named, subs); err != nil || !stored {
		t.Fatalf("other name: stored=%v err=%v", stored, err)
	}
	// Another emitter may reuse the key.
	other := emitted("k1")
	other.Emitter = "other"
	if _, stored, err := repo.Publish(ctx, other, subs); err != nil || !stored {
		t.Fatalf("other emitter: stored=%v err=%v", stored, err)
	}
}

func TestPublishWithoutKeyStoresEveryTime(t *testing.T) {
	repo, db := testRepo(t)
	ctx := context.Background()
	for range 2 {
		if _, stored, err := repo.Publish(ctx, emitted(""), []string{"one"}); err != nil || !stored {
			t.Fatalf("stored=%v err=%v", stored, err)
		}
	}
	if n := count(t, db, `SELECT count(*) FROM hatamoto_plugin_events`); n != 2 {
		t.Errorf("events = %d, want 2", n)
	}
}

func TestLinkOffExcludesOnlyThatPair(t *testing.T) {
	repo, db := testRepo(t)
	ctx := context.Background()
	if err := repo.SetLink(ctx, "emitter", "one", false); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetLink(ctx, "emitter", "one", false); err != nil {
		t.Fatalf("switching off twice: %v", err)
	}
	if on, err := repo.LinkOn(ctx, "emitter", "one"); err != nil || on {
		t.Fatalf("LinkOn = %v, %v; want off", on, err)
	}
	if on, _ := repo.LinkOn(ctx, "emitter", "two"); !on {
		t.Error("an untouched link is on")
	}
	if _, _, err := repo.Publish(ctx, emitted("k"), []string{"one", "two"}); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, `SELECT count(*) FROM hatamoto_plugin_event_deliveries WHERE subscriber = 'one'`); n != 0 {
		t.Errorf("off link got %d deliveries", n)
	}
	if n := count(t, db, `SELECT count(*) FROM hatamoto_plugin_event_deliveries WHERE subscriber = 'two'`); n != 1 {
		t.Errorf("other subscriber got %d deliveries, want 1", n)
	}
	// Another emitter still reaches the subscriber.
	other := emitted("k")
	other.Emitter = "other"
	if _, _, err := repo.Publish(ctx, other, []string{"one"}); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, `SELECT count(*) FROM hatamoto_plugin_event_deliveries WHERE subscriber = 'one'`); n != 1 {
		t.Errorf("a link is per pair: subscriber got %d deliveries from another emitter, want 1", n)
	}
	off, err := repo.LinksOff(ctx, "one")
	if err != nil || len(off) != 1 || !off[[2]string{"emitter", "one"}] {
		t.Fatalf("LinksOff = %v, %v", off, err)
	}
	if off, _ := repo.LinksOff(ctx, "unrelated"); len(off) != 0 {
		t.Errorf("LinksOff for an unrelated plugin = %v", off)
	}
	if err := repo.SetLink(ctx, "emitter", "one", true); err != nil {
		t.Fatal(err)
	}
	if on, _ := repo.LinkOn(ctx, "emitter", "one"); !on {
		t.Error("link should be back on")
	}
}

func TestPublishCapsPendingPerSubscriber(t *testing.T) {
	repo, db := testRepo(t)
	ctx := context.Background()
	if _, _, err := repo.Publish(ctx, emitted("seed"), []string{"full"}); err != nil {
		t.Fatal(err)
	}
	// Fill the subscriber's backlog to the cap with copies of the seed row.
	sql(t, db, `INSERT INTO hatamoto_plugin_event_deliveries (id, event_id, subscriber)
		SELECT gen_random_uuid(), (SELECT id FROM hatamoto_plugin_events LIMIT 1), 'full' FROM generate_series(1, $1 - 1)`, MaxPending)
	if _, _, err := repo.Publish(ctx, emitted("more"), []string{"full", "roomy"}); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, `SELECT count(*) FROM hatamoto_plugin_event_deliveries WHERE subscriber = 'full'`); n != MaxPending {
		t.Errorf("full subscriber has %d, want %d", n, MaxPending)
	}
	if n := count(t, db, `SELECT count(*) FROM hatamoto_plugin_event_deliveries WHERE subscriber = 'roomy'`); n != 1 {
		t.Errorf("roomy subscriber has %d, want 1", n)
	}
}

func TestClaimMarkAndLease(t *testing.T) {
	repo, db := testRepo(t)
	ctx := context.Background()
	e := emitted("k")
	e.Public = []byte(`{}`)
	e.Hop = 2
	if _, _, err := repo.Publish(ctx, e, []string{"one", "two"}); err != nil {
		t.Fatal(err)
	}
	d, err := repo.ClaimOne(ctx, []string{"two"})
	if err != nil || d == nil {
		t.Fatalf("claim: %v %v", d, err)
	}
	if d.Subscriber != "one" || d.Emitter != "emitter" || d.Name != "emitter.done" || d.Key != "k" || d.Hop != 2 || d.Attempts != 0 ||
		string(d.Public) != `{}` || !strings.Contains(string(d.Payload), `"id"`) || d.EmittedAt.IsZero() {
		t.Fatalf("delivery = %+v", d)
	}
	if again, _ := repo.ClaimOne(ctx, []string{"two"}); again != nil {
		t.Fatal("a leased delivery must not be claimed twice")
	}
	if err := repo.MarkRetry(ctx, d.ID, "boom", time.Hour); err != nil {
		t.Fatal(err)
	}
	if again, _ := repo.ClaimOne(ctx, []string{"two"}); again != nil {
		t.Fatal("a delivery waiting for its retry is not due")
	}
	if due, ok := repo.NextDue(ctx); !ok || due.After(time.Now()) {
		t.Fatalf("NextDue = %v, %v; want the other (due) delivery", due, ok)
	}
	sql(t, db, `UPDATE hatamoto_plugin_event_deliveries SET next_attempt_at = now() WHERE id = $1`, d.ID)
	d, err = repo.ClaimOne(ctx, []string{"two"})
	if err != nil || d == nil || d.Attempts != 1 || d.Public != nil && string(d.Public) != `{}` {
		t.Fatalf("second claim: %+v %v", d, err)
	}
	if err := repo.MarkDelivered(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	c, err := repo.Counts(ctx, "one")
	if err != nil || c != (Counts{Delivered: 1}) {
		t.Fatalf("Counts = %+v, %v", c, err)
	}
	c, _ = repo.Counts(ctx, "two")
	if c != (Counts{Waiting: 1}) {
		t.Fatalf("Counts(two) = %+v", c)
	}
	two, _ := repo.ClaimOne(ctx, nil)
	if err := repo.MarkSkipped(ctx, two.ID, "link off"); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, `SELECT count(*) FROM hatamoto_plugin_event_deliveries WHERE status = 'skipped' AND error = 'link off' AND finished_at IS NOT NULL`); n != 1 {
		t.Errorf("skipped rows = %d", n)
	}
	if _, ok := repo.NextDue(ctx); ok {
		t.Error("nothing pending, nothing due")
	}
}

func TestSettleDeadCountsAnExpiredLease(t *testing.T) {
	repo, db := testRepo(t)
	ctx := context.Background()
	if _, _, err := repo.Publish(ctx, emitted("k"), []string{"one"}); err != nil {
		t.Fatal(err)
	}
	for try := 1; try <= MaxTries; try++ {
		d, err := repo.ClaimOne(ctx, nil)
		if err != nil || d == nil {
			t.Fatalf("try %d: claim %v %v", try, d, err)
		}
		if d.Attempts != try-1 {
			t.Fatalf("try %d: attempts = %d", try, d.Attempts)
		}
		if n, _ := repo.SettleDead(ctx); n != 0 {
			t.Fatalf("a live lease settled: %d", n)
		}
		sql(t, db, `UPDATE hatamoto_plugin_event_deliveries SET leased_until = now() - interval '1 second'`)
		if n, err := repo.SettleDead(ctx); err != nil || n != 1 {
			t.Fatalf("try %d: settled %d, %v", try, n, err)
		}
	}
	c, _ := repo.Counts(ctx, "one")
	if c != (Counts{Failed: 1}) {
		t.Fatalf("after %d lost tries: %+v, want dead", MaxTries, c)
	}
	if n, err := repo.RetryDead(ctx, "one"); err != nil || n != 1 {
		t.Fatalf("RetryDead = %d, %v", n, err)
	}
	if n, _ := repo.RetryDead(ctx, "one"); n != 0 {
		t.Errorf("nothing left to retry, got %d", n)
	}
	d, err := repo.ClaimOne(ctx, nil)
	if err != nil || d == nil || d.Attempts != 0 {
		t.Fatalf("requeued claim: %+v %v", d, err)
	}
	if err := repo.MarkDead(ctx, d.ID, "gave up"); err != nil {
		t.Fatal(err)
	}
	if c, _ := repo.Counts(ctx, "one"); c != (Counts{Failed: 1}) {
		t.Fatalf("Counts = %+v", c)
	}
}

func TestPruneBoundaries(t *testing.T) {
	repo, db := testRepo(t)
	ctx := context.Background()
	// One event per row so each delivery is judged alone.
	mk := func(key, status string, finishedAgo, eventAgo time.Duration) {
		t.Helper()
		id, stored, err := repo.Publish(ctx, emitted(key), []string{"one"})
		if err != nil || !stored {
			t.Fatal(err)
		}
		sql(t, db, `UPDATE hatamoto_plugin_event_deliveries SET status = $2,
			finished_at = CASE WHEN $2 = 'pending' THEN NULL ELSE now() - make_interval(secs => $3) END WHERE event_id = $1`,
			id, status, finishedAgo.Seconds())
		sql(t, db, `UPDATE hatamoto_plugin_events SET created_at = now() - make_interval(secs => $2) WHERE id = $1`, id, eventAgo.Seconds())
	}
	day := 24 * time.Hour
	mk("delivered-old", "delivered", 8*day, 8*day)
	mk("delivered-new", "delivered", 6*day, 6*day)
	mk("skipped-old", "skipped", 8*day, 8*day)
	mk("dead-mid", "dead", 20*day, 20*day)
	mk("dead-old", "dead", 31*day, 31*day)
	mk("pending-ancient", "pending", 0, 90*day)
	// An event whose deliveries are all gone goes after 7 days, not before.
	for _, c := range []struct {
		key string
		age time.Duration
	}{{"bare-old", 8 * day}, {"bare-new", 6 * day}} {
		id, _, err := repo.Publish(ctx, emitted(c.key), nil)
		if err != nil {
			t.Fatal(err)
		}
		sql(t, db, `UPDATE hatamoto_plugin_events SET created_at = now() - make_interval(secs => $2) WHERE id = $1`, id, c.age.Seconds())
	}
	if err := repo.Prune(ctx); err != nil {
		t.Fatal(err)
	}
	var left []string
	rows, err := db.Pool().Query(ctx, `SELECT idem_key FROM hatamoto_plugin_events ORDER BY idem_key`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			t.Fatal(err)
		}
		left = append(left, k)
	}
	want := "bare-new,dead-mid,delivered-new,pending-ancient"
	if got := strings.Join(left, ","); got != want {
		t.Errorf("events left = %s, want %s", got, want)
	}
	if n := count(t, db, `SELECT count(*) FROM hatamoto_plugin_event_deliveries`); n != 3 {
		t.Errorf("deliveries left = %d, want 3", n)
	}
}
