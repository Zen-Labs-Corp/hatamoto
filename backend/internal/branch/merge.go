package branch

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/audit"
	"hatamoto.dev/core/internal/changeset"
)

// mergeEngine is what merge, undo, review and discard need from the changeset engine.
type mergeEngine interface {
	BranchConflicts(ctx context.Context, csID int64) ([]changeset.BranchConflict, error)
	PublishWhole(ctx context.Context, csID int64, check changeset.BranchItemCheck, branchStatus string, afterPublish changeset.BranchPublishHook) (changeset.Result, error)
	Revert(ctx context.Context, csID int64) (changeset.Result, error)
	RevertPreview(ctx context.Context, csID int64) (int, int, error)
	Discard(ctx context.Context, csID int64) error
	DecideStage(ctx context.Context, csID int64, d changeset.StageDecision) error
	BranchReview(ctx context.Context, csID int64) (changeset.BranchReviewRow, error)
	Header(ctx context.Context, id int64) (changeset.Header, error)
}

// eng is the engine the merge steps call: the test double when set, otherwise Engine.
func (s *Store) eng() mergeEngine {
	if s.merge != nil {
		return s.merge
	}
	return s.Engine
}

// Reviewer says whether a branch needs review and who may decide it.
type Reviewer interface {
	// Stages is the review chain the signed-in person's changes need; empty means none.
	Stages(ctx context.Context, items []changeset.BranchItem) ([]changeset.StageSpec, error)
	// Gated is how many entity items of the branch need review; 0 means none.
	Gated(ctx context.Context, items []changeset.BranchItem) (int, error)
	// MayDecide checks that the signed-in person may decide a stage of group for every item.
	MayDecide(ctx context.Context, group string, items []changeset.BranchItem) error
}

// Actor is who acts on a branch.
type Actor struct {
	ID    uuid.UUID
	Email string
}

// Errors of merging.
var (
	// ErrConflictsOpen means some change conflicts with live, so nothing was merged.
	ErrConflictsOpen = errors.New("resolve the conflicts with live first")
	// ErrReviewRequired means the branch needs review before it is merged.
	ErrReviewRequired = errors.New("this branch needs review before it is merged")

	// errMergeRaced means another request marked the branch merged first.
	errMergeRaced = errors.New("branch was merged by another request")
)

// MergeResult is what a merge did.
type MergeResult struct {
	Branch  *Branch
	Kinds   map[changeset.Kind]int
	Applied int
	// Already is true when the branch was merged before this call; nothing was written.
	Already bool
}

// openConflicts counts the items of changeset csID that conflict with live now, whatever the branch status.
func (s *Store) openConflicts(ctx context.Context, csID int64) (int, error) {
	list, err := s.eng().BranchConflicts(ctx, csID)
	return len(list), err
}

// kindCounts counts items by kind.
func kindCounts(items []changeset.BranchItem) map[changeset.Kind]int {
	out := map[changeset.Kind]int{}
	for _, it := range items {
		out[it.Kind]++
	}
	return out
}

// Merge publishes every change of an open branch to live in one transaction and marks it merged.
// check (may be nil) is the caller's item permission check; it refuses with an error wrapping ErrItemNotAllowed.
func (s *Store) Merge(ctx context.Context, id uuid.UUID, by Actor, check changeset.BranchItemCheck) (MergeResult, error) {
	b, err := s.Get(ctx, id)
	if err != nil {
		return MergeResult{}, err
	}
	if b.Status == StatusMerged {
		return MergeResult{Branch: b, Already: true}, nil
	}
	if b.Status != StatusOpen {
		return MergeResult{}, ErrNotOpen
	}
	items, err := s.Engine.BranchItems(ctx, b.ChangesetID)
	if err != nil {
		return MergeResult{}, err
	}
	h, err := s.eng().Header(ctx, b.ChangesetID)
	if err != nil {
		return MergeResult{}, err
	}
	if h.State == changeset.StatePublished {
		// A merge published the changeset but did not mark the branch: finish it.
		return s.finishRepair(ctx, b, by, kindCounts(items), len(items), "")
	}
	if check != nil {
		if err := check(ctx, items); err != nil {
			return MergeResult{}, err
		}
	}
	n, err := s.openConflicts(ctx, b.ChangesetID)
	if err != nil {
		return MergeResult{}, err
	}
	if n > 0 {
		return MergeResult{}, fmt.Errorf("%w: %d", ErrConflictsOpen, n)
	}
	if s.Review != nil {
		stages, err := s.Review.Stages(ctx, items)
		if err != nil {
			return MergeResult{}, err
		}
		if len(stages) > 0 {
			return MergeResult{}, ErrReviewRequired
		}
	}
	return s.mergeCore(ctx, b, items, by, "", check)
}

// mergeCore runs PublishWhole(csID, check) and marks the branch merged inside the same transaction; Approve reuses it (requester "" for a direct merge).
func (s *Store) mergeCore(ctx context.Context, b *Branch, items []changeset.BranchItem, by Actor, requester string, check changeset.BranchItemCheck) (MergeResult, error) {
	kinds := kindCounts(items)
	res, err := s.eng().PublishWhole(ctx, b.ChangesetID, check, string(b.Status), func(ctx context.Context, tx pgx.Tx, res changeset.Result) error {
		return s.finishMergeTx(ctx, tx, b, by, kinds, res.Applied, requester)
	})
	if errors.Is(err, changeset.ErrBranchStatus) || errors.Is(err, changeset.ErrNotStaged) {
		return s.afterLostRace(ctx, b, items, by, requester, err)
	}
	if errors.Is(err, changeset.ErrConflictsOpen) {
		return MergeResult{}, fmt.Errorf("%w: %w", ErrConflictsOpen, err)
	}
	if err != nil {
		return MergeResult{}, err
	}
	merged, err := s.Get(ctx, b.ID)
	if err != nil {
		return MergeResult{}, err
	}
	return MergeResult{Branch: merged, Kinds: kinds, Applied: res.Applied}, nil
}

// afterLostRace answers a PublishWhole that found the branch changed or the changeset already published, as when a
// double click sends two merges. A branch that is merged now (or published and still to be marked) is the Already
// outcome; otherwise Discard or Withdraw won and the branch is no longer in the status the caller needed.
func (s *Store) afterLostRace(ctx context.Context, b *Branch, items []changeset.BranchItem, by Actor, requester string, cause error) (MergeResult, error) {
	cur, err := s.Get(ctx, b.ID)
	if err != nil {
		return MergeResult{}, err
	}
	if cur.Status == StatusMerged {
		return MergeResult{Branch: cur, Already: true}, nil
	}
	if cur.Status == b.Status && errors.Is(cause, changeset.ErrNotStaged) {
		if h, err := s.eng().Header(ctx, b.ChangesetID); err == nil && h.State == changeset.StatePublished {
			return s.finishRepair(ctx, b, by, kindCounts(items), len(items), requester)
		}
	}
	if b.Status == StatusInReview {
		return MergeResult{}, ErrNotInReview
	}
	return MergeResult{}, ErrNotOpen
}

// finishRepair runs finishMerge and returns the merged branch; a branch another request merged meanwhile is Already.
func (s *Store) finishRepair(ctx context.Context, b *Branch, by Actor, kinds map[changeset.Kind]int, applied int, requester string) (MergeResult, error) {
	err := s.finishMerge(ctx, b, by, kinds, applied, requester)
	if err != nil && !errors.Is(err, errMergeRaced) {
		return MergeResult{}, err
	}
	merged, gerr := s.Get(ctx, b.ID)
	if gerr != nil {
		return MergeResult{}, gerr
	}
	return MergeResult{Branch: merged, Kinds: kinds, Applied: applied, Already: err != nil}, nil
}

// finishMerge marks b merged and writes branch.merge, in one transaction, only while b is active.
// It returns errMergeRaced when the branch is no longer active.
func (s *Store) finishMerge(ctx context.Context, b *Branch, by Actor, kinds map[changeset.Kind]int, applied int, requester string) error {
	return s.DB.WithTx(ctx, func(tx pgx.Tx) error {
		return s.finishMergeTx(ctx, tx, b, by, kinds, applied, requester)
	})
}

func (s *Store) finishMergeTx(ctx context.Context, tx pgx.Tx, b *Branch, by Actor, kinds map[changeset.Kind]int, applied int, requester string) error {
	byKind := make(map[string]int, len(kinds))
	for k, n := range kinds {
		byKind[string(k)] = n
	}
	detail := map[string]any{
		"name": b.Name, "changeset": b.ChangesetID, "kinds": byKind, "applied": applied,
		"label": "Merged branch " + b.Name,
	}
	if requester != "" {
		detail["requested_by"] = requester
	}
	tag, err := tx.Exec(ctx, `UPDATE hatamoto_branches SET status = 'merged', merged_at = $2, merged_by = $3 WHERE id = $1 AND status IN ('open', 'in_review')`,
		b.ID, s.now(), by.ID)
	if err != nil {
		return fmt.Errorf("failed to mark the branch merged: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errMergeRaced
	}
	return audit.Record(ctx, tx, audit.Event{
		ActorID: by.ID.String(), Actor: by.Email, ActorKind: audit.KindUser,
		Action: "branch.merge", Target: b.ID.String(), Detail: detail,
	})
}
