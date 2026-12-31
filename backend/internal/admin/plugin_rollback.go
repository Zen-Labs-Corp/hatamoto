package admin

import (
	"errors"
	"net/http"
	"strings"

	"hatamoto.dev/core/internal/i18n"
)

// pluginVersionsView is the Versions disclosure of one installed plugin (nil: fewer than two kept versions).
type pluginVersionsView struct {
	Plugin string
	Rows   []pluginVersionRow
}

// pluginVersionRow is one kept version in the Versions disclosure; Signer is
// already worded for the owner, Snapshot is the date of its data snapshot
// ("" for none) and Href is the confirm page address.
type pluginVersionRow struct {
	PluginVersion
	Kept, Snapshot, Href string
}

// pluginRollbackData is what the plugin rollback confirm page prints.
type pluginRollbackData struct {
	Plugin, Version, Age, Action, Back, Label string
	HasSnapshot                               bool
	SchemaNote                                string
	Grants                                    string
	// Confirm is the hm/field data of the no-snapshot checkbox.
	Confirm map[string]any
}

// pluginRollbackPath is the confirm page address of plugin name and version sha.
func (a *Admin) pluginRollbackPath(name, sha string) string {
	return a.pluginURL(name, "versions/"+sha+"/rollback")
}

// pluginVersions builds the Versions disclosure of plugin name. It returns nil
// when fewer than two versions are kept or listing failed (logged).
func (a *Admin) pluginVersions(r *http.Request, pk PackageAdmin, name string) *pluginVersionsView {
	vs, err := pk.PluginVersions(r.Context(), name)
	if err != nil {
		if !errors.Is(err, ErrVersionNotKept) {
			a.logger().Error("plugin versions", "plugin", name, "err", err)
		}
		return nil
	}
	if len(vs) < 2 {
		return nil
	}
	view := &pluginVersionsView{Plugin: name}
	for _, v := range vs {
		row := pluginVersionRow{PluginVersion: v, Kept: fmtDate(v.KeptAt), Href: a.pluginRollbackPath(name, v.SHA256)}
		row.Signer = a.T(r, msgThemeVersionsUnsigned)
		if v.Signer != "" {
			row.Signer = a.T(r, msgThemeVersionsSignedBy, i18n.A("signer", v.Signer))
		}
		if !v.SnapshotAt.IsZero() {
			row.Snapshot = a.T(r, msgPluginVersionsSnapAt, i18n.A("date", fmtDate(v.SnapshotAt)))
		}
		view.Rows = append(view.Rows, row)
	}
	return view
}

// pluginVersionNotKept answers a version that is not kept (or a malformed address).
func (a *Admin) pluginVersionNotKept(w http.ResponseWriter, r *http.Request) {
	a.ErrorBack(w, r, http.StatusNotFound, a.T(r, msgPluginVersionsRefusedTitle), a.T(r, msgPluginVersionsNotFound),
		a.adminPath+"/plugins", a.T(r, msgPluginVersionsBack))
}

// pluginRollbackRefused shows a refusal on the way back to the plugin list.
func (a *Admin) pluginRollbackRefused(w http.ResponseWriter, r *http.Request, msg string) {
	a.ErrorBack(w, r, http.StatusUnprocessableEntity, a.T(r, msgPluginVersionsRefusedTitle), msg,
		a.adminPath+"/plugins", a.T(r, msgPluginVersionsBack))
}

// pluginRollbackCheck reads the confirm data for the request's plugin and version
// and answers the failures itself (ok false).
func (a *Admin) pluginRollbackCheck(w http.ResponseWriter, r *http.Request, pk PackageAdmin) (c PluginRollbackCheck, ok bool) {
	name, sha := r.PathValue("name"), r.PathValue("sha")
	if !validSHA(sha) {
		a.pluginVersionNotKept(w, r)
		return c, false
	}
	c, err := pk.PluginRollbackCheck(r.Context(), name, sha)
	var ref *Refusal
	switch {
	case err == nil:
		return c, true
	case errors.As(err, &ref):
		a.pluginRollbackRefused(w, r, ref.Msg)
	case errors.Is(err, ErrVersionNotKept):
		a.pluginVersionNotKept(w, r)
	default:
		a.logger().Error("plugin rollback check", "plugin", name, "err", err)
		a.Error(w, r, http.StatusInternalServerError, a.T(r, msgPluginVersionsRefusedTitle), a.T(r, msgPluginVersionsErrorCheck))
	}
	return c, false
}

// handlePluginRollbackForm shows what rolling back to a kept version does and asks to confirm.
func (a *Admin) handlePluginRollbackForm(w http.ResponseWriter, r *http.Request) {
	pk, ok := a.packageAdmin(w, r)
	if !ok {
		return
	}
	c, ok := a.pluginRollbackCheck(w, r, pk)
	if !ok {
		return
	}
	name, sha := r.PathValue("name"), r.PathValue("sha")
	back := a.adminPath + "/plugins"
	if c.Current {
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	if c.Refused != "" {
		a.pluginRollbackRefused(w, r, a.T(r, msgPluginVersionsRefused, i18n.A("reason", c.Refused)))
		return
	}
	d := pluginRollbackData{
		Plugin: name, Version: c.Version, Back: back, HasSnapshot: c.HasSnapshot, SchemaNote: c.SchemaNote,
		Action: a.pluginRollbackPath(name, sha), Label: a.T(r, msgPluginVersionsSubmit, i18n.A("version", c.Version)),
		Age: fmtDate(c.SnapshotAt), Grants: strings.Join(c.GrantsChange, ", "),
	}
	if !c.HasSnapshot {
		if c.SchemaNote != "" {
			d.SchemaNote = a.T(r, msgPluginVersionsNoSnapNote, i18n.A("note", c.SchemaNote))
		}
		d.Confirm = map[string]any{"ID": "no-snapshot", "Name": "no_snapshot", "Value": "1", "Control": "checkbox",
			"Label": a.T(r, msgPluginVersionsNoSnapConfirm), "Required": true}
	}
	v := a.NewView(w, r, a.T(r, msgPluginVersionsTitle, i18n.A("plugin", name), i18n.A("version", c.Version)))
	v.Crumbs = []Crumb{{Label: "Plugins", Href: back}, {Label: name}}
	v.Data = d
	v.Width = "narrow"
	a.Render(w, r, http.StatusOK, "plugins/rollback", v)
}

// handlePluginRollback rolls the plugin back to a kept version. A version without
// a data snapshot needs the owner's tick.
func (a *Admin) handlePluginRollback(w http.ResponseWriter, r *http.Request) {
	pk, ok := a.packageAdmin(w, r)
	if !ok {
		return
	}
	c, ok := a.pluginRollbackCheck(w, r, pk)
	if !ok {
		return
	}
	name, sha := r.PathValue("name"), r.PathValue("sha")
	noSnapshot := r.PostFormValue("no_snapshot") == "1"
	if !c.HasSnapshot && !noSnapshot {
		a.pluginRollbackRefused(w, r, a.T(r, msgPluginVersionsNoSnapNeeded))
		return
	}
	err := pk.RollbackPlugin(r.Context(), name, sha, noSnapshot)
	var ref *Refusal
	switch {
	case errors.As(err, &ref):
		a.pluginRollbackRefused(w, r, ref.Msg)
		return
	case errors.Is(err, ErrVersionNotKept):
		a.pluginVersionNotKept(w, r)
		return
	case err != nil:
		a.logger().Error("plugin rollback", "plugin", name, "err", err)
		a.Error(w, r, http.StatusInternalServerError, a.T(r, msgPluginVersionsRefusedTitle), a.T(r, msgPluginVersionsErrorRollback))
		return
	}
	a.invalidate(r.Context())
	a.flashT(w, r, "success", msgPluginVersionsDone, i18n.A("plugin", name), i18n.A("version", c.Version))
	http.Redirect(w, r, a.adminPath+"/plugins", http.StatusSeeOther)
}
