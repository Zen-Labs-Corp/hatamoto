package siteconfig

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/internal/database"
)

// TrashRetentionDaysMin, TrashRetentionDaysMax and TrashRetentionDaysDefault bound and default the number of
// days an item stays in Trash.
const (
	TrashRetentionDaysMin     = 1
	TrashRetentionDaysMax     = 365
	TrashRetentionDaysDefault = 30
)

// ErrInvalidTrashRetention is returned for a number of days outside the allowed range.
var ErrInvalidTrashRetention = errors.New("trash retention must be 1 to 365 days")

// TrashRetentionDays returns how many days an item stays in Trash (the default when there is no row). It
// reads the column directly, not through Get, so the cached Config scan stays as it is.
func (s *Store) TrashRetentionDays(ctx context.Context) (int, error) {
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return 0, fmt.Errorf("acquire db conn: %w", err)
	}
	defer conn.Release()

	var days int
	err = conn.QueryRow(ctx, `SELECT trash_retention_days FROM hatamoto_site_config WHERE id = TRUE`).Scan(&days)
	if errors.Is(err, pgx.ErrNoRows) {
		return TrashRetentionDaysDefault, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read trash retention: %w", err)
	}
	return days, nil
}

// SetTrashRetentionDays stores the number of days an item stays in Trash.
func (s *Store) SetTrashRetentionDays(ctx context.Context, days int) error {
	if days < TrashRetentionDaysMin || days > TrashRetentionDaysMax {
		return ErrInvalidTrashRetention
	}
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return fmt.Errorf("acquire db conn: %w", err)
	}
	defer conn.Release()

	if _, err := database.ExecAs(ctx, conn, `
		UPDATE hatamoto_site_config SET trash_retention_days = $1, updated_at = NOW()
		WHERE id = TRUE`, days); err != nil {
		return fmt.Errorf("set trash retention: %w", err)
	}
	s.Invalidate()
	return nil
}
