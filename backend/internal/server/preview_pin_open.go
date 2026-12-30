package server

import (
	"net/http"

	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/authzsubject"
)

// handlePreviewPinOpen is the admin's "Open at pin" (GET /-/preview/open?pin=<id>): a
// signed-in user with the preview-site permission gets the preview cookie of the pin's
// site and lands on the pin. Every refusal is a plain 404 (no oracle); an ended site is 410.
func (s *Server) handlePreviewPinOpen(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	h := r.Header
	if r.Method != http.MethodGet || h.Get("Sec-Fetch-Mode") != "navigate" || h.Get("Sec-Fetch-Dest") != "document" ||
		h.Get("Sec-Fetch-User") != "?1" {
		http.NotFound(w, r)
		return
	}
	id, err := uuid.Parse(r.URL.Query().Get("pin"))
	if err != nil || s.previewPins == nil || s.previewSiteGate == nil || !s.previewPinStaff(r) {
		http.NotFound(w, r)
		return
	}
	pin, err := s.previewPins.Get(r.Context(), id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_, active, expires, err := s.previewPins.Site(r.Context(), pin.SiteID)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if !active {
		http.Error(w, "This preview has ended.", http.StatusGone)
		return
	}
	s.previewSiteGate.setCookie(w, r, pin.SiteID, expires)
	target, ok := cleanPinPath(pin.PagePath)
	if !ok {
		target = "/"
	}
	http.Redirect(w, r, target+"#hm-pin="+pin.ID.String(), http.StatusSeeOther)
}

// previewPinStaff reports whether the request carries a session whose role may manage
// preview sites.
func (s *Server) previewPinStaff(r *http.Request) bool {
	var claims *auth.Claims
	if s.previewPinClaims != nil {
		claims = s.previewPinClaims(r)
	} else if s.authService != nil {
		if c, err := r.Cookie(auth.SessionCookieName); err == nil && c.Value != "" {
			if cl, err := s.authService.ValidateSession(r.Context(), c.Value); err == nil {
				claims = cl
			}
		}
	}
	if claims == nil {
		return false
	}
	ok, err := authz.Can(r.Context(), authzsubject.ForSession(claims.UserID.String(), claims.Role), authz.ActionPreviewSiteManage, authz.Object{})
	if err != nil {
		s.logger.WarnContext(r.Context(), "authz check failed", "action", string(authz.ActionPreviewSiteManage), "err", err)
		return false
	}
	return ok
}
