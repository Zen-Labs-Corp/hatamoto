package admin

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"sync"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/branch"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/i18n"
)

// Admin text of the branch guard: the refusal that live-only screens and routes give on a branch.
var (
	msgBranchLiveOnlyTitle = i18n.AM("admin.branch.live_only_title", "Switch to Live")
	msgBranchLiveOnly      = i18n.AM("admin.branch.live_only", "Switch to Live to change this.")
	msgBranchLostTitle     = i18n.AM("admin.branch.lost_title", "Branch unavailable")
	msgBranchLost          = i18n.AM("admin.branch.lost", "Your branch is no longer available; you are back on Live. Nothing was saved.")
	msgBranchLookup        = i18n.AM("admin.branch.lookup_failed", "The branch could not be checked right now. Nothing was saved. Try again.")
)

// ErrBranchUnsupported means the change cannot be saved on a branch; the admin shows the live-only notice.
var ErrBranchUnsupported = errors.New("switch to Live to change this")

// BranchService is the branch store as the admin uses it (the server supplies it); nil turns branches off.
type BranchService interface {
	// Get returns the branch id, or branch.ErrNotFound.
	Get(ctx context.Context, id uuid.UUID) (*branch.Branch, error)
	// List returns the open branches, and with includeClosed the merged and discarded ones.
	List(ctx context.Context, includeClosed bool) ([]branch.Branch, error)
	// Create opens a branch named name for owner.
	Create(ctx context.Context, name string, owner uuid.UUID, ownerEmail string) (*branch.Branch, error)
	// Items lists the branch's saved items.
	Items(ctx context.Context, id uuid.UUID) ([]changeset.BranchItem, error)
	// Item returns the branch's item of kind for key, or nil, nil when it has none.
	Item(ctx context.Context, id uuid.UUID, kind changeset.Kind, key string) (*changeset.BranchItem, error)
	// Marks maps the key of each item of kind to "changed", "new" or "deleted".
	Marks(ctx context.Context, id uuid.UUID, kind changeset.Kind) (map[string]string, error)
	// Save stores one item on an open branch.
	Save(ctx context.Context, id uuid.UUID, s changeset.BranchSave) (changeset.BranchItem, error)
	// Drop removes the branch's item of kind for key; no item is not an error.
	Drop(ctx context.Context, id uuid.UUID, kind changeset.Kind, key, token string) error
	// Conflicts lists the items of an open branch that conflict with live now; nil for a branch that is not open.
	Conflicts(ctx context.Context, id uuid.UUID) ([]changeset.BranchConflict, error)
	// ItemConflict checks a single item of an open branch for conflicts; nil when none or inactive.
	ItemConflict(ctx context.Context, id uuid.UUID, itemID int64) (*changeset.BranchConflict, error)
	// Rebase re-bases one item on live as it is now (Keep branch) and keeps its payload.
	Rebase(ctx context.Context, id uuid.UUID, kind changeset.Kind, key, token, seenLive string, by uuid.UUID) (changeset.BranchItem, error)
	// LiveSetting is the live value of a settings key (JSON null when absent).
	LiveSetting(ctx context.Context, kind changeset.Kind, target string) (jsontext.Value, error)
	// Merge merges an open branch into live in one step; check is the item permission check of the signed-in person.
	Merge(ctx context.Context, id uuid.UUID, by branch.Actor, check changeset.BranchItemCheck) (branch.MergeResult, error)
	// Undo reverts a merge within the undo window; changes made on live since the merge are kept.
	Undo(ctx context.Context, id uuid.UUID, by branch.Actor, check changeset.BranchItemCheck) (branch.UndoResult, error)
	// UndoPreview counts the changes made on live since the merge (kept) out of the merged changes (total).
	UndoPreview(ctx context.Context, id uuid.UUID) (kept, total int, err error)
	// Discard deletes the changes of an open or in-review branch and closes it.
	Discard(ctx context.Context, id uuid.UUID, by branch.Actor) error
	// SendForReview sends an open branch to review as one request.
	SendForReview(ctx context.Context, id uuid.UUID, by branch.Actor) (*branch.Branch, error)
	// Approve records the approval of the current stage and merges the branch after the last one.
	Approve(ctx context.Context, id uuid.UUID, by branch.Actor, comment string, check changeset.BranchItemCheck) (branch.ApproveResult, error)
	// SendBack ends the review and makes the branch open again, with comment as the note.
	SendBack(ctx context.Context, id uuid.UUID, by branch.Actor, comment string) error
	// Withdraw ends the review at the request of the requester and makes the branch open again.
	Withdraw(ctx context.Context, id uuid.UUID, by branch.Actor) error
	// ReviewPlan is the review chain a merge by the signed-in person needs now; empty when it merges directly.
	ReviewPlan(ctx context.Context, id uuid.UUID) ([]changeset.StageSpec, error)
	// ReviewGated is how many entity items of the branch that plan covers; 0 when none need review.
	ReviewGated(ctx context.Context, id uuid.UUID) (int, error)
	// ReviewState is the requester, stages and decisions of the branch's review.
	ReviewState(ctx context.Context, id uuid.UUID) (changeset.BranchReviewRow, error)
	// SetSessionBranch sets the branch of an admin session; nil means the live site.
	SetSessionBranch(ctx context.Context, sessionID uuid.UUID, branchID *uuid.UUID) error
}

// branchReq is the branch of this admin request, the item tokens its reads saw and the token the form posted.
type branchReq struct {
	B *branch.Branch

	mu     sync.Mutex
	tokens map[string]string
	posted string
	// hasPosted is true when the form carried the token field at all, even for "no item yet".
	hasPosted bool
}

// branchFrom returns the branch the request works on, or nil for the live site.
func branchFrom(ctx context.Context) *branchReq {
	b, _ := ctx.Value(branchKey).(*branchReq)
	return b
}

// tokenKey is the map key of one object's item token.
func tokenKey(kind changeset.Kind, key string) string { return string(kind) + ":" + key }

// noteToken records the item token a read of (kind, key) saw, so the form can post it back.
func (b *branchReq) noteToken(kind changeset.Kind, key, tok string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.tokens == nil {
		b.tokens = map[string]string{}
	}
	b.tokens[tokenKey(kind, key)] = tok
}

// Token returns the item token the request's reads saw for (kind, key), "" when there is none.
func (b *branchReq) Token(kind changeset.Kind, key string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.tokens[tokenKey(kind, key)]
}

// noItemToken is what the item field of a form carries when the object has no branch item yet, so that the
// save is checked against "no item" rather than against whatever the request reads.
const noItemToken = "-"

// setPosted stores the item token the posted form carried; noItemToken means "no item yet".
func (b *branchReq) setPosted(tok string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.hasPosted = true
	b.posted = tok
	if tok == noItemToken {
		b.posted = ""
	}
}

// Posted returns the item token the posted form carried, "" for no item or no field (see HasPosted).
func (b *branchReq) Posted() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.posted
}

// HasPosted reports whether the posted form carried the item token field. A save then uses Posted(), even when
// it is "", and never the token this request read.
func (b *branchReq) HasPosted() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.hasPosted
}

// branchLost returns the HTTP status a write must be refused with because the session's branch could not be
// confirmed (409 gone, closed or not usable; 503 lookup failed), 0 when there is no such branch.
func branchLost(ctx context.Context) int {
	st, _ := ctx.Value(branchLostKey).(int)
	return st
}

// contextWithBranch returns ctx with b as the branch of the request.
func contextWithBranch(ctx context.Context, b *branchReq) context.Context {
	return context.WithValue(ctx, branchKey, b)
}
