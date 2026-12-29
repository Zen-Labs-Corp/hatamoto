//go:build integration

package server

import (
	"context"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/auditctx"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/entity"
)

type recordedEvents struct{ evs []entity.Event }

func (r *recordedEvents) Emit(_ context.Context, ev entity.Event) { r.evs = append(r.evs, ev) }

type consumerFixture struct {
	db       *database.DB
	admin    *entity.Service // the server's service: events go to sink
	cli      *entity.Service // the CLI's: no sink, queues events
	sink     *recordedEvents
	consumer *entityEventConsumer
	schemaID uuid.UUID
	ctx      context.Context
}

func newConsumerFixture(t *testing.T) *consumerFixture {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set — skipping integration test")
	}
	ctx := context.Background()
	db, err := database.New(ctx, config.DatabaseConfig{URL: dsn, MaxConnections: 4, MinConnections: 1,
		MaxConnLifetime: time.Hour, MaxConnIdleTime: time.Minute})
	must(t, err, "setup")
	t.Cleanup(db.Close)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	adminRepo := entity.NewPostgresEntityRepository(db)
	cliRepo := entity.NewPostgresEntityRepository(db)
	cliRepo.SetQueueEvents(true)
	f := &consumerFixture{db: db, sink: &recordedEvents{}, schemaID: uuid.New(),
		ctx: auditctx.With(ctx, auditctx.Actor{Name: "cli", Kind: "cli", Via: "cli"})}
	f.admin = entity.NewService(entity.NewPostgresSchemaRepository(db), adminRepo, log)
	f.admin.SetEvents(f.sink)
	f.cli = entity.NewService(entity.NewPostgresSchemaRepository(db), cliRepo, log)
	slug := "ev-" + uuid.NewString()[:8]
	_, err = db.Pool().Exec(ctx, `INSERT INTO hatamoto_entity_schemas (id,name,slug,schema,settings) VALUES ($1,$2,$2,'{"type":"object"}','{}')`, f.schemaID, slug)
	must(t, err, "setup")
	t.Cleanup(func() {
		c := context.Background()
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_entity_events WHERE entity_id IN (SELECT id FROM hatamoto_entities WHERE schema_id=$1)`, f.schemaID)
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_entities WHERE schema_id=$1`, f.schemaID)
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_entity_schemas WHERE id=$1`, f.schemaID)
	})
	f.consumer = &entityEventConsumer{db: db.Pool(), replay: f.admin.ReplayEvent, logger: log}
	return f
}

func (f *consumerFixture) newEntity(t *testing.T, svc *entity.Service, name string) *entity.Entity {
	t.Helper()
	e, err := svc.CreateEntity(f.ctx, nil, &entity.CreateEntityInput{SchemaID: f.schemaID, Name: name, Slug: name + "-" + uuid.NewString()[:6], Attributes: []byte(`{}`)})
	must(t, err, "create")
	return e
}

// An unpublish made by the CLI reaches the server's sink as the event an admin
// unpublish emits: same kind, previous status and entity fields, once only.
func TestEntityEventConsumer_CLIUnpublishMatchesAdminEvent_Integration(t *testing.T) {
	f := newConsumerFixture(t)
	_, err := f.consumer.Poll(f.ctx) // seeds: nothing before this point is replayed
	must(t, err, "seed")

	adminEnt := f.newEntity(t, f.admin, "adm")
	_, err = f.admin.UpdateEntityStatus(f.ctx, adminEnt.ID, nil, entity.StatusPublished)
	must(t, err, "admin publish")
	_, err = f.admin.UpdateEntityStatus(f.ctx, adminEnt.ID, nil, entity.StatusDraft)
	must(t, err, "admin unpublish")
	adminUnpublish := f.sink.evs[len(f.sink.evs)-1]
	f.sink.evs = nil

	cliEnt := f.newEntity(t, f.cli, "cli")
	_, err = f.cli.UpdateEntityStatus(f.ctx, cliEnt.ID, nil, entity.StatusPublished)
	must(t, err, "cli publish")
	_, err = f.cli.UpdateEntityStatus(f.ctx, cliEnt.ID, nil, entity.StatusDraft)
	must(t, err, "cli unpublish")
	if len(f.sink.evs) != 0 {
		t.Fatalf("the CLI service emitted %d events itself", len(f.sink.evs))
	}

	n, err := f.consumer.Poll(f.ctx)
	must(t, err, "poll")
	if n != 3 || len(f.sink.evs) != 3 {
		t.Fatalf("delivered %d (%d recorded), want 3 (created, published, unpublish)", n, len(f.sink.evs))
	}
	kinds := []entity.EventKind{f.sink.evs[0].Kind, f.sink.evs[1].Kind, f.sink.evs[2].Kind}
	if kinds[0] != entity.EventCreated || kinds[1] != entity.EventPublished || kinds[2] != entity.EventUpdated {
		t.Fatalf("kinds = %v", kinds)
	}
	got := f.sink.evs[2]
	if got.Kind != adminUnpublish.Kind || got.PrevStatus != adminUnpublish.PrevStatus || got.Status != adminUnpublish.Status ||
		got.SchemaSlug != adminUnpublish.SchemaSlug || got.Locale != adminUnpublish.Locale || got.ID != cliEnt.ID {
		t.Fatalf("CLI unpublish event = %+v, admin's = %+v", got, adminUnpublish)
	}

	n, err = f.consumer.Poll(f.ctx)
	must(t, err, "second poll")
	if n != 0 || len(f.sink.evs) != 3 {
		t.Fatalf("second poll delivered %d, recorded %d: a row was delivered twice", n, len(f.sink.evs))
	}
	// A second server instance claims nothing either.
	other := &entityEventConsumer{db: f.db.Pool(), replay: f.admin.ReplayEvent, logger: f.consumer.logger, after: f.consumer.after, seeded: true}
	if n, err = other.Poll(f.ctx); err != nil || n != 0 {
		t.Fatalf("second instance delivered %d (%v)", n, err)
	}
}

// A row queued before the server started is not replayed on boot, and a row
// whose entity is gone is skipped.
func TestEntityEventConsumer_OldRowsNotReplayedGoneEntitySkipped_Integration(t *testing.T) {
	f := newConsumerFixture(t)
	old := f.newEntity(t, f.cli, "old")
	_, err := f.consumer.Poll(f.ctx) // "boot": seeds after the old row
	must(t, err, "seed")
	n, err := f.consumer.Poll(f.ctx)
	must(t, err, "poll")
	if n != 0 || len(f.sink.evs) != 0 {
		t.Fatalf("an old row was replayed (%d, %d events)", n, len(f.sink.evs))
	}
	var pending int
	must(t, f.db.Pool().QueryRow(f.ctx, `SELECT count(*) FROM hatamoto_entity_events WHERE entity_id=$1 AND consumed_at IS NULL`, old.ID).Scan(&pending), "count")
	if pending != 1 {
		t.Fatalf("old row consumed by a later server: pending = %d", pending)
	}

	gone := f.newEntity(t, f.cli, "gone")
	must(t, f.cli.DeleteEntity(f.ctx, gone.ID), "delete")
	n, err = f.consumer.Poll(f.ctx)
	must(t, err, "poll")
	if n != 0 || len(f.sink.evs) != 0 {
		t.Fatalf("an event for a deleted entity was emitted (%d, %d)", n, len(f.sink.evs))
	}
}
