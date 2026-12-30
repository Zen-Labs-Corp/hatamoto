package admin

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/branch"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
)

// Admin text of Keep branch and Take live.
var (
	msgBranchItemGone     = i18n.AM("admin.branch.item_gone", "That change is no longer on the branch.")
	msgBranchKeepRefused  = i18n.AM("admin.branch.keep_refused", "Take live or edit instead.")
	msgBranchLiveMoved    = i18n.AM("admin.branch.keep_live_moved", "Live changed again. Review the new live version before you decide.")
	msgBranchTypeRefused  = i18n.AM("admin.branch.keep_type_refused", "Edit the entry to match the changed content type.")
	msgBranchKept         = i18n.AM("admin.branch.kept", "Kept the branch version. It now replaces the live {fields}.")
	msgBranchKeptPlain    = i18n.AM("admin.branch.kept_plain", "Kept the branch version.")
	msgBranchTookLive     = i18n.AM("admin.branch.took_live", "Took the live version. The branch change is gone.")
	msgBranchKeepNotFound = i18n.AM("admin.branch.keep_not_found", "That branch could not be found.")
)

// keptFieldsShown is how many field names the Keep branch message lists before it stops.
const keptFieldsShown = 5

// ValidateEntityAttributes checks attributes against the type of schemaID with the live store's validator, nil
// (valid) when the store has none.
func (s branchEntities) ValidateEntityAttributes(ctx context.Context, schemaID uuid.UUID, attributes jsontext.Value) *entity.ValidationResult {
	if v, ok := s.EntityStore.(attributeValidator); ok {
		return v.ValidateEntityAttributes(ctx, schemaID, attributes)
	}
	return nil
}

// branchItemAction is the permission a person needs to keep or drop an item of kind: the permission that saves
// that kind. A site_settings item needs the permission of its key's own screen, so path is its settings path
// ("" for the other kinds).
func branchItemAction(kind changeset.Kind, path string) authz.Action {
	switch kind {
	case changeset.KindTerm:
		return authz.ActionTermManage
	case changeset.KindMenu:
		return authz.ActionMenuManage
	case changeset.KindRedirect:
		return authz.ActionRedirectManage
	case changeset.KindMedia:
		return authz.ActionMediaUpdate
	case changeset.KindSiteSettings:
		return siteSettingAction(path)
	case changeset.KindThemeSettings:
		return authz.ActionThemeManage
	}
	return authz.ActionEntityPublish
}

// mayActOnBranchItem reports whether the signed-in user may keep, drop or apply it: an entry delete item also needs
// entity.delete on the entry. The error is a settings target that
// does not parse.
func (a *Admin) mayActOnBranchItem(ctx context.Context, it changeset.BranchItem) (bool, error) {
	path := ""
	if it.Kind == changeset.KindSiteSettings {
		_, p, err := changeset.ParseSettingTarget(it.TargetID)
		if err != nil {
			return false, err
		}
		path = p
	}
	act := branchItemAction(it.Kind, path)
	if it.Kind != changeset.KindEntity {
		return a.can(ctx, act), nil
	}
	var p changeset.EntityPayload
	_ = payloadOf(&it, &p)
	obj := authz.Object{Kind: "entity", ID: strings.TrimPrefix(it.Key(), newKeyPrefix), Schema: p.Schema, Locale: p.Locale, Status: p.Status}
	if !a.canObj(ctx, act, obj) {
		return false, nil
	}
	// Deleting an entry needs entity.delete as well, as the save path does.
	if it.Op == changeset.OpDelete {
		return a.canObj(ctx, authz.ActionEntityDelete, obj), nil
	}
	return true, nil
}

// conflictTarget loads the open branch and the item a Keep branch or Take live request names and checks the
// permission. When it answers the request itself it returns ok false.
func (a *Admin) conflictTarget(w http.ResponseWriter, r *http.Request) (b *branch.Branch, it changeset.BranchItem, ok bool) {
	if !a.branchesOn(w, r) {
		return nil, it, false
	}
	id, valid := uuidParam(r, "id")
	if !valid {
		a.flashT(w, r, "error", msgBranchKeepNotFound)
		Redirect(w, r, a.adminPath+"/branches")
		return nil, it, false
	}
	b, err := a.deps.Branches.Get(r.Context(), id)
	if errors.Is(err, branch.ErrNotFound) {
		a.flashT(w, r, "error", msgBranchKeepNotFound)
		Redirect(w, r, a.adminPath+"/branches")
		return nil, it, false
	}
	if err != nil {
		a.serverError(w, r, "The branch could not be loaded", err)
		return nil, it, false
	}
	page := a.adminPath + "/branches/" + b.ID.String()
	if b.Status != branch.StatusOpen {
		a.flashT(w, r, "error", msgBranchUnavailable)
		Redirect(w, r, page)
		return nil, it, false
	}
	itemID, err := strconv.ParseInt(r.PathValue("item"), 10, 64)
	if err != nil {
		a.flashT(w, r, "error", msgBranchItemGone)
		Redirect(w, r, page)
		return nil, it, false
	}
	items, err := a.deps.Branches.Items(r.Context(), b.ID)
	if err != nil {
		a.serverError(w, r, "The branch could not be loaded", err)
		return nil, it, false
	}
	found := false
	for _, x := range items {
		if x.ID == itemID {
			it, found = x, true
		}
	}
	if !found {
		a.flashT(w, r, "error", msgBranchItemGone)
		Redirect(w, r, page)
		return nil, it, false
	}
	allowed, err := a.mayActOnBranchItem(r.Context(), it)
	if err != nil {
		a.errorT(w, r, http.StatusBadRequest, msgBranchTitle, msgBranchItemGone)
		return nil, it, false
	}
	if !allowed {
		a.forbidden(w, r)
		return nil, it, false
	}
	return b, it, true
}

// conflictReasons returns the reasons the item conflicts with live now, as text.
func (a *Admin) conflictReasons(ctx context.Context, b *branch.Branch, it changeset.BranchItem) ([]changeset.ConflictReason, error) {
	list, err := a.deps.Branches.Conflicts(ctx, b.ID)
	if err != nil {
		return nil, err
	}
	for _, c := range list {
		if c.ItemID == it.ID {
			return c.Reasons, nil
		}
	}
	return nil, nil
}

// reasonStrings is the reasons as audit text.
func reasonStrings(reasons []changeset.ConflictReason) []string {
	out := make([]string, len(reasons))
	for i, r := range reasons {
		out[i] = string(r)
	}
	return out
}

// hasReason reports whether reasons holds want.
func hasReason(reasons []changeset.ConflictReason, want changeset.ConflictReason) bool {
	for _, r := range reasons {
		if r == want {
			return true
		}
	}
	return false
}

// handleBranchKeep keeps the branch version of one item: the item is re-based on live as it is now, so its payload
// replaces what live has.
func (a *Admin) handleBranchKeep(w http.ResponseWriter, r *http.Request) {
	b, it, ok := a.conflictTarget(w, r)
	if !ok {
		return
	}
	page := a.adminPath + "/branches/" + b.ID.String()
	reasons, err := a.conflictReasons(r.Context(), b, it)
	if err != nil {
		a.serverError(w, r, "The branch conflicts could not be checked", err)
		return
	}
	if hasReason(reasons, changeset.ConflictURLTaken) || hasReason(reasons, changeset.ConflictLiveGone) {
		a.flashT(w, r, "error", msgBranchKeepRefused)
		Redirect(w, r, page)
		return
	}
	if hasReason(reasons, changeset.ConflictTypeChanged) && !a.fitsLiveType(r.Context(), it) {
		a.flashT(w, r, "error", msgBranchTypeRefused)
		Redirect(w, r, page)
		return
	}
	fields := a.overriddenFields(r.Context(), it)
	by := uuid.Nil
	if id := actorID(r); id != nil {
		by = *id
	}
	if _, err := a.deps.Branches.Rebase(r.Context(), b.ID, it.Kind, it.Key(), r.PostFormValue("token"), r.PostFormValue("live"), by); err != nil {
		switch {
		case errors.Is(err, changeset.ErrLiveMoved):
			a.flashT(w, r, "error", msgBranchLiveMoved)
			Redirect(w, r, page)
		case errors.Is(err, changeset.ErrLiveGone), errors.Is(err, changeset.ErrInvalidItem):
			a.flashT(w, r, "error", msgBranchKeepRefused)
			Redirect(w, r, page)
		case a.branchRefused(w, r, err):
		default:
			a.serverError(w, r, "The branch change could not be kept", err)
		}
		return
	}
	a.audit(r, "branch.conflict_keep", b.ID.String(), map[string]any{"branch": b.Name, "kind": string(it.Kind), "key": it.Key(), "reasons": reasonStrings(reasons)})
	if fields == "" {
		a.flashT(w, r, "success", msgBranchKeptPlain)
	} else {
		a.flashT(w, r, "success", msgBranchKept, i18n.Arg{Name: "fields", Value: fields})
	}
	Redirect(w, r, page)
}

// handleBranchTakeLive drops one item from the branch, so live stays as it is.
func (a *Admin) handleBranchTakeLive(w http.ResponseWriter, r *http.Request) {
	b, it, ok := a.conflictTarget(w, r)
	if !ok {
		return
	}
	page := a.adminPath + "/branches/" + b.ID.String()
	reasons, err := a.conflictReasons(r.Context(), b, it)
	if err != nil {
		a.serverError(w, r, "The branch conflicts could not be checked", err)
		return
	}
	if err := a.deps.Branches.Drop(r.Context(), b.ID, it.Kind, it.Key(), r.PostFormValue("token")); err != nil {
		if !a.branchRefused(w, r, err) {
			a.serverError(w, r, "The branch change could not be dropped", err)
		}
		return
	}
	a.audit(r, "branch.conflict_take_live", b.ID.String(), map[string]any{"branch": b.Name, "kind": string(it.Kind), "key": it.Key(), "reasons": reasonStrings(reasons)})
	a.flashT(w, r, "success", msgBranchTookLive)
	Redirect(w, r, page)
}

// fitsLiveType reports whether the item's attributes are valid against the live content type of its entry.
func (a *Admin) fitsLiveType(ctx context.Context, it changeset.BranchItem) bool {
	v, ok := a.deps.Content.Entities.(attributeValidator)
	id, err := uuid.Parse(it.TargetID)
	if !ok || err != nil {
		return false
	}
	lc := liveCtx(ctx)
	e, err := a.deps.Content.Entities.GetEntity(lc, id)
	if err != nil {
		return false
	}
	var p changeset.EntityPayload
	if payloadOf(&it, &p) != nil {
		return false
	}
	res := v.ValidateEntityAttributes(lc, e.SchemaID, p.Attributes)
	return res == nil || res.Valid
}

// overriddenFields names the live fields Keep branch replaces: the changed paths of the comparison, or the object
// for a menu. "" when it cannot be told.
func (a *Admin) overriddenFields(ctx context.Context, it changeset.BranchItem) string {
	d, err := a.branchDiff(ctx, it)
	if err != nil || d == nil {
		return ""
	}
	var names []string
	for _, row := range d.Rows {
		if len(names) == keptFieldsShown {
			names = append(names, "…")
			break
		}
		names = append(names, row.Path)
	}
	if len(d.LiveTree)+len(d.BranchTree) > 0 && len(names) == 0 {
		names = append(names, a.branchItemLabel(it))
	}
	return strings.Join(names, ", ")
}
