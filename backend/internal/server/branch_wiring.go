package server

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin"
	"hatamoto.dev/core/internal/branch"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/reviewflow"
	"hatamoto.dev/core/internal/session"
)

// branchAdmin is admin.BranchService over the branch store and the session store.
type branchAdmin struct {
	*branch.Store
	sessions *session.Store
	srv      *Server
}

// Merge merges the branch and then refreshes caches: entities reach the CDN through entity events; any other kind
// drops the rendered pages and queues a CDN purge of every page.
func (b branchAdmin) Merge(ctx context.Context, id uuid.UUID, by branch.Actor, check changeset.BranchItemCheck) (branch.MergeResult, error) {
	res, err := b.Store.Merge(ctx, id, by, check)
	if err == nil && !res.Already {
		b.srv.afterBranchLive(ctx, res.Kinds)
	}
	return res, err
}

// Approve records the approval and, when it merged the branch, refreshes caches like Merge.
func (b branchAdmin) Approve(ctx context.Context, id uuid.UUID, by branch.Actor, comment string, check changeset.BranchItemCheck) (branch.ApproveResult, error) {
	res, err := b.Store.Approve(ctx, id, by, comment, check)
	if err == nil && !res.Pending && !res.Merge.Already {
		b.srv.afterBranchLive(ctx, res.Merge.Kinds)
	}
	return res, err
}

// Undo reverts the merge and then refreshes caches for the restored kinds like Merge.
func (b branchAdmin) Undo(ctx context.Context, id uuid.UUID, by branch.Actor, check changeset.BranchItemCheck) (branch.UndoResult, error) {
	res, err := b.Store.Undo(ctx, id, by, check)
	if err == nil {
		b.srv.afterBranchLive(ctx, res.Kinds)
	}
	return res, err
}

// afterBranchLive drops the rendered pages and queues a purge of every page when a branch changed anything but
// entities, whose own events already reach the CDN.
func (s *Server) afterBranchLive(ctx context.Context, kinds map[changeset.Kind]int) {
	for k, n := range kinds {
		if k != changeset.KindEntity && n > 0 {
			s.invalidateRendered(ctx)
			s.notifyPurgeAll()
			return
		}
	}
}

// reviewerAdapter is branch.Reviewer over the server's review flow, read at call time (nil flow means review is off).
type reviewerAdapter struct{ srv *Server }

// Stages returns the review chain the entity items need; none when review is not set up.
func (r reviewerAdapter) Stages(ctx context.Context, items []changeset.BranchItem) ([]changeset.StageSpec, error) {
	if r.srv.reviewFlow == nil {
		return nil, nil
	}
	return r.srv.reviewFlow.BranchStages(ctx, items)
}

// Gated is how many entity items need review; none when review is not set up.
func (r reviewerAdapter) Gated(ctx context.Context, items []changeset.BranchItem) (int, error) {
	if r.srv.reviewFlow == nil {
		return 0, nil
	}
	return r.srv.reviewFlow.BranchGated(ctx, items)
}

// MayDecide checks that the signed-in person may decide the stage of group for every entity item.
func (r reviewerAdapter) MayDecide(ctx context.Context, group string, items []changeset.BranchItem) error {
	if r.srv.reviewFlow == nil {
		return branch.ErrNotDecider
	}
	err := r.srv.reviewFlow.MayDecideBranch(ctx, group, items)
	if errors.Is(err, reviewflow.ErrNotDecider) || errors.Is(err, reviewflow.ErrUnknownGroup) {
		return fmt.Errorf("%w: %w", branch.ErrNotDecider, err)
	}
	return err
}

// SetSessionBranch stores the branch an admin session works on; nil means the live site.
func (b branchAdmin) SetSessionBranch(ctx context.Context, id uuid.UUID, br *uuid.UUID) error {
	if err := b.sessions.SetBranch(ctx, id, br); err != nil {
		return fmt.Errorf("failed to set the session branch: %w", err)
	}
	return nil
}

// newBranchAdmin returns the admin's branch service, or nil (branches off) without a database, a changeset engine or a
// session store.
func (s *Server) newBranchAdmin() admin.BranchService {
	if s.db == nil || s.changesets == nil || s.sessionStore == nil {
		return nil
	}
	return branchAdmin{Store: &branch.Store{DB: s.db, Engine: s.changesets, Review: reviewerAdapter{s}}, sessions: s.sessionStore, srv: s}
}
