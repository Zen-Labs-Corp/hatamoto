package server

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin"
	"hatamoto.dev/core/internal/bizprofile"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/middleware"
	"hatamoto.dev/core/internal/siteconfig"
)

// siteSettingsStore is the slice of siteconfig.Store the admin settings
// handlers use.
type siteSettingsStore interface {
	Get(ctx context.Context) (*siteconfig.Config, error)
	Update(ctx context.Context, in siteconfig.UpdateInput) (*siteconfig.Config, error)
	SetLocaleProfile(ctx context.Context, tag string, raw jsontext.Value) error
}

// siteSettingsHandlers serves the owner-only site settings admin API: site
// name, branding, homepage, notifications and theme tokens, all stored in the
// singleton hatamoto_site_config row the public renderer reads.
type siteSettingsHandlers struct {
	store      siteSettingsStore
	logger     *slog.Logger
	invalidate func(context.Context)
	// checkLocales validates the locale list against the running site (see
	// Server.checkLocaleSegments); nil runs the pure rules only.
	checkLocales func(context.Context, []string) error
	// apiPrefix is the public API prefix ("" = none); entry paths may not sit under it.
	apiPrefix string
	// audit records a successful save as the signed-in caller; nil writes nothing.
	audit func(r *http.Request, action, target string, detail map[string]any)
}

// siteSettingsResponse is the wire shape of GET/PATCH /settings/site.
type siteSettingsResponse struct {
	Name              string `json:"name"`
	LogoURL           string `json:"logo_url"`
	FaviconURL        string `json:"favicon_url"`
	PrimaryColor      string `json:"primary_color"`
	CustomDomain      string `json:"custom_domain"`
	NotificationEmail string `json:"notification_email"`
	Timezone          string `json:"timezone"`
	Language          string `json:"language"`
	// Locales is the ordered public locale list (empty: a single-locale site);
	// the default locale is Language. PrefixAll puts the default locale under
	// its own segment too, XDefaultLocale is the hreflang x-default ("" = the
	// first live copy).
	Locales        []siteconfig.LocaleEntry `json:"locales"`
	PrefixAll      bool                     `json:"prefix_all"`
	XDefaultLocale string                   `json:"x_default_locale"`
	// VisitorEntry is the "send visitors of / to their locale" setting; absent
	// while it is unset, so the response of a site that never used it is unchanged.
	VisitorEntry *siteconfig.VisitorEntry `json:"visitor_entry,omitempty"`
	// SitemapNaming is "group" (default) or "legacy" (see siteconfig.Config).
	SitemapNaming     string                 `json:"sitemap_naming"`
	Phone             string                 `json:"phone"`
	BusinessHours     string                 `json:"business_hours"`
	Address           siteAddress            `json:"address"`
	LegacyWPRedirects bool                   `json:"legacy_wp_redirects"`
	HomepageEntityID  *uuid.UUID             `json:"homepage_entity_id,omitempty"`
	ThemeConfig       siteconfig.ThemeConfig `json:"theme_config"`
	UpdatedAt         time.Time              `json:"updated_at"`
	// BusinessProfile is the default locale's business details and LocaleProfiles the
	// other locales' cards keyed by tag; both are objects, empty when unset.
	BusinessProfile jsontext.Value            `json:"business_profile"`
	LocaleProfiles  map[string]jsontext.Value `json:"locale_profiles"`
}

// siteSettingsPatch is the PATCH body; omitted (null) fields are unchanged.
type siteSettingsPatch struct {
	Name              *string                   `json:"name"`
	LogoURL           *string                   `json:"logo_url"`
	FaviconURL        *string                   `json:"favicon_url"`
	PrimaryColor      *string                   `json:"primary_color"`
	CustomDomain      *string                   `json:"custom_domain"`
	NotificationEmail *string                   `json:"notification_email"`
	Timezone          *string                   `json:"timezone"`
	Language          *string                   `json:"language"`
	Locales           *[]siteconfig.LocaleEntry `json:"locales"`
	PrefixAll         *bool                     `json:"prefix_all"`
	XDefaultLocale    *string                   `json:"x_default_locale"`
	VisitorEntry      *siteconfig.VisitorEntry  `json:"visitor_entry"`
	SitemapNaming     *string                   `json:"sitemap_naming"`
	Phone             *string                   `json:"phone"`
	BusinessHours     *string                   `json:"business_hours"`
	Address           *siteAddress              `json:"address"`
	LegacyWPRedirects *bool                     `json:"legacy_wp_redirects"`
	HomepageEntityID  *uuid.UUID                `json:"homepage_entity_id"`
	// BusinessProfile replaces the default locale's business; LocaleProfiles
	// replaces (object) or deletes (null) the cards of the other locales. Raw so null is visible.
	BusinessProfile jsontext.Value            `json:"business_profile"`
	LocaleProfiles  map[string]jsontext.Value `json:"locale_profiles"`
}

// siteAddress is the business postal address (stored as JSON in
// hatamoto_site_config.postal_address, used by the Organization JSON-LD).
type siteAddress struct {
	Street     string `json:"street"`
	City       string `json:"city"`
	State      string `json:"state"`
	PostalCode string `json:"postal_code"`
	Country    string `json:"country"`
}

const (
	maxContactFieldLen = 200
	maxPhoneLen        = 50
)

// valid reports whether every address field fits.
func (a siteAddress) valid() bool {
	for _, f := range []string{a.Street, a.City, a.State, a.PostalCode, a.Country} {
		if utf8.RuneCountInString(f) > maxContactFieldLen {
			return false
		}
	}
	return true
}

// canonicalLanguage validates a BCP 47 tag and returns it in canonical case
// ("en-au" -> "en-AU").
func canonicalLanguage(v string) (string, bool) {
	tag, err := entity.NormalizeLocale(v)
	return tag, err == nil
}

func mountSiteSettings(r *httpx.Group, h *siteSettingsHandlers) {
	{
		r := r.Group("/settings/site", middleware.RequireCan(authz.ActionSettingsManage))
		r.HandleFunc("GET /", h.handleGet)
		r.HandleFunc("PATCH /", h.handlePatch)
		r.HandleFunc("GET /theme", h.handleGetTheme)
		r.HandleFunc("PUT /theme", h.handlePutTheme)
	}
}

func (s *Server) mountSiteSettingsRoutes(r *httpx.Group) {
	mountSiteSettings(r, &siteSettingsHandlers{
		store:      s.siteConfig,
		logger:     s.logger,
		invalidate: s.invalidateSiteSettings,

		checkLocales: s.checkLocaleSegments,
		apiPrefix:    s.publicAPIPrefix(),
		audit:        s.restSettingsAudit,
	})
}

// invalidateSiteSettings runs after site settings changed, also when they were
// written with raw SQL (the locale conversion), so the cached site config goes
// first, with the plugin site.info cache. The URL registry reads the time zone for {month} and {day} and the
// locale set, so it is rebuilt before the pages: pages rendered after the purge
// must not cache URLs from the old settings.
func (s *Server) invalidateSiteSettings(ctx context.Context) {
	if s.siteConfig != nil {
		s.siteConfig.Invalidate()
	}
	if s.entityService != nil {
		s.entityService.URLRegistry().Invalidate()
	}
	// After the registry: Info reads its locales and URL patterns, so a load
	// that starts earlier would cache the old ones.
	if s.pluginSiteInfo != nil {
		s.pluginSiteInfo.Invalidate()
	}
	// The static origin S derives from the Site URL, so it is read fresh.
	s.refreshStaticHosting(ctx)
	s.invalidateRendered(ctx)
	s.staticTrigger.Notify("settings", true)
}

func (h *siteSettingsHandlers) responseFrom(cfg *siteconfig.Config) siteSettingsResponse {
	resp := siteSettingsFrom(cfg)
	site, cards, err := profilesFrom(cfg)
	if err != nil {
		h.logger.Error("site settings: parse business profile", "error", err)
	}
	resp.BusinessProfile = profileJSON(site)
	resp.LocaleProfiles = make(map[string]jsontext.Value, len(cards))
	def := normalisedTag(siteLanguage(cfg))
	for tag, card := range cards {
		if normalisedTag(tag) == def {
			continue // a leftover card of the default locale: its business is business_profile
		}
		resp.LocaleProfiles[tag] = profileJSON(card)
	}
	return resp
}

func siteSettingsFrom(cfg *siteconfig.Config) siteSettingsResponse {
	resp := siteSettingsResponse{
		Name:              cfg.CompanyName,
		LogoURL:           cfg.LogoURL,
		FaviconURL:        cfg.FaviconURL,
		PrimaryColor:      cfg.PrimaryColor,
		CustomDomain:      cfg.CustomDomain,
		NotificationEmail: cfg.NotificationEmail,
		Timezone:          cfg.Timezone,
		Language:          siteLanguage(cfg),
		Locales:           append([]siteconfig.LocaleEntry{}, cfg.Locales...),
		PrefixAll:         cfg.PrefixAll,
		XDefaultLocale:    cfg.XDefaultLocale,
		SitemapNaming:     cmp.Or(cfg.SitemapNaming, "group"),
		Phone:             cfg.Phone,
		BusinessHours:     cfg.BusinessHours,
		Address:           siteAddress(postalAddress(cfg.PostalAddress)),
		LegacyWPRedirects: cfg.LegacyWPRedirects,
		ThemeConfig:       effectiveTheme(cfg),
		UpdatedAt:         cfg.UpdatedAt,
	}
	if cfg.HomepageEntityID != uuid.Nil {
		id := cfg.HomepageEntityID
		resp.HomepageEntityID = &id
	}
	if !reflect.DeepEqual(cfg.VisitorEntry, siteconfig.VisitorEntry{}) {
		ve := cfg.VisitorEntry
		resp.VisitorEntry = &ve
	}
	return resp
}

func (h *siteSettingsHandlers) handleGet(w http.ResponseWriter, r *http.Request) {
	cfg, err := h.store.Get(r.Context())
	if err != nil {
		h.logger.Error("site settings: load", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load site settings")
		return
	}
	writeJSON(w, http.StatusOK, h.responseFrom(cfg))
}

func (h *siteSettingsHandlers) handlePatch(w http.ResponseWriter, r *http.Request) {
	var in siteSettingsPatch
	if err := parseJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if in.LogoURL != nil && !validSiteURL(*in.LogoURL) {
		writeError(w, http.StatusBadRequest, "invalid logo_url: must be an http(s), relative or protocol-relative URL")
		return
	}
	if in.FaviconURL != nil && !validSiteURL(*in.FaviconURL) {
		writeError(w, http.StatusBadRequest, "invalid favicon_url: must be an http(s), relative or protocol-relative URL")
		return
	}
	// Trim as the admin form does, so " www.example.com" is the same value on both.
	if in.CustomDomain != nil {
		v := strings.TrimSpace(*in.CustomDomain)
		in.CustomDomain = &v
	}
	if in.NotificationEmail != nil {
		v := strings.TrimSpace(*in.NotificationEmail)
		in.NotificationEmail = &v
	}
	if in.CustomDomain != nil && !siteconfig.ValidCustomDomain(*in.CustomDomain) {
		writeError(w, http.StatusBadRequest, "invalid custom_domain: use a bare domain such as www.example.com")
		return
	}
	if in.NotificationEmail != nil && !siteconfig.ValidNotificationEmail(*in.NotificationEmail) {
		writeError(w, http.StatusBadRequest, "invalid notification_email: use one email address")
		return
	}
	if in.PrimaryColor != nil && !validColor(*in.PrimaryColor) {
		writeError(w, http.StatusBadRequest, "invalid primary_color")
		return
	}
	if in.SitemapNaming != nil && *in.SitemapNaming != "group" && *in.SitemapNaming != "legacy" {
		writeError(w, http.StatusBadRequest, "invalid sitemap_naming: use group or legacy")
		return
	}
	update := siteconfig.UpdateInput{
		SitemapNaming:     in.SitemapNaming,
		CompanyName:       in.Name,
		LogoURL:           in.LogoURL,
		FaviconURL:        in.FaviconURL,
		PrimaryColor:      in.PrimaryColor,
		CustomDomain:      in.CustomDomain,
		NotificationEmail: in.NotificationEmail,
		Timezone:          in.Timezone,
		HomepageEntityID:  in.HomepageEntityID,
		Phone:             in.Phone,
		BusinessHours:     in.BusinessHours,
		LegacyWPRedirects: in.LegacyWPRedirects,
	}
	if in.Language != nil {
		lang, ok := canonicalLanguage(*in.Language)
		if !ok {
			writeError(w, http.StatusBadRequest, "invalid language: use a BCP 47 tag such as en or en-AU")
			return
		}
		update.Language = &lang
	}
	if in.Locales != nil || in.PrefixAll != nil || in.XDefaultLocale != nil || in.Language != nil {
		if !h.applyLocales(w, r, &in, &update) {
			return
		}
	}
	if in.VisitorEntry != nil && !h.applyVisitorEntry(w, r, &in, &update) {
		return
	}
	if in.SitemapNaming != nil && *in.SitemapNaming == "legacy" {
		entries := update.Locales
		if entries == nil {
			cfg, err := h.store.Get(r.Context())
			if err != nil {
				h.logger.Error("site settings: load", "error", err)
				writeError(w, http.StatusInternalServerError, "failed to update site settings")
				return
			}
			entries = &cfg.Locales
		}
		if seg := siteconfig.SitemapFileSegment(*entries); seg != "" {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid sitemap_naming: the locale segment %q is also a sitemap file name (sitemap-%s.xml). Rename that segment first, or keep group", seg, seg))
			return
		}
	}
	if in.Phone != nil && utf8.RuneCountInString(*in.Phone) > maxPhoneLen ||
		in.BusinessHours != nil && utf8.RuneCountInString(*in.BusinessHours) > maxContactFieldLen {
		writeError(w, http.StatusBadRequest, "phone or business_hours too long")
		return
	}
	if in.Address != nil {
		if !in.Address.valid() {
			writeError(w, http.StatusBadRequest, "address field too long")
			return
		}
		raw, err := jsonx.Marshal(in.Address)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid address")
			return
		}
		update.PostalAddress = raw
	}
	var profiles *profileWrite
	if in.BusinessProfile != nil || in.LocaleProfiles != nil {
		def, locales, stored, ok := h.localesAfter(w, r, update)
		if !ok {
			return
		}
		var fields map[string]string
		var msg string
		if profiles, fields, msg = prepareProfiles(&in, def, locales, stored); msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		} else if fields != nil {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "validation failed", "fields": fields})
			return
		}
		update.BusinessProfile = profiles.site
	}
	cfg, err := h.store.Update(r.Context(), update)
	if err != nil {
		h.logger.Error("site settings: update", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to update site settings")
		return
	}
	if profiles != nil && len(profiles.cards) > 0 {
		for _, tag := range profiles.sortedTags() {
			if err := h.store.SetLocaleProfile(r.Context(), tag, profiles.cards[tag]); err != nil {
				h.logger.Error("site settings: update locale profile", "locale", tag, "error", err)
				h.invalidate(r.Context())
				writeError(w, http.StatusInternalServerError, "failed to update site settings")
				return
			}
		}
		if cfg, err = h.store.Get(r.Context()); err != nil {
			h.logger.Error("site settings: load", "error", err)
			h.invalidate(r.Context())
			writeError(w, http.StatusInternalServerError, "failed to update site settings")
			return
		}
	}
	h.invalidate(r.Context())
	h.auditSaved(r, admin.AuditSettingsUpdated, "site", restSettingsAuditPatchKeys(&in))
	writeJSON(w, http.StatusOK, h.responseFrom(cfg))
}

// auditSaved records a save by the names of the fields it set. Values stay out
// of the log.
func (h *siteSettingsHandlers) auditSaved(r *http.Request, action, target string, changed []string) {
	if h.audit != nil {
		h.audit(r, action, target, map[string]any{"changed": changed})
	}
}

// localesAfter returns the default locale and the locale list the site will
// have once update is written: the new values when set, else the stored ones.
func (h *siteSettingsHandlers) localesAfter(w http.ResponseWriter, r *http.Request, update siteconfig.UpdateInput) (string, []siteconfig.LocaleEntry, map[string]bool, bool) {
	cfg, err := h.store.Get(r.Context())
	if err != nil {
		h.logger.Error("site settings: load", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to update site settings")
		return "", nil, nil, false
	}
	def := siteLanguage(cfg)
	if update.Language != nil {
		def = *update.Language
	}
	// A card that is stored but whose locale is gone can still be deleted.
	stored := map[string]bool{}
	if cards, err := bizprofile.ParseLocales(cfg.LocaleProfiles); err == nil {
		for tag := range cards {
			stored[tag] = true
		}
	}
	if update.Locales != nil {
		return def, *update.Locales, stored, true
	}
	return def, cfg.Locales, stored, true
}

func (h *siteSettingsHandlers) handleGetTheme(w http.ResponseWriter, r *http.Request) {
	cfg, err := h.store.Get(r.Context())
	if err != nil {
		h.logger.Error("site settings: load theme", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load theme")
		return
	}
	writeJSON(w, http.StatusOK, effectiveTheme(cfg))
}

// handlePutTheme merges the sent top-level theme keys on the stored
// theme_extra object. Keys that are not sent (headerCta, socialLinks and any
// other extras) are preserved.
func (h *siteSettingsHandlers) handlePutTheme(w http.ResponseWriter, r *http.Request) {
	var sent map[string]jsontext.Value
	if err := parseJSON(r, &sent); err != nil || sent == nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := validateThemePayload(sent); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	cfg, err := h.store.Get(r.Context())
	if err != nil {
		h.logger.Error("site settings: load theme", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to update theme")
		return
	}
	merged := map[string]jsontext.Value{}
	if len(cfg.ThemeExtra) > 0 {
		_ = jsonx.Unmarshal(cfg.ThemeExtra, &merged, jsonx.Stored)
	}
	for k, v := range sent {
		merged[k] = v
	}
	// colors.primary lives only in the primary_color column (the Branding
	// field), never in the blob, so there is a single source of truth.
	primary := extractPrimary(merged)
	raw, err := jsonx.Marshal(merged)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid theme config")
		return
	}
	updated, err := h.store.Update(r.Context(), siteconfig.UpdateInput{ThemeExtra: raw, PrimaryColor: primary})
	if err != nil {
		h.logger.Error("site settings: update theme", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to update theme")
		return
	}
	h.invalidate(r.Context())
	h.auditSaved(r, admin.AuditSettingsUpdated, "site-theme", slices.Sorted(maps.Keys(sent)))
	writeJSON(w, http.StatusOK, effectiveTheme(updated))
}

// extractPrimary removes colors.primary from merged["colors"] and returns it
// for the primary_color column. A primary sent in this request replaces the
// stored colors object; a legacy primary left in the blob is migrated. Nil when
// there is none.
func extractPrimary(merged map[string]jsontext.Value) *string {
	raw, ok := merged["colors"]
	if !ok {
		return nil
	}
	var colors map[string]jsontext.Value
	if jsonx.Unmarshal(raw, &colors, jsonx.Stored) != nil || colors == nil {
		return nil
	}
	var primary *string
	if p, ok := colors["primary"]; ok {
		var v string
		if jsonx.Unmarshal(p, &v, jsonx.Stored) == nil && v != "" {
			primary = &v
		}
		delete(colors, "primary")
	}
	if b, err := jsonx.Marshal(colors); err == nil {
		merged["colors"] = b
	}
	return primary
}

// restSettingsAuditEvent builds the audit event of a REST settings save: an API
// key is recorded as the key (kind api_key, key id), a session as the user.
func restSettingsAuditEvent(r *http.Request, action, target string, detail map[string]any) (admin.AuditEvent, bool) {
	detail["via"] = "api"
	e := admin.AuditEvent{
		Action: action, Target: target, Detail: detail,
		IP: middleware.GetClientIP(r), UserAgent: r.UserAgent(), RequestID: r.Header.Get("X-Request-ID"),
	}
	if a, ok := restAuditActor(r); ok && a.KeyID != "" {
		e.ActorID, e.Actor, e.ActorKind, e.KeyID = a.ID, a.Name, a.Kind, a.KeyID
		return e, true
	}
	claims, ok := middleware.GetClaims(r.Context())
	if !ok {
		return admin.AuditEvent{}, false
	}
	e.ActorID, e.Actor = claims.UserID.String(), claims.Email
	return e, true
}

// restSettingsAudit records a settings save made over the JSON API as the
// caller: the API key when one authenticated the request, else the signed-in
// user (the settings routes are owner only).
func (s *Server) restSettingsAudit(r *http.Request, action, target string, detail map[string]any) {
	if e, ok := restSettingsAuditEvent(r, action, target, detail); ok {
		s.adminAudit(r.Context(), e)
	}
}

// restSettingsAuditPatchKeys lists, sorted, the JSON names of the fields a
// patch sets (a pointer, map or raw value that is present).
func restSettingsAuditPatchKeys(in *siteSettingsPatch) []string {
	var out []string
	v := reflect.ValueOf(in).Elem()
	t := v.Type()
	for i := range t.NumField() {
		f := v.Field(i)
		if f.IsNil() {
			continue
		}
		if name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ","); name != "" {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}
