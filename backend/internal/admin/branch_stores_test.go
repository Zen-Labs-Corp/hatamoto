package admin

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/redirect"
	"hatamoto.dev/core/internal/taxonomy"
)

// liveStores are fakes of the live term, menu, redirect and media stores; every write that reaches one is counted.
type liveStores struct {
	writes int
	term   *taxonomy.Term
	menu   *menu.Menu
	redir  *redirect.Redirect
	media  *media.Media
	forEnt []*taxonomy.Term
}

type liveTerms struct {
	TermStore
	l *liveStores
}

func (f liveTerms) GetTerm(_ context.Context, id uuid.UUID) (*taxonomy.Term, error) {
	if f.l.term != nil && f.l.term.ID == id {
		c := *f.l.term
		return &c, nil
	}
	return nil, taxonomy.ErrTermNotFound
}

func (f liveTerms) CreateTerm(context.Context, taxonomy.CreateTermInput) (*taxonomy.Term, error) {
	f.l.writes++
	return nil, nil
}

func (f liveTerms) UpdateTerm(context.Context, taxonomy.UpdateTermInput) (*taxonomy.Term, error) {
	f.l.writes++
	return nil, nil
}

func (f liveTerms) DeleteTerm(context.Context, uuid.UUID) error {
	f.l.writes++
	return nil
}

func (f liveTerms) MergeTerms(context.Context, uuid.UUID, uuid.UUID) error {
	f.l.writes++
	return nil
}

func (f liveTerms) ListTermsForEntity(context.Context, uuid.UUID) ([]*taxonomy.Term, error) {
	return f.l.forEnt, nil
}

func (f liveTerms) ReplaceEntityTerms(context.Context, uuid.UUID, []uuid.UUID) error {
	f.l.writes++
	return nil
}

type liveMenus struct {
	MenuStore
	l *liveStores
}

func (f liveMenus) GetMenuWithItems(_ context.Context, id uuid.UUID) (*menu.Menu, error) {
	if f.l.menu != nil && f.l.menu.ID == id {
		c := *f.l.menu
		return &c, nil
	}
	return nil, menu.ErrMenuNotFound
}

func (f liveMenus) CreateMenu(context.Context, *menu.CreateMenuInput) (*menu.Menu, error) {
	f.l.writes++
	return nil, nil
}

func (f liveMenus) ReplaceMenu(context.Context, uuid.UUID, *menu.UpdateMenuInput, []menu.ReplaceItem) (*menu.Menu, error) {
	f.l.writes++
	return nil, nil
}

func (f liveMenus) DeleteMenu(context.Context, uuid.UUID) error {
	f.l.writes++
	return nil
}

type liveRedirects struct {
	RedirectStore
	l *liveStores
}

func (f liveRedirects) GetRedirect(_ context.Context, id uuid.UUID) (*redirect.Redirect, error) {
	if f.l.redir != nil && f.l.redir.ID == id {
		c := *f.l.redir
		return &c, nil
	}
	return nil, redirect.ErrRedirectNotFound
}

func (f liveRedirects) CreateRedirect(context.Context, *redirect.CreateRedirectInput) (*redirect.Redirect, error) {
	f.l.writes++
	return nil, nil
}

func (f liveRedirects) UpdateRedirect(context.Context, uuid.UUID, *redirect.UpdateRedirectInput) (*redirect.Redirect, error) {
	f.l.writes++
	return nil, nil
}

func (f liveRedirects) DeleteRedirect(context.Context, uuid.UUID) error {
	f.l.writes++
	return nil
}

type liveMedia struct {
	MediaStore
	l *liveStores
}

func (f liveMedia) Get(_ context.Context, id uuid.UUID) (*media.Media, error) {
	if f.l.media != nil && f.l.media.ID == id {
		c := *f.l.media
		return &c, nil
	}
	return nil, media.ErrMediaNotFound
}

func (f liveMedia) Update(_ context.Context, _ uuid.UUID, _ *media.UpdateMediaInput) (*media.Media, error) {
	f.l.writes++
	return nil, nil
}

func (f liveMedia) Delete(context.Context, uuid.UUID) error {
	f.l.writes++
	return nil
}

// branchStoreRig wires the four decorators over fakes holding one live object each, and returns a context per request on the branch.
func branchStoreRig(t *testing.T) (*liveStores, *fakeBranches, branchTerms, branchMenus, branchRedirects, branchMedia, func() context.Context) {
	t.Helper()
	fake, b := newFakeBranches("QA branch")
	alt := "old alt"
	l := &liveStores{
		term:  &taxonomy.Term{ID: uuid.New(), Kind: "category", Slug: "news", Name: "News"},
		menu:  &menu.Menu{ID: uuid.New(), Name: "Main", Slug: "main"},
		redir: &redirect.Redirect{ID: uuid.New(), SourcePath: "/old", TargetURL: "/new", StatusCode: 301, IsActive: true},
		media: &media.Media{ID: uuid.New(), Filename: "a.png", AltText: &alt, Folder: ""},
	}
	ctx := func() context.Context { return contextWithBranch(context.Background(), &branchReq{B: b}) }
	return l, fake, branchTerms{liveTerms{l: l}, fake}, branchMenus{liveMenus{l: l}, fake}, branchRedirects{liveRedirects{l: l}, fake}, branchMedia{liveMedia{l: l}, fake}, ctx
}

func TestBranchTermMenuRedirectStage(t *testing.T) {
	l, fake, terms, menus, redirs, _, ctx := branchStoreRig(t)
	n := func() int { return len(fake.saves) }

	desc := "All the news"
	got, err := terms.UpdateTerm(ctx(), taxonomy.UpdateTermInput{ID: l.term.ID, Name: "Press", Description: &desc})
	if err != nil || got.Name != "Press" || n() != 1 || fake.saves[0].Item.Kind != changeset.KindTerm || fake.saves[0].Item.TargetID != l.term.ID.String() {
		t.Fatalf("term update: %+v, %v, saves %d", got, err, n())
	}
	if seen, err := terms.GetTerm(ctx(), l.term.ID); err != nil || seen.Name != "Press" || seen.Description != desc {
		t.Errorf("term read = %+v, %v; want the branch version", seen, err)
	}
	created, err := terms.CreateTerm(ctx(), taxonomy.CreateTermInput{Kind: "tag", Name: "Fresh"})
	if err != nil || n() != 2 || fake.saves[1].Item.SourceKey != newKeyPrefix+created.ID.String() {
		t.Fatalf("term create: %+v, %v", created, err)
	}
	if err := terms.DeleteTerm(ctx(), l.term.ID); err != nil || n() != 3 || fake.saves[2].Item.Op != changeset.OpDelete {
		t.Fatalf("term delete: %v, saves %d", err, n())
	}
	if _, err := terms.GetTerm(ctx(), l.term.ID); !errors.Is(err, taxonomy.ErrTermNotFound) {
		t.Errorf("deleted term read = %v, want not found", err)
	}
	if err := terms.MergeTerms(ctx(), l.term.ID, uuid.New()); !errors.Is(err, ErrBranchUnsupported) {
		t.Errorf("merge = %v", err)
	}

	items := []menu.ReplaceItem{{Label: "Home", LinkType: menu.LinkTypeNone, Parent: -1}, {Label: "Sub", LinkType: menu.LinkTypeNone, Parent: 0}}
	name := "Main nav"
	m, err := menus.ReplaceMenu(ctx(), l.menu.ID, &menu.UpdateMenuInput{Name: &name}, items)
	if err != nil || m.Name != name || n() != 4 || fake.saves[3].Item.Kind != changeset.KindMenu {
		t.Fatalf("menu replace: %+v, %v", m, err)
	}
	seen, err := menus.GetMenuWithItems(ctx(), l.menu.ID)
	if err != nil || len(seen.Items) != 1 || len(seen.Items[0].Children) != 1 || seen.Items[0].Children[0].Label != "Sub" {
		t.Fatalf("menu read = %+v, %v; want a two-level tree", seen, err)
	}
	loc := "header"
	if _, err := menus.ReplaceMenu(ctx(), l.menu.ID, &menu.UpdateMenuInput{Location: &loc}, items); !errors.Is(err, ErrBranchUnsupported) {
		t.Errorf("menu location change = %v", err)
	}

	target := "/newer"
	r, err := redirs.UpdateRedirect(ctx(), l.redir.ID, &redirect.UpdateRedirectInput{TargetURL: &target})
	if err != nil || r.TargetURL != target || n() != 5 || fake.saves[4].Item.Kind != changeset.KindRedirect {
		t.Fatalf("redirect update: %+v, %v", r, err)
	}
	off := false
	if _, err := redirs.UpdateRedirect(ctx(), l.redir.ID, &redirect.UpdateRedirectInput{IsActive: &off}); !errors.Is(err, ErrBranchUnsupported) {
		t.Errorf("redirect toggle = %v", err)
	}
	if _, err := redirs.CreateRedirect(ctx(), &redirect.CreateRedirectInput{SourcePath: "/a", TargetURL: "/b", StatusCode: 301}); err != nil || n() != 6 {
		t.Errorf("redirect create: %v, saves %d", err, n())
	}
	if err := redirs.DeleteRedirect(ctx(), l.redir.ID); err != nil || n() != 7 {
		t.Errorf("redirect delete: %v, saves %d", err, n())
	}
	if l.writes != 0 {
		t.Errorf("%d live writes ran on a branch", l.writes)
	}
}

func TestBranchMediaAltOnly(t *testing.T) {
	l, fake, _, _, _, media_, ctx := branchStoreRig(t)
	alt := "new alt"
	out, err := media_.Update(ctx(), l.media.ID, &media.UpdateMediaInput{AltText: &alt})
	if err != nil || out.AltText == nil || *out.AltText != alt || len(fake.saves) != 1 || fake.saves[0].Item.Kind != changeset.KindMedia {
		t.Fatalf("alt update: %+v, %v, saves %d", out, err, len(fake.saves))
	}
	if seen, err := media_.Get(ctx(), l.media.ID); err != nil || seen.AltText == nil || *seen.AltText != alt {
		t.Errorf("media read = %+v, %v; want the branch alt text", seen, err)
	}
	caption := "A caption"
	if _, err := media_.Update(ctx(), l.media.ID, &media.UpdateMediaInput{Caption: &caption}); !errors.Is(err, ErrBranchUnsupported) {
		t.Errorf("caption change = %v, want ErrBranchUnsupported", err)
	}
	if _, err := media_.Update(ctx(), l.media.ID, &media.UpdateMediaInput{AltText: &alt}); err != nil || len(fake.saves) != 1 {
		t.Errorf("an unchanged alt text staged again: %v, saves %d", err, len(fake.saves))
	}
	if err := media_.Delete(ctx(), l.media.ID); !errors.Is(err, ErrBranchUnsupported) {
		t.Errorf("delete = %v", err)
	}
	if l.writes != 0 {
		t.Errorf("%d live writes ran on a branch", l.writes)
	}
}

func TestBranchReplaceEntityTermsUnchangedNoop(t *testing.T) {
	l, fake, terms, _, _, _, ctx := branchStoreRig(t)
	keep := &taxonomy.Term{ID: uuid.New()}
	l.forEnt = []*taxonomy.Term{keep}
	e := uuid.New()
	if err := terms.ReplaceEntityTerms(ctx(), e, []uuid.UUID{keep.ID}); err != nil {
		t.Errorf("the live set: %v, want a no-op", err)
	}
	if err := terms.ReplaceEntityTerms(ctx(), e, []uuid.UUID{keep.ID, uuid.New()}); !errors.Is(err, ErrBranchUnsupported) {
		t.Errorf("a different set: %v, want ErrBranchUnsupported", err)
	}
	if l.writes != 0 || len(fake.saves) != 0 {
		t.Errorf("writes %d, saves %d; want none", l.writes, len(fake.saves))
	}
}

func TestBranchDecoratorsOffBranchDelegate(t *testing.T) {
	l, fake, terms, menus, redirs, media_, _ := branchStoreRig(t)
	ctx := context.Background()
	_, _ = terms.CreateTerm(ctx, taxonomy.CreateTermInput{Name: "x"})
	_, _ = terms.UpdateTerm(ctx, taxonomy.UpdateTermInput{ID: l.term.ID})
	_ = terms.DeleteTerm(ctx, l.term.ID)
	_ = terms.MergeTerms(ctx, uuid.New(), uuid.New())
	_ = terms.ReplaceEntityTerms(ctx, uuid.New(), nil)
	_, _ = menus.CreateMenu(ctx, &menu.CreateMenuInput{Name: "x"})
	_, _ = menus.ReplaceMenu(ctx, l.menu.ID, nil, nil)
	_ = menus.DeleteMenu(ctx, l.menu.ID)
	_, _ = redirs.CreateRedirect(ctx, &redirect.CreateRedirectInput{})
	_, _ = redirs.UpdateRedirect(ctx, l.redir.ID, &redirect.UpdateRedirectInput{})
	_ = redirs.DeleteRedirect(ctx, l.redir.ID)
	_, _ = media_.Update(ctx, l.media.ID, &media.UpdateMediaInput{})
	_ = media_.Delete(ctx, l.media.ID)
	if l.writes != 13 || len(fake.saves) != 0 {
		t.Errorf("live writes %d, saves %d; want 13 and 0", l.writes, len(fake.saves))
	}
	if got, err := terms.GetTerm(ctx, l.term.ID); err != nil || got.Name != "News" {
		t.Errorf("live read = %+v, %v", got, err)
	}
}

// Two first saves of the same term, both from forms rendered before either saved: the second form says "no item
// yet" (hm_branch_item=-), so it must be refused as stale rather than silently overwrite the first.
func TestBranchSecondFirstSaveIsStale(t *testing.T) {
	l, fake, terms, _, _, _, ctx := branchStoreRig(t)
	formCtx := func() context.Context {
		c := ctx()
		branchFrom(c).setPosted(noItemToken)
		return c
	}
	if _, err := terms.UpdateTerm(formCtx(), taxonomy.UpdateTermInput{ID: l.term.ID, Name: "Latest news"}); err != nil {
		t.Fatalf("first save: %v", err)
	}
	_, err := terms.UpdateTerm(formCtx(), taxonomy.UpdateTermInput{ID: l.term.ID, Name: "Updates"})
	var stale *changeset.BranchStaleError
	if !errors.As(err, &stale) {
		t.Fatalf("second first save = %v, want a stale error", err)
	}
	if len(fake.items[fake.items0()]) != 1 {
		t.Errorf("items = %d, want the first save kept", len(fake.items[fake.items0()]))
	}
}
