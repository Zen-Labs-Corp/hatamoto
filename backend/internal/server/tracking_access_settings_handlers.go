package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"sort"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/middleware"
	"hatamoto.dev/core/internal/siteaccess"
	"hatamoto.dev/core/internal/tags"
)

// trackingStore is tags.Store as the REST tracking routes use it.
type trackingStore interface {
	Get(ctx context.Context) (tags.Settings, error)
	Save(ctx context.Context, s tags.Settings) error
}

// siteAccessStore is the site access gate; siteAccessAdmin's Save also clears the page cache.
type siteAccessStore interface {
	Get(ctx context.Context) (siteaccess.Settings, error)
	Save(ctx context.Context, s siteaccess.Settings) error
}

// trackingAccessHandlers serves Settings > Tracking and Site access over the JSON API
// (owner, or an owner-created write:settings key). Validation is the admin page's:
// tags.Settings.Validate and siteaccess.Apply.
type trackingAccessHandlers struct {
	tracking   trackingStore         // nil: 503
	access     siteAccessStore       // nil: 503
	invalidate func(context.Context) // after a tracking save, as the admin page does
	hash       func(context.Context, string) (string, error)
	audit      func(r *http.Request, action, target string, detail map[string]any)
	logger     *slog.Logger
}

func mountTrackingAccessSettings(r *httpx.Group, h *trackingAccessHandlers) {
	{
		r := r.Group("/settings/tracking", middleware.RequireCan(authz.ActionSettingsManage))
		r.HandleFunc("GET /", h.handleGetTracking)
		r.HandleFunc("PUT /", h.handlePutTracking)
	}
	{
		r := r.Group("/settings/site-access", middleware.RequireCan(authz.ActionSettingsManage))
		r.HandleFunc("GET /", h.handleGetSiteAccess)
		r.HandleFunc("PUT /", h.handlePutSiteAccess)
	}
}

func (s *Server) mountTrackingAccessSettingsRoutes(r *httpx.Group) {
	h := &trackingAccessHandlers{
		logger:     s.logger,
		invalidate: s.invalidateSiteSettings,
		hash:       auth.HashPasswordContext,
		audit:      s.restSettingsAudit,
	}
	// A nil pointer inside an interface would not be a nil interface.
	if s.tagsStore != nil {
		h.tracking = s.tagsStore
	}
	if s.siteConfig != nil {
		h.access = siteAccessAdmin{site: s.siteConfig, purge: s.purgeRendered}
	}
	mountTrackingAccessSettings(r, h)
}

// Wire types. They never embed tags.Settings or siteaccess.Settings: the latter
// has no json tags and holds the password hash, the former holds admin page state.

type trackingResponse struct {
	ExcludeSignedIn bool                        `json:"exclude_signed_in"`
	Vendors         map[string]tags.VendorState `json:"vendors"`
	ExtraHosts      []string                    `json:"extra_hosts"`
}

type trackingVendorPatch struct {
	Enabled    *bool   `json:"enabled"`
	ID         *string `json:"id"`
	Aux        *string `json:"aux"`
	ViaGTM     *bool   `json:"via_gtm"`
	CustomHTML *bool   `json:"custom_html"`
	CustomJS   *bool   `json:"custom_js"`
}

type trackingPut struct {
	ExcludeSignedIn *bool                          `json:"exclude_signed_in"`
	ExtraHosts      *[]string                      `json:"extra_hosts"`
	Vendors         map[string]trackingVendorPatch `json:"vendors"`
}

type siteAccessResponse struct {
	Mode        string `json:"mode"`
	RetryAfter  int    `json:"retry_after"`
	Heading     string `json:"heading"`
	Message     string `json:"message"`
	HasPassword bool   `json:"has_password"`
}

type siteAccessPut struct {
	Mode       *string `json:"mode"`
	RetryAfter *int    `json:"retry_after"`
	Heading    *string `json:"heading"`
	Message    *string `json:"message"`
	Password   *string `json:"password"`
}

type settingsFieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

type settingsValidationBody struct {
	Error  string               `json:"error"`
	Errors []settingsFieldError `json:"errors"`
}

func trackingResponseFrom(s tags.Settings) trackingResponse {
	resp := trackingResponse{ExcludeSignedIn: s.ExcludeSignedIn, Vendors: map[string]tags.VendorState{}, ExtraHosts: []string{}}
	for k, v := range s.Vendors {
		resp.Vendors[k] = v
	}
	resp.ExtraHosts = append(resp.ExtraHosts, s.ExtraHosts...)
	return resp
}

func (h *trackingAccessHandlers) handleGetTracking(w http.ResponseWriter, r *http.Request) {
	if h.tracking == nil {
		writeError(w, http.StatusServiceUnavailable, "tracking settings are not available")
		return
	}
	stored, err := h.tracking.Get(r.Context())
	if err != nil {
		h.logger.Error("tracking settings: load", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load tracking settings")
		return
	}
	writeJSON(w, http.StatusOK, trackingResponseFrom(stored))
}

func (h *trackingAccessHandlers) handlePutTracking(w http.ResponseWriter, r *http.Request) {
	if h.tracking == nil {
		writeError(w, http.StatusServiceUnavailable, "tracking settings are not available")
		return
	}
	var in trackingPut
	if err := parseJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	ctx := r.Context()
	stored, err := h.tracking.Get(ctx)
	if err != nil {
		h.logger.Error("tracking settings: load", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load tracking settings")
		return
	}
	var unknown []string
	for k := range in.Vendors {
		if _, ok := tags.ByID(k); !ok {
			unknown = append(unknown, k)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		errs := make([]tags.FieldError, 0, len(unknown))
		for _, k := range unknown {
			errs = append(errs, tags.FieldError{Field: k, Message: "Unknown tag."})
		}
		writeTrackingInvalid(w, errs)
		return
	}
	next := mergeTracking(stored, in)
	if errs := next.Validate(); len(errs) > 0 {
		writeTrackingInvalid(w, errs)
		return
	}
	if err := h.tracking.Save(ctx, next); err != nil {
		var verr *tags.ValidationError
		if errors.As(err, &verr) {
			writeTrackingInvalid(w, verr.Errors)
			return
		}
		h.logger.Error("tracking settings: save", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to save tracking settings")
		return
	}
	enabled, disabled, changed := tags.Diff(stored, next)
	detail := map[string]any{
		"enabled": enabled, "disabled": disabled, "changed": changed,
		"exclude_signed_in": next.ExcludeSignedIn,
	}
	if !slices.Equal(stored.Normalize().ExtraHosts, next.ExtraHosts) {
		detail["extra_hosts"] = next.ExtraHosts
	}
	if h.audit != nil {
		h.audit(r, "tracking.settings", "tracking", detail)
	}
	if h.invalidate != nil {
		h.invalidate(ctx)
	}
	writeJSON(w, http.StatusOK, trackingResponseFrom(next))
}

// mergeTracking applies the request over stored: every field is optional, and
// the fields of a vendor the request omits keep their stored values.
func mergeTracking(stored tags.Settings, in trackingPut) tags.Settings {
	next := stored
	next.Vendors = make(map[string]tags.VendorState, len(stored.Vendors))
	for k, v := range stored.Vendors {
		next.Vendors[k] = v
	}
	if in.ExcludeSignedIn != nil {
		next.ExcludeSignedIn = *in.ExcludeSignedIn
	}
	if in.ExtraHosts != nil {
		next.ExtraHosts = *in.ExtraHosts
	}
	for k, p := range in.Vendors {
		st := next.Vendors[k]
		if p.Enabled != nil {
			st.Enabled = *p.Enabled
		}
		if p.ID != nil {
			st.ID = *p.ID
		}
		if p.Aux != nil {
			st.Aux = *p.Aux
		}
		if p.ViaGTM != nil {
			st.ViaGTM = *p.ViaGTM
		}
		if p.CustomHTML != nil {
			st.CustomHTML = *p.CustomHTML
		}
		if p.CustomJS != nil {
			st.CustomJS = *p.CustomJS
		}
		next.Vendors[k] = st
	}
	return next.Normalize()
}

func writeTrackingInvalid(w http.ResponseWriter, errs []tags.FieldError) {
	body := settingsValidationBody{Error: "invalid tracking settings", Errors: make([]settingsFieldError, 0, len(errs))}
	for _, e := range errs {
		body.Errors = append(body.Errors, settingsFieldError{Field: e.Field, Message: e.Message})
	}
	writeJSON(w, http.StatusBadRequest, body)
}

func siteAccessResponseFrom(s siteaccess.Settings) siteAccessResponse {
	return siteAccessResponse{
		Mode: string(s.Mode), RetryAfter: s.RetryAfter, Heading: s.Heading, Message: s.Message,
		HasPassword: s.PasswordHash != "",
	}
}

func (h *trackingAccessHandlers) handleGetSiteAccess(w http.ResponseWriter, r *http.Request) {
	if h.access == nil {
		writeError(w, http.StatusServiceUnavailable, "site access settings are not available")
		return
	}
	stored, err := h.access.Get(r.Context())
	if err != nil {
		h.logger.Error("site access settings: load", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load site access settings")
		return
	}
	writeJSON(w, http.StatusOK, siteAccessResponseFrom(stored))
}

func (h *trackingAccessHandlers) handlePutSiteAccess(w http.ResponseWriter, r *http.Request) {
	if h.access == nil {
		writeError(w, http.StatusServiceUnavailable, "site access settings are not available")
		return
	}
	var in siteAccessPut
	if err := parseJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	ctx := r.Context()
	stored, err := h.access.Get(ctx)
	if err != nil {
		h.logger.Error("site access settings: load", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load site access settings")
		return
	}
	c := siteaccess.Change{RetryAfter: in.RetryAfter, Heading: in.Heading, Message: in.Message, Password: in.Password}
	if in.Mode != nil {
		m := siteaccess.Mode(*in.Mode)
		c.Mode = &m
	}
	next, password, errs := siteaccess.Apply(stored, c)
	if len(errs) > 0 {
		body := settingsValidationBody{Error: "invalid site access settings", Errors: make([]settingsFieldError, 0, len(errs))}
		for _, e := range errs {
			body.Errors = append(body.Errors, settingsFieldError{Field: e.Field, Message: e.Message})
		}
		writeJSON(w, http.StatusBadRequest, body)
		return
	}
	if password != "" {
		hash, err := h.hash(ctx, password)
		if err != nil {
			h.logger.Error("site access settings: password hash", "error", err)
			writeError(w, http.StatusInternalServerError, "failed to save site access settings")
			return
		}
		next.PasswordHash, next.Epoch = hash, stored.Epoch+1
	}
	if err := h.access.Save(ctx, next); err != nil {
		h.logger.Error("site access settings: save", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to save site access settings")
		return
	}
	if h.audit != nil {
		h.audit(r, "site-access.change", "site-access", map[string]any{
			"old_mode": string(stored.Mode), "new_mode": string(next.Mode),
			"retry_after": next.RetryAfter, "password_changed": password != "",
		})
	}
	writeJSON(w, http.StatusOK, siteAccessResponseFrom(next))
}
