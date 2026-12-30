package admin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/redirect"
	"hatamoto.dev/core/internal/taxonomy"
)

// readBranchItem returns the branch's item of the object id of kind (nil when it has none) and notes its token for the
// forms of this request. An object that is gone from the live site is looked up by its source key.
func readBranchItem(ctx context.Context, br BranchService, b *branchReq, kind changeset.Kind, id uuid.UUID, liveExists bool) (*changeset.BranchItem, error) {
	key := id.String()
	if !liveExists {
		key = newKeyPrefix + key
	}
	it, err := br.Item(ctx, b.B.ID, kind, key)
	if err != nil {
		return nil, fmt.Errorf("failed to read the branch item: %w", err)
	}
	b.noteToken(kind, id.String(), itemToken(it))
	return it, nil
}

// saveBranchItem stages payload as the item of the object id of kind and returns the item as saved. The token is the one the
// form posted (even "no item"), or else the one this request read; tok overrides both when it is not nil.
func saveBranchItem(ctx context.Context, br BranchService, b *branchReq, kind changeset.Kind, id uuid.UUID, liveExists bool, op string, payload any, tok *string) (changeset.BranchItem, error) {
	raw, err := jsonx.Marshal(payload)
	if err != nil {
		return changeset.BranchItem{}, fmt.Errorf("failed to build the branch item: %w", err)
	}
	it := changeset.Item{Kind: kind, Op: op, Payload: raw}
	if liveExists {
		it.TargetID = id.String()
	} else {
		it.SourceKey = newKeyPrefix + id.String()
	}
	t := b.Token(kind, id.String())
	if b.HasPosted() {
		t = b.Posted()
	}
	if tok != nil {
		t = *tok
	}
	var by uuid.UUID
	if u := userFrom(ctx); u != nil {
		by, _ = uuid.Parse(u.ID)
	}
	return br.Save(ctx, b.B.ID, changeset.BranchSave{Item: it, Token: t, By: by})
}

// currentToken is the token of the item as read just now, so a save with it never counts as stale.
func currentToken(it *changeset.BranchItem) *string {
	t := itemToken(it)
	return &t
}

// payloadOf decodes the payload of it into v.
func payloadOf(it *changeset.BranchItem, v any) error {
	if err := jsonx.Unmarshal(it.Payload, v, jsonx.StoredLoose); err != nil {
		return fmt.Errorf("failed to read the branch item: %w", err)
	}
	return nil
}

// branchTerms is a TermStore that, on a branch, stages term writes in the branch changeset.
type branchTerms struct {
	TermStore
	br BranchService
}

// termView is the term id as the branch sees it, or nil when the branch deletes it or no term has that id.
func (s branchTerms) termView(ctx context.Context, b *branchReq, id uuid.UUID) (t *taxonomy.Term, live bool, it *changeset.BranchItem, err error) {
	lt, err := s.TermStore.GetTerm(ctx, id)
	if err != nil && !errors.Is(err, taxonomy.ErrTermNotFound) {
		return nil, false, nil, err
	}
	live = err == nil
	if it, err = readBranchItem(ctx, s.br, b, changeset.KindTerm, id, live); err != nil {
		return nil, live, nil, err
	}
	switch {
	case it == nil && live:
		return lt, true, nil, nil
	case it == nil || it.Op == changeset.OpDelete:
		return nil, live, it, taxonomy.ErrTermNotFound
	}
	var p changeset.TermPayload
	if err := payloadOf(it, &p); err != nil {
		return nil, live, it, err
	}
	var out taxonomy.Term
	if lt != nil {
		out = *lt
	}
	out.ID, out.Kind, out.Slug, out.Name, out.Description, out.ParentID = id, p.Kind, p.Slug, p.Name, p.Description, p.ParentID
	if len(p.SEO) > 0 && string(p.SEO) != "null" {
		var seo taxonomy.TermSEO
		if err := jsonx.Unmarshal(p.SEO, &seo, jsonx.StoredLoose); err == nil {
			out.SEO = &seo
		}
	} else {
		out.SEO = nil
	}
	out.UpdatedAt = it.SavedAt
	if lt == nil {
		out.CreatedAt = it.SavedAt
	}
	return &out, live, it, nil
}

// termPayload is the item payload that holds t as a whole.
func termPayload(t *taxonomy.Term) (changeset.TermPayload, error) {
	p := changeset.TermPayload{Kind: t.Kind, Slug: t.Slug, Name: t.Name, Description: t.Description, ParentID: t.ParentID}
	if !t.SEO.IsZero() {
		raw, err := jsonx.Marshal(t.SEO)
		if err != nil {
			return p, fmt.Errorf("failed to build the branch item: %w", err)
		}
		p.SEO = raw
	}
	return p, nil
}

// GetTerm returns the term with the branch's change applied.
func (s branchTerms) GetTerm(ctx context.Context, id uuid.UUID) (*taxonomy.Term, error) {
	b := branchFrom(ctx)
	if b == nil {
		return s.TermStore.GetTerm(ctx, id)
	}
	t, _, _, err := s.termView(ctx, b, id)
	return t, err
}

// CreateTerm stages a new term. Its admin id is the uuid of its source key.
func (s branchTerms) CreateTerm(ctx context.Context, in taxonomy.CreateTermInput) (*taxonomy.Term, error) {
	b := branchFrom(ctx)
	if b == nil {
		return s.TermStore.CreateTerm(ctx, in)
	}
	if strings.TrimSpace(in.Name) == "" {
		return nil, taxonomy.ErrInvalidName
	}
	now := time.Now().UTC()
	t := &taxonomy.Term{ID: uuid.New(), Kind: in.Kind, Slug: in.Slug, Name: strings.TrimSpace(in.Name), Description: in.Description, ParentID: in.ParentID, CreatedAt: now, UpdatedAt: now}
	p, err := termPayload(t)
	if err != nil {
		return nil, err
	}
	empty := ""
	if _, err := saveBranchItem(ctx, s.br, b, changeset.KindTerm, t.ID, false, changeset.OpUpsert, p, &empty); err != nil {
		return nil, err
	}
	return t, nil
}

// UpdateTerm stages the change as the branch item of the term.
func (s branchTerms) UpdateTerm(ctx context.Context, in taxonomy.UpdateTermInput) (*taxonomy.Term, error) {
	b := branchFrom(ctx)
	if b == nil {
		return s.TermStore.UpdateTerm(ctx, in)
	}
	cur, live, _, err := s.termView(ctx, b, in.ID)
	if err != nil {
		return nil, err
	}
	next := *cur
	if in.Name != "" {
		next.Name = in.Name
	}
	if in.Slug != "" {
		next.Slug = in.Slug
	}
	if in.Description != nil {
		next.Description = *in.Description
	}
	switch {
	case in.ClearParent:
		next.ParentID = nil
	case in.ParentID != nil:
		next.ParentID = in.ParentID
	}
	if in.SEO != nil {
		next.SEO = in.SEO
	}
	p, err := termPayload(&next)
	if err != nil {
		return nil, err
	}
	if _, err := saveBranchItem(ctx, s.br, b, changeset.KindTerm, in.ID, live, changeset.OpUpsert, p, nil); err != nil {
		return nil, err
	}
	return &next, nil
}

// DeleteTerm stages the delete; a term new on the branch is dropped from it.
func (s branchTerms) DeleteTerm(ctx context.Context, id uuid.UUID) error {
	b := branchFrom(ctx)
	if b == nil {
		return s.TermStore.DeleteTerm(ctx, id)
	}
	cur, live, it, err := s.termView(ctx, b, id)
	if err != nil {
		return err
	}
	p, err := termPayload(cur)
	if err != nil {
		return err
	}
	_, err = saveBranchItem(ctx, s.br, b, changeset.KindTerm, id, live, changeset.OpDelete, p, currentToken(it))
	return err
}

// MergeTerms is not available on a branch.
func (s branchTerms) MergeTerms(ctx context.Context, from, into uuid.UUID) error {
	if branchFrom(ctx) != nil {
		return ErrBranchUnsupported
	}
	return s.TermStore.MergeTerms(ctx, from, into)
}

// MoveTerm is not available on a branch.
func (s branchTerms) MoveTerm(ctx context.Context, id uuid.UUID, in taxonomy.MoveInput) (*taxonomy.MoveResult, error) {
	if branchFrom(ctx) != nil {
		return nil, ErrBranchUnsupported
	}
	return s.TermStore.MoveTerm(ctx, id, in)
}

// ReplaceEntityTerms does nothing on a branch when the set is the live one, and refuses a different set: term
// assignments are not saved on a branch.
func (s branchTerms) ReplaceEntityTerms(ctx context.Context, entityID uuid.UUID, termIDs []uuid.UUID) error {
	if branchFrom(ctx) == nil {
		return s.TermStore.ReplaceEntityTerms(ctx, entityID, termIDs)
	}
	have, err := s.TermStore.ListTermsForEntity(ctx, entityID)
	if err != nil {
		return err
	}
	var ids []string
	for _, t := range have {
		ids = append(ids, t.ID.String())
	}
	var want []string
	for _, id := range termIDs {
		want = append(want, id.String())
	}
	slices.Sort(ids)
	slices.Sort(want)
	if !slices.Equal(slices.Compact(ids), slices.Compact(want)) {
		return ErrBranchUnsupported
	}
	return nil
}

// branchMenus is a MenuStore that, on a branch, stages menu writes in the branch changeset. A menu is one item, whole.
type branchMenus struct {
	MenuStore
	br BranchService
}

// menuView is the menu id as the branch sees it.
func (s branchMenus) menuView(ctx context.Context, b *branchReq, id uuid.UUID) (m *menu.Menu, live bool, it *changeset.BranchItem, err error) {
	lm, err := s.MenuStore.GetMenuWithItems(ctx, id)
	if err != nil && !errors.Is(err, menu.ErrMenuNotFound) {
		return nil, false, nil, err
	}
	live = err == nil
	if it, err = readBranchItem(ctx, s.br, b, changeset.KindMenu, id, live); err != nil {
		return nil, live, nil, err
	}
	switch {
	case it == nil && live:
		return lm, true, nil, nil
	case it == nil || it.Op == changeset.OpDelete:
		return nil, live, it, menu.ErrMenuNotFound
	}
	var p changeset.MenuPayload
	if err := payloadOf(it, &p); err != nil {
		return nil, live, it, err
	}
	out := &menu.Menu{ID: id, Name: p.Name, Slug: p.Slug, CreatedAt: it.SavedAt, UpdatedAt: it.SavedAt}
	if lm != nil {
		out.Location, out.CreatedAt = lm.Location, lm.CreatedAt
	}
	out.Items = menuTree(id, p.Items, it.SavedAt)
	return out, live, it, nil
}

// menuTree builds the nested items of a menu from the flat, ordered list a save carries.
func menuTree(menuID uuid.UUID, items []menu.ReplaceItem, at time.Time) []*menu.MenuItem {
	nodes := make([]*menu.MenuItem, len(items))
	var roots []*menu.MenuItem
	for i, ri := range items {
		n := &menu.MenuItem{ID: uuid.New(), MenuID: menuID, Label: ri.Label, LinkType: ri.LinkType, EntityID: ri.EntityID, URL: ri.URL,
			SchemaSlug: ri.SchemaSlug, OpenInNewTab: ri.OpenInNewTab, CSSClasses: ri.CSSClasses, Attrs: ri.Attrs, CreatedAt: at, UpdatedAt: at}
		nodes[i] = n
		if ri.Parent >= 0 && ri.Parent < i {
			p := nodes[ri.Parent]
			n.ParentID, n.Position = &p.ID, len(p.Children)
			p.Children = append(p.Children, n)
		} else {
			n.Position = len(roots)
			roots = append(roots, n)
		}
	}
	return roots
}

// GetMenuWithItems returns the menu with the branch's change applied.
func (s branchMenus) GetMenuWithItems(ctx context.Context, id uuid.UUID) (*menu.Menu, error) {
	b := branchFrom(ctx)
	if b == nil {
		return s.MenuStore.GetMenuWithItems(ctx, id)
	}
	m, _, _, err := s.menuView(ctx, b, id)
	return m, err
}

// replaceItemsOf is the flat item list of a menu tree, parents before children.
func replaceItemsOf(items []*menu.MenuItem, parent int, out *[]menu.ReplaceItem) {
	for _, it := range items {
		*out = append(*out, menu.ReplaceItem{Label: it.Label, LinkType: it.LinkType, EntityID: it.EntityID, URL: it.URL, SchemaSlug: it.SchemaSlug,
			OpenInNewTab: it.OpenInNewTab, CSSClasses: it.CSSClasses, Attrs: it.Attrs, Parent: parent})
		replaceItemsOf(it.Children, len(*out)-1, out)
	}
}

// sameLocation reports whether a and b name the same menu location, nil and "" being none.
func sameLocation(a, b *string) bool {
	var x, y string
	if a != nil {
		x = *a
	}
	if b != nil {
		y = *b
	}
	return x == y
}

// CreateMenu stages a new menu. A location is not saved on a branch.
func (s branchMenus) CreateMenu(ctx context.Context, in *menu.CreateMenuInput) (*menu.Menu, error) {
	b := branchFrom(ctx)
	if b == nil {
		return s.MenuStore.CreateMenu(ctx, in)
	}
	if !sameLocation(in.Location, nil) {
		return nil, ErrBranchUnsupported
	}
	m := &menu.Menu{ID: uuid.New(), Name: strings.TrimSpace(in.Name), Slug: in.Slug, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	empty := ""
	if _, err := saveBranchItem(ctx, s.br, b, changeset.KindMenu, m.ID, false, changeset.OpUpsert, changeset.MenuPayload{Slug: m.Slug, Name: m.Name}, &empty); err != nil {
		return nil, err
	}
	return m, nil
}

// ReplaceMenu stages the whole menu as the branch item. Moving it to another location is not saved on a branch.
func (s branchMenus) ReplaceMenu(ctx context.Context, id uuid.UUID, fields *menu.UpdateMenuInput, items []menu.ReplaceItem) (*menu.Menu, error) {
	b := branchFrom(ctx)
	if b == nil {
		return s.MenuStore.ReplaceMenu(ctx, id, fields, items)
	}
	cur, live, _, err := s.menuView(ctx, b, id)
	if err != nil {
		return nil, err
	}
	p := changeset.MenuPayload{Slug: cur.Slug, Name: cur.Name, Items: items}
	if fields != nil {
		if fields.Location != nil && !sameLocation(fields.Location, cur.Location) {
			return nil, ErrBranchUnsupported
		}
		if fields.Name != nil {
			p.Name = strings.TrimSpace(*fields.Name)
		}
	}
	it, err := saveBranchItem(ctx, s.br, b, changeset.KindMenu, id, live, changeset.OpUpsert, p, nil)
	if err != nil {
		return nil, err
	}
	out := *cur
	out.Name, out.Items, out.UpdatedAt = p.Name, menuTree(id, items, it.SavedAt), time.Now().UTC()
	return &out, nil
}

// DeleteMenu stages the delete; a menu new on the branch is dropped from it.
func (s branchMenus) DeleteMenu(ctx context.Context, id uuid.UUID) error {
	b := branchFrom(ctx)
	if b == nil {
		return s.MenuStore.DeleteMenu(ctx, id)
	}
	cur, live, it, err := s.menuView(ctx, b, id)
	if err != nil {
		return err
	}
	var items []menu.ReplaceItem
	replaceItemsOf(cur.Items, -1, &items)
	_, err = saveBranchItem(ctx, s.br, b, changeset.KindMenu, id, live, changeset.OpDelete, changeset.MenuPayload{Slug: cur.Slug, Name: cur.Name, Items: items}, currentToken(it))
	return err
}

// UpdateMenuItem is not available on a branch: a menu is saved whole.
func (s branchMenus) UpdateMenuItem(ctx context.Context, id uuid.UUID, in *menu.UpdateMenuItemInput) (*menu.MenuItem, error) {
	if branchFrom(ctx) != nil {
		return nil, ErrBranchUnsupported
	}
	return s.MenuStore.UpdateMenuItem(ctx, id, in)
}

// branchRedirects is a RedirectStore that, on a branch, stages redirect writes in the branch changeset.
type branchRedirects struct {
	RedirectStore
	br BranchService
}

// redirectView is the redirect id as the branch sees it.
func (s branchRedirects) redirectView(ctx context.Context, b *branchReq, id uuid.UUID) (r *redirect.Redirect, live bool, it *changeset.BranchItem, err error) {
	lr, err := s.RedirectStore.GetRedirect(ctx, id)
	if err != nil && !errors.Is(err, redirect.ErrRedirectNotFound) {
		return nil, false, nil, err
	}
	live = err == nil
	if it, err = readBranchItem(ctx, s.br, b, changeset.KindRedirect, id, live); err != nil {
		return nil, live, nil, err
	}
	switch {
	case it == nil && live:
		return lr, true, nil, nil
	case it == nil || it.Op == changeset.OpDelete:
		return nil, live, it, redirect.ErrRedirectNotFound
	}
	var p changeset.RedirectPayload
	if err := payloadOf(it, &p); err != nil {
		return nil, live, it, err
	}
	out := &redirect.Redirect{ID: id, SourcePath: p.SourcePath, TargetURL: p.Target, StatusCode: p.Status, IsActive: true, CreatedAt: it.SavedAt, UpdatedAt: it.SavedAt}
	if lr != nil {
		out.HitCount, out.IsActive, out.CreatedAt = lr.HitCount, lr.IsActive, lr.CreatedAt
	}
	return out, live, it, nil
}

// GetRedirect returns the redirect with the branch's change applied.
func (s branchRedirects) GetRedirect(ctx context.Context, id uuid.UUID) (*redirect.Redirect, error) {
	b := branchFrom(ctx)
	if b == nil {
		return s.RedirectStore.GetRedirect(ctx, id)
	}
	r, _, _, err := s.redirectView(ctx, b, id)
	return r, err
}

// CreateRedirect stages a new redirect. A rule that starts switched off is not saved on a branch.
func (s branchRedirects) CreateRedirect(ctx context.Context, in *redirect.CreateRedirectInput) (*redirect.Redirect, error) {
	b := branchFrom(ctx)
	if b == nil {
		return s.RedirectStore.CreateRedirect(ctx, in)
	}
	if in.Inactive {
		return nil, ErrBranchUnsupported
	}
	r := &redirect.Redirect{ID: uuid.New(), SourcePath: in.SourcePath, TargetURL: in.TargetURL, StatusCode: in.StatusCode, IsActive: true, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	empty := ""
	if _, err := saveBranchItem(ctx, s.br, b, changeset.KindRedirect, r.ID, false, changeset.OpUpsert, changeset.RedirectPayload{SourcePath: r.SourcePath, Target: r.TargetURL, Status: r.StatusCode}, &empty); err != nil {
		return nil, err
	}
	return r, nil
}

// UpdateRedirect stages the change as the branch item of the redirect. Turning a rule on or off is not saved on a branch.
func (s branchRedirects) UpdateRedirect(ctx context.Context, id uuid.UUID, in *redirect.UpdateRedirectInput) (*redirect.Redirect, error) {
	b := branchFrom(ctx)
	if b == nil {
		return s.RedirectStore.UpdateRedirect(ctx, id, in)
	}
	cur, live, _, err := s.redirectView(ctx, b, id)
	if err != nil {
		return nil, err
	}
	if in.IsActive != nil && *in.IsActive != cur.IsActive {
		return nil, ErrBranchUnsupported
	}
	next := *cur
	if in.SourcePath != nil {
		next.SourcePath = *in.SourcePath
	}
	if in.TargetURL != nil {
		next.TargetURL = *in.TargetURL
	}
	if in.StatusCode != nil {
		next.StatusCode = *in.StatusCode
	}
	if _, err := saveBranchItem(ctx, s.br, b, changeset.KindRedirect, id, live, changeset.OpUpsert,
		changeset.RedirectPayload{SourcePath: next.SourcePath, Target: next.TargetURL, Status: next.StatusCode}, nil); err != nil {
		return nil, err
	}
	next.UpdatedAt = time.Now().UTC()
	return &next, nil
}

// DeleteRedirect stages the delete; a redirect new on the branch is dropped from it.
func (s branchRedirects) DeleteRedirect(ctx context.Context, id uuid.UUID) error {
	b := branchFrom(ctx)
	if b == nil {
		return s.RedirectStore.DeleteRedirect(ctx, id)
	}
	cur, live, it, err := s.redirectView(ctx, b, id)
	if err != nil {
		return err
	}
	_, err = saveBranchItem(ctx, s.br, b, changeset.KindRedirect, id, live, changeset.OpDelete,
		changeset.RedirectPayload{SourcePath: cur.SourcePath, Target: cur.TargetURL, Status: cur.StatusCode}, currentToken(it))
	return err
}

// branchMedia is a MediaStore that, on a branch, stages alt text changes in the branch changeset. An upload still goes
// live at once.
type branchMedia struct {
	MediaStore
	br BranchService
}

// mediaView is the file id with the branch's alt text applied.
func (s branchMedia) mediaView(ctx context.Context, b *branchReq, id uuid.UUID) (*media.Media, *changeset.BranchItem, error) {
	m, err := s.MediaStore.Get(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	it, err := readBranchItem(ctx, s.br, b, changeset.KindMedia, id, true)
	if err != nil || it == nil {
		return m, it, err
	}
	var p changeset.MediaPayload
	if err := payloadOf(it, &p); err != nil {
		return nil, it, err
	}
	out := *m
	out.AltText = p.AltText
	return &out, it, nil
}

// Get returns the file with the branch's alt text.
func (s branchMedia) Get(ctx context.Context, id uuid.UUID) (*media.Media, error) {
	b := branchFrom(ctx)
	if b == nil {
		return s.MediaStore.Get(ctx, id)
	}
	m, _, err := s.mediaView(ctx, b, id)
	return m, err
}

// samePtr reports whether a set value equals the current one, nil and "" being the same.
func samePtr(want, cur *string) bool {
	var w, c string
	if want != nil {
		w = *want
	}
	if cur != nil {
		c = *cur
	}
	return w == c
}

// Update stages an alt text change. Caption, credit, folder and privacy are not saved on a branch: a change to them
// refuses, and an unchanged value is ignored.
func (s branchMedia) Update(ctx context.Context, id uuid.UUID, in *media.UpdateMediaInput) (*media.Media, error) {
	b := branchFrom(ctx)
	if b == nil {
		return s.MediaStore.Update(ctx, id, in)
	}
	cur, _, err := s.mediaView(ctx, b, id)
	if err != nil {
		return nil, err
	}
	if in.MakePublic || in.Caption != nil && !samePtr(in.Caption, cur.Caption) || in.Credit != nil && !samePtr(in.Credit, cur.Credit) ||
		in.Folder != nil && *in.Folder != cur.Folder {
		return nil, ErrBranchUnsupported
	}
	if in.AltText == nil || samePtr(in.AltText, cur.AltText) {
		return cur, nil
	}
	alt := *in.AltText
	if _, err := saveBranchItem(ctx, s.br, b, changeset.KindMedia, id, true, changeset.OpUpsert, changeset.MediaPayload{AltText: &alt}, nil); err != nil {
		return nil, err
	}
	out := *cur
	out.AltText = &alt
	return &out, nil
}

// Replace is not available on a branch.
func (s branchMedia) Replace(ctx context.Context, id uuid.UUID, file io.Reader, filename string, size int64) (*media.Media, error) {
	if branchFrom(ctx) != nil {
		return nil, ErrBranchUnsupported
	}
	return s.MediaStore.Replace(ctx, id, file, filename, size)
}

// Delete is not available on a branch.
func (s branchMedia) Delete(ctx context.Context, id uuid.UUID) error {
	if branchFrom(ctx) != nil {
		return ErrBranchUnsupported
	}
	return s.MediaStore.Delete(ctx, id)
}

// SetFolderPrivate is not available on a branch.
func (s branchMedia) SetFolderPrivate(ctx context.Context, folder string, private bool, by *uuid.UUID, budget time.Duration) (media.MoveResult, error) {
	if branchFrom(ctx) != nil {
		return media.MoveResult{}, ErrBranchUnsupported
	}
	return s.MediaStore.SetFolderPrivate(ctx, folder, private, by, budget)
}

// wrapBranchStores installs the branch decorators once, when branches are on: every save of an entry, term, menu,
// redirect or media alt text then goes through them. Off a branch each one delegates unchanged.
func (a *Admin) wrapBranchStores() {
	br := a.deps.Branches
	if br == nil {
		return
	}
	c, g := &a.deps.Content, &a.deps.Growth
	if c.Entities != nil {
		c.Entities = branchEntities{EntityStore: c.Entities, br: br, can: a.canObj}
	}
	if c.Terms != nil {
		c.Terms = branchTerms{TermStore: c.Terms, br: br}
	}
	if c.Media != nil {
		c.Media = branchMedia{MediaStore: c.Media, br: br}
	}
	if g.Menus != nil {
		g.Menus = branchMenus{MenuStore: g.Menus, br: br}
	}
	if g.Redirects != nil {
		g.Redirects = branchRedirects{RedirectStore: g.Redirects, br: br}
	}
}
