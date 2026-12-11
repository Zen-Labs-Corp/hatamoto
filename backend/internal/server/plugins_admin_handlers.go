package server

import (
	"encoding/json/jsontext"
	"net/http"
	"time"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/pluginhost"
	"hatamoto.dev/core/internal/render"
	"hatamoto.dev/sdk"
)

// pausedTemplateView is one template the range breaker skips for now.
type pausedTemplateView struct {
	Kind  string    `json:"kind"`
	Name  string    `json:"name"`
	Until time.Time `json:"until"` // UTC
}

// pausedViews maps the render snapshot to the API shape (nil stays nil).
func pausedViews(in []render.PausedTemplate) []pausedTemplateView {
	if len(in) == 0 {
		return nil
	}
	out := make([]pausedTemplateView, len(in))
	for i, p := range in {
		out[i] = pausedTemplateView{Kind: p.Kind, Name: p.Name, Until: p.Until.UTC()}
	}
	return out
}

// pluginView is one item of GET /api/v1/plugins: the load status plus
// manifest metadata the admin UI needs.
type pluginView struct {
	Name           string         `json:"name"`
	Loaded         bool           `json:"loaded"`
	Error          string         `json:"error,omitempty"`
	Hooks          []string       `json:"hooks"`
	Version        string         `json:"version,omitempty"`
	SDK            string         `json:"sdk,omitempty"`
	Description    string         `json:"description,omitempty"`
	AllowedHosts   []string       `json:"allowed_hosts,omitempty"`
	SettingsSchema jsontext.Value `json:"settings_schema,omitzero"`
	// Capabilities: what the manifest requests, what the owner granted, and
	// what the plugin exposes.
	Permissions []string      `json:"permissions"`
	Granted     []string      `json:"granted"`
	Routes      []routeView   `json:"routes,omitempty"`
	Cron        []sdk.CronJob `json:"cron,omitempty"`
	Cookies     []string      `json:"cookies,omitempty"`
	// RedirectPaths are the exact public paths it may answer with a redirect
	// (request.redirect).
	RedirectPaths []string `json:"redirect_paths,omitempty"`
	// SharesIdentity: an access provider that shares the visitor's identity with
	// other plugins (manifest shares_identity).
	SharesIdentity bool `json:"shares_identity,omitzero"`
	// RequestHeaders are the extra request headers its routes receive.
	RequestHeaders []string `json:"request_headers,omitempty"`
	// omitzero: a declared empty "csp":{} is still listed, as before.
	CSP       *sdk.CSP `json:"csp,omitzero"`
	Funcs     []string `json:"funcs,omitempty"`
	DataError string   `json:"data_error,omitempty"`
	// TemplatesRefused lists the sections and partials that are not registered,
	// each with its reason.
	TemplatesRefused []string `json:"templates_refused,omitempty"`
	// TemplatesPaused lists the templates paused by the range breaker, with
	// the time each is tried again.
	TemplatesPaused  []pausedTemplateView `json:"templates_paused,omitempty"`
	TempFileLimitOff bool                 `json:"temp_file_limit_off,omitempty"`
}

// routeView is sdk.Route as listed: omitzero keeps "public" absent on a
// non-public route (omitempty would write false).
type routeView struct {
	Method string   `json:"method"`
	Path   string   `json:"path"`
	Public bool     `json:"public,omitzero"`
	Roles  []string `json:"roles,omitempty"`
}

// pluginStatuses returns the load results of the plugin runtime (none before
// plugins are set up).
func (s *Server) pluginStatuses() []pluginhost.Status {
	switch {
	case s.pluginStatusFn != nil:
		return s.pluginStatusFn()
	case s.plugins != nil:
		return s.plugins.Statuses()
	}
	return nil
}

func (s *Server) pluginViews() []pluginView {
	var views []pluginView
	for _, st := range s.pluginStatuses() {
		m := st.Manifest
		v := pluginView{
			Name: st.Name, Loaded: st.Loaded, Error: st.Error, Hooks: st.Hooks,
			Version: m.Version, SDK: m.SDK, Description: m.Description, AllowedHosts: m.AllowedHosts,
			Permissions: m.Asked(), Cron: m.Cron,
			Cookies: m.Cookies, SharesIdentity: m.SharesIdentity && m.AccessProvider, RedirectPaths: m.RedirectPaths, RequestHeaders: m.RequestHeaders, CSP: m.CSP, Funcs: m.Funcs, DataError: st.DataError, TempFileLimitOff: st.TempFileLimitOff,
			TemplatesRefused: render.PluginTemplatesRefused(st.Name),
			TemplatesPaused:  pausedViews(render.PluginTemplatesPaused(st.Name)),
		}
		for _, r := range m.Routes {
			v.Routes = append(v.Routes, routeView(r))
		}
		if s.plugins != nil {
			v.Granted = s.plugins.Grants().Granted(st.Name)
		}
		// Invalid JSON would make the whole list response fail to encode.
		if jsonx.Valid(m.SettingsSchema) {
			v.SettingsSchema = m.SettingsSchema
		}
		views = append(views, v)
	}
	return views
}

// handleListPlugins returns every plugin found in the plugin directory with
// its load status and manifest metadata. Mounted at GET /api/v1/plugins
// (owner role enforced in server_core.go).
//
// Response shape:
//
//	{"public_objects"?: [...], "public_objects_allowed"?: bool,
//	 "plugins": [{name, loaded, error?, hooks[], version, sdk, description,
//	  allowed_hosts?, settings_schema?, permissions[], granted[], routes?,
//	  cron?, cookies?, funcs?, data_error?, templates_refused?, templates_paused?}]}
//
// Order: load order (plugin directory names, sorted).
func (s *Server) handleListPlugins(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"plugins": s.pluginViews()}
	if s.pluginDB != nil {
		// Objects PUBLIC can use that the application role cannot close: while
		// any exist, db.* is refused (unless the operator accepted the risk).
		if objs, err := s.pluginDB.PublicObjects(r.Context()); err == nil && len(objs) > 0 {
			out["public_objects"] = objs
			out["public_objects_allowed"] = s.pluginDB.AllowPublicObjects
		}
	}
	writeJSON(w, http.StatusOK, out)
}
