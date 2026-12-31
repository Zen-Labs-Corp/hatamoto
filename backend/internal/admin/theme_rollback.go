package admin

import (
	"errors"
	"net/http"
	"regexp"

	"hatamoto.dev/core/internal/i18n"
)

// themeVersionsView is the Versions disclosure of one installed theme (nil: nothing to show).
type themeVersionsView struct {
	Theme string
	Rows  []themeVersionRow
}

// themeVersionRow is one kept version in the Versions disclosure; Signer is
// already worded for the owner and Href is the confirm page address.
type themeVersionRow struct {
	Version, Kept, Signer, Refused, Href string
	Current                              bool
}

// themeRollbackData is what the rollback confirm page prints.
type themeRollbackData struct {
	Theme, Version, Kept, Current, Action, Back string
	Missing                                     []MissingSection
	SettingsNone                                bool
	// Settings is the radiocard data of the keep or restore choice.
	Settings map[string]any
	Label    string
}

// shaPattern matches the hex digest of a kept archive.
var shaPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// validSHA reports whether s is 64 lowercase hex characters.
func validSHA(s string) bool { return shaPattern.MatchString(s) }

// themeVersions builds the Versions disclosure of theme name. It returns nil
// when fewer than two versions are kept or listing failed (logged).
func (a *Admin) themeVersions(r *http.Request, pk PackageAdmin, name string) *themeVersionsView {
	vs, err := pk.ThemeVersions(r.Context(), name)
	if err != nil {
		if !errors.Is(err, ErrVersionNotKept) {
			a.logger().Error("theme versions", "theme", name, "err", err)
		}
		return nil
	}
	if len(vs) < 2 {
		return nil
	}
	view := &themeVersionsView{Theme: name}
	for _, v := range vs {
		signer := a.T(r, msgThemeVersionsUnsigned)
		if v.Signer != "" {
			signer = a.T(r, msgThemeVersionsSignedBy, i18n.A("signer", v.Signer))
		}
		view.Rows = append(view.Rows, themeVersionRow{
			Version: v.Version, Kept: fmtDate(v.KeptAt), Signer: signer, Refused: v.Refused,
			Href: a.adminPath + "/theme/themes/" + name + "/versions/" + v.SHA256 + "/activate", Current: v.Current,
		})
	}
	return view
}

// themeVersionNotKept answers a version that is not kept (or a malformed address).
func (a *Admin) themeVersionNotKept(w http.ResponseWriter, r *http.Request) {
	a.ErrorBack(w, r, http.StatusNotFound, a.T(r, msgThemeVersionsRefusedTitle), a.T(r, msgThemeVersionsNotFound),
		a.adminPath+"/theme/themes", a.T(r, msgThemeVersionsBack))
}

// handleThemeVersionForm shows what activating a kept version does and asks to confirm.
func (a *Admin) handleThemeVersionForm(w http.ResponseWriter, r *http.Request) {
	pk, ok := a.packageAdmin(w, r)
	if !ok {
		return
	}
	name, sha := r.PathValue("name"), r.PathValue("sha")
	if !validSHA(sha) {
		a.themeVersionNotKept(w, r)
		return
	}
	c, err := pk.ThemeRollbackCheck(r.Context(), name, sha)
	if err != nil {
		var ref *Refusal
		if errors.As(err, &ref) {
			a.ErrorBack(w, r, http.StatusUnprocessableEntity, a.T(r, msgThemeVersionsRefusedTitle), ref.Msg,
				a.adminPath+"/theme/themes", a.T(r, msgThemeVersionsBack))
			return
		}
		if errors.Is(err, ErrVersionNotKept) {
			a.themeVersionNotKept(w, r)
			return
		}
		a.logger().Error("theme rollback check", "theme", name, "err", err)
		a.Error(w, r, http.StatusInternalServerError, a.T(r, msgThemeVersionsRefusedTitle), a.T(r, msgThemeVersionsErrorList))
		return
	}
	back := a.adminPath + "/theme/themes"
	if c.Current {
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	if c.Refused != "" {
		a.ErrorBack(w, r, http.StatusUnprocessableEntity, a.T(r, msgThemeVersionsRefusedTitle),
			a.T(r, msgThemeVersionsRefused, i18n.A("reason", c.Refused)), back, a.T(r, msgThemeVersionsBack))
		return
	}
	current := currentVersion(r, pk, name)
	d := themeRollbackData{
		Theme: name, Version: c.Version, Kept: fmtDate(c.KeptAt), Current: current, Back: back,
		Action:  a.adminPath + "/theme/themes/" + name + "/versions/" + sha + "/activate",
		Missing: c.Missing, SettingsNone: c.SettingsAt.IsZero(),
	}
	items := []map[string]any{{"Value": "keep", "Checked": true,
		"Title": a.T(r, msgThemeVersionsSettingsKeep), "Description": a.T(r, msgThemeVersionsSettingsKeepDesc)}}
	if !c.SettingsAt.IsZero() {
		items = append(items, map[string]any{"Value": "restore",
			"Title":       a.T(r, msgThemeVersionsSettingsRestore, i18n.A("version", c.Version)),
			"Description": a.T(r, msgThemeVersionsSettingsRestoreDesc, i18n.A("date", fmtDate(c.SettingsAt)))})
	}
	d.Settings = map[string]any{"Legend": a.T(r, msgThemeVersionsSettingsLegend), "Name": "settings", "Items": items}
	d.Label = a.T(r, msgThemeVersionsActivateButton, i18n.A("version", c.Version))
	if len(c.Missing) > 0 {
		d.Label = a.T(r, msgThemeVersionsActivateAnyway)
	}
	v := a.NewView(w, r, a.T(r, msgThemeVersionsConfirmTitle, i18n.A("theme", name), i18n.A("version", c.Version)))
	v.Crumbs = a.areaCrumbs("themes", Crumb{Label: name})
	v.Data = d
	v.Width = "narrow"
	a.Render(w, r, http.StatusOK, "settings/themerollback", v)
}

// handleThemeVersionActivate activates a kept version, keeping or restoring its settings.
func (a *Admin) handleThemeVersionActivate(w http.ResponseWriter, r *http.Request) {
	pk, ok := a.packageAdmin(w, r)
	if !ok {
		return
	}
	name, sha := r.PathValue("name"), r.PathValue("sha")
	if !validSHA(sha) {
		a.themeVersionNotKept(w, r)
		return
	}
	err := pk.RollbackTheme(r.Context(), name, sha, r.PostFormValue("settings") == "restore")
	var ref *Refusal
	switch {
	case errors.As(err, &ref):
		a.ErrorBack(w, r, http.StatusUnprocessableEntity, a.T(r, msgThemeVersionsRefusedTitle), ref.Msg,
			a.adminPath+"/theme/themes", a.T(r, msgThemeVersionsBack))
		return
	case errors.Is(err, ErrVersionNotKept):
		a.themeVersionNotKept(w, r)
		return
	case err != nil:
		a.logger().Error("theme rollback", "theme", name, "err", err)
		a.Error(w, r, http.StatusInternalServerError, a.T(r, msgThemeVersionsRefusedTitle), a.T(r, msgThemeVersionsErrorActivate))
		return
	}
	a.invalidate(r.Context())
	a.flashT(w, r, "success", msgThemeVersionsDone, i18n.A("theme", name), i18n.A("version", keptVersion(r, pk, name, sha)))
	http.Redirect(w, r, a.adminPath+"/theme/themes", http.StatusSeeOther)
}

// keptVersion is the version label of the kept archive sha ("" when it cannot be read).
func keptVersion(r *http.Request, pk PackageAdmin, name, sha string) string {
	vs, err := pk.ThemeVersions(r.Context(), name)
	if err != nil {
		return ""
	}
	for _, v := range vs {
		if v.SHA256 == sha {
			return v.Version
		}
	}
	return ""
}

// currentVersion is the version label of the live archive of theme name ("" when unknown).
func currentVersion(r *http.Request, pk PackageAdmin, name string) string {
	vs, err := pk.ThemeVersions(r.Context(), name)
	if err != nil {
		return ""
	}
	for _, v := range vs {
		if v.Current {
			return v.Version
		}
	}
	return ""
}
