package admin

import (
	"context"
	"errors"
	"net/http"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/branch"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/previewsite"
	"hatamoto.dev/core/internal/user"
)

// Admin text of the Share preview link control on the Branch page.
var (
	msgBranchShareButton  = i18n.AM("admin.branch.share_button", "Share preview link")
	_                     = i18n.AM("admin.branch.share_title", "Share a preview link")
	_                     = i18n.AM("admin.branch.share_desc", "Visitors see this branch, read-only, without signing in. The link is never cached or indexed.")
	msgBranchShareName    = i18n.AM("admin.branch.share_default_name", "Branch {name}")
	_                     = i18n.AM("admin.branch.share_name_label", "Name")
	_                     = i18n.AM("admin.branch.share_lifetime", "How long the link works")
	_                     = i18n.AM("admin.branch.share_password_label", "Password")
	_                     = i18n.AM("admin.branch.share_password_help", "Optional. Visitors type it once.")
	_                     = i18n.AM("admin.branch.share_create", "Create link")
	msgBranchShareReady   = i18n.AM("admin.branch.share_ready", "Link ready")
	msgBranchShareExpires = i18n.AM("admin.branch.share_expires", "Expires {when}")
	_                     = i18n.AM("admin.branch.share_failed_title", "The link was not made")
	msgBranchShareErrName = i18n.AM("admin.branch.share_err_name", "Enter a name of 1 to 120 characters.")
	msgBranchShareErrTTL  = i18n.AM("admin.branch.share_err_ttl", "Pick how long the link works.")
	msgBranchShareErrMany = i18n.AM("admin.branch.share_err_many", "Revoke an old preview site first.")
)

// branchLinkForm is the Share preview link dialog of the Branch page and the answer of its last submit.
type branchLinkForm struct {
	// Action is the address the dialog posts to.
	Action string
	// Name is the link name field; Error the message of a refused submit.
	Name, Error string
	// Lifetimes are the lifetime cards.
	Lifetimes []ui.RadioCardItem
	// Secret is the new link, shown once.
	Secret *ui.Secret
}

// mayShareBranch reports whether the signed-in user may make a preview link to b: an open branch, the preview sites
// on, the preview-site permission, and the site owner or the owner of the branch.
func (a *Admin) mayShareBranch(ctx context.Context, b *branch.Branch) bool {
	u := userFrom(ctx)
	if u == nil || b.Status != branch.StatusOpen || a.deps.PreviewSites == nil || !a.can(ctx, authz.ActionPreviewSiteManage) {
		return false
	}
	return u.Role == string(user.RoleOwner) || b.OwnerID != nil && b.OwnerID.String() == u.ID
}

// handleBranchPreviewLink makes a preview link to one open branch and shows it once on the Branch page.
func (a *Admin) handleBranchPreviewLink(w http.ResponseWriter, r *http.Request) {
	if !a.branchesOn(w, r) {
		return
	}
	id, ok := uuidParam(r, "id")
	if !ok {
		a.flashT(w, r, "error", msgBranchUnavailable)
		Redirect(w, r, a.adminPath+"/branches")
		return
	}
	b, err := a.deps.Branches.Get(r.Context(), id)
	if errors.Is(err, branch.ErrNotFound) {
		a.flashT(w, r, "error", msgBranchUnavailable)
		Redirect(w, r, a.adminPath+"/branches")
		return
	}
	if err != nil {
		a.serverError(w, r, "The branch could not be loaded", err)
		return
	}
	if b.Status != branch.StatusOpen {
		a.flashT(w, r, "error", msgBranchUnavailable)
		Redirect(w, r, a.adminPath+"/branches/"+b.ID.String())
		return
	}
	if !a.mayShareBranch(r.Context(), b) {
		a.forbidden(w, r)
		return
	}
	pick := r.PostFormValue("lifetime")
	if pick == "" {
		pick = previewsite.DefaultLifetime
	}
	form := branchLinkForm{Name: r.PostFormValue("name"), Lifetimes: previewLifetimeItems(pick)}
	ttl, ok := previewsite.Lifetimes[pick]
	if !ok {
		form.Error, form.Lifetimes = a.T(r, msgBranchShareErrTTL), previewLifetimeItems(previewsite.DefaultLifetime)
		a.renderBranch(w, r, http.StatusUnprocessableEntity, b, form)
		return
	}
	in := previewsite.CreateInput{Name: form.Name, Password: r.PostFormValue("password"), TTL: ttl, BranchID: &b.ID, CreatedBy: actorID(r)}
	if u := userFrom(r.Context()); u != nil {
		in.CreatedByName = u.Email
		if u.Name != "" {
			in.CreatedByName = u.Name
		}
	}
	tok, site, err := a.deps.PreviewSites.Create(r.Context(), in)
	switch {
	case errors.Is(err, previewsite.ErrName):
		form.Error = a.T(r, msgBranchShareErrName)
	case errors.Is(err, previewsite.ErrTTL):
		form.Error, form.Lifetimes = a.T(r, msgBranchShareErrTTL), previewLifetimeItems(previewsite.DefaultLifetime)
	case errors.Is(err, previewsite.ErrTooMany):
		form.Error = a.T(r, msgBranchShareErrMany)
	case err != nil:
		a.serverError(w, r, "The preview link could not be created", err)
		return
	}
	if err != nil {
		a.renderBranch(w, r, http.StatusUnprocessableEntity, b, form)
		return
	}
	a.audit(r, auditPreviewSiteCreate, site.ID.String(), map[string]any{
		"name": site.Name, "lifetime": pick, "password": site.HasPassword, "include_drafts": false,
		"token_tail": site.TokenTail, "branch_id": b.ID.String(), "branch": b.Name,
	})
	loc := a.siteLocation(r.Context())
	a.renderBranch(w, r, http.StatusOK, b, branchLinkForm{Secret: &ui.Secret{
		Heading:     a.T(r, msgBranchShareReady),
		Note:        a.T(r, msgBranchShareExpires, i18n.Arg{Name: "when", Value: fmtDateTime(site.ExpiresAt.In(loc))}),
		Value:       a.addressOrigin(r) + "/preview/" + tok,
		DismissHref: a.adminPath + "/branches/" + b.ID.String(),
	}})
}
