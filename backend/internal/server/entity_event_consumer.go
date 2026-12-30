package server

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/idle"
)

// entityEventConsumer delivers entity events queued by processes without a
// plugin host (the CLI) through this server's event sink. Each row is claimed
// once (consumed_at, SKIP LOCKED), so several replicas share the work and a
// row is never delivered twice. On its first poll the consumer delivers rows
// queued while no server ran if they are younger than entityEventBootWindow
// (a change made during a restart still reaches plugins) and marks older
// unconsumed rows consumed without delivering them.
type entityEventConsumer struct {
	db interface {
		QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
		Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
		Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	}
	replay func(ctx context.Context, kind entity.EventKind, id uuid.UUID, prev string) bool
	logger *slog.Logger
	after  int64 // only rows with a higher id are claimed
	booted bool
	prune  time.Time
}

// entityEventRetention is how long queued rows are kept before pruning.
const entityEventRetention = "24 hours"

// entityEventBootWindow is how old an unconsumed row may be and still be
// delivered by a starting server.
const entityEventBootWindow = "10 minutes"

// Poll claims and delivers the queued events. The first call first marks the
// rows older than entityEventBootWindow consumed. It returns how many events
// it delivered.
func (c *entityEventConsumer) Poll(ctx context.Context) (int, error) {
	if !c.booted {
		if _, err := c.db.Exec(ctx, `UPDATE hatamoto_entity_events SET consumed_at = now()
			WHERE consumed_at IS NULL AND at < now() - interval '`+entityEventBootWindow+`'`); err != nil {
			return 0, err
		}
		c.booted = true
	}
	rows, err := c.db.Query(ctx, `
		UPDATE hatamoto_entity_events SET consumed_at = now()
		WHERE id IN (SELECT id FROM hatamoto_entity_events
		             WHERE consumed_at IS NULL AND id > $1
		             ORDER BY id LIMIT 200 FOR UPDATE SKIP LOCKED)
		RETURNING id, entity_id, kind, prev_status`, c.after)
	if err != nil {
		return 0, err
	}
	type queued struct {
		id     int64
		entity uuid.UUID
		kind   string
		prev   string
	}
	var claimed []queued
	for rows.Next() {
		var q queued
		if err := rows.Scan(&q.id, &q.entity, &q.kind, &q.prev); err != nil {
			rows.Close()
			return 0, err
		}
		claimed = append(claimed, q)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	slices.SortFunc(claimed, func(a, b queued) int { return int(a.id - b.id) })
	n := 0
	for _, q := range claimed {
		if c.replay(ctx, entity.EventKind(q.kind), q.entity, q.prev) {
			n++
		}
	}
	c.prunePast(ctx)
	return n, nil
}

func (c *entityEventConsumer) prunePast(ctx context.Context) {
	if time.Since(c.prune) < contentChangePruneEvery {
		return
	}
	c.prune = time.Now()
	if _, err := c.db.Exec(ctx, `DELETE FROM hatamoto_entity_events WHERE at < now() - interval '`+entityEventRetention+`'`); err != nil && ctx.Err() == nil {
		c.logger.Warn("entity events: pruning failed", "error", err)
	}
}

// Run polls every interval (the shared idle beat once the install is idle)
// until ctx ends. A failed poll is logged once and retried.
func (c *entityEventConsumer) Run(ctx context.Context, every time.Duration, gate *idle.Gate) {
	warned := false
	for {
		if _, err := c.Poll(ctx); err != nil && ctx.Err() == nil {
			if !warned {
				c.logger.Warn("entity events: poll failed, will retry", "error", err)
				warned = true
			}
		} else {
			warned = false
		}
		if !gate.Wait(ctx, every, nil) {
			return
		}
	}
}

// runEntityEventConsumer delivers CLI-queued entity events through the entity
// service's sink. It returns when ctx ends.
func (s *Server) runEntityEventConsumer(ctx context.Context) {
	c := &entityEventConsumer{db: s.db.Pool(), replay: s.entityService.ReplayEvent, logger: s.logger}
	c.Run(ctx, s.contentEpochEvery(), s.idle)
}
