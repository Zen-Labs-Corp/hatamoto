package historyrestore

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/history"
)

// planner builds the plan of one kind and applies it.
type planner interface {
	plan(ctx context.Context, s *Service, t Target) (*Preview, error)
	apply(ctx context.Context, s *Service, p *Preview, req Request) (Result, error)
}

// Service previews and applies restores. The admin handler writes the audit row.
type Service struct {
	History  HistoryStore
	Engine   Engine
	DB       *database.DB
	Theme    ThemeInfo
	Entities EntityExists
	Schemas  SchemaRestorer
	Media    MediaRestorer
}

// plannerFor returns the planner of a kind, nil when the kind has none.
func (s *Service) plannerFor(k history.Kind) planner {
	switch k {
	case history.KindMenu:
		return menuPlanner{}
	case history.KindTerm:
		return termPlanner{}
	case history.KindRedirect:
		return redirectPlanner{}
	case history.KindSiteConfig:
		return sitePlanner{}
	case history.KindThemeSettings:
		return themePlanner{}
	case history.KindEntitySchema:
		return schemaPlanner{}
	case history.KindMediaMeta:
		return mediaPlanner{}
	}
	return nil
}

// liveInstant is an instant after every recorded state, so AsOf answers with the open row. The
// minute absorbs a clock that differs a little from the database's.
func liveInstant() time.Time { return time.Now().Add(time.Minute) }

// states reads the live and the recorded state of the target object. blocked is set when the
// object is gone live. A recorded state that never existed is ErrNotRestorable.
func (s *Service) states(ctx context.Context, t Target) (target, live *history.Version, blocked Blocked, err error) {
	live, err = s.History.AsOf(ctx, t.Kind, t.Object, liveInstant())
	if errors.Is(err, history.ErrNotFound) {
		return nil, nil, BlockedGone, nil
	}
	if err != nil {
		return nil, nil, "", fmt.Errorf("failed to read the live state: %w", err)
	}
	target, err = s.History.AsOf(ctx, t.Kind, t.Object, t.At)
	if errors.Is(err, history.ErrNotFound) {
		return nil, nil, "", ErrNotRestorable
	}
	if err != nil {
		return nil, nil, "", fmt.Errorf("failed to read the recorded state: %w", err)
	}
	return target, live, "", nil
}

// Preview plans a restore. A blocked plan is returned with a nil error. When nothing differs it
// returns the plan (for its NotRestored list) with ErrNothing.
func (s *Service) Preview(ctx context.Context, t Target, user uuid.UUID) (*Preview, error) {
	if !Restorable(t.Kind) {
		return nil, ErrNotRestorable
	}
	if t.Kind == history.KindMenuItem {
		menuID, err := s.menuOfItem(ctx, t)
		if err != nil {
			return nil, err
		}
		t.Kind, t.Object = history.KindMenu, menuID
	}
	pl := s.plannerFor(t.Kind)
	if pl == nil {
		return nil, ErrNotRestorable
	}
	if start, ok, err := s.History.Start(ctx, t.Kind); err != nil {
		return nil, fmt.Errorf("failed to read where the history starts: %w", err)
	} else if ok && t.At.Before(start) {
		return &Preview{Target: t, Blocked: BlockedTooOld}, nil
	}
	p, err := pl.plan(ctx, s, t)
	if err != nil {
		return nil, err
	}
	p.Target = t
	if p.Blocked != "" {
		return p, nil
	}
	if len(t.Keys) > 0 {
		p.Items = slices.DeleteFunc(p.Items, func(it Item) bool { return !slices.Contains(t.Keys, it.Key) })
		p.NotRestored = slices.DeleteFunc(p.NotRestored, func(k string) bool { return !slices.Contains(t.Keys, k) })
	}
	if len(p.Items) == 0 {
		return p, ErrNothing
	}
	if err := s.markConflicts(ctx, p, user); err != nil {
		return nil, err
	}
	p.Basis = basis(p.Items, p.newest)
	return p, nil
}

// menuOfItem reads the menu a menu_item row belonged to. A removal has no state at its own
// instant, so the state just before is used.
func (s *Service) menuOfItem(ctx context.Context, t Target) (string, error) {
	v, err := s.History.AsOf(ctx, history.KindMenuItem, t.Object, t.At)
	if errors.Is(err, history.ErrNotFound) {
		v, err = s.History.AsOf(ctx, history.KindMenuItem, t.Object, t.At.Add(-time.Microsecond))
	}
	if errors.Is(err, history.ErrNotFound) {
		return "", ErrNotRestorable
	}
	if err != nil {
		return "", fmt.Errorf("failed to read the menu item: %w", err)
	}
	var snap struct {
		MenuID string `json:"menu_id"`
	}
	if err := unmarshal(v.Snapshot, &snap); err != nil || snap.MenuID == "" {
		return "", ErrNotRestorable
	}
	return snap.MenuID, nil
}

// Apply restores what the user confirmed. Nothing is written when the plan is blocked, when the
// basis moved, or when an edit made since by someone else is not confirmed.
func (s *Service) Apply(ctx context.Context, req Request) (Result, error) {
	p, err := s.Preview(ctx, req.Target, req.User)
	if err != nil {
		if errors.Is(err, ErrNothing) {
			return Result{}, ErrStale // it changed to match since the page was drawn
		}
		return Result{}, err
	}
	if p.Blocked != "" {
		return Result{}, fmt.Errorf("%w: %s", ErrNotRestorable, p.Blocked)
	}
	if p.Basis != req.Basis {
		return Result{}, ErrStale
	}
	var forced []string
	for _, it := range p.Items {
		if it.Conflict == nil {
			continue
		}
		if !slices.Contains(req.Confirmed, it.Key) {
			return Result{}, ErrUnconfirmed
		}
		forced = append(forced, it.Key)
	}
	ctx = database.WithUser(ctx, req.User)
	res, err := s.plannerFor(p.Target.Kind).apply(ctx, s, p, req)
	if err != nil {
		return Result{}, err
	}
	res.Forced = forced
	return res, nil
}

// applyChangeset stages one item per plan item in a new edit changeset and publishes it whole. A
// conflict at publish discards the changeset and is ErrStale.
func (s *Service) applyChangeset(ctx context.Context, p *Preview, req Request) (Result, error) {
	cs, err := s.Engine.BeginEdit(ctx, changeset.EditOptions{Requester: req.User.String()})
	if err != nil {
		return Result{}, fmt.Errorf("failed to open the restore: %w", err)
	}
	for _, it := range p.Items {
		err := s.Engine.Stage(ctx, cs, changeset.Item{Kind: it.CS.Kind, Op: it.CS.Op, TargetID: it.CS.TargetID,
			BaseToken: it.Token, Payload: it.CS.Payload})
		if err != nil {
			s.discard(ctx, cs)
			return Result{}, fmt.Errorf("failed to stage %s: %w", it.Key, err)
		}
	}
	res, err := s.Engine.PublishWhole(ctx, cs, nil, "")
	switch {
	case invalidValue(res.Conflicts):
		s.discard(ctx, cs)
		return Result{}, ErrInvalidValue
	case errors.Is(err, changeset.ErrConflictsOpen) || (err == nil && len(res.Conflicts) > 0):
		s.discard(ctx, cs)
		return Result{}, ErrStale
	case err != nil:
		s.discard(ctx, cs)
		return Result{}, fmt.Errorf("failed to publish the restore: %w", err)
	}
	return Result{Changeset: cs, Items: len(p.Items)}, nil
}

// discard drops a changeset that will never publish; a failure only leaves it staged.
func (s *Service) discard(ctx context.Context, cs int64) {
	_ = s.Engine.Discard(ctx, cs)
}

// invalidValue reports whether a publish conflict is a theme value that fails validation, which
// retrying cannot fix.
func invalidValue(conflicts []changeset.ConflictItem) bool {
	for _, c := range conflicts {
		if c.Reason == changeset.ReasonInvalidValue {
			return true
		}
	}
	return false
}
