package admin

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"net/http"
	"slices"

	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/siteconfig"
)

// Admin text of the settings forms on a branch.
var (
	msgSettingChanged   = i18n.AM("admin.branch.settings.changed", "Changed on branch")
	_                   = i18n.AM("admin.branch.settings.live", "Live: {value}")
	_                   = i18n.AM("admin.branch.settings.reset", "Reset")
	msgSettingResetDone = i18n.AM("admin.branch.settings.reset_done", "Reset to live.")
	msgSavedToBranch    = i18n.AM("admin.branch.settings.saved", "Saved to branch.")
)

// branchItemsField carries, on a settings form, the item token of every key that had a branch item when the form
// was rendered, as a JSON object {path: token}.
const branchItemsField = "hm_branch_items"

// branchResetField carries the path of the one key a Reset button drops back to live.
const branchResetField = "hm_branch_reset"

// branchSetting is one key a settings form changed on a branch.
type branchSetting struct {
	// Path is the key within the object (a column name, a dotted theme_extra path or a theme settings key).
	Path string
	// Value is the new value as JSON; ignored when Delete is set.
	Value jsontext.Value
	// Delete stages the removal of the key instead of a value.
	Delete bool
}

// branchSettingItems returns the branch's items of kind for object keyed by path, and the hm_branch_items JSON
// ({path: token}) a form must post back so each key is checked against the item it was rendered from.
func (a *Admin) branchSettingItems(ctx context.Context, kind changeset.Kind, object string) (map[string]changeset.BranchItem, string, error) {
	b := branchFrom(ctx)
	if b == nil || a.deps.Branches == nil {
		return nil, "", nil
	}
	items, err := a.deps.Branches.Items(ctx, b.B.ID)
	if err != nil {
		return nil, "", fmt.Errorf("failed to read the branch items: %w", err)
	}
	over := map[string]changeset.BranchItem{}
	tokens := map[string]string{}
	for _, it := range items {
		if it.Kind != kind {
			continue
		}
		obj, path, err := changeset.ParseSettingTarget(it.TargetID)
		if err != nil || obj != object {
			continue
		}
		over[path] = it
		tokens[path] = it.Token()
	}
	raw, err := jsonx.Marshal(tokens, jsonx.Output)
	if err != nil {
		return nil, "", fmt.Errorf("failed to build the branch tokens: %w", err)
	}
	return over, string(raw), nil
}

// postedSettingTokens reads the hm_branch_items field of the form; bad JSON counts as no tokens.
func postedSettingTokens(r *http.Request) map[string]string {
	tokens := map[string]string{}
	if err := jsonx.Unmarshal([]byte(r.PostFormValue(branchItemsField)), &tokens, jsonx.StoredLoose); err != nil {
		return map[string]string{}
	}
	return tokens
}

// settingsDenied answers 403 and reports true when the user may not act on settings.
func (a *Admin) settingsDenied(w http.ResponseWriter, r *http.Request, act authz.Action) bool {
	if a.can(r.Context(), act) {
		return false
	}
	if a.fetchError(w, r, http.StatusForbidden, a.T(r, msgErrRoleDenied)) {
		return true
	}
	a.errorT(w, r, http.StatusForbidden, msgErrNotAllowed, msgErrRoleDenied)
	return true
}

// stageSettings saves or drops each change on the branch and reports whether it answered the request (a refusal or
// an error, already written); false means every change was staged and the caller flashes and redirects. live holds
// the live value of each changed path: a change equal to it drops the key's item instead of saving one. It never
// calls the live stores, invalidates a cache or writes an audit row.
func (a *Admin) stageSettings(w http.ResponseWriter, r *http.Request, act authz.Action, kind changeset.Kind, object string, live map[string]jsontext.Value, changes []branchSetting) bool {
	if a.settingsDenied(w, r, act) {
		return true
	}
	ctx := r.Context()
	b := branchFrom(ctx)
	if b == nil || a.deps.Branches == nil {
		a.branchRefused(w, r, ErrBranchUnsupported)
		return true
	}
	tokens := postedSettingTokens(r)
	var by uuid.UUID
	if u := userFrom(ctx); u != nil {
		by, _ = uuid.Parse(u.ID)
	}
	for _, c := range changes {
		target := changeset.SettingTarget(object, c.Path)
		var err error
		if !c.Delete && changeset.SettingToken(c.Value) == changeset.SettingToken(live[c.Path]) {
			if _, has := tokens[c.Path]; has {
				err = a.deps.Branches.Drop(ctx, b.B.ID, kind, target, tokens[c.Path])
			}
		} else {
			err = a.saveSetting(ctx, b, kind, target, c, tokens[c.Path], by)
		}
		if err != nil {
			if !a.branchRefused(w, r, err) {
				a.serverError(w, r, "failed to stage the setting on the branch", err)
			}
			return true
		}
	}
	return false
}

// saveSetting stages one key as an upsert, or as a delete when c.Delete is set.
func (a *Admin) saveSetting(ctx context.Context, b *branchReq, kind changeset.Kind, target string, c branchSetting, token string, by uuid.UUID) error {
	it := changeset.Item{Kind: kind, Op: changeset.OpUpsert, TargetID: target}
	if c.Delete {
		it.Op = changeset.OpDelete
	} else {
		raw, err := jsonx.Marshal(changeset.SettingPayload{Value: c.Value})
		if err != nil {
			return fmt.Errorf("failed to build the branch item: %w", err)
		}
		it.Payload = raw
	}
	if _, err := a.deps.Branches.Save(ctx, b.B.ID, changeset.BranchSave{Item: it, Token: token, By: by}); err != nil {
		return fmt.Errorf("failed to save the setting on the branch: %w", err)
	}
	return nil
}

// siteSettingAction is the permission that saves the site settings key path: the Identity keys need settings.manage,
// the colours, fonts and theme strings need theme.manage.
func siteSettingAction(path string) authz.Action {
	switch path {
	case "company_name", "tagline", "logo_url", "favicon_url":
		return authz.ActionSettingsManage
	}
	return authz.ActionThemeManage
}

// resetSetting handles a Reset button (hm_branch_reset=<path>): it drops that key's item and redirects to back. It
// reports whether the request was a reset, in which case it has answered.
func (a *Admin) resetSetting(w http.ResponseWriter, r *http.Request, act authz.Action, kind changeset.Kind, object, back string) bool {
	path := r.PostFormValue(branchResetField)
	if path == "" {
		return false
	}
	if kind == changeset.KindSiteSettings {
		// Only an allowlisted key goes, and it needs the permission its own screen saves it with.
		if !siteconfig.BranchKeyAllowed(path) {
			a.Error(w, r, http.StatusBadRequest, "Bad request", "That setting cannot be reset.")
			return true
		}
		act = siteSettingAction(path)
	}
	if a.settingsDenied(w, r, act) {
		return true
	}
	ctx := r.Context()
	b := branchFrom(ctx)
	if b == nil || a.deps.Branches == nil {
		a.branchRefused(w, r, ErrBranchUnsupported)
		return true
	}
	target := changeset.SettingTarget(object, path)
	if err := a.deps.Branches.Drop(ctx, b.B.ID, kind, target, postedSettingTokens(r)[path]); err != nil {
		if !a.branchRefused(w, r, err) {
			a.serverError(w, r, "failed to reset the setting on the branch", err)
		}
		return true
	}
	a.flashT(w, r, "success", msgSettingResetDone)
	http.Redirect(w, r, back, http.StatusSeeOther)
	return true
}

// branchSettingsView is what a settings page adds on a branch; the handler sets it only when the request works on a
// branch, so the live page carries none of its markup.
type branchSettingsView struct {
	// Items is the hm_branch_items JSON the form posts back.
	Items string
	// Changed maps the path of each key changed on the branch to its live value; a key not changed has no entry.
	Changed map[string]*branchChange
}

// branchChange is a key changed on a branch.
type branchChange struct {
	// Live is the live value of the key as text.
	Live string
}

// settingText shows a JSON setting value as plain text: a string without its quotes, anything else as written.
func settingText(v jsontext.Value) string {
	var s string
	if err := jsonx.Unmarshal(v, &s, jsonx.StoredLoose); err == nil {
		return s
	}
	return string(v)
}

// branchSiteConfig returns the site settings as the branch shows them: live with every site_settings item of the
// branch applied. The view is nil off a branch, where the result is a copy of live.
func (a *Admin) branchSiteConfig(ctx context.Context, live *siteconfig.Config) (siteconfig.Config, *branchSettingsView, error) {
	eff := *live
	if branchFrom(ctx) == nil {
		return eff, nil, nil
	}
	over, tokens, err := a.branchSettingItems(ctx, changeset.KindSiteSettings, changeset.SettingObjectSite)
	if err != nil {
		return eff, nil, err
	}
	view := &branchSettingsView{Items: tokens, Changed: map[string]*branchChange{}}
	for path, it := range over {
		var p changeset.SettingPayload
		if it.Op != changeset.OpDelete {
			if err := jsonx.Unmarshal(it.Payload, &p, jsonx.StoredLoose); err != nil {
				return eff, nil, fmt.Errorf("failed to read the branch item: %w", err)
			}
		}
		if eff, err = siteconfig.WithKey(eff, path, p.Value, it.Op == changeset.OpDelete); err != nil {
			return eff, nil, fmt.Errorf("failed to show the branch value of %s: %w", path, err)
		}
		lv, _ := siteconfig.KeyValue(live, path)
		view.Changed[path] = &branchChange{Live: settingText(lv)}
	}
	return eff, view, nil
}

// siteTexts reads the text of each allowlisted path in cfg (a missing key reads as "").
func siteTexts(cfg *siteconfig.Config, paths ...string) map[string]string {
	out := make(map[string]string, len(paths))
	for _, p := range paths {
		v, _ := siteconfig.KeyValue(cfg, p)
		out[p] = settingText(v)
	}
	return out
}

// textChanges lists the keys of posted (path to new text) that differ from eff, the text the branch shows now, as
// changes to stage, and the live text of each of them as the value to compare a change with.
func textChanges(posted, eff, live map[string]string) ([]branchSetting, map[string]jsontext.Value) {
	paths := make([]string, 0, len(posted))
	for p := range posted {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	var changes []branchSetting
	liveVals := map[string]jsontext.Value{}
	for _, p := range paths {
		if posted[p] == eff[p] {
			continue
		}
		nv, err := jsonx.Marshal(posted[p])
		if err != nil {
			continue
		}
		lv, err := jsonx.Marshal(live[p])
		if err != nil {
			continue
		}
		changes = append(changes, branchSetting{Path: p, Value: nv})
		liveVals[p] = lv
	}
	return changes, liveVals
}
