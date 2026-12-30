package admin

import (
	"context"
	"sync"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/branch"
	"hatamoto.dev/core/internal/changeset"
)

// sessionBranchSet is one SetSessionBranch call of the fake.
type sessionBranchSet struct {
	Session uuid.UUID
	Branch  *uuid.UUID
}

// fakeBranches is an in-memory BranchService that records what the admin asks of it.
type fakeBranches struct {
	mu       sync.Mutex
	branches map[uuid.UUID]*branch.Branch
	items    map[uuid.UUID][]changeset.BranchItem
	creates  []string
	saves    []changeset.BranchSave
	sets     []sessionBranchSet
	// createErr, when set, is what Create returns.
	createErr error
}

// newFakeBranches returns a fake with one open branch named name, and that branch.
func newFakeBranches(name string) (*fakeBranches, *branch.Branch) {
	b := &branch.Branch{ID: uuid.MustParse("00000000-0000-4000-8000-0000000000b1"), Name: name, Status: branch.StatusOpen, ChangesetID: 1}
	return &fakeBranches{branches: map[uuid.UUID]*branch.Branch{b.ID: b}, items: map[uuid.UUID][]changeset.BranchItem{}}, b
}

func (f *fakeBranches) Get(_ context.Context, id uuid.UUID) (*branch.Branch, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if b, ok := f.branches[id]; ok {
		c := *b
		return &c, nil
	}
	return nil, branch.ErrNotFound
}

func (f *fakeBranches) List(_ context.Context, includeClosed bool) ([]branch.Branch, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []branch.Branch
	for _, b := range f.branches {
		if includeClosed || b.Status == branch.StatusOpen {
			out = append(out, *b)
		}
	}
	return out, nil
}

func (f *fakeBranches) Create(_ context.Context, name string, owner uuid.UUID, _ string) (*branch.Branch, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.creates = append(f.creates, name)
	if f.createErr != nil {
		return nil, f.createErr
	}
	b := &branch.Branch{ID: uuid.New(), Name: name, OwnerID: &owner, Status: branch.StatusOpen, ChangesetID: int64(len(f.branches) + 1)}
	f.branches[b.ID] = b
	return b, nil
}

func (f *fakeBranches) Items(_ context.Context, id uuid.UUID) ([]changeset.BranchItem, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]changeset.BranchItem(nil), f.items[id]...), nil
}

func (f *fakeBranches) Item(_ context.Context, id uuid.UUID, kind changeset.Kind, key string) (*changeset.BranchItem, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, it := range f.items[id] {
		if it.Kind == kind && it.Key() == key {
			c := it
			return &c, nil
		}
	}
	return nil, nil
}

func (f *fakeBranches) Marks(context.Context, uuid.UUID, changeset.Kind) (map[string]string, error) {
	return map[string]string{}, nil
}

func (f *fakeBranches) Save(_ context.Context, _ uuid.UUID, s changeset.BranchSave) (changeset.BranchItem, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saves = append(f.saves, s)
	return changeset.BranchItem{}, nil
}

func (f *fakeBranches) SetSessionBranch(_ context.Context, sessionID uuid.UUID, branchID *uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sets = append(f.sets, sessionBranchSet{Session: sessionID, Branch: branchID})
	return nil
}
