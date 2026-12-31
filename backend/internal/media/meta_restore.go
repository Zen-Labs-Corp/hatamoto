package media

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Meta is the metadata a restore writes: the four editable details, never a file column.
type Meta struct{ AltText, Caption, Credit, Folder string }

// ErrMetaMoved is returned by RestoreMetaTx when the item changed after the caller read it.
var ErrMetaMoved = errors.New("media changed since the restore was prepared")

// RestoreMetaTx writes alt_text, caption, credit and folder only, if updated_at still equals base.
// The caller opens tx with database.InTx, so the history row carries the user.
func RestoreMetaTx(ctx context.Context, tx pgx.Tx, id uuid.UUID, m Meta, base time.Time) error {
	var updated time.Time
	err := tx.QueryRow(ctx, `SELECT updated_at FROM hatamoto_media WHERE id = $1 FOR UPDATE`, id).Scan(&updated)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrMediaNotFound
	}
	if err != nil {
		return fmt.Errorf("failed to lock media: %w", err)
	}
	if !updated.Equal(base) {
		return ErrMetaMoved
	}
	if _, err := tx.Exec(ctx, `UPDATE hatamoto_media SET alt_text = $2, caption = $3, credit = $4, folder = $5, updated_at = now() WHERE id = $1`,
		id, m.AltText, m.Caption, m.Credit, m.Folder); err != nil {
		return fmt.Errorf("failed to restore media details: %w", err)
	}
	return nil
}

// MetaChanged refreshes media caches after a direct restore.
func (s *Service) MetaChanged(ctx context.Context) { s.notifyChanged(ctx) }
