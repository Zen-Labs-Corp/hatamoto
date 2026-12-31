package importundo

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/historyrestore"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/wpimport"
)

// applyTimeout caps one undo; the request that started it may be gone by then.
const applyTimeout = 10 * time.Minute

// The outcomes a ledger row ends with.
const (
	outcomeUndone  = "undone"
	outcomeKept    = "kept"
	outcomeBlocked = "blocked"
	outcomeFailed  = "failed"
)

// Request is a confirmed undo.
type Request struct {
	// Run is the import run to undo.
	Run uuid.UUID
	// User is who undoes it.
	User uuid.UUID
	// Undo lists the keys ("kind:target") of the Ask rows the user chose to undo.
	Undo []string
	// CanTheme says whether the user may switch themes.
	CanTheme bool
}

// Result counts what an undo did.
type Result struct {
	// Deleted counts rows the import created that were deleted.
	Deleted int
	// Restored counts rows the import changed that were put back.
	Restored int
	// Kept counts edited rows the user chose to keep.
	Kept int
	// Blocked counts rows undo could not handle.
	Blocked int
	// Failed counts rows that errored; the run can be finished later.
	Failed int
	// State is the run's undo state afterwards: undone or partial.
	State string
}

// Apply undoes a run. A row that fails is recorded and the rest still run; the run then ends
// partial and offers Undo again.
func (s *Service) Apply(ctx context.Context, req Request) (Result, error) {
	st := s.store()
	prev, ok, err := st.Claim(ctx, req.Run)
	if err != nil {
		return Result{}, err
	}
	if !ok {
		info, err := st.Run(ctx, req.Run)
		if err != nil {
			return Result{}, err
		}
		if err := info.gate(false); err != nil {
			return Result{}, err
		}
		return Result{}, ErrBusy
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), applyTimeout)
	defer cancel()
	ctx = database.WithUser(ctx, req.User)

	info, err := st.Run(ctx, req.Run)
	if err == nil {
		err = info.gate(true)
	}
	var plan *Plan
	if err == nil {
		plan, err = s.plan(ctx, info, req.User, req.CanTheme)
	}
	if err != nil {
		if rerr := st.Release(ctx, req.Run, prev); rerr != nil {
			err = errors.Join(err, rerr)
		}
		return Result{}, err
	}
	return s.run(ctx, req, info, plan)
}

// worker holds the state of one undo.
type worker struct {
	s        *Service
	req      Request
	res      Result
	deleted  []uuid.UUID
	writeErr error
}

// run does the work of a claimed undo and ends it.
func (s *Service) run(ctx context.Context, req Request, info *runInfo, plan *Plan) (Result, error) {
	w := &worker{s: s, req: req}
	chosen := req.Undo
	var deletes, rest []Row
	going := map[string]bool{}
	for _, r := range plan.Rows {
		if effective(r, chosen) == Delete && r.Kind != string(wpimport.LedgerMedia) {
			going[r.Target] = true
		}
	}
	for _, r := range slices.Backward(plan.Rows) {
		if effective(r, chosen) == Delete && r.Kind == string(wpimport.LedgerEntity) {
			deletes = append(deletes, r)
		} else {
			rest = append(rest, r)
		}
	}
	for _, r := range s.childrenFirst(ctx, deletes) {
		w.row(ctx, r, Delete)
	}
	siteDone := false
	for _, r := range rest {
		eff := effective(r, chosen)
		if eff == Delete && r.Kind == string(wpimport.LedgerMedia) && slices.ContainsFunc(r.holders, func(h string) bool { return !going[h] }) {
			eff = Ask // a page that stays still shows it
		}
		if r.Kind == string(wpimport.LedgerSiteSetting) && eff == Restore {
			if !siteDone {
				siteDone = true
				w.siteSettings(ctx, rest, chosen)
			}
			continue
		}
		w.row(ctx, r, eff)
	}
	st := s.store()
	if err := st.DropMap(ctx, info.ref, w.deleted); err != nil {
		w.writeErr = errors.Join(w.writeErr, fmt.Errorf("failed to clean the import map: %w", err))
	}
	w.res.State = "undone"
	if w.res.Failed > 0 || w.writeErr != nil {
		w.res.State = "partial"
	}
	if err := st.Finish(ctx, req.Run, w.res.State, req.User); err != nil {
		w.writeErr = errors.Join(w.writeErr, fmt.Errorf("failed to finish the undo: %w", err))
	}
	return w.res, w.writeErr
}

// effective is what an undo does with a row once the user's choices are known: an Ask row the
// user picked acts on its action; an Ask row not picked is kept.
func effective(r Row, chosen []string) Decision {
	if r.Do != Ask {
		return r.Do
	}
	if !slices.Contains(chosen, r.Key()) {
		return Ask
	}
	if r.Action == wpimport.ActionCreated {
		return Delete
	}
	return Restore
}

// childrenFirst orders entity rows to delete so a page goes before the page it sits under.
func (s *Service) childrenFirst(ctx context.Context, rows []Row) []Row {
	parent := map[string]string{}
	for _, r := range rows {
		id, err := uuid.Parse(r.Target)
		if err != nil {
			continue
		}
		if e, err := s.Entities.GetEntity(ctx, id); err == nil && e.ParentID != nil {
			parent[r.Target] = e.ParentID.String()
		}
	}
	depth := func(target string) int {
		n := 0
		for p, ok := parent[target]; ok && n < len(rows); p, ok = parent[p] {
			n++
		}
		return n
	}
	slices.SortStableFunc(rows, func(a, b Row) int { return depth(b.Target) - depth(a.Target) })
	return rows
}

// record writes a row's outcome and counts it.
func (w *worker) record(ctx context.Context, r Row, eff Decision, outcome string) {
	if err := w.s.store().SetOutcome(ctx, w.req.Run, r.Kind, r.Target, outcome); err != nil {
		w.writeErr = errors.Join(w.writeErr, fmt.Errorf("failed to record the outcome of %s: %w", r.Label, err))
	}
	switch outcome {
	case outcomeUndone:
		if eff == Delete {
			w.res.Deleted++
			if id, err := uuid.Parse(r.Target); err == nil && r.Kind != string(wpimport.LedgerSiteSetting) {
				w.deleted = append(w.deleted, id)
			}
		} else {
			w.res.Restored++
		}
	case outcomeKept:
		w.res.Kept++
	case outcomeBlocked:
		w.res.Blocked++
	case outcomeFailed:
		w.res.Failed++
	}
}

// row undoes one row.
func (w *worker) row(ctx context.Context, r Row, eff Decision) {
	switch eff {
	case Ask:
		w.record(ctx, r, eff, outcomeKept)
	case Blocked:
		w.record(ctx, r, eff, outcomeBlocked)
	case Delete:
		if r.Action == wpimport.ActionReused {
			return
		}
		w.record(ctx, r, eff, w.delete(ctx, r))
	case Restore:
		w.record(ctx, r, eff, w.restore(ctx, r))
	}
}

// delete removes what the import created, through the service of its kind.
func (w *worker) delete(ctx context.Context, r Row) string {
	id, err := uuid.Parse(r.Target)
	if err != nil {
		return outcomeBlocked
	}
	switch wpimport.LedgerKind(r.Kind) {
	case wpimport.LedgerEntity:
		err = w.s.Entities.DeleteEntity(ctx, id)
	case wpimport.LedgerMedia:
		err = w.s.Media.Delete(ctx, id)
	case wpimport.LedgerTerm:
		err = w.s.Terms.DeleteTerm(ctx, id)
	case wpimport.LedgerMenu:
		err = w.s.Menus.DeleteMenu(ctx, id)
	case wpimport.LedgerRedirect:
		err = w.s.Redirects.DeleteRedirect(ctx, id)
	default:
		return outcomeBlocked
	}
	if err != nil && !gone(err) {
		return outcomeFailed
	}
	return outcomeUndone
}

// restore puts back what the import changed.
func (w *worker) restore(ctx context.Context, r Row) string {
	switch wpimport.LedgerKind(r.Kind) {
	case wpimport.LedgerEntity:
		return w.restoreEntity(ctx, r)
	case wpimport.LedgerTerm:
		return w.restoreHistory(ctx, history.KindTerm, r.Target, r.BeforeAt, nil)
	case wpimport.LedgerMenu:
		if loc := r.TakenLocation(); loc != "" {
			return w.giveLocationBack(ctx, r.Target, loc)
		}
		return w.restoreHistory(ctx, history.KindMenu, r.Target, r.BeforeAt, nil)
	case wpimport.LedgerRedirect:
		return w.restoreHistory(ctx, history.KindRedirect, r.Target, r.BeforeAt, nil)
	case wpimport.LedgerThemeSettings:
		return w.restoreHistory(ctx, history.KindThemeSettings, r.Target, r.BeforeAt, nil)
	case wpimport.LedgerThemeActive:
		return w.activatePrevious(ctx, r)
	}
	return outcomeBlocked
}

// giveLocationBack puts a menu back on the location the import took from it.
func (w *worker) giveLocationBack(ctx context.Context, target, loc string) string {
	id, err := uuid.Parse(target)
	if err != nil {
		return outcomeBlocked
	}
	_, err = w.s.Menus.UpdateMenu(ctx, id, &menu.UpdateMenuInput{Location: &loc, TakeLocation: true})
	switch {
	case gone(err):
		return outcomeUndone
	case err != nil:
		return outcomeFailed
	}
	return outcomeUndone
}

// restoreEntity restores the version before the import, only while the live version is still the
// one the plan read.
func (w *worker) restoreEntity(ctx context.Context, r Row) string {
	id, err := uuid.Parse(r.Target)
	if err != nil || r.BeforeVersion == nil {
		return outcomeBlocked
	}
	live, err := w.s.Entities.GetEntity(ctx, id)
	if gone(err) {
		return outcomeUndone
	}
	if err != nil {
		return outcomeFailed
	}
	version := live.Version
	_, err = w.s.Entities.RestoreVersionIf(ctx, id, &w.req.User, *r.BeforeVersion, &version)
	switch {
	case errors.Is(err, entity.ErrVersionNotFound):
		return outcomeBlocked
	case errors.Is(err, entity.ErrVersionConflict):
		return outcomeKept
	case err != nil:
		return outcomeFailed
	}
	return outcomeUndone
}

// restoreHistory restores one history-backed object as it was at at. The import already asked
// about every edited row, so every conflicted item counts as confirmed.
func (w *worker) restoreHistory(ctx context.Context, k history.Kind, object string, at time.Time, keys []string) string {
	t := historyrestore.Target{Kind: k, Object: object, At: at, Keys: keys}
	p, err := w.s.Restore.Preview(ctx, t, w.req.User)
	switch {
	case errors.Is(err, historyrestore.ErrNothing):
		return outcomeUndone
	case errors.Is(err, historyrestore.ErrNotRestorable):
		return outcomeBlocked
	case err != nil:
		return outcomeFailed
	case p.Blocked != "":
		return outcomeBlocked
	}
	var confirmed []string
	for _, it := range p.Items {
		if it.Conflict != nil {
			confirmed = append(confirmed, it.Key)
		}
	}
	_, err = w.s.Restore.Apply(ctx, historyrestore.Request{Target: p.Target, Basis: p.Basis, Confirmed: confirmed, User: w.req.User})
	switch {
	case errors.Is(err, historyrestore.ErrNothing):
		return outcomeUndone
	case err != nil:
		return outcomeFailed
	}
	return outcomeUndone
}

// siteSettings restores every site setting key the import wrote in one history restore, limited
// to those keys.
func (w *worker) siteSettings(ctx context.Context, rows []Row, chosen []string) {
	var group []Row
	var keys []string
	var at time.Time
	for _, r := range rows {
		if r.Kind == string(wpimport.LedgerSiteSetting) && effective(r, chosen) == Restore {
			group = append(group, r)
			keys = append(keys, r.Target)
			if at.IsZero() || r.BeforeAt.Before(at) {
				at = r.BeforeAt
			}
		}
	}
	outcome := w.restoreHistory(ctx, history.KindSiteConfig, history.SiteObject, at, keys)
	for _, r := range group {
		w.record(ctx, r, Restore, outcome)
	}
}

// activatePrevious switches back to the theme that was active before Pick your look. It never
// uninstalls anything.
func (w *worker) activatePrevious(ctx context.Context, r Row) string {
	var b struct {
		Theme string `json:"theme"`
	}
	if jsonx.Unmarshal(r.Before, &b, jsonx.StoredLoose) != nil || b.Theme == "" || !w.s.Themes.Installed(ctx, b.Theme) {
		return outcomeBlocked
	}
	if err := w.s.Themes.Activate(ctx, b.Theme); err != nil {
		return outcomeFailed
	}
	return outcomeUndone
}
