package admin

import (
	"context"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/historyrestore"
)

// HistoryRestorer is the restore service behind "Restore this state".
type HistoryRestorer interface {
	Preview(ctx context.Context, t historyrestore.Target, user uuid.UUID) (*historyrestore.Preview, error)
	Apply(ctx context.Context, req historyrestore.Request) (historyrestore.Result, error)
}
