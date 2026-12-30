package admin

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/branch"
)

const (
	// branchConflictBudget bounds the conflict check of one branch on the Branches list.
	branchConflictBudget = 500 * time.Millisecond
	// branchConflictWorkers is how many branches are checked at once.
	branchConflictWorkers = 4
	// branchConflictUnknown is shown when a branch's check failed or ran out of time.
	branchConflictUnknown = "?"
)

// branchConflictCounts returns the conflict count of each open branch as text: the number, or "?" when the
// check failed or took longer than branchConflictBudget. Closed branches are absent. Nothing is cached.
func (a *Admin) branchConflictCounts(ctx context.Context, list []branch.Branch) map[uuid.UUID]string {
	open := make(chan uuid.UUID)
	var (
		mu  sync.Mutex
		wg  sync.WaitGroup
		out = map[uuid.UUID]string{}
	)
	for range branchConflictWorkers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for id := range open {
				text := a.branchConflictCount(ctx, id)
				mu.Lock()
				out[id] = text
				mu.Unlock()
			}
		}()
	}
	for _, b := range list {
		if b.Status == branch.StatusOpen {
			open <- b.ID
		}
	}
	close(open)
	wg.Wait()
	return out
}

// branchConflictCount is the conflict count of one open branch as text, or "?".
func (a *Admin) branchConflictCount(ctx context.Context, id uuid.UUID) string {
	ctx, cancel := context.WithTimeout(ctx, branchConflictBudget)
	defer cancel()
	conflicts, err := a.deps.Branches.Conflicts(ctx, id)
	if err != nil {
		return branchConflictUnknown
	}
	return strconv.Itoa(len(conflicts))
}
