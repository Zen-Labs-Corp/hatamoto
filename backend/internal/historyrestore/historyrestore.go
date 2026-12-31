// Package historyrestore turns "kind, object, instant" from the History page into a plan (what a
// restore would change, who edited it since) and applies it. Menus, terms, redirects, site settings
// and theme settings go through the changeset engine like a branch merge; content type fields and
// media details are written directly in one stamped transaction (the documented exception to ADR 0023).
package historyrestore

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/jsonx"
)

// Target names the state to restore: the object as it was at At.
type Target struct {
	Kind   history.Kind
	Object string
	At     time.Time
	// Keys, when not empty, limits a settings restore to these item keys (the keys an import wrote).
	// Only settings plans have per-key items; every other kind ignores it in effect.
	Keys []string
}

// Blocked says why a preview cannot be applied.
type Blocked string

// The reasons a restore is blocked. The empty value means it can run.
const (
	BlockedGone          Blocked = "gone"           // the object no longer exists
	BlockedTooOld        Blocked = "too_old"        // the instant is before the retained history
	BlockedThemeInactive Blocked = "theme_inactive" // the theme is not the active one
	BlockedBuiltin       Blocked = "builtin"        // the content type is built in or owned by a plugin
	BlockedInvalid       Blocked = "invalid"        // the restored theme settings no longer validate
)

// Conflict is an edit made by someone else after the chosen instant.
type Conflict struct {
	Actor *uuid.UUID // the newest editor; nil when unknown
	At    time.Time  // when the newest edit happened
	Count int        // how many edits touched the item
}

// Item is one part of a restore the user can see and, when it was edited since, must confirm.
type Item struct {
	Key      string                // stable id, what the form posts in confirm
	Label    string                // what the page shows
	CS       *changeset.BranchItem // the staged item; nil for a direct restore
	Live     jsontext.Value        // the value now; nil when the diff reads it itself
	Restored jsontext.Value        // the value after the restore
	Token    string                // the live token the write is checked against
	Conflict *Conflict
}

// Preview is what a restore would do, before anything is written.
type Preview struct {
	Target      Target
	Items       []Item
	Removed     []entity.FieldChange // fields that would disappear from the form
	Changed     []entity.FieldChange // the other field differences of a content type
	LeftOut     []string             // parts that cannot be restored because what they point at is gone
	NotRestored []string             // parts that differ but a restore never writes
	Invalid     []string             // why theme settings no longer validate
	Blocked     Blocked
	Basis       string // echoed by the POST; changes when anything the plan read changes

	scope  conflictScope
	newest int64 // the newest history id the conflict scan saw
	direct directWrite
}

// Request is a confirmed restore.
type Request struct {
	Target    Target
	Basis     string
	Confirmed []string // keys of the conflicted items the user ticked
	User      uuid.UUID
}

// Result reports a restore that was written.
type Result struct {
	Changeset int64    // the edit changeset; 0 for a direct restore
	Items     int      // parts written
	Forced    []string // conflicted keys the user confirmed
}

// The refusals of Preview and Apply.
var (
	ErrNothing       = errors.New("the object already matches that state")
	ErrStale         = errors.New("the object changed since the restore was prepared")
	ErrUnconfirmed   = errors.New("an edit made since by someone else is not confirmed")
	ErrNotRestorable = errors.New("this state cannot be restored")
	ErrInvalidValue  = errors.New("a restored value does not pass the current rules")
)

// Restorable reports whether rows of kind k can offer "Restore this state". The active theme and
// the published state of entries have their own tools (N3).
func Restorable(k history.Kind) bool {
	switch k {
	case history.KindMenu, history.KindMenuItem, history.KindTerm, history.KindRedirect,
		history.KindSiteConfig, history.KindThemeSettings, history.KindEntitySchema, history.KindMediaMeta:
		return true
	}
	return false
}

// HistoryStore is the part of history.Store the service reads.
type HistoryStore interface {
	AsOf(ctx context.Context, k history.Kind, objectID string, at time.Time) (*history.Version, error)
	ChildrenAsOf(ctx context.Context, menuID string, at time.Time) ([]history.Version, error)
	Since(ctx context.Context, k history.Kind, objectID string, at time.Time, withChildren bool) ([]history.Edit, error)
	Start(ctx context.Context, k history.Kind) (time.Time, bool, error)
}

// Engine is the part of changeset.Engine the service uses.
type Engine interface {
	LiveToken(ctx context.Context, kind changeset.Kind, targetID string) (string, error)
	BeginEdit(ctx context.Context, o changeset.EditOptions) (int64, error)
	Stage(ctx context.Context, csID int64, it changeset.Item) error
	PublishWhole(ctx context.Context, csID int64, check changeset.BranchItemCheck, branchStatus string) (changeset.Result, error)
	Discard(ctx context.Context, csID int64) error
}

// unmarshal decodes a recorded snapshot.
func unmarshal(raw jsontext.Value, v any) error { return jsonx.Unmarshal(raw, v, jsonx.StoredLoose) }

// ThemeInfo is what the theme settings planner needs from the package manager.
type ThemeInfo interface {
	// Active is the name of the active theme, "" when there is none.
	Active(ctx context.Context) (string, error)
	// Validate checks a whole settings object against the theme's current schema and returns one
	// message per problem.
	Validate(ctx context.Context, theme string, settings jsontext.Value) ([]string, error)
}

// EntityExists tells whether an entry is still there.
type EntityExists interface {
	Exists(ctx context.Context, id uuid.UUID) (bool, error)
}
