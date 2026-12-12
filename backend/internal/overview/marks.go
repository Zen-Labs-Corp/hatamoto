// Package overview stores per-user marks on Overview items: a tick (done) or
// a snooze, each valid while the item's fingerprint stays the same.
package overview

import (
	"context"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/database"
)

// Mark states.
const (
	StateDone    = "done"
	StateSnoozed = "snoozed"
)

// Mark is one user's tick or snooze on one item.
type Mark struct {
	UserID      uuid.UUID
	Key         string
	Fingerprint string
	State       string
	At          time.Time
}

// Store reads and writes marks.
type Store struct{ db *database.DB }

// NewStore returns a Store on db.
func NewStore(db *database.DB) *Store { return &Store{db: db} }

// Marks returns the user's marks by item key.
func (s *Store) Marks(ctx context.Context, userID uuid.UUID) (map[string]Mark, error) {
	rows, err := s.db.Pool().Query(ctx,
		`SELECT item_key, fingerprint, state, marked_at FROM hatamoto_overview_marks WHERE user_id = $1`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Mark{}
	for rows.Next() {
		m := Mark{UserID: userID}
		if err := rows.Scan(&m.Key, &m.Fingerprint, &m.State, &m.At); err != nil {
			return nil, err
		}
		m.At = m.At.UTC()
		out[m.Key] = m
	}
	return out, rows.Err()
}

// Put stores m, replacing any earlier mark on the same item.
func (s *Store) Put(ctx context.Context, m Mark) error {
	_, err := s.db.Pool().Exec(ctx,
		`INSERT INTO hatamoto_overview_marks (user_id, item_key, fingerprint, state, marked_at)
		 VALUES ($1, $2, $3, $4, $5)
		 ON CONFLICT (user_id, item_key) DO UPDATE
		 SET fingerprint = EXCLUDED.fingerprint, state = EXCLUDED.state, marked_at = EXCLUDED.marked_at`,
		m.UserID, m.Key, m.Fingerprint, m.State, m.At.UTC())
	return err
}

// Delete removes the user's mark on key; a missing mark is not an error.
func (s *Store) Delete(ctx context.Context, userID uuid.UUID, key string) error {
	_, err := s.db.Pool().Exec(ctx,
		`DELETE FROM hatamoto_overview_marks WHERE user_id = $1 AND item_key = $2`, userID, key)
	return err
}

// DeleteKeys removes the user's marks on keys in one statement; keys without
// a mark are ignored.
func (s *Store) DeleteKeys(ctx context.Context, userID uuid.UUID, keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	_, err := s.db.Pool().Exec(ctx,
		`DELETE FROM hatamoto_overview_marks WHERE user_id = $1 AND item_key = ANY($2)`, userID, keys)
	return err
}
