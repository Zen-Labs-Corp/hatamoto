package importundo

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hatamoto.dev/core/internal/wpimport"
)

// Store reads and writes the runs and the ledger.
type Store interface {
	// Run loads a run, or ErrNoLedger when there is none.
	Run(ctx context.Context, id uuid.UUID) (*runInfo, error)
	// Rows reads the ledger rows of a run that are not undone yet, oldest write first.
	Rows(ctx context.Context, run uuid.UUID) ([]Row, error)
	// Claim takes the run for an undo and returns the state it had; false when it cannot be taken.
	Claim(ctx context.Context, run uuid.UUID) (string, bool, error)
	// Release puts the run back in state and drops the claim.
	Release(ctx context.Context, run uuid.UUID, state string) error
	// SetOutcome records what undo did with one row.
	SetOutcome(ctx context.Context, run uuid.UUID, kind, target, outcome string) error
	// Finish ends an undo in state (undone or partial) and drops the claim.
	Finish(ctx context.Context, run uuid.UUID, state string, user uuid.UUID) error
	// DropMap removes the id map rows of a source whose target was deleted.
	DropMap(ctx context.Context, source string, ids []uuid.UUID) error
}

// store is the service's Store: the given one, or the database.
func (s *Service) store() Store {
	if s.Store != nil {
		return s.Store
	}
	return pgStore{pool: s.Pool}
}

// pgStore is the database Store.
type pgStore struct{ pool *pgxpool.Pool }

// Run loads a run, or ErrNoLedger when there is none.
func (p pgStore) Run(ctx context.Context, id uuid.UUID) (*runInfo, error) {
	r := &runInfo{id: id}
	err := p.pool.QueryRow(ctx, `SELECT source, source_ref, status, COALESCE(undo_state, ''), undo_claimed_at, report FROM hatamoto_import_runs WHERE id = $1`, id).
		Scan(&r.source, &r.ref, &r.status, &r.state, &r.claimed, &r.report)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNoLedger
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read the import run: %w", err)
	}
	r.state = wpimport.NormalizeUndoState(r.state)
	return r, nil
}

// Rows reads the ledger rows of a run that are not undone yet, oldest write first.
func (p pgStore) Rows(ctx context.Context, run uuid.UUID) ([]Row, error) {
	q, err := p.pool.Query(ctx, `SELECT seq, kind, target, action, label, before_version, after_version, before, before_at, after_at
		FROM hatamoto_import_ledger WHERE run_id = $1 AND outcome <> 'undone' ORDER BY seq`, run)
	if err != nil {
		return nil, fmt.Errorf("failed to read the import ledger: %w", err)
	}
	defer q.Close()
	var rows []Row
	for q.Next() {
		var r Row
		var before []byte
		if err := q.Scan(&r.Seq, &r.Kind, &r.Target, &r.Action, &r.Label, &r.BeforeVersion, &r.AfterVersion, &before, &r.BeforeAt, &r.AfterAt); err != nil {
			return nil, fmt.Errorf("failed to read an import ledger row: %w", err)
		}
		r.Before = before
		rows = append(rows, r)
	}
	return rows, q.Err()
}

// Claim takes the run: ready, partial, or undoing with a stale claim.
func (p pgStore) Claim(ctx context.Context, run uuid.UUID) (string, bool, error) {
	var prev string
	err := p.pool.QueryRow(ctx, `WITH prev AS (SELECT id, undo_state FROM hatamoto_import_runs WHERE id = $1 FOR UPDATE)
		UPDATE hatamoto_import_runs r SET undo_state = 'undoing', undo_claimed_at = now()
		FROM prev WHERE r.id = prev.id AND r.source = 'wordpress' AND r.status <> 'running' AND
			(r.undo_state IN ('ready', 'partial') OR (r.undo_state = 'undoing' AND r.undo_claimed_at < now() - interval '15 minutes'))
		RETURNING prev.undo_state`, run).Scan(&prev)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("failed to claim the import for undo: %w", err)
	}
	if prev == "undoing" {
		prev = "partial"
	}
	return prev, true, nil
}

// Release puts the run back in state.
func (p pgStore) Release(ctx context.Context, run uuid.UUID, state string) error {
	if state != wpimport.NormalizeUndoState(state) {
		return fmt.Errorf("unknown undo state %q", state)
	}
	_, err := p.pool.Exec(ctx, `UPDATE hatamoto_import_runs SET undo_state = $2, undo_claimed_at = NULL WHERE id = $1`, run, state)
	return err
}

// SetOutcome records the outcome of one row.
func (p pgStore) SetOutcome(ctx context.Context, run uuid.UUID, kind, target, outcome string) error {
	_, err := p.pool.Exec(ctx, `UPDATE hatamoto_import_ledger SET outcome = $4 WHERE run_id = $1 AND kind = $2 AND target = $3`, run, kind, target, outcome)
	return err
}

// Finish ends the undo; an undone run records when and by whom.
func (p pgStore) Finish(ctx context.Context, run uuid.UUID, state string, user uuid.UUID) error {
	if state != wpimport.NormalizeUndoState(state) {
		return fmt.Errorf("unknown undo state %q", state)
	}
	_, err := p.pool.Exec(ctx, `UPDATE hatamoto_import_runs SET undo_state = $2::text, undo_claimed_at = NULL,
		undone_at = CASE WHEN $2::text = 'undone' THEN now() ELSE undone_at END,
		undone_by = CASE WHEN $2::text = 'undone' THEN $3::uuid ELSE undone_by END WHERE id = $1`, run, state, user)
	return err
}

// DropMap removes the map rows that point at deleted targets.
func (p pgStore) DropMap(ctx context.Context, source string, ids []uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := p.pool.Exec(ctx, `DELETE FROM hatamoto_import_map WHERE source = $1 AND target_id = ANY($2)`, source, ids)
	return err
}
