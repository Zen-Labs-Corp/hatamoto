package siteconfig

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/internal/database"
)

// HistoryRetentionYearsMin and HistoryRetentionYearsMax bound the owner's cap
// on kept history.
const (
	HistoryRetentionYearsMin = 1
	HistoryRetentionYearsMax = 100
)

// ErrInvalidHistoryRetention is returned for a cap outside the allowed range.
var ErrInvalidHistoryRetention = errors.New("history retention must be 1 to 100 years, or unset")

// HistoryRetentionYears returns the owner's cap in years; nil keeps history
// forever. It reads the column directly, not through Get, so the cached Config
// scan stays as it is.
func (s *Store) HistoryRetentionYears(ctx context.Context) (*int, error) {
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return nil, fmt.Errorf("acquire db conn: %w", err)
	}
	defer conn.Release()

	var years *int
	err = conn.QueryRow(ctx, `SELECT history_retention_years FROM hatamoto_site_config WHERE id = TRUE`).Scan(&years)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read history retention: %w", err)
	}
	return years, nil
}

// SetHistoryRetentionYears stores the cap; nil clears it (keep forever).
func (s *Store) SetHistoryRetentionYears(ctx context.Context, years *int) error {
	if err := validHistoryRetention(years); err != nil {
		return err
	}
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return fmt.Errorf("acquire db conn: %w", err)
	}
	defer conn.Release()

	if _, err := database.ExecAs(ctx, conn, `
		UPDATE hatamoto_site_config SET history_retention_years = $1, updated_at = NOW()
		WHERE id = TRUE`, years); err != nil {
		return fmt.Errorf("set history retention: %w", err)
	}
	s.Invalidate()
	return nil
}

func validHistoryRetention(years *int) error {
	if years == nil {
		return nil
	}
	if *years < HistoryRetentionYearsMin || *years > HistoryRetentionYearsMax {
		return ErrInvalidHistoryRetention
	}
	return nil
}
