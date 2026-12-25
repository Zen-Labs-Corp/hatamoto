package server

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/middleware"
	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/sdk"
)

// themeInstaller is the part of *packages.Manager the theme install routes use.
type themeInstaller interface {
	Install(ctx context.Context, raw []byte, req packages.InstallRequest) (*packages.Installed, error)
	InstallFromRegistry(ctx context.Context, kind packages.Kind, name string, req packages.InstallRequest) (*packages.Installed, error)
	Activate(ctx context.Context, name string, force bool) error
	ActiveTheme() string
	RegistryConfigured() bool
}

// themeInstallHandlers upload, install (from the registry, by name) and
// activate themes. Signature policy, confirmation and the audit row are the
// package manager's; the handlers only map its errors to statuses.
type themeInstallHandlers struct {
	mgr        func() themeInstaller // returns nil when the server has no package manager
	logger     *slog.Logger
	invalidate func(context.Context)
}

// themeUploadWindow is how long an upload may take beyond the server's default
// read and write timeouts.
const themeUploadWindow = 15 * time.Minute

func mountThemeInstall(r *httpx.Group, h *themeInstallHandlers) {
	r = r.Group("/themes", middleware.RequireCan(authz.ActionThemeManage))
	r.HandleFunc("POST /upload", h.handleUpload)
	r.HandleFunc("POST /install", h.handleInstall)
	r.HandleFunc("POST /{name}/activate", h.handleActivate)
}

func (s *Server) mountThemeInstallRoutes(r *httpx.Group) {
	mountThemeInstall(r, &themeInstallHandlers{
		mgr: func() themeInstaller {
			if s.packages == nil {
				return nil // a literal nil, never a typed-nil interface
			}
			return s.packages
		},
		logger:     s.logger,
		invalidate: s.invalidateSiteSettings,
	})
}

// restPackageActor is the REST caller as a package audit actor: the API key
// (kind api_key, key id, "api-key:<name>", its creator's id) or the signed-in
// user, via "api". It is false for an anonymous request.
func restPackageActor(r *http.Request) (packages.Actor, bool) {
	a, ok := restAuditActor(r)
	if !ok {
		return packages.Actor{}, false
	}
	id, _ := uuid.Parse(a.ID)
	return packages.Actor{
		ID: id, Email: a.Name, Kind: a.Kind, KeyID: a.KeyID, Via: "api",
		IP: a.IP, UserAgent: a.UserAgent, RequestID: a.RequestID,
	}, true
}

// restPackageCtx tags the request context with restPackageActor.
func restPackageCtx(r *http.Request) context.Context {
	if a, ok := restPackageActor(r); ok {
		return packages.WithActor(r.Context(), a)
	}
	return r.Context()
}

type themeInstalled struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Updated bool   `json:"updated"`
	Active  bool   `json:"active"`
}

type missingSectionJSON struct {
	Type string `json:"type"`
	Uses int    `json:"uses"`
}

func missingSectionsJSON(in []packages.MissingSection) []missingSectionJSON {
	out := make([]missingSectionJSON, 0, len(in))
	for _, m := range in {
		out = append(out, missingSectionJSON{Type: m.Type, Uses: m.Uses})
	}
	return out
}

// manager answers 503 and returns nil when themes are not available.
func (h *themeInstallHandlers) manager(w http.ResponseWriter) themeInstaller {
	m := h.mgr()
	if m == nil {
		writeError(w, http.StatusServiceUnavailable, "theme packages are not available")
	}
	return m
}

// confirmParam reads ?confirm; it answers 400 for a value that is not a boolean.
func confirmParam(w http.ResponseWriter, r *http.Request) (confirm, ok bool) {
	v := r.URL.Query().Get("confirm")
	if v == "" {
		return false, true
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid confirm value")
		return false, false
	}
	return b, true
}

func (h *themeInstallHandlers) handleUpload(w http.ResponseWriter, r *http.Request) {
	m := h.manager(w)
	if m == nil {
		return
	}
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/octet-stream" {
		writeError(w, http.StatusUnsupportedMediaType, "send the package as application/octet-stream")
		return
	}
	confirm, ok := confirmParam(w, r)
	if !ok {
		return
	}
	limit := packages.DefaultLimits.Archive
	tooLarge := func() { writeError(w, http.StatusRequestEntityTooLarge, "a package can be at most 64 MB") }
	if r.ContentLength > limit {
		tooLarge()
		return
	}
	// A large upload may take longer than the server's read and write
	// timeouts; not every ResponseWriter can extend them (tests).
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(themeUploadWindow))
	_ = rc.SetWriteDeadline(time.Now().Add(themeUploadWindow))
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit+1))
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig) || int64(len(data)) > limit:
		tooLarge()
		return
	case err != nil:
		writeError(w, http.StatusBadRequest, "could not read the package")
		return
	case len(data) == 0:
		writeError(w, http.StatusBadRequest, "empty package")
		return
	}
	pkg, err := packages.ParseNew(data, packages.DefaultLimits)
	if err != nil {
		h.fail(w, "", err)
		return
	}
	if pkg.Kind != packages.KindTheme {
		writeError(w, http.StatusUnprocessableEntity, "not a theme package")
		return
	}
	inst, err := m.Install(restPackageCtx(r), data, packages.InstallRequest{Source: packages.SourceUpload, Confirm: confirm})
	if err != nil {
		h.fail(w, pkg.Name, err)
		return
	}
	h.installed(w, r, m, inst)
}

func (h *themeInstallHandlers) handleInstall(w http.ResponseWriter, r *http.Request) {
	m := h.manager(w)
	if m == nil {
		return
	}
	confirm, ok := confirmParam(w, r)
	if !ok {
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if status, err := jsonx.DecodeRequest(w, r, &body, 4<<10, jsonx.StrictNoUnknown); err != nil {
		writeError(w, status, "invalid request body")
		return
	}
	if !sdk.NamePattern.MatchString(body.Name) {
		writeError(w, http.StatusBadRequest, "invalid theme name")
		return
	}
	if !m.RegistryConfigured() { // as the admin: no fetch from the developer index either
		writeError(w, http.StatusUnprocessableEntity, "No registry is set up.")
		return
	}
	inst, err := m.InstallFromRegistry(restPackageCtx(r), packages.KindTheme, body.Name, packages.InstallRequest{Confirm: confirm})
	if errors.Is(err, packages.ErrNotListed) {
		writeError(w, http.StatusNotFound, `the registry has no theme "`+body.Name+`"`)
		return
	}
	if err != nil {
		h.fail(w, body.Name, err)
		return
	}
	h.installed(w, r, m, inst)
}

func (h *themeInstallHandlers) installed(w http.ResponseWriter, r *http.Request, m themeInstaller, inst *packages.Installed) {
	h.invalidate(r.Context())
	writeJSON(w, http.StatusCreated, themeInstalled{
		Name: inst.Name, Version: inst.Version, Updated: inst.Updated, Active: m.ActiveTheme() == inst.Name,
	})
}

func (h *themeInstallHandlers) handleActivate(w http.ResponseWriter, r *http.Request) {
	m := h.manager(w)
	if m == nil {
		return
	}
	name := r.PathValue("name")
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<10))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	var body struct {
		Force bool `json:"force"`
	}
	if len(bytes.TrimSpace(b)) > 0 {
		if err := jsonx.Unmarshal(b, &body, jsonx.StrictNoUnknown); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
	}
	if err := m.Activate(restPackageCtx(r), name, body.Force); err != nil {
		h.fail(w, name, err)
		return
	}
	h.invalidate(r.Context())
	writeJSON(w, http.StatusOK, map[string]string{"active": name})
}

// fail maps a package manager error to a status: 409 when the owner must
// confirm, 404 for an unknown theme, 422 for a refusal the owner can read,
// else a logged 500.
func (h *themeInstallHandlers) fail(w http.ResponseWriter, name string, err error) {
	var need *packages.ConfirmationRequired
	var ms *packages.MissingSectionsError
	var ref *admin.Refusal
	switch {
	case errors.As(err, &need):
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":         need.Error() + ". Re-send with ?confirm=true.",
			"code":          "confirmation_required",
			"downgrade":     need.Downgrade,
			"signer_change": need.SignerChange,
			"old_version":   need.OldVersion,
			"new_version":   need.NewVersion,
			"missing":       missingSectionsJSON(need.Missing),
		})
	case errors.As(err, &ms):
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":   ms.Error() + `. Re-send with {"force":true}.`,
			"code":    "missing_sections",
			"missing": missingSectionsJSON(ms.Missing),
		})
	case errors.Is(err, packages.ErrNotFound):
		writeError(w, http.StatusNotFound, "theme not found")
	case errors.As(refusal(err), &ref):
		writeError(w, http.StatusUnprocessableEntity, ref.Msg)
	default:
		h.logger.Error("theme install or activate failed", "theme", name, "err", err)
		writeError(w, http.StatusInternalServerError, "failed to install or activate the theme")
	}
}
