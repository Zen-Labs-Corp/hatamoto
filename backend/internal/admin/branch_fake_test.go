package admin

import (
	"context"
	"encoding/json/jsontext"
	"sync"
	"time"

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
	drops    []string
	sets     []sessionBranchSet
	// createErr, when set, is what Create returns.
	createErr error
	// getErr, when set, is what Get returns.
	getErr error
	// conflicts is what Conflicts returns per branch; conflictDelay makes it wait (honouring ctx) first.
	conflicts     map[uuid.UUID][]changeset.BranchConflict
	conflictDelay time.Duration
	// conflictCalls lists the branches Conflicts was asked about.
	conflictCalls []uuid.UUID
	rebases       []rebaseCall
	// liveSettings is the live value LiveSetting returns by "kind:target".
	liveSettings map[string]jsontext.Value
	// liveTokens is the live token Rebase compares the posted one with, by "kind:key"; no entry means no check.
	liveTokens map[string]string
}

// rebaseCall is one Rebase call of the fake.
type rebaseCall struct {
	Kind  changeset.Kind
	Key   string
	Token string
}

// newFakeBranches returns a fake with one open branch named name, and that branch.
func newFakeBranches(name string) (*fakeBranches, *branch.Branch) {
	b := &branch.Branch{ID: uuid.MustParse("00000000-0000-4000-8000-0000000000b1"), Name: name, Status: branch.StatusOpen, ChangesetID: 1}
	return &fakeBranches{branches: map[uuid.UUID]*branch.Branch{b.ID: b}, items: map[uuid.UUID][]changeset.BranchItem{}, conflicts: map[uuid.UUID][]changeset.BranchConflict{}}, b
}

func (f *fakeBranches) Get(_ context.Context, id uuid.UUID) (*branch.Branch, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.getErr != nil {
		return nil, f.getErr
	}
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

// Marks maps each item of kind to "changed", "new" or "deleted", like changeset.Engine.BranchMarks.
func (f *fakeBranches) Marks(_ context.Context, id uuid.UUID, kind changeset.Kind) (map[string]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]string{}
	for _, it := range f.items[id] {
		switch {
		case it.Kind != kind:
		case it.Op == changeset.OpDelete:
			out[it.Key()] = "deleted"
		case it.TargetID == "":
			out[it.Key()] = "new"
		default:
			out[it.Key()] = "changed"
		}
	}
	return out, nil
}

// Save keeps one item per object, like changeset.Engine.StageBranch: the token must be the item's revision ("" for
// no item), a save bumps the revision in place, and a delete of an object new on the branch drops the item.
func (f *fakeBranches) Save(_ context.Context, id uuid.UUID, s changeset.BranchSave) (changeset.BranchItem, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saves = append(f.saves, s)
	key := s.Item.TargetID
	if key == "" {
		key = s.Item.SourceKey
	}
	list := f.items[id]
	at := -1
	for i, it := range list {
		if it.Kind == s.Item.Kind && it.Key() == key {
			at = i
		}
	}
	have := ""
	if at >= 0 {
		have = list[at].Token()
	}
	if s.Token != have {
		stale := &changeset.BranchStaleError{}
		if at >= 0 {
			stale.SavedBy = list[at].SavedBy
		}
		return changeset.BranchItem{}, stale
	}
	by := s.By
	it := changeset.BranchItem{Kind: s.Item.Kind, Op: s.Item.Op, TargetID: s.Item.TargetID, SourceKey: s.Item.SourceKey, Payload: s.Item.Payload, Rev: 1, SavedBy: &by}
	switch {
	case at < 0:
		f.items[id] = append(list, it)
	case s.Item.Op == changeset.OpDelete && list[at].TargetID == "":
		f.items[id] = append(list[:at:at], list[at+1:]...)
		return changeset.BranchItem{Kind: it.Kind, Op: it.Op, SourceKey: key}, nil
	default:
		it.Rev = list[at].Rev + 1
		it.BaseToken = list[at].BaseToken
		list[at] = it
	}
	return it, nil
}

// Drop removes the item of kind for key, like changeset.Engine.DropBranchItem: no item is nil, a stale token errors.
func (f *fakeBranches) Drop(_ context.Context, id uuid.UUID, kind changeset.Kind, key, token string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.drops = append(f.drops, string(kind)+":"+key)
	list := f.items[id]
	for i, it := range list {
		if it.Kind != kind || it.Key() != key {
			continue
		}
		if token != it.Token() {
			return &changeset.BranchStaleError{SavedBy: it.SavedBy}
		}
		f.items[id] = append(list[:i:i], list[i+1:]...)
		return nil
	}
	return nil
}

// Conflicts returns the conflicts set for the branch, after conflictDelay, or the context error if that ends first.
func (f *fakeBranches) Conflicts(ctx context.Context, id uuid.UUID) ([]changeset.BranchConflict, error) {
	f.mu.Lock()
	delay, list := f.conflictDelay, f.conflicts[id]
	f.conflictCalls = append(f.conflictCalls, id)
	f.mu.Unlock()
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return list, nil
}

// Rebase re-bases the item like changeset.Engine.RebaseBranchItem: the token must be its revision, the revision goes
// up, the base token becomes "rebased" and the item's conflict goes away.
func (f *fakeBranches) Rebase(_ context.Context, id uuid.UUID, kind changeset.Kind, key, token, seenLive string, by uuid.UUID) (changeset.BranchItem, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rebases = append(f.rebases, rebaseCall{Kind: kind, Key: key, Token: token})
	list := f.items[id]
	for i, it := range list {
		if it.Kind != kind || it.Key() != key {
			continue
		}
		if token != it.Token() {
			return changeset.BranchItem{}, &changeset.BranchStaleError{SavedBy: it.SavedBy}
		}
		if now, ok := f.liveTokens[string(kind)+":"+key]; ok && now != seenLive {
			return changeset.BranchItem{}, changeset.ErrLiveMoved
		}
		list[i].Rev++
		list[i].BaseToken = "rebased"
		list[i].SavedBy = &by
		var left []changeset.BranchConflict
		for _, c := range f.conflicts[id] {
			if c.Kind != kind || c.Key != key {
				left = append(left, c)
			}
		}
		f.conflicts[id] = left
		return list[i], nil
	}
	return changeset.BranchItem{}, changeset.ErrNotFound
}

// LiveSetting returns the value set for kind and target, JSON null when none.
func (f *fakeBranches) LiveSetting(_ context.Context, kind changeset.Kind, target string) (jsontext.Value, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if v, ok := f.liveSettings[string(kind)+":"+target]; ok {
		return v, nil
	}
	return jsontext.Value("null"), nil
}

func (f *fakeBranches) SetSessionBranch(_ context.Context, sessionID uuid.UUID, branchID *uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sets = append(f.sets, sessionBranchSet{Session: sessionID, Branch: branchID})
	return nil
}

// items0 is the id of the fake's first branch.
func (f *fakeBranches) items0() uuid.UUID {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id := range f.branches {
		return id
	}
	return uuid.Nil
}
