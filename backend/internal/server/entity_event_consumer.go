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
// row is never delivered twice. Rows queued before the consumer started are
// left alone: a restart does not replay old changes.
type entityEventConsumer struct {
	db interface {
		QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
		Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
		Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	}
	replay func(ctx context.Context, kind entity.EventKind, id uuid.UUID, prev string) bool
	logger *slog.Logger
	after  int64 // only rows with a higher id are claimed
	seeded bool
	prune  time.Time
}

// entityEventRetention is how long queued rows are kept before pruning.
const entityEventRetention = "24 hours"

// Poll claims and delivers the queued events. The first call only sets the
// start point and delivers nothing. It returns how many events it delivered.
func (c *entityEventConsumer) Poll(ctx context.Context) (int, error) {
	if !c.seeded {
		if err := c.db.QueryRow(ctx, `SELECT coalesce(max(id), 0) FROM hatamoto_entity_events`).Scan(&c.after); err != nil {
			return 0, err
		}
		c.seeded = true
		return 0, nil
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
