package admin

import (
	"net/http"
	"strings"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/i18n"
)

// Admin text of the branch switcher and strip. The templates read these ids; the blank declarations keep the
// catalog extractor seeing them.
var (
	_                    = i18n.AM("admin.branch.live", "Live")
	_                    = i18n.AM("admin.branch.save", "Save to branch")
	_                    = i18n.AM("admin.branch.switcher_label", "Branch: {name}")
	_                    = i18n.AM("admin.branch.switcher_title", "Work on a branch")
	msgBranchOptionLabel = i18n.AM("admin.branch.option_label", "{name}, {owner}, {changes}")
	_                    = i18n.AM("admin.branch.switcher_new", "New branch")
	_                    = i18n.AM("admin.branch.switcher_all", "All branches")
	_                    = i18n.AM("admin.branch.switcher_cancel", "Close")
	_                    = i18n.AM("admin.branch.strip_editing", "Editing branch {name}")
	_                    = i18n.AM("admin.branch.strip_page", "Branch page")
	_                    = i18n.AM("admin.branch.strip_live", "Switch to Live")
	_                    = i18n.AM("admin.branch.strip_view_site", "View site")
	_                    = i18n.AM("admin.branch.strip_view_site_aria", "View site on this branch (opens in a new tab)")
)

// BranchOption is one open branch in the switcher.
type BranchOption struct {
	ID, Name, Owner string
	Changes         int
	// Label is the option's accessible name: the name, the owner and the number of changes.
	Label   string
	Current bool
}

// BranchChrome is the top bar's branch switcher and the branch strip; nil when branches are off or the user lacks
// branch.use.
type BranchChrome struct {
	// ID, Name and Href are the current branch; Name is "" on the live site.
	ID, Name, Href string
	// ViewSite is the public address that opens the site on the current branch; "" hides the button.
	ViewSite string
	// Options are the open branches.
	Options []BranchOption
	// SwitchAction and NewAction are the form addresses, ListHref the Branches list, CSRF the form token and Next
	// the page a switch returns to.
	SwitchAction, NewAction, ListHref, CSRF, Next string
	// LiveOnly is set on a branch for a screen that only works on the live site.
	LiveOnly bool

	req *branchReq
}

// Token returns the item token the request's reads saw for the object of kind with key, "" off a branch.
func (c *BranchChrome) Token(kind, key string) string {
	if c == nil || c.req == nil {
		return ""
	}
	return c.req.Token(changeset.Kind(kind), key)
}

// branchChrome builds the switcher and strip data of r, or nil when the user cannot use branches.
func (a *Admin) branchChrome(r *http.Request) *BranchChrome {
	if a.deps.Branches == nil {
		return nil
	}
	ctx := r.Context()
	u := userFrom(ctx)
	if u == nil || !a.can(ctx, authz.ActionBranchUse) {
		return nil
	}
	c := &BranchChrome{
		SwitchAction: a.adminPath + "/branches/switch", NewAction: a.adminPath + "/branches", ListHref: a.adminPath + "/branches",
		CSRF: csrfToken(ctx), req: branchFrom(ctx),
	}
	if r.Method == http.MethodGet {
		c.Next = SafeNextFor(a.adminPath, r.URL.RequestURI())
	}
	if c.req != nil {
		c.ID, c.Name = c.req.B.ID.String(), c.req.B.Name
		c.Href = a.adminPath + "/branches/" + c.ID
		if a.deps.BranchViewLink != nil {
			c.ViewSite = a.deps.BranchViewLink(c.req.B.ID, "/")
		}
		c.LiveOnly = liveOnly(strings.TrimPrefix(r.URL.Path, a.adminPath))
	}
	if isFragment(r) {
		return c
	}
	list, err := a.deps.Branches.List(ctx, false)
	if err != nil {
		a.logger().Warn("failed to list branches for the switcher", "err", err)
		return c
	}
	for _, b := range list {
		label := a.T(r, msgBranchOptionLabel, i18n.Arg{Name: "name", Value: b.Name}, i18n.Arg{Name: "owner", Value: b.OwnerName}, i18n.Arg{Name: "changes", Value: a.T(r, msgBranchChipChanges, i18n.N(b.Changes))})
		c.Options = append(c.Options, BranchOption{ID: b.ID.String(), Name: b.Name, Owner: b.OwnerName, Changes: b.Changes, Label: label, Current: b.ID.String() == c.ID})
	}
	return c
}
