package changeset

import (
	"context"
	"fmt"

	"hatamoto.dev/core/internal/database"
)

// LiveToken is the token a restore stages as Item.BaseToken, or "" when the object is gone.
func (e *Engine) LiveToken(ctx context.Context, kind Kind, targetID string) (string, error) {
	tx, err := database.Begin(ctx, e.DB.Pool())
	if err != nil {
		return "", fmt.Errorf("failed to begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	return liveToken(ctx, tx, kind, targetID)
}
