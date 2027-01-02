package admin

import (
	"encoding/json/jsontext"
	"net/http"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/siteconfig"
)

// mountURLSettings registers the save of the General page's URLs card.
func (a *Admin) mountURLSettings(owner *httpx.Group) {
	owner.HandleFunc("POST /settings/general/urls", a.handleURLsSave)
}

// urlsData is the URLs card of the General page.
type urlsData struct {
	Cards []ui.RadioCardItem
	Error string
	// LegacyWP is the "Forward old WordPress addresses" switch (the
	// legacy_wp_redirects site setting).
	LegacyWP bool
}

// urlsCards are the two address forms, the saved one checked.
func urlsCards(l i18n.Localizer, on bool) []ui.RadioCardItem {
	return []ui.RadioCardItem{
		{Value: "off", Title: l.T(msgGeneralSlashOff), Description: l.T(msgGeneralSlashOffDesc), Checked: !on, Tag: &ui.Badge{Label: l.T(msgCommonDefault), Kind: "neutral"}},
		{Value: "on", Title: l.T(msgGeneralSlashOn), Description: l.T(msgGeneralSlashOnDesc), Checked: on},
	}
}

func (a *Admin) handleURLsSave(w http.ResponseWriter, r *http.Request) {
	l := a.requestLocalizer(r)
	var on bool
	switch r.PostFormValue("trailing_slash") {
	case "on":
		on = true
	case "off":
	default:
		a.renderGeneral(w, r, http.StatusUnprocessableEntity, generalData{URLs: &urlsData{Error: l.T(msgGeneralErrSlash)}})
		return
	}
	// The switch posts "on" or "off"; a form without it leaves the setting alone.
	var legacy *bool
	switch r.PostFormValue("legacy_wp_redirects") {
	case "on":
		v := true
		legacy = &v
	case "off":
		v := false
		legacy = &v
	}
	cfg, err := a.loadSite(r.Context())
	if err != nil {
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgGeneralLoadFail)
		return
	}
	var changed []string
	if legacy != nil && cfg.LegacyWPRedirects != *legacy {
		if _, err := a.deps.Site.Update(r.Context(), siteconfig.UpdateInput{LegacyWPRedirects: legacy}); err != nil {
			a.logger().Error("save url settings failed", "err", err)
			a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgGeneralURLsSaveFail)
			return
		}
		changed = append(changed, "legacy_wp_redirects")
	}
	if cfg.TrailingSlash() != on {
		raw := jsontext.Value("false")
		if on {
			raw = jsontext.Value("true")
		}
		if err := a.deps.Site.PatchThemeExtra(r.Context(), siteconfig.TrailingSlashKey, raw); err != nil {
			a.logger().Error("save url settings failed", "err", err)
			a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgGeneralURLsSaveFail)
			return
		}
		changed = append(changed, "trailing_slash")
	}
	if len(changed) > 0 {
		a.invalidate(r.Context())
		a.audit(r, AuditSettingsUpdated, "urls", map[string]any{"changed": changed})
	}
	a.flashT(w, r, "success", msgGeneralURLsSaved)
	http.Redirect(w, r, a.adminPath+"/settings/general#urls", http.StatusSeeOther)
}
