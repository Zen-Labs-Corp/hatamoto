package importundo

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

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

// claimTTL is how long an undo claim holds before another undo may take it over.
const claimTTL = 15 * time.Minute

// lookWindow is how long after the ledger row of a design step its own settings save may land;
// a theme settings edit inside it is the import's, not the owner's.
const lookWindow = 2 * time.Minute

// runInfo is the part of an import run undo reads.
type runInfo struct {
	id      uuid.UUID
	source  string
	ref     string
	status  string
	state   string
	claimed *time.Time
	report  jsontext.Value
}

// gate refuses a run undo cannot work on. An applying undo has already claimed the run.
func (r *runInfo) gate(applying bool) error {
	if r.source != wpimport.SourceName {
		return ErrNoLedger
	}
	switch r.state {
	case "none":
		return ErrNoLedger
	case "broken":
		return ErrBroken
	case "undone":
		return ErrUndone
	case "undoing":
		if !applying && r.claimed != nil && time.Since(*r.claimed) < claimTTL {
			return ErrBusy
		}
	}
	if r.status == wpimport.RunRunning {
		return ErrRunning
	}
	return nil
}

// Preview plans an undo of run for user without writing anything. canTheme says whether the
// user may switch themes; without it the design rows are blocked.
func (s *Service) Preview(ctx context.Context, run, user uuid.UUID, canTheme bool) (*Plan, error) {
	info, err := s.store().Run(ctx, run)
	if err != nil {
		return nil, err
	}
	if err := info.gate(false); err != nil {
		return nil, err
	}
	return s.plan(ctx, info, user, canTheme)
}

// plan classifies every ledger row of an already gated run.
func (s *Service) plan(ctx context.Context, info *runInfo, user uuid.UUID, canTheme bool) (*Plan, error) {
	rows, err := s.store().Rows(ctx, info.id)
	if err != nil {
		return nil, err
	}
	c := &classifier{s: s, user: user, canTheme: canTheme, madeEntities: map[string]bool{}, going: map[string]bool{}, looks: map[string]bool{}, runMenus: map[string]bool{}}
	for _, r := range rows {
		if r.Action == wpimport.ActionCreated && (r.Kind == string(wpimport.LedgerEntity) || r.Kind == string(wpimport.LedgerMenu)) {
			c.madeEntities[r.Target] = true
		}
		if r.Kind == string(wpimport.LedgerMenu) {
			c.runMenus[r.Target] = true
		}
		if r.Kind == string(wpimport.LedgerThemeActive) {
			var b struct {
				Theme string `json:"theme"`
			}
			_ = jsonx.Unmarshal(r.Before, &b, jsonx.StoredLoose)
			// Looks applied more than once: the first one saw the original theme.
			if !c.hasActiveRow {
				c.prevTheme, c.hasActiveRow = b.Theme, true
			}
			c.looks[r.Target] = true
		}
	}
	for _, r := range rows {
		if r.Kind == string(wpimport.LedgerThemeActive) && r.Target != c.prevTheme {
			c.acting = r.Key() // the one row that switches back; the others stay
			break
		}
	}
	p := &Plan{Run: info.id, State: info.state, Counts: map[string]map[Decision]int{}}
	// Media go last: whether one may go depends on what happens to the pages that use it.
	for _, media := range []bool{false, true} {
		for i := range rows {
			if (rows[i].Kind == string(wpimport.LedgerMedia)) != media {
				continue
			}
			if err := c.classify(ctx, &rows[i]); err != nil {
				return nil, err
			}
			if !media && rows[i].Do == Delete {
				c.going[rows[i].Target] = true
			}
		}
	}
	for _, r := range rows {
		p.Rows = append(p.Rows, r)
		if p.Counts[r.Kind] == nil {
			p.Counts[r.Kind] = map[Decision]int{}
		}
		p.Counts[r.Kind][r.Do]++
	}
	p.NotUndone = notUndone(info.report, rows)
	return p, nil
}

// notUndone lists what an import changes that undo never touches.
func notUndone(report jsontext.Value, rows []Row) []string {
	var out []string
	var res wpimport.Result
	if jsonx.Unmarshal(report, &res, jsonx.StoredLoose) == nil {
		if res.Comments != nil {
			out = append(out, "Comments")
		}
		if res.Forms != nil {
			out = append(out, "Forms")
		}
		if res.ACF != nil {
			out = append(out, "Content type fields")
		}
		if res.Authors > 0 {
			out = append(out, "People and authors")
		}
	}
	for _, r := range rows {
		if r.Kind == string(wpimport.LedgerMedia) && r.Action == wpimport.ActionChanged {
			out = append(out, "Alt text and caption changes")
			break
		}
	}
	return out
}

// classifier decides the rows of one plan.
type classifier struct {
	s            *Service
	user         uuid.UUID
	canTheme     bool
	madeEntities map[string]bool // ids of entities and menus this run created
	going        map[string]bool // ids of entities and menus the plan deletes by default
	prevTheme    string          // the theme active before the first Pick your look
	runMenus     map[string]bool // ids of the menus this run wrote
	looks        map[string]bool // themes Pick your look switched on
	acting       string          // key of the theme_active row that switches back
	hasActiveRow bool
	active       *string // the active theme, read once
}

// gone reports whether err says the object no longer exists.
func gone(err error) bool {
	return errors.Is(err, entity.ErrEntityNotFound) || errors.Is(err, media.ErrMediaNotFound) ||
		errors.Is(err, taxonomy.ErrTermNotFound) || errors.Is(err, menu.ErrMenuNotFound) ||
		errors.Is(err, redirect.ErrRedirectNotFound)
}

// decide turns an action and the edited flag into a decision.
func decide(r *Row) {
	switch {
	case r.Action == wpimport.ActionReused:
		r.Do, r.Reason = Stays, "it existed before the import"
	case r.Edited:
		r.Do, r.Reason = Ask, "edited since the import"
	case r.Action == wpimport.ActionCreated:
		r.Do = Delete
	default:
		r.Do = Restore
	}
}

// classify sets Do, Edited and Reason of one row.
func (c *classifier) classify(ctx context.Context, r *Row) error {
	switch wpimport.LedgerKind(r.Kind) {
	case wpimport.LedgerEntity:
		return c.entity(ctx, r)
	case wpimport.LedgerMedia:
		return c.media(ctx, r)
	case wpimport.LedgerTerm, wpimport.LedgerMenu, wpimport.LedgerRedirect:
		return c.object(ctx, r)
	case wpimport.LedgerSiteSetting:
		return c.siteSetting(ctx, r)
	case wpimport.LedgerThemeSettings, wpimport.LedgerThemeActive:
		return c.theme(ctx, r)
	}
	r.Do, r.Reason = Blocked, "unknown kind of change"
	return nil
}

// objectID parses the target of a row that holds an id; a bad id blocks the row.
func objectID(r *Row) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.Target)
	if err != nil {
		r.Do, r.Reason = Blocked, "its record is unreadable"
		return uuid.Nil, false
	}
	return id, true
}

// entity classifies an entity row by its live version.
func (c *classifier) entity(ctx context.Context, r *Row) error {
	id, ok := objectID(r)
	if !ok {
		return nil
	}
	ent, err := c.s.Entities.GetEntity(ctx, id)
	if gone(err) {
		r.Do, r.Reason = Stays, "already deleted"
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to read %s: %w", r.Label, err)
	}
	r.Edited = r.AfterVersion != nil && ent.Version != *r.AfterVersion
	decide(r)
	if r.Do != Restore {
		return nil
	}
	if r.BeforeVersion == nil {
		r.Do, r.Reason = Blocked, "its earlier version was not recorded"
		return nil
	}
	if _, err := c.s.Entities.GetVersion(ctx, id, *r.BeforeVersion); err != nil {
		if errors.Is(err, entity.ErrVersionNotFound) {
			r.Do, r.Reason = Blocked, "its earlier version is no longer kept"
			return nil
		}
		return fmt.Errorf("failed to read an earlier version of %s: %w", r.Label, err)
	}
	return nil
}

// media classifies a media row: reused and changed rows stay, created rows are deleted unless
// content that is not from this run uses them.
func (c *classifier) media(ctx context.Context, r *Row) error {
	if r.Action == wpimport.ActionChanged {
		r.Do, r.Reason = Stays, "alt text and caption changes are not undone"
		return nil
	}
	if r.Action == wpimport.ActionReused {
		decide(r)
		return nil
	}
	id, ok := objectID(r)
	if !ok {
		return nil
	}
	m, err := c.s.Media.Get(ctx, id)
	if gone(err) {
		r.Do, r.Reason = Stays, "already deleted"
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to read %s: %w", r.Label, err)
	}
	use, err := c.s.Media.Usage(ctx, m)
	if err != nil {
		r.Do, r.Reason = Blocked, "where it is used could not be checked"
		return nil
	}
	reason := "used by content this import did not create"
	for _, u := range use {
		id := u.ID.String()
		if !c.madeEntities[id] {
			r.Edited = true
		} else if !c.going[id] {
			r.Edited, reason = true, "used by a page or menu that stays"
		}
		if c.madeEntities[id] {
			r.holders = append(r.holders, id)
		}
	}
	decide(r)
	if r.Do == Ask {
		r.Reason = reason
	}
	return nil
}

// historyKind maps a ledger kind to the history kind that records its edits.
func historyKind(kind string) history.Kind {
	switch wpimport.LedgerKind(kind) {
	case wpimport.LedgerTerm:
		return history.KindTerm
	case wpimport.LedgerMenu:
		return history.KindMenu
	case wpimport.LedgerRedirect:
		return history.KindRedirect
	case wpimport.LedgerSiteSetting:
		return history.KindSiteConfig
	}
	return history.KindThemeSettings
}

// object classifies a term, menu or redirect row by the history edits after the import.
func (c *classifier) object(ctx context.Context, r *Row) error {
	id, ok := objectID(r)
	if !ok {
		return nil
	}
	if r.TakenLocation() != "" {
		return c.location(ctx, r, id)
	}
	var err error
	switch wpimport.LedgerKind(r.Kind) {
	case wpimport.LedgerTerm:
		_, err = c.s.Terms.GetTerm(ctx, id)
	case wpimport.LedgerMenu:
		_, err = c.s.Menus.GetMenu(ctx, id)
	default:
		_, err = c.s.Redirects.GetRedirect(ctx, id)
	}
	if gone(err) {
		r.Do, r.Reason = Stays, "already deleted"
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to read %s: %w", r.Label, err)
	}
	k := historyKind(r.Kind)
	edits, err := c.s.History.Since(ctx, k, r.Target, r.AfterAt, k == history.KindMenu)
	if err != nil {
		return fmt.Errorf("failed to read the edits of %s: %w", r.Label, err)
	}
	r.Edited = len(edits) > 0
	decide(r)
	return c.checkRestore(ctx, r, k, r.Target, nil)
}

// location classifies a menu the import took a location from: it gets the location back unless
// another menu of the owner holds it now.
func (c *classifier) location(ctx context.Context, r *Row, id uuid.UUID) error {
	if _, err := c.s.Menus.GetMenu(ctx, id); gone(err) {
		r.Do, r.Reason = Stays, "already deleted"
		return nil
	} else if err != nil {
		return fmt.Errorf("failed to read %s: %w", r.Label, err)
	}
	holder, err := c.s.Menus.GetMenuByLocation(ctx, r.TakenLocation())
	switch {
	case gone(err):
		r.Do = Restore
	case err != nil:
		return fmt.Errorf("failed to read the menu at %s: %w", r.TakenLocation(), err)
	case holder.ID == id:
		r.Do, r.Reason = Stays, "it already has the location"
	case c.runMenus[holder.ID.String()]:
		r.Do = Restore
	default:
		r.Edited = true
		decide(r)
		r.Reason = "the location went to another menu since"
	}
	return nil
}

// checkRestore blocks a row to restore when the history before the import is gone.
func (c *classifier) checkRestore(ctx context.Context, r *Row, k history.Kind, object string, keys []string) error {
	if r.Do != Restore {
		return nil
	}
	p, err := c.s.Restore.Preview(ctx, historyrestore.Target{Kind: k, Object: object, At: r.BeforeAt, Keys: keys}, c.user)
	switch {
	case errors.Is(err, historyrestore.ErrNothing):
		return nil
	case errors.Is(err, historyrestore.ErrNotRestorable):
		r.Do, r.Reason = Blocked, "it cannot be restored"
		return nil
	case err != nil:
		return fmt.Errorf("failed to plan the restore of %s: %w", r.Label, err)
	case p.Blocked == historyrestore.BlockedTooOld:
		r.Do, r.Reason = Blocked, "its earlier state is no longer kept"
	case p.Blocked == historyrestore.BlockedThemeInactive:
		r.Do, r.Reason = Blocked, "the theme was switched since"
	case p.Blocked != "":
		r.Do, r.Reason = Blocked, "it cannot be restored ("+string(p.Blocked)+")"
	}
	return nil
}

// siteSetting classifies a site setting by whether a later edit changed its key.
func (c *classifier) siteSetting(ctx context.Context, r *Row) error {
	edits, err := c.s.History.Since(ctx, history.KindSiteConfig, history.SiteObject, r.AfterAt, false)
	if err != nil {
		return fmt.Errorf("failed to read the edits of %s: %w", r.Label, err)
	}
	if len(edits) > 0 {
		var base jsontext.Value
		if v, err := c.s.History.AsOf(ctx, history.KindSiteConfig, history.SiteObject, r.AfterAt); err == nil {
			base = v.Snapshot
		} else if !errors.Is(err, history.ErrNotFound) {
			return fmt.Errorf("failed to read the setting %s: %w", r.Label, err)
		}
		r.Edited = keyChanged(edits, base, r.Target)
	}
	decide(r)
	return c.checkRestore(ctx, r, history.KindSiteConfig, history.SiteObject, []string{r.Target})
}

// keyChanged tells whether any edit changed key, starting from the snapshot base.
func keyChanged(edits []history.Edit, base jsontext.Value, key string) bool {
	prev := snapshotKey(base, key)
	for _, e := range edits {
		if e.Removed {
			return true
		}
		cur := snapshotKey(e.Snapshot, key)
		if !bytes.Equal(prev, cur) {
			return true
		}
		prev = cur
	}
	return false
}

// snapshotKey reads one key of a site settings snapshot; nil when absent.
func snapshotKey(snap jsontext.Value, key string) jsontext.Value {
	var m map[string]jsontext.Value
	if len(snap) == 0 || jsonx.Unmarshal(snap, &m, jsonx.StoredLoose) != nil {
		return nil
	}
	return m[key]
}

// activeTheme reads the active theme once.
func (c *classifier) activeTheme(ctx context.Context) (string, error) {
	if c.active == nil {
		a, err := c.s.Themes.Active(ctx)
		if err != nil {
			return "", fmt.Errorf("failed to read the active theme: %w", err)
		}
		c.active = &a
	}
	return *c.active, nil
}

// theme classifies the design rows written by Pick your look.
func (c *classifier) theme(ctx context.Context, r *Row) error {
	if !c.canTheme {
		r.Do, r.Reason = Blocked, "needs theme permission"
		return nil
	}
	active, err := c.activeTheme(ctx)
	if err != nil {
		return err
	}
	if r.Kind == string(wpimport.LedgerThemeActive) {
		switch {
		case c.prevTheme == r.Target:
			r.Do, r.Reason = Stays, "that theme was already active"
		case c.prevTheme == "":
			r.Do, r.Reason = Blocked, "the earlier theme was not recorded"
		case r.Key() != c.acting:
			r.Do, r.Reason = Stays, "an earlier look already brings the first theme back"
		case !c.s.Themes.Installed(ctx, c.prevTheme):
			r.Do, r.Reason = Blocked, "the earlier theme is no longer installed"
		default:
			r.Edited = !c.looks[active]
			decide(r)
		}
		return nil
	}
	switch {
	case c.hasActiveRow && c.prevTheme != r.Target:
		r.Do, r.Reason = Stays, "the earlier theme comes back and keeps its own settings"
	case active != r.Target:
		r.Do, r.Reason = Blocked, "the theme was switched since"
	default:
		edits, err := c.s.History.Since(ctx, history.KindThemeSettings, r.Target, r.AfterAt.Add(lookWindow), false)
		if err != nil {
			return fmt.Errorf("failed to read the edits of %s: %w", r.Label, err)
		}
		r.Edited = len(edits) > 0
		decide(r)
		return c.checkRestore(ctx, r, history.KindThemeSettings, r.Target, nil)
	}
	return nil
}
