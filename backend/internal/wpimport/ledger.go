package wpimport

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/media"
)

// LedgerKind names what a ledger row points at.
type LedgerKind string

// The kinds of thing an import run records in its undo ledger.
const (
	// LedgerEntity is a content entry.
	LedgerEntity LedgerKind = "entity"
	// LedgerMedia is a media library file.
	LedgerMedia LedgerKind = "media"
	// LedgerTerm is a taxonomy term.
	LedgerTerm LedgerKind = "term"
	// LedgerMenu is a navigation menu.
	LedgerMenu LedgerKind = "menu"
	// LedgerRedirect is a redirect or a redirect rule.
	LedgerRedirect LedgerKind = "redirect"
	// LedgerSiteSetting is one site setting key.
	LedgerSiteSetting LedgerKind = "site_setting"
	// LedgerThemeSettings is the saved settings of a theme (Pick your look).
	LedgerThemeSettings LedgerKind = "theme_settings"
	// LedgerThemeActive is the theme that was active before Pick your look.
	LedgerThemeActive LedgerKind = "theme_active"
)

// The actions a ledger row can record.
const (
	// ActionCreated marks a row the run created.
	ActionCreated = "created"
	// ActionChanged marks a row that existed and that the run updated.
	ActionChanged = "changed"
	// ActionReused marks a row the run found and used without writing it.
	ActionReused = "reused"
)

// LedgerEntry is one thing a run created or changed.
type LedgerEntry struct {
	// Kind and Target identify the row: a uuid as text, a setting key or a theme name.
	Kind   LedgerKind
	Target string
	// Action is ActionCreated, ActionChanged or ActionReused.
	Action string
	// Label is the name shown on the undo preview.
	Label string
	// BeforeVersion and AfterVersion are the entity versions around the write.
	BeforeVersion *int
	AfterVersion  *int
	// Before is extra state to restore (theme_active keeps {"theme": "<previous>"}).
	Before jsontext.Value
	// BeforeAt is the history instant to restore; zero means the run's undo_since.
	BeforeAt time.Time
}

// Ledger records e for run. The first action, before state and before time win;
// the after version and time move to the latest write, so a row one run writes
// twice is not a conflict with itself. A run whose undo state is not ready
// records nothing.
func (s *Store) Ledger(ctx context.Context, run uuid.UUID, e LedgerEntry) error {
	before := e.Before
	if len(before) == 0 {
		before = jsontext.Value(`{}`)
	}
	var beforeAt *time.Time
	if !e.BeforeAt.IsZero() {
		t := e.BeforeAt.UTC()
		beforeAt = &t
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO hatamoto_import_ledger
		(run_id, kind, target, action, label, before_version, after_version, before, before_at)
		SELECT id, $2, $3, $4, $5, $6, $7, $8, COALESCE($9, undo_since, now())
		FROM hatamoto_import_runs WHERE id = $1 AND undo_state = 'ready'
		ON CONFLICT (run_id, kind, target) DO UPDATE SET
			after_version = EXCLUDED.after_version, after_at = now(), label = EXCLUDED.label`,
		run, string(e.Kind), e.Target, e.Action, e.Label, e.BeforeVersion, e.AfterVersion, []byte(before), beforeAt)
	return err
}

// BreakLedger marks the run so it never offers Undo: a ledger write failed, so
// the ledger may miss something and a partial undo must not happen.
func (s *Store) BreakLedger(ctx context.Context, run uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `UPDATE hatamoto_import_runs SET undo_state = 'broken' WHERE id = $1 AND undo_state = 'ready'`, run)
	return err
}

// ledger records e and, when that fails, marks the run as not undoable and warns once.
func (r *Runner) ledger(ctx context.Context, e LedgerEntry) {
	if r.st == nil || r.run == nil {
		return
	}
	if err := r.st.Ledger(ctx, r.run.ID, e); err != nil {
		r.breakLedger(ctx, err)
	}
}

// breakLedger marks the run as not undoable because err stopped the ledger from
// being complete, and warns about it once.
func (r *Runner) breakLedger(ctx context.Context, err error) {
	if r.st == nil || r.run == nil || !r.ledgerBroken.CompareAndSwap(false, true) {
		return
	}
	_ = r.st.BreakLedger(ctx, r.run.ID)
	r.warn(fmt.Sprintf("undo record: %v; this import cannot be undone", err))
}

// noteEntityVersions remembers the current version of the entities holding the
// given import keys, before a batch writes them: an update does not always add
// a version, so the version before the write cannot be derived afterwards. The
// first version seen for a key stays.
func (r *Runner) noteEntityVersions(ctx context.Context, keys []string) {
	if r.st == nil || r.run == nil || r.d.DB == nil || len(keys) == 0 {
		return
	}
	rows, err := r.d.DB.Pool().Query(ctx, `SELECT metadata->>'import_key', version FROM hatamoto_entities WHERE metadata->>'import_key' = ANY($1)`, keys)
	if err != nil {
		r.breakLedger(ctx, err)
		return
	}
	defer rows.Close()
	if r.preVersion == nil {
		r.preVersion = map[string]int{}
	}
	for rows.Next() {
		var key string
		var v int
		if err := rows.Scan(&key, &v); err != nil {
			r.breakLedger(ctx, err)
			return
		}
		if _, ok := r.preVersion[key]; !ok {
			r.preVersion[key] = v
		}
	}
	if err := rows.Err(); err != nil {
		r.breakLedger(ctx, err)
	}
}

// ledgerEntity records an entity write of this run. A created row is recorded
// as created; any other as changed, with the version noted before the batch
// (key is its import key). A changed row whose earlier version is unknown
// breaks the ledger rather than guessing.
func (r *Runner) ledgerEntity(ctx context.Context, ent *entity.Entity, key string, created bool) {
	e := LedgerEntry{Kind: LedgerEntity, Target: ent.ID.String(), Label: ent.Name, AfterVersion: &ent.Version, Action: ActionCreated}
	if !created {
		before, ok := r.preVersion[key]
		if !ok {
			r.breakLedger(ctx, fmt.Errorf("version of %q before the import is unknown", ent.Name))
			return
		}
		e.Action, e.BeforeVersion = ActionChanged, &before
	}
	r.ledger(ctx, e)
}

// ledgerRewrite records a later write of this run to an entity that the content
// step already handled (relations, link rewrites): the row is created when it
// did not exist before the run, changed otherwise.
func (r *Runner) ledgerRewrite(ctx context.Context, ent *entity.Entity, key string) {
	_, existed := r.preVersion[key]
	r.ledgerEntity(ctx, ent, key, !existed)
}

// ledgerMedia records a media row this run uploaded (created) or found and used
// without writing (reused). A reused row is never deleted by an undo. The
// first action for a row stays, so a file the run uploaded and then met again
// remains created.
func (r *Runner) ledgerMedia(ctx context.Context, m *media.Media, action, label string) {
	r.ledger(ctx, LedgerEntry{Kind: LedgerMedia, Target: m.ID.String(), Action: action, Label: label})
}

// The undo states of an import run (hatamoto_import_runs.undo_state). The column has
// no CHECK constraint, so the allowed set is enforced here.
const (
	// UndoNone is a run without a ledger: it predates undo or never had it.
	UndoNone = "none"
	// UndoReady is a run whose writes are ledgered and can be undone.
	UndoReady = "ready"
	// UndoBroken is a run whose ledger may be incomplete.
	UndoBroken = "broken"
	// UndoUndoing is a run an undo is working on.
	UndoUndoing = "undoing"
	// UndoPartial is a run an undo left half done.
	UndoPartial = "partial"
	// UndoUndone is a run that was undone.
	UndoUndone = "undone"
)

// NormalizeUndoState returns s when it is a known undo state and UndoNone for
// anything else, an empty value included.
func NormalizeUndoState(s string) string {
	switch s {
	case UndoReady, UndoBroken, UndoUndoing, UndoPartial, UndoUndone:
		return s
	}
	return UndoNone
}
