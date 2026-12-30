// Package changeset stages content writes of a plugin run and applies them
// all at once: one transaction, one savepoint per item, side effects only
// after the commit. Every content table carries an origin ("owner" or
// "plugin:<name>") so a changeset can be limited to what its plugin made.
package changeset

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Tx is the transaction the engine hands to writers.
type Tx = pgx.Tx

// TTL is how long a staged changeset waits for a decision before it expires.
const TTL = 72 * time.Hour

// NoExpiry is the expires_at of a human edit: it waits for its reviewers,
// however long. The column stays NOT NULL so every expiry check keeps working.
var NoExpiry = time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)

// ChangesetKind tells how a changeset came to be: a plugin or owner-tool run,
// or a human edit that waits for review.
type ChangesetKind string

// The changeset kinds. Every changeset created before edits existed is a run.
const (
	ChangesetRun  ChangesetKind = "run"
	ChangesetEdit ChangesetKind = "edit"
)

// StageSpec is one ordered review stage of an edit changeset, snapshotted
// when the edit is staged.
type StageSpec struct {
	Name  string `json:"name"`
	Group string `json:"group"`
}

// EditOptions opens an edit changeset. The caller resolves Stages (an empty
// list needs no review).
type EditOptions struct {
	Requester string
	Stages    []StageSpec
}

// Kind is the content kind of an item.
type Kind string

// The content kinds a changeset can carry.
const (
	KindEntity   Kind = "entity"
	KindTerm     Kind = "term"
	KindMenu     Kind = "menu"
	KindRedirect Kind = "redirect"
	KindMedia    Kind = "media"
	// KindSiteSettings is one key of the site settings row (a branch item only).
	KindSiteSettings Kind = "site_settings"
	// KindThemeSettings is one top-level key of the active theme's settings (a branch item only).
	KindThemeSettings Kind = "theme_settings"
)

// Item operations.
const (
	OpUpsert = "upsert"
	OpDelete = "delete"
)

// Changeset states.
const (
	StateStaged    = "staged"
	StatePublished = "published"
	StateDiscarded = "discarded"
	StateReverted  = "reverted"
	StateExpired   = "expired"
)

// Item results.
const (
	ResultApplied         = "applied"
	ResultSkippedConflict = "skipped_conflict"
	ResultSkippedOther    = "skipped_other"
	// ResultReverted marks an item a revert already restored, so a retry of a
	// partly conflicted revert leaves it alone.
	ResultReverted = "reverted"
)

// Errors of the engine.
var (
	ErrNotFound     = errors.New("changeset not found")
	ErrNotStaged    = errors.New("changeset is not staged")
	ErrNotPublished = errors.New("changeset is not published")
	ErrExpired      = errors.New("changeset expired")
	ErrUnknownKind  = errors.New("unknown changeset item kind")
	ErrInvalidItem  = errors.New("invalid changeset item")
	// ErrSuggestOwn marks a suggested edit aimed at an entry the plugin owns. It is an ErrInvalidItem.
	ErrSuggestOwn = fmt.Errorf("%w: a plugin's own entry is not a suggestion", ErrInvalidItem)
	// ErrInvalidEdit means an edit changeset was asked for without a requester or with an unnamed stage.
	ErrInvalidEdit = errors.New("invalid edit changeset")
	// ErrReviewStarted means an edit already has a stage decision, so it takes no more items: an
	// approval covers the items that were staged when it was given.
	ErrReviewStarted = errors.New("edit review has started")
	ErrNoWriter      = errors.New("no writer for this kind")
	ErrUnsupportedOp = errors.New("operation not supported for this kind")
	// ErrBranchStale means a branch save was made against an item that was saved again since the editor read it.
	ErrBranchStale = errors.New("branch item changed since it was read")
	// ErrBranchClosed means the branch was merged or discarded, so it takes no more saves.
	ErrBranchClosed = errors.New("branch is not open")
	// ErrLiveGone means the live object a branch item changes was deleted, so the item cannot be re-based on it.
	ErrLiveGone = errors.New("the live object was deleted")
	// ErrLiveMoved means the live object changed after the version the person compared the branch item with.
	ErrLiveMoved = errors.New("the live object changed since it was read")
	// ErrQuotaExceeded means the changeset holds as many items or bytes as it may.
	ErrQuotaExceeded = errors.New("changeset quota exceeded")

	// ErrRevertConflict is what a writer's Restore returns, before it writes
	// anything, for an object the revert must not touch (something was built on
	// it or it changed since the publish). Revert skips the item and reports it.
	ErrRevertConflict = errors.New("object changed since the changeset was published")
)

// Origin is the origin recorded on content a plugin's changeset creates. An
// empty plugin is the site owner.
func Origin(plugin string) string {
	if plugin == "" {
		return "owner"
	}
	return "plugin:" + plugin
}

// Item is one staged write. BaseToken is the token the plugin read the live
// object with ("version:updated_at" for entities, "updated_at" for the other
// kinds, RFC 3339); empty skips the conflict check. TargetID names the object
// to update or delete; an upsert without it creates, or updates the object
// the source key maps to. BlobKeys are the staged files the item publishes.
type Item struct {
	Kind      Kind
	Op        string
	SourceKey string
	TargetID  string
	BaseToken string
	Payload   jsontext.Value
	BlobKeys  []string
	Suggested bool
}

// StoredItem is an Item as saved, with its publish outcome.
type StoredItem struct {
	Item
	ID           int64
	Seq          int
	Before       jsontext.Value
	AfterToken   string // live token when the publish ended; empty when none was recorded
	BeforeToken  string // live token just before the publish applied the item; empty for a create
	Result       string
	ResultDetail string
}

// Outcome is what a KindWriter did with one item. Conflict skips the item
// (Detail says why). Before is the pre-image for Restore (nil for a create).
// Undo, when set, reverts effects outside the transaction (copied files) and
// runs if the transaction does not commit.
type Outcome struct {
	TargetID string
	Before   jsontext.Value
	Created  bool
	Deleted  bool
	Conflict bool
	Detail   string
	// PathMoved: an entity update changed the slug or the parent.
	PathMoved bool
	Undo      func(ctx context.Context)
}

// AppliedItem is a change that committed, for the writers' After hooks.
type AppliedItem struct {
	Kind     Kind
	TargetID string
	Created  bool
	Deleted  bool
	// Before is the pre-image of an update or delete (nil for a create).
	Before jsontext.Value
	// PathMoved: an entity update changed the slug or the parent.
	PathMoved bool
}

// KindWriter applies and restores items of one kind inside the engine's
// transaction. Implementations must not emit events, call observers or touch
// the file system beyond what Undo/After undo or finish; After runs once,
// after the commit, with the items of its kind.
type KindWriter interface {
	Apply(ctx context.Context, tx Tx, origin string, it Item, target string) (Outcome, error)
	// Restore puts back the pre-image of an applied item (nil Before: the item
	// created the object, so remove it). The returned func, if any, runs after
	// the commit.
	Restore(ctx context.Context, tx Tx, it StoredItem) (func(context.Context), error)
	After(ctx context.Context, applied []AppliedItem)
}

// ConflictItem is an item publish skipped.
type ConflictItem struct {
	Seq       int
	Kind      Kind
	SourceKey string
	TargetID  string
	Reason    string
}

// Result is the outcome of Publish or Revert.
type Result struct {
	Applied   int
	Skipped   int
	Conflicts []ConflictItem
	Items     []AppliedItem
}
