// Package importundo undoes a WordPress import from its ledger: it deletes what the import created
// and puts back what it changed, asking about anything edited since.
package importundo

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/historyrestore"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/redirect"
	"hatamoto.dev/core/internal/taxonomy"
	"hatamoto.dev/core/internal/wpimport"
)

// Decision says what undo does with a ledger row.
type Decision string

// The decisions a plan makes for a row.
const (
	// Delete removes what the import created.
	Delete Decision = "delete"
	// Restore puts back what the import changed.
	Restore Decision = "restore"
	// Ask lists a row edited since the import; it is kept unless the user picks it.
	Ask Decision = "ask"
	// Blocked is a row undo cannot handle; Reason says why.
	Blocked Decision = "blocked"
	// Stays is a row undo leaves alone; Reason says why.
	Stays Decision = "stays"
)

// Row is one ledger row with what undo will do to it.
type Row struct {
	// Seq is the order the import wrote the row in.
	Seq int64
	// Kind is the ledger kind (entity, media, term, menu, redirect, site_setting, theme_settings, theme_active).
	Kind string
	// Target is the object id, setting key or theme name.
	Target string
	// Action is created, changed or reused.
	Action string
	// Label is what the page shows for the row.
	Label string
	// BeforeVersion is the entity version before the import wrote it.
	BeforeVersion *int
	// AfterVersion is the entity version the import left.
	AfterVersion *int
	// Before is extra state to restore (the previous theme of a theme_active row).
	Before jsontext.Value
	// BeforeAt is the history instant to restore.
	BeforeAt time.Time
	// AfterAt is when the import last wrote the row.
	AfterAt time.Time
	// holders are the ids of the entities and menus this run created that use the row (media).
	holders []string
	// Do is what undo does with the row.
	Do Decision
	// Edited is true when the row was edited since the import.
	Edited bool
	// Reason explains a Blocked or Stays decision, or why an Ask row asks.
	Reason string
}

// TakenLocation is the menu location the import took from this menu row; empty for any other row.
func (r Row) TakenLocation() string {
	if r.Kind != string(wpimport.LedgerMenu) {
		return ""
	}
	var b struct {
		Location string `json:"location"`
	}
	_ = jsonx.Unmarshal(r.Before, &b, jsonx.StoredLoose)
	return b.Location
}

// Key is the form key of a row: "kind:target".
func (r Row) Key() string { return r.Kind + ":" + r.Target }

// Plan is the preview of an undo.
type Plan struct {
	// Run is the import run.
	Run uuid.UUID
	// State is the run's undo state when the plan was made.
	State string
	// Rows are the rows still to undo, oldest write first.
	Rows []Row
	// Counts counts rows per kind and decision.
	Counts map[string]map[Decision]int
	// NotUndone lists what an import changes that undo never touches.
	NotUndone []string
}

// The refusals of Preview and Apply.
var (
	// ErrNoLedger means the run ran before undo was available (or is not a WordPress run).
	ErrNoLedger = errors.New("this import ran before undo was available")
	// ErrBroken means the ledger could not record everything the import changed.
	ErrBroken = errors.New("this import could not record everything it changed")
	// ErrUndone means the run was already undone.
	ErrUndone = errors.New("this import was already undone")
	// ErrBusy means an undo of the run is running.
	ErrBusy = errors.New("an undo of this import is running")
	// ErrRunning means the import itself is still running.
	ErrRunning = errors.New("the import is still running")
)

// Entities is the entity service as undo uses it.
type Entities interface {
	// GetEntity reads an entity.
	GetEntity(ctx context.Context, id uuid.UUID) (*entity.Entity, error)
	// DeleteEntity deletes an entity (to the trash where the trash exists).
	DeleteEntity(ctx context.Context, id uuid.UUID) error
	// RestoreVersionIf restores a version as a new one when the live version is expected.
	RestoreVersionIf(ctx context.Context, id uuid.UUID, user *uuid.UUID, version int, expected *int, opts ...entity.RestoreOption) (*entity.Entity, error)
	// GetVersion reads one stored version.
	GetVersion(ctx context.Context, id uuid.UUID, version int) (*entity.EntityVersion, error)
}

// Media is the media service as undo uses it.
type Media interface {
	// Get reads a media row.
	Get(ctx context.Context, id uuid.UUID) (*media.Media, error)
	// Delete deletes a media row (to the trash where the trash exists).
	Delete(ctx context.Context, id uuid.UUID) error
	// Usage lists what references a media row.
	Usage(ctx context.Context, m *media.Media) ([]media.Usage, error)
}

// Terms is the taxonomy service as undo uses it.
type Terms interface {
	// GetTerm reads a term.
	GetTerm(ctx context.Context, id uuid.UUID) (*taxonomy.Term, error)
	// DeleteTerm deletes a term.
	DeleteTerm(ctx context.Context, id uuid.UUID) error
}

// Menus is the menu service as undo uses it.
type Menus interface {
	// GetMenuByLocation reads the menu that holds a location.
	GetMenuByLocation(ctx context.Context, location string) (*menu.Menu, error)
	// UpdateMenu gives a menu its location back.
	UpdateMenu(ctx context.Context, id uuid.UUID, input *menu.UpdateMenuInput) (*menu.Menu, error)
	// GetMenu reads a menu.
	GetMenu(ctx context.Context, id uuid.UUID) (*menu.Menu, error)
	// DeleteMenu deletes a menu.
	DeleteMenu(ctx context.Context, id uuid.UUID) error
}

// Redirects is the redirect service as undo uses it.
type Redirects interface {
	// GetRedirect reads a redirect.
	GetRedirect(ctx context.Context, id uuid.UUID) (*redirect.Redirect, error)
	// DeleteRedirect deletes a redirect.
	DeleteRedirect(ctx context.Context, id uuid.UUID) error
}

// History is the history store as undo uses it.
type History interface {
	// Since lists the edits of an object after an instant.
	Since(ctx context.Context, k history.Kind, object string, at time.Time, withChildren bool) ([]history.Edit, error)
	// AsOf reads an object's state at an instant.
	AsOf(ctx context.Context, k history.Kind, object string, at time.Time) (*history.Version, error)
}

// Restorer is the history restore service as undo uses it.
type Restorer interface {
	// Preview plans a restore.
	Preview(ctx context.Context, t historyrestore.Target, user uuid.UUID) (*historyrestore.Preview, error)
	// Apply writes a confirmed restore.
	Apply(ctx context.Context, r historyrestore.Request) (historyrestore.Result, error)
}

// Themes is the theme manager as undo uses it.
type Themes interface {
	// Active names the active theme.
	Active(ctx context.Context) (string, error)
	// Activate switches the site to a theme.
	Activate(ctx context.Context, name string) error
	// Installed tells whether a theme is installed.
	Installed(ctx context.Context, name string) bool
}

// Service previews and applies undos.
type Service struct {
	// Pool is the database holding the runs and the ledger.
	Pool *pgxpool.Pool
	// Store replaces the database access (tests); nil uses Pool.
	Store Store
	// Entities, Media, Terms, Menus and Redirects delete and restore what the import wrote.
	Entities  Entities
	Media     Media
	Terms     Terms
	Menus     Menus
	Redirects Redirects
	// History tells which rows were edited since the import.
	History History
	// Restore puts back terms, menus, redirects, site settings and theme settings.
	Restore Restorer
	// Themes re-activates the theme that was active before Pick your look.
	Themes Themes
}
