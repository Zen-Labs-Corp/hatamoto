package server

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin"
	"hatamoto.dev/core/internal/branch"
	"hatamoto.dev/core/internal/session"
)

// branchAdmin is admin.BranchService over the branch store and the session store.
type branchAdmin struct {
	*branch.Store
	sessions *session.Store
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
	return branchAdmin{Store: &branch.Store{DB: s.db, Engine: s.changesets}, sessions: s.sessionStore}
}
