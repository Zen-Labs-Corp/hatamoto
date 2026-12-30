package admin

import (
	"context"
	"fmt"
	"net/http"

	"hatamoto.dev/core/internal/branch"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/i18n"
)

// Admin text naming the group of a branch's changes in a refusal.
var (
	msgBranchKindPages     = i18n.AM("admin.branch.kind_pages", "Pages")
	msgBranchKindMenus     = i18n.AM("admin.branch.kind_menus", "Menus")
	msgBranchKindTerms     = i18n.AM("admin.branch.kind_terms", "Terms")
	msgBranchKindRedirects = i18n.AM("admin.branch.kind_redirects", "Redirects")
	msgBranchKindMedia     = i18n.AM("admin.branch.kind_media", "Media")
	msgBranchKindTheme     = i18n.AM("admin.branch.kind_theme_settings", "Theme settings")
	msgBranchKindSite      = i18n.AM("admin.branch.kind_site_settings", "Site settings")
)

// branchItemRefused is the error of the item check: the person may not change the Group of the branch. It matches
// branch.ErrItemNotAllowed.
type branchItemRefused struct{ Group string }

// Error names the group that was refused.
func (e *branchItemRefused) Error() string {
	return fmt.Sprintf("%s: %s", branch.ErrItemNotAllowed, e.Group)
}

// Is reports a match with branch.ErrItemNotAllowed.
func (e *branchItemRefused) Is(target error) bool { return target == branch.ErrItemNotAllowed }

// branchKindName is the name of the group of kind, without a count.
func branchKindName(l i18n.Localizer, kind changeset.Kind) string {
	msg := msgBranchKindPages
	switch kind {
	case changeset.KindMenu:
		msg = msgBranchKindMenus
	case changeset.KindTerm:
		msg = msgBranchKindTerms
	case changeset.KindRedirect:
		msg = msgBranchKindRedirects
	case changeset.KindMedia:
		msg = msgBranchKindMedia
	case changeset.KindThemeSettings:
		msg = msgBranchKindTheme
	case changeset.KindSiteSettings:
		msg = msgBranchKindSite
	}
	return l.T(msg)
}

// firstRefusedKind returns the first kind, in page order, with an item the signed-in person may not change.
func (a *Admin) firstRefusedKind(ctx context.Context, items []changeset.BranchItem) (kind changeset.Kind, refused bool, err error) {
	for _, k := range branchKindOrder {
		for _, it := range items {
			if it.Kind != k {
				continue
			}
			ok, err := a.mayActOnBranchItem(ctx, it)
			if err != nil {
				return k, true, err
			}
			if !ok {
				return k, true, nil
			}
		}
	}
	return "", false, nil
}

// branchItemCheck is the item permission check Merge, Approve and Undo pass to the branch store: the signed-in
// person must be allowed to save every item (mayActOnBranchItem), else an error matching branch.ErrItemNotAllowed
// that names the group ("Theme settings"). It reads only the payloads and the ctx subject, so it is safe inside
// the publish transaction.
func (a *Admin) branchItemCheck() changeset.BranchItemCheck {
	return func(ctx context.Context, items []changeset.BranchItem) error {
		kind, refused, err := a.firstRefusedKind(ctx, items)
		switch {
		case err != nil:
			return fmt.Errorf("failed to check the branch items: %w: %w", branch.ErrItemNotAllowed, err)
		case refused:
			return &branchItemRefused{Group: branchKindName(a.ctxLocalizer(ctx), kind)}
		}
		return nil
	}
}

// mayApplyBranch reports whether the signed-in person may apply every item; blocked is the first refused group
// title ("" when allowed). The Branch page uses it to disable Merge, Approve and Undo with a reason.
func (a *Admin) mayApplyBranch(r *http.Request, items []changeset.BranchItem) (ok bool, blocked string) {
	kind, refused, err := a.firstRefusedKind(r.Context(), items)
	if err != nil && !refused {
		return false, ""
	}
	if !refused {
		return true, ""
	}
	return false, branchKindName(a.requestLocalizer(r), kind)
}

// branchAlsoPages is the number of distinct live pages that change with the branch: the union of Also.LivePaths
// over every item of groups (not the sum of PageCount, which double counts shared pages).
func branchAlsoPages(groups []branchGroup) int {
	seen := map[string]bool{}
	for _, g := range groups {
		for _, it := range g.Items {
			if it.Also == nil {
				continue
			}
			for _, p := range it.Also.LivePaths {
				seen[p] = true
			}
		}
	}
	return len(seen)
}
