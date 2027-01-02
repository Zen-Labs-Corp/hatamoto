package admin

import (
	"encoding/json/jsontext"
	"fmt"
	"html/template"
	"net/http"
	"os"
	"strconv"
	"strings"

	"hatamoto.dev/core/internal/admin/schemaform"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/siteconfig"
)

const embedsPath = "/settings/embeds"

func (a *Admin) mountEmbedSettings(owner *httpx.Group) {
	owner.HandleFunc("GET "+embedsPath, a.handleEmbeds)
	owner.HandleFunc("POST "+embedsPath, a.handleEmbedsSave)
}

// embedsSchema is the form of the provider list: one repeater row per rule.
var embedsSchema = jsontext.Value(`{"type":"object","properties":{"providers":{"type":"array","title":"Providers","items":{"type":"object","properties":{
"name":{"type":"string","title":"Provider"},
"link":{"type":"string","title":"Link pattern"},
"player":{"type":"string","title":"Player address"},
"enabled":{"type":"boolean","title":"On"}},"required":["name","player"]}}}}`)

type embedsData struct {
	Summary []ui.FieldError
	Form    template.HTML
	// EnvHosts are the hosts HATAMOTO_EMBED_HOSTS adds on top of the providers.
	EnvHosts string
}

func embedValues(list []entity.EmbedProvider) map[string]any {
	items := make([]any, 0, len(list))
	for _, p := range list {
		items = append(items, map[string]any{"name": p.Name, "link": p.Link, "player": p.Player, "enabled": p.Enabled})
	}
	return map[string]any{"providers": items}
}

// embedList reads the decoded repeater rows back into providers.
func embedList(vals map[string]any) []entity.EmbedProvider {
	rows, _ := vals["providers"].([]any)
	list := make([]entity.EmbedProvider, 0, len(rows))
	for _, row := range rows {
		m, _ := row.(map[string]any)
		str := func(k string) string { s, _ := m[k].(string); return strings.TrimSpace(s) }
		on, _ := m["enabled"].(bool)
		list = append(list, entity.EmbedProvider{Name: str("name"), Link: str("link"), Player: str("player"), Enabled: on})
	}
	return list
}

func (a *Admin) handleEmbeds(w http.ResponseWriter, r *http.Request) {
	cfg, ok := a.embedsConfig(w, r)
	if !ok {
		return
	}
	a.renderEmbeds(w, r, http.StatusOK, embedValues(siteconfig.ParseEmbedProviders(cfg.ThemeExtra)), nil, "")
}

func (a *Admin) handleEmbedsSave(w http.ResponseWriter, r *http.Request) {
	cfg, ok := a.embedsConfig(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		a.Error(w, r, http.StatusBadRequest, "Bad request", "The form could not be read.")
		return
	}
	prev := embedValues(siteconfig.ParseEmbedProviders(cfg.ThemeExtra))
	vals, errs := schemaform.Decode(embedsSchema, r.PostForm, prev, schemaform.Options{})
	open := openAfterAdd(r.PostForm, "", vals)
	if schemaform.Structural(r.PostForm) {
		a.renderEmbeds(w, r, http.StatusOK, vals, nil, open)
		return
	}
	list := embedList(vals)
	if errs == nil {
		errs = schemaform.Errors{}
	}
	if len(list) > entity.MaxEmbedProviders {
		errs["providers"] = append(errs["providers"], fmt.Sprintf("Keep at most %d providers.", entity.MaxEmbedProviders))
	}
	for i, p := range list {
		for field, msg := range entity.ValidateEmbedProvider(p) {
			key := "providers." + strconv.Itoa(i) + "." + field
			if len(errs[key]) == 0 {
				errs[key] = []string{msg}
			}
		}
	}
	if len(errs) > 0 {
		a.renderEmbeds(w, r, http.StatusUnprocessableEntity, vals, errs, open)
		return
	}
	raw, err := siteconfig.MarshalEmbedProviders(list)
	if err == nil {
		err = a.deps.Site.PatchThemeExtra(r.Context(), siteconfig.EmbedProvidersKey, raw)
	}
	if err != nil {
		a.logger().Error("embed settings save", "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The embed providers could not be saved.")
		return
	}
	entity.SetEmbedProviders(list)
	names := make([]string, 0, len(list))
	for _, p := range list {
		names = append(names, p.Name)
	}
	a.audit(r, AuditSettingsUpdated, "embeds", map[string]any{"providers": names})
	if a.deps.Invalidate != nil {
		a.deps.Invalidate(r.Context())
	}
	a.SetFlash(w, r, "success", "Embed providers saved.")
	http.Redirect(w, r, a.adminPath+embedsPath, http.StatusSeeOther)
}

// embedsConfig loads the site settings; it answers the request itself on failure.
func (a *Admin) embedsConfig(w http.ResponseWriter, r *http.Request) (*siteconfig.Config, bool) {
	if a.deps.Site == nil {
		a.unavailable(w, r, "Embeds")
		return nil, false
	}
	cfg, err := a.loadSite(r.Context())
	if err != nil {
		a.logger().Error("embed settings", "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The embed providers could not be loaded.")
		return nil, false
	}
	return cfg, true
}

func (a *Admin) renderEmbeds(w http.ResponseWriter, r *http.Request, status int, vals map[string]any, errs schemaform.Errors, open string) {
	form, err := schemaform.Render(embedsSchema, vals, schemaform.Options{AddIcon: plusIcon(), Errors: errs, OpenPath: open,
		UI: map[string]schemaform.UIHint{
			"providers.link":   {Help: "The address an author pastes, for example https://vimeo.com/{id}."},
			"providers.player": {Help: "Where the player lives. Must be https on its own host, with the same placeholders as the link."},
		}})
	if err != nil {
		a.logger().Error("embed settings render", "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The embed providers could not be shown.")
		return
	}
	d := embedsData{Form: form, EnvHosts: strings.TrimSpace(os.Getenv(entity.EmbedHostsEnv))}
	d.Summary = formErrors(adminEnglish(), "", errs)
	view := a.NewView(w, r, "Embeds")
	view.Section, view.Tab = "embeds", "embeds"
	view.Width = "narrow"
	view.Data = d
	a.Render(w, r, status, "settings/embeds", view)
}
