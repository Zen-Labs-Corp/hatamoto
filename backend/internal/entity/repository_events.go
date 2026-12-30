package entity

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/auditctx"
)

// SetQueueEvents makes the repository add a hatamoto_entity_events row, in the
// transaction of the change, for every create and status change. A process
// without a plugin host (the CLI) uses it: a running server claims the rows
// and emits the events through its own sink (see ReplayEvent).
func (r *PostgresEntityRepository) SetQueueEvents(on bool) { r.queueEvents = on }

// statusEvent is the event the service emits for a move from prev to to.
func statusEvent(prev, to EntityStatus) Event {
	if to == StatusPublished && prev != StatusPublished {
		return Event{Kind: EventPublished, PrevStatus: string(prev)}
	}
	return Event{Kind: EventUpdated, PrevStatus: string(prev)}
}

func (r *PostgresEntityRepository) queueEvent(ctx context.Context, tx rowQuerier, a auditctx.Actor, kind EventKind, id uuid.UUID, prev string) error {
	if _, err := tx.Exec(ctx, `INSERT INTO hatamoto_entity_events (entity_id, kind, prev_status, actor) VALUES ($1, $2, $3, $4)`,
		id, string(kind), prev, a.Name); err != nil {
		return fmt.Errorf("failed to queue entity event: %w", err)
	}
	return nil
}
