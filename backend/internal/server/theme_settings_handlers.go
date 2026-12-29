package server

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"reflect"
	"slices"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/middleware"
	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/pluginhost"
)

// themeManager is the part of *packages.Manager the theme REST routes use.
type themeManager interface {
	Rows(ctx context.Context) ([]packages.Row, error)
	ActiveTheme() string
	ThemeSettingsSchema(ctx context.Context, name string) (jsontext.Value, error)
	ThemeSettings(ctx context.Context, name string) (map[string]any, error)
	SaveThemeSettings(ctx context.Context, name string, values map[string]any) ([]pluginhost.FieldError, error)
}

// themeSettingsHandlers serve the installed-theme list and a theme's setting
// values. Validation, storage and the live reload are the package manager's.
type themeSettingsHandlers struct {
	mgr        func() themeManager // returns nil when the server has no package manager
	logger     *slog.Logger
	invalidate func(context.Context)
	audit      func(r *http.Request, action, target string, detail map[string]any)
}

type themeListItem struct {
	Name        string `json:"name"`
	Version     string `json:"version,omitempty"`
	Active      bool   `json:"active"`
	Builtin     bool   `json:"builtin,omitempty"`
	HasSettings bool   `json:"has_settings"`
}

func mountThemeSettings(r *httpx.Group, h *themeSettingsHandlers) {
	r = r.Group("/themes", middleware.RequireCan(authz.ActionThemeManage))
	r.HandleFunc("GET /", h.handleList)
	r.HandleFunc("GET /{name}/settings", h.handleGetSettings)
	r.HandleFunc("PUT /{name}/settings", h.handlePutSettings)
}

func (s *Server) mountThemeRoutes(r *httpx.Group) {
	mountThemeSettings(r, &themeSettingsHandlers{
		mgr: func() themeManager {
			if s.packages == nil {
				return nil // a literal nil, never a typed-nil interface
			}
			return s.packages
		},
		logger:     s.logger,
		invalidate: s.invalidateSiteSettings,
		audit:      s.restSettingsAudit,
	})
}

// manager answers 503 and returns nil when themes are not available.
func (h *themeSettingsHandlers) manager(w http.ResponseWriter) themeManager {
	m := h.mgr()
	if m == nil {
		writeError(w, http.StatusServiceUnavailable, "theme packages are not available")
	}
	return m
}

// schemaFor loads the theme's settings schema, answering 404 for an unknown
// theme or one without settings.
func (h *themeSettingsHandlers) schemaFor(w http.ResponseWriter, r *http.Request, m themeManager, name string) bool {
	schema, err := m.ThemeSettingsSchema(r.Context(), name)
	switch {
	case errors.Is(err, packages.ErrNotFound):
		writeError(w, http.StatusNotFound, "theme not found")
	case err != nil:
		h.logger.Error("load theme settings schema failed", "theme", name, "err", err)
		writeError(w, http.StatusInternalServerError, "failed to load theme settings")
	case len(schema) == 0:
		writeError(w, http.StatusNotFound, "theme has no settings")
	default:
		return true
	}
	return false
}

func (h *themeSettingsHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	m := h.manager(w)
	if m == nil {
		return
	}
	rows, err := m.Rows(r.Context())
	if err != nil {
		h.logger.Error("list themes failed", "err", err)
		writeError(w, http.StatusInternalServerError, "failed to list themes")
		return
	}
	active := m.ActiveTheme()
	out := []themeListItem{{Name: packages.DefaultTheme, Builtin: true, Active: active == packages.DefaultTheme}}
	for _, row := range rows {
		if row.Kind != packages.KindTheme {
			continue
		}
		out = append(out, themeListItem{
			Name: row.Name, Version: row.Version, Active: row.Name == active,
			HasSettings: themeHasSettings(row.Manifest),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"themes": out})
}

func (h *themeSettingsHandlers) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	m := h.manager(w)
	if m == nil {
		return
	}
	name := r.PathValue("name")
	if !h.schemaFor(w, r, m, name) {
		return
	}
	h.writeValues(w, r, m, name)
}

func (h *themeSettingsHandlers) writeValues(w http.ResponseWriter, r *http.Request, m themeManager, name string) {
	values, err := m.ThemeSettings(r.Context(), name)
	if err != nil {
		h.logger.Error("load theme settings failed", "theme", name, "err", err)
		writeError(w, http.StatusInternalServerError, "failed to load theme settings")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"values": values})
}

func (h *themeSettingsHandlers) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	m := h.manager(w)
	if m == nil {
		return
	}
	var body struct {
		Values map[string]any `json:"values"`
	}
	if err := parseJSON(r, &body); err != nil || body.Values == nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	name := r.PathValue("name")
	if !h.schemaFor(w, r, m, name) {
		return
	}
	prev, err := m.ThemeSettings(r.Context(), name)
	if err != nil {
		h.logger.Error("load theme settings failed", "theme", name, "err", err)
		writeError(w, http.StatusInternalServerError, "failed to load theme settings")
		return
	}
	merged := maps.Clone(prev)
	if merged == nil {
		merged = map[string]any{}
	}
	for k, v := range body.Values {
		if v == nil {
			delete(merged, k) // null removes the stored value; the schema default applies again
			continue
		}
		merged[k] = v
	}
	fields, err := m.SaveThemeSettings(r.Context(), name, merged)
	if err != nil {
		h.logger.Error("save theme settings failed", "theme", name, "err", err)
		writeError(w, http.StatusInternalServerError, "failed to save theme settings")
		return
	}
	if len(fields) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "invalid settings", "fields": themeFieldErrors(fields)})
		return
	}
	h.invalidate(r.Context())
	changed := []string{}
	for k, v := range merged {
		if pv, had := prev[k]; !had || !reflect.DeepEqual(v, pv) {
			changed = append(changed, k)
		}
	}
	for k := range prev {
		if _, kept := merged[k]; !kept {
			changed = append(changed, k) // removed
		}
	}
	slices.Sort(changed)
	h.audit(r, admin.AuditSettingsUpdated, "theme:"+name, map[string]any{"changed": changed})
	h.writeValues(w, r, m, name)
}
