package admin

import (
	"context"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/importundo"
)

// ImportUndoer previews and applies the undo of a WordPress import.
type ImportUndoer interface {
	Preview(ctx context.Context, run, user uuid.UUID, canTheme bool) (*importundo.Plan, error)
	Apply(ctx context.Context, req importundo.Request) (importundo.Result, error)
}
