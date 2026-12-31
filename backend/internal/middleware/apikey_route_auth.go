package middleware

import (
	"context"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/authzsubject"
	"hatamoto.dev/core/internal/database"
)

// APIKeyValidator is the slice of auth.APIKeyService that AuthOrAPIKey needs.
type APIKeyValidator interface {
	ValidateKey(ctx context.Context, plainKey string) (*auth.APIKey, error)
	RecordUsage(ctx context.Context, keyID uuid.UUID, ipAddress string) error
}

// APIKeyAllower is the slice of APIKeyRateLimiter that AuthOrAPIKey needs.
type APIKeyAllower interface {
	Allow(keyID uuid.UUID, rateLimit int) bool
}

type keyRoute struct {
	method string
	re     *lazyRegexp
	action authz.Action
}

// lazyRegexp compiles its pattern on first use. The allow-list has over a
// hundred patterns and only a request carrying an API key reads it, so
// compiling them all at start-up held a few hundred KiB in every process.
type lazyRegexp struct {
	src  string
	once sync.Once
	re   *regexp.Regexp
}

func (l *lazyRegexp) String() string { return l.src }

func (l *lazyRegexp) MatchString(s string) bool {
	l.once.Do(func() { l.re = regexp.MustCompile(l.src) })
	return l.re.MatchString(s)
}

func keyRoutePattern(p string) *lazyRegexp { return &lazyRegexp{src: p} }

var (
	entityPath = keyRoutePattern(`^/api/v1/entities/[^/]+/?$`)

	// formID matches a UUID (forms, redirects, menus, terms, schemas), so literal siblings such as
	// /forms/export never reach a key.
	formID = `[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`

	// themeName is one theme-name-shaped segment. Real names match sdk.NamePattern;
	// the handler answers 404 for anything not installed.
	themeName = `[a-z0-9][a-z0-9-]{0,39}`

	// keyRoutes is the complete, fail-closed list of routes an API key may
	// reach through AuthOrAPIKey. Anything not listed is 403, whatever the
	// key's scopes (including "*"). Patterns are anchored; ids are one
	// segment.
	keyRoutes = []keyRoute{
		{http.MethodGet, keyRoutePattern(`^/api/v1/entities/?$`), authz.ActionEntityRead},
		{http.MethodGet, entityPath, authz.ActionEntityRead},
		{http.MethodGet, keyRoutePattern(`^/api/v1/entities/[^/]+/versions(/[^/]+)?/?$`), authz.ActionEntityRead},
		// History for owner-created keys: raw versions, one object as of T, the site timeline.
		// Object ids are text ("site", theme names), so the id segment is not a UUID.
		{http.MethodGet, keyRoutePattern(`^/api/v1/history/?$`), authz.ActionHistoryRead},
		{http.MethodGet, keyRoutePattern(`^/api/v1/history/[a-z_]+/[^/]+/?$`), authz.ActionHistoryRead},
		{http.MethodGet, keyRoutePattern(`^/api/v1/timeline/?$`), authz.ActionHistoryRead},
		{http.MethodGet, keyRoutePattern(`^/api/v1/render/theme/?$`), authz.ActionRenderPreview},
		{http.MethodPost, keyRoutePattern(`^/api/v1/render/preview/?$`), authz.ActionRenderPreview},
		{http.MethodPost, keyRoutePattern(`^/api/v1/entities/?$`), authz.ActionEntityCreate},
		{http.MethodPatch, keyRoutePattern(`^/api/v1/entities/[^/]+/status/?$`), authz.ActionEntityPublish},
		{http.MethodPut, entityPath, authz.ActionEntityUpdate},
		{http.MethodPatch, entityPath, authz.ActionEntityUpdate},
		{http.MethodPost, keyRoutePattern(`^/api/v1/entities/[^/]+/restore/[^/]+/?$`), authz.ActionEntityVersionRestore},
		// Internal-linking v2 for automated publishers: suggest is a
		// non-mutating scan of the rules catalog against one entity's
		// content (read); insert wraps one anchor in a source entity's
		// stored content, the same power as PATCH /entities/{id} (write).
		{http.MethodPost, keyRoutePattern(`^/api/v1/linking/suggest/[^/]+/?$`), authz.ActionLinkSuggest},
		{http.MethodPost, keyRoutePattern(`^/api/v1/linking/insert/?$`), authz.ActionLinkInsert},
		// Settings > SEO: read and partial update only.
		{http.MethodGet, keyRoutePattern(`^/api/v1/settings/seo/?$`), authz.ActionSettingsSEORead},
		{http.MethodPatch, keyRoutePattern(`^/api/v1/settings/seo/?$`), authz.ActionSettingsSEOWrite},
		// Settings > General (site settings and theme design tokens), Tracking and Site
		// access: read and change need write:settings (owner-created keys only); there is
		// no read-only settings scope.
		{http.MethodGet, keyRoutePattern(`^/api/v1/settings/site/?$`), authz.ActionSettingsManage},
		{http.MethodPatch, keyRoutePattern(`^/api/v1/settings/site/?$`), authz.ActionSettingsManage},
		{http.MethodGet, keyRoutePattern(`^/api/v1/settings/site/theme/?$`), authz.ActionSettingsManage},
		{http.MethodPut, keyRoutePattern(`^/api/v1/settings/site/theme/?$`), authz.ActionSettingsManage},
		{http.MethodGet, keyRoutePattern(`^/api/v1/settings/tracking/?$`), authz.ActionSettingsManage},
		{http.MethodPut, keyRoutePattern(`^/api/v1/settings/tracking/?$`), authz.ActionSettingsManage},
		{http.MethodGet, keyRoutePattern(`^/api/v1/settings/site-access/?$`), authz.ActionSettingsManage},
		{http.MethodPut, keyRoutePattern(`^/api/v1/settings/site-access/?$`), authz.ActionSettingsManage},
		// Themes: list installed themes, read and change a theme's settings
		// values, upload or install (registry, by name) a theme and activate one;
		// write:themes (owner-created keys only). Uninstall is not here.
		{http.MethodGet, keyRoutePattern(`^/api/v1/themes/?$`), authz.ActionThemeManage},
		{http.MethodGet, keyRoutePattern(`^/api/v1/themes/` + themeName + `/settings/?$`), authz.ActionThemeManage},
		{http.MethodPut, keyRoutePattern(`^/api/v1/themes/` + themeName + `/settings/?$`), authz.ActionThemeManage},
		{http.MethodPost, keyRoutePattern(`^/api/v1/themes/upload/?$`), authz.ActionThemeManage},
		{http.MethodPost, keyRoutePattern(`^/api/v1/themes/install/?$`), authz.ActionThemeManage},
		{http.MethodPost, keyRoutePattern(`^/api/v1/themes/` + themeName + `/activate/?$`), authz.ActionThemeManage},
		// Media: list and upload only; per-item routes stay closed.
		{http.MethodGet, keyRoutePattern(`^/api/v1/media/?$`), authz.ActionMediaRead},
		{http.MethodPost, keyRoutePattern(`^/api/v1/media/upload/?$`), authz.ActionMediaUpload},
		// Forms: list and get read (read:forms or write:forms); create, update and
		// delete need write:forms (owner-created keys only). Submissions: list with
		// read:forms only; single submissions and every submission write stay closed.
		{http.MethodGet, keyRoutePattern(`^/api/v1/forms/?$`), authz.ActionFormRead},
		{http.MethodGet, keyRoutePattern(`^/api/v1/forms/` + formID + `/?$`), authz.ActionFormRead},
		{http.MethodGet, keyRoutePattern(`^/api/v1/forms/` + formID + `/submissions/?$`), authz.ActionFormSubmissionRead},
		{http.MethodPost, keyRoutePattern(`^/api/v1/forms/?$`), authz.ActionFormManage},
		{http.MethodPut, keyRoutePattern(`^/api/v1/forms/` + formID + `/?$`), authz.ActionFormManage},
		{http.MethodDelete, keyRoutePattern(`^/api/v1/forms/` + formID + `/?$`), authz.ActionFormManage},
		// Redirects: list and explain read (read:entities or write:redirects, as
		// MCP redirects_list); create, update and delete need write:redirects.
		// Ids are UUIDs.
		{http.MethodGet, keyRoutePattern(`^/api/v1/redirects/?$`), authz.ActionRedirectRead},
		{http.MethodGet, keyRoutePattern(`^/api/v1/redirects/explain/?$`), authz.ActionRedirectRead},
		{http.MethodPost, keyRoutePattern(`^/api/v1/redirects/?$`), authz.ActionRedirectManage},
		{http.MethodPut, keyRoutePattern(`^/api/v1/redirects/` + formID + `/?$`), authz.ActionRedirectManage},
		{http.MethodDelete, keyRoutePattern(`^/api/v1/redirects/` + formID + `/?$`), authz.ActionRedirectManage},
		// Menus: list and get read (read:entities or write:menus); every write,
		// including PUT /menus/{id}/items (replace all), needs write:menus. Ids
		// are UUIDs.
		{http.MethodGet, keyRoutePattern(`^/api/v1/menus/?$`), authz.ActionMenuRead},
		{http.MethodGet, keyRoutePattern(`^/api/v1/menus/` + formID + `/?$`), authz.ActionMenuRead},
		{http.MethodPost, keyRoutePattern(`^/api/v1/menus/?$`), authz.ActionMenuManage},
		{http.MethodPut, keyRoutePattern(`^/api/v1/menus/` + formID + `/?$`), authz.ActionMenuManage},
		{http.MethodDelete, keyRoutePattern(`^/api/v1/menus/` + formID + `/?$`), authz.ActionMenuManage},
		{http.MethodPost, keyRoutePattern(`^/api/v1/menus/` + formID + `/items/?$`), authz.ActionMenuManage},
		{http.MethodPut, keyRoutePattern(`^/api/v1/menus/` + formID + `/items/?$`), authz.ActionMenuManage},
		{http.MethodPut, keyRoutePattern(`^/api/v1/menus/` + formID + `/items/` + formID + `/?$`), authz.ActionMenuManage},
		{http.MethodDelete, keyRoutePattern(`^/api/v1/menus/` + formID + `/items/` + formID + `/?$`), authz.ActionMenuManage},
		{http.MethodPost, keyRoutePattern(`^/api/v1/menus/` + formID + `/items/reorder/?$`), authz.ActionMenuManage},
		// Terms: list reads (read:entities or write:terms); create, update and
		// delete need write:terms (owner-created keys only). Ids are UUIDs.
		{http.MethodGet, keyRoutePattern(`^/api/v1/terms/?$`), authz.ActionTermRead},
		{http.MethodPost, keyRoutePattern(`^/api/v1/terms/?$`), authz.ActionTermManage},
		{http.MethodPut, keyRoutePattern(`^/api/v1/terms/` + formID + `/?$`), authz.ActionTermManage},
		{http.MethodDelete, keyRoutePattern(`^/api/v1/terms/` + formID + `/?$`), authz.ActionTermManage},
		// Schemas: read only (read:entities). Schema writes stay owner-session only.
		{http.MethodGet, keyRoutePattern(`^/api/v1/schemas/?$`), authz.ActionSchemaRead},
		{http.MethodGet, keyRoutePattern(`^/api/v1/schemas/` + formID + `/?$`), authz.ActionSchemaRead},
	}
)

// matchKeyRoute returns the action authz is asked about for method+path, or
// false when the route is not on the allowlist. Paths that are not in canonical form
// (dot segments, encoded slashes or backslashes, empty segments) never match.
func matchKeyRoute(r *http.Request) (authz.Action, bool) {
	p := r.URL.Path
	if strings.Contains(p, "..") || strings.Contains(p, "//") || strings.Contains(p, `\`) {
		return "", false
	}
	// RawPath is only set when the escaped form differs from the default
	// encoding of Path (e.g. %2F). ServeMux routes on the escaped form, so never trust such paths.
	if r.URL.RawPath != "" && r.URL.RawPath != p {
		return "", false
	}
	for _, kr := range keyRoutes {
		if kr.method == r.Method && kr.re.MatchString(p) {
			return kr.action, true
		}
	}
	return "", false
}

// AuthOrAPIKey authenticates a request that carries an X-API-Key header as an
// API key, restricted to keyRoutes; requests without the header go to next
// (the regular session auth) unchanged. A request with both a header and a
// session cookie is key-authenticated.
//
// Key requests run with synthesised editor claims for the key's creator (never
// superadmin) so existing handlers work unmodified, plus the API key and
// AuthTypeAPIKey in the context (so CSRF can be skipped and saves attributed).
func AuthOrAPIKey(v APIKeyValidator, limiter APIKeyAllower, next func(http.Handler) http.Handler) func(http.Handler) http.Handler {
	return func(h http.Handler) http.Handler {
		session := next(h)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			trace(r, "auth")
			raw := r.Header.Get("X-API-Key")
			if raw == "" {
				session.ServeHTTP(w, r)
				return
			}

			key, err := v.ValidateKey(r.Context(), raw)
			// The creator must still be allowed to act (key power never outlives it).
			if err != nil || key == nil || !authzsubject.CreatorCanAct(r.Context(), key) {
				http.Error(w, `{"error":"invalid api key"}`, http.StatusUnauthorized)
				return
			}

			if limiter != nil && !limiter.Allow(key.ID, key.RateLimit) {
				w.Header().Set("Retry-After", "60")
				w.Header().Set("X-RateLimit-Limit", strconv.Itoa(key.RateLimit))
				http.Error(w, `{"error":"rate limit exceeded"}`, http.StatusTooManyRequests)
				return
			}

			// The allow-list comes first and is fail-closed; authz then
			// decides from the key's scopes and creator.
			act, ok := matchKeyRoute(r)
			if ok {
				ok = allowed(r, authzsubject.ForKey(key), act)
			}
			if !ok {
				http.Error(w, `{"error":"forbidden"}`, http.StatusForbidden)
				return
			}

			ip := getIP(r)
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				_ = v.RecordUsage(ctx, key.ID, ip)
			}()

			claims := &auth.Claims{UserID: *key.CreatedBy, Role: "editor"}
			ctx := context.WithValue(r.Context(), claimsContextKey, claims)
			ctx = context.WithValue(ctx, apiKeyContextKey, key)
			ctx = context.WithValue(ctx, authTypeContextKey, AuthTypeAPIKey)
			ctx = database.WithUser(ctx, claims.UserID)
			h.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
