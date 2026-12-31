package branch

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"hatamoto.dev/core/audit"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/database"
)

// Store reads and writes branches. Engine owns the branch changesets.
type Store struct {
	DB     *database.DB
	Engine *changeset.Engine
	// Review decides which branch changes need review; nil means review is off.
	Review Reviewer
	// Now is the clock; nil means time.Now.
	Now func() time.Time

	// merge replaces Engine for the merge, undo, review and discard steps in tests.
	merge mergeEngine
}

// branchSelect is the column list and scan order of a Branch.
const branchSelect = `
	SELECT b.id, b.name, b.owner_id, COALESCE(NULLIF(u.name, ''), u.email, ''), b.status, COALESCE(b.changeset_id, 0),
	       COALESCE(c.item_count, 0), b.created_at, b.merged_at, b.discarded_at,
	       b.merged_by, COALESCE(NULLIF(mu.name, ''), mu.email, ''), b.undone_at,
	       b.review_requested_by, COALESCE(NULLIF(ru.name, ''), ru.email, ''), b.review_requested_at, COALESCE(b.review_note, '')
	FROM hatamoto_branches b
	LEFT JOIN hatamoto_users u ON u.id = b.owner_id
	LEFT JOIN hatamoto_users mu ON mu.id = b.merged_by
	LEFT JOIN hatamoto_users ru ON ru.id = b.review_requested_by
	LEFT JOIN hatamoto_changesets c ON c.id = b.changeset_id`

// scanBranch reads one row of branchSelect.
func scanBranch(row pgx.Row) (Branch, error) {
	var b Branch
	var status string
	err := row.Scan(&b.ID, &b.Name, &b.OwnerID, &b.OwnerName, &status, &b.ChangesetID, &b.Changes, &b.CreatedAt, &b.MergedAt, &b.DiscardedAt,
		&b.MergedBy, &b.MergedByName, &b.UndoneAt, &b.ReviewRequestedBy, &b.ReviewRequesterName, &b.ReviewRequestedAt, &b.ReviewNote)
	b.Status = Status(status)
	return b, err
}

// Create opens a branch named name for owner, with a changeset of its own, and
// records branch.create. A site has at most MaxOpen open branches, and an open
// branch's name is unique without regard to letter case.
func (s *Store) Create(ctx context.Context, name string, owner uuid.UUID, ownerEmail string) (*Branch, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > maxNameLen {
		return nil, fmt.Errorf("%w: use 1 to %d characters", ErrInvalidName, maxNameLen)
	}
	id := uuid.New()
	err := s.DB.WithTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('hatamoto:branches'))`); err != nil {
			return fmt.Errorf("failed to lock the branch list: %w", err)
		}
		var open int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM hatamoto_branches WHERE status IN ('open', 'in_review')`).Scan(&open); err != nil {
			return fmt.Errorf("failed to count open branches: %w", err)
		}
		if open >= MaxOpen {
			return fmt.Errorf("%w: at most %d open branches", ErrCapReached, MaxOpen)
		}
		csID, err := s.Engine.BeginEditTx(ctx, tx, changeset.EditOptions{Requester: owner.String()})
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO hatamoto_branches (id, name, owner_id, changeset_id, created_at) VALUES ($1, $2, $3, $4, $5)`,
			id, name, owner, csID, s.now())
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && (pgErr.ConstraintName == "hatamoto_branches_open_name" || pgErr.ConstraintName == "hatamoto_branches_active_name") {
			return ErrNameTaken
		}
		if err != nil {
			return fmt.Errorf("failed to create the branch: %w", err)
		}
		return audit.Record(ctx, tx, audit.Event{
			ActorID: owner.String(), Actor: ownerEmail, ActorKind: audit.KindUser,
			Action: "branch.create", Target: id.String(),
			Detail: map[string]any{"name": name, "owner": owner.String()},
		})
	})
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, id)
}

// now is the store's clock in UTC.
func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// Get returns the branch id, or ErrNotFound.
func (s *Store) Get(ctx context.Context, id uuid.UUID) (*Branch, error) {
	b, err := scanBranch(s.DB.Pool().QueryRow(ctx, branchSelect+` WHERE b.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read the branch: %w", err)
	}
	return &b, nil
}

// List returns the open and in-review branches, newest first; with includeClosed the merged
// and discarded ones follow, newest first.
func (s *Store) List(ctx context.Context, includeClosed bool) ([]Branch, error) {
	rows, err := s.DB.Pool().Query(ctx, branchSelect+`
		WHERE $1 OR b.status IN ('open', 'in_review')
		ORDER BY (b.status IN ('open', 'in_review')) DESC, b.created_at DESC, b.id`, includeClosed)
	if err != nil {
		return nil, fmt.Errorf("failed to list branches: %w", err)
	}
	defer rows.Close()
	var out []Branch
	for rows.Next() {
		b, err := scanBranch(rows)
		if err != nil {
			return nil, fmt.Errorf("failed to list branches: %w", err)
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// Items lists the branch's saved items in the order they were first saved.
func (s *Store) Items(ctx context.Context, id uuid.UUID) ([]changeset.BranchItem, error) {
	b, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.Engine.BranchItems(ctx, b.ChangesetID)
}

// Item returns the branch's item of kind for key, or nil, nil when it has none.
func (s *Store) Item(ctx context.Context, id uuid.UUID, kind changeset.Kind, key string) (*changeset.BranchItem, error) {
	b, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.Engine.BranchItem(ctx, b.ChangesetID, kind, key)
}

// Marks maps the key of each of the branch's items of kind to "changed", "new" or "deleted".
func (s *Store) Marks(ctx context.Context, id uuid.UUID, kind changeset.Kind) (map[string]string, error) {
	b, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.Engine.BranchMarks(ctx, b.ChangesetID, kind)
}

// Save stores one item on an open branch (see changeset.Engine.StageBranch).
func (s *Store) Save(ctx context.Context, id uuid.UUID, sv changeset.BranchSave) (changeset.BranchItem, error) {
	b, err := s.Get(ctx, id)
	if err != nil {
		return changeset.BranchItem{}, err
	}
	if b.Status != StatusOpen {
		return changeset.BranchItem{}, ErrNotOpen
	}
	return s.Engine.StageBranch(ctx, b.ChangesetID, sv)
}

// Drop removes the item of kind for key from an open branch (see
// changeset.Engine.DropBranchItem).
func (s *Store) Drop(ctx context.Context, id uuid.UUID, kind changeset.Kind, key, token string) error {
	b, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if b.Status != StatusOpen {
		return ErrNotOpen
	}
	return s.Engine.DropBranchItem(ctx, b.ChangesetID, kind, key, token)
}

// Conflicts lists the items of an open or in-review branch that conflict with live now; nil
// for a branch that is not active or has no changeset (see
// changeset.Engine.BranchConflicts).
func (s *Store) Conflicts(ctx context.Context, id uuid.UUID) ([]changeset.BranchConflict, error) {
	b, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if !b.Status.Active() || b.ChangesetID == 0 {
		return nil, nil
	}
	return s.Engine.BranchConflicts(ctx, b.ChangesetID)
}

// ItemConflict checks a single item of an open or in-review branch for conflicts
// (see changeset.Engine.BranchItemConflict); nil for an inactive branch.
func (s *Store) ItemConflict(ctx context.Context, id uuid.UUID, itemID int64) (*changeset.BranchConflict, error) {
	b, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if !b.Status.Active() || b.ChangesetID == 0 {
		return nil, nil
	}
	return s.Engine.BranchItemConflict(ctx, b.ChangesetID, itemID)
}

// Rebase re-bases one item of an open branch on live (Keep branch; see
// changeset.Engine.RebaseBranchItem).
func (s *Store) Rebase(ctx context.Context, id uuid.UUID, kind changeset.Kind, key, token, seenLive string, by uuid.UUID) (changeset.BranchItem, error) {
	b, err := s.Get(ctx, id)
	if err != nil {
		return changeset.BranchItem{}, err
	}
	if b.Status != StatusOpen {
		return changeset.BranchItem{}, ErrNotOpen
	}
	return s.Engine.RebaseBranchItem(ctx, b.ChangesetID, kind, key, token, seenLive, by)
}

// LiveSetting is the live value of a settings key (see
// changeset.Engine.BranchLiveSetting).
func (s *Store) LiveSetting(ctx context.Context, kind changeset.Kind, target string) (jsontext.Value, error) {
	return s.Engine.BranchLiveSetting(ctx, kind, target)
}
