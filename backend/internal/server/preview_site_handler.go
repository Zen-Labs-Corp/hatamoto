package server

import (
	"html"
	"net/http"

	"hatamoto.dev/core/internal/admin"
	"hatamoto.dev/core/internal/previewsite"
)

// previewPasswordBodyMax caps the password form body.
const previewPasswordBodyMax = 4 << 10

// servePreviewSite answers a site token and reports whether it was one: an ended site
// is 410, a site with a password and no cookie for it gets the password page, any
// other opens the preview. An unknown token is not ours: false, and the per-entry
// handler answers.
func (s *Server) servePreviewSite(w http.ResponseWriter, r *http.Request, token string) bool {
	g := s.previewSiteGate
	if g == nil {
		return false
	}
	site, st, err := g.store.Resolve(r.Context(), token)
	if err != nil {
		// Not a 503: the token may be a per-entry link, which does not need this
		// store. A site token then answers the same 404 as an unknown one.
		s.logger.Warn("preview: resolve", "error", err)
		return false
	}
	switch st {
	case previewsite.Ended:
		g.writeEnded(w, r)
	case previewsite.Active:
		if id, _, ok := g.cookieID(r); site.HasPassword && !(ok && id == site.ID) {
			g.writePasswordPage(w, token, "", http.StatusOK)
			return true
		}
		s.issuePreviewSite(w, r, site)
	default:
		return false
	}
	return true
}

// handlePreviewSitePassword is POST /preview/{token}: the password form of a site.
func (s *Server) handlePreviewSitePassword(w http.ResponseWriter, r *http.Request) {
	privatePageHeaders(w.Header())
	token := r.PathValue("token")
	g := s.previewSiteGate
	if g == nil || len(token) != shareTokenLen {
		http.NotFound(w, r)
		return
	}
	site, st, err := g.store.Resolve(r.Context(), token)
	if err != nil {
		s.logger.Warn("preview: resolve", "error", err)
		http.Error(w, "preview unavailable", http.StatusServiceUnavailable)
		return
	}
	switch st {
	case previewsite.Unknown:
		http.NotFound(w, r)
		return
	case previewsite.Ended:
		g.writeEnded(w, r)
		return
	}
	allowed, err := g.store.AllowPasswordAttempt(r.Context(), token)
	if err != nil {
		s.logger.Warn("preview: password attempt", "error", err)
		http.Error(w, "preview unavailable", http.StatusServiceUnavailable)
		return
	}
	if !allowed {
		g.writePasswordPage(w, token, "Too many attempts. Try again later.", http.StatusTooManyRequests)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, previewPasswordBodyMax)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if !g.checkPassword(r.Context(), site, r.PostFormValue("password")) {
		g.writePasswordPage(w, token, "That password is not right.", http.StatusUnauthorized)
		return
	}
	s.issuePreviewSite(w, r, site)
}

// issuePreviewSite opens the preview: counts the open (the first one is audited), sets
// the cookie and sends the visitor to the home page.
func (s *Server) issuePreviewSite(w http.ResponseWriter, r *http.Request, site *previewsite.Site) {
	g := s.previewSiteGate
	privatePageHeaders(w.Header())
	first, err := g.store.RecordOpen(r.Context(), site.ID)
	if err != nil {
		s.logger.Warn("preview: record open", "error", err)
	}
	if first {
		detail := map[string]any{"name": site.Name, "token_tail": site.TokenTail}
		if site.BranchID != nil {
			detail["branch_id"] = site.BranchID.String()
		}
		s.adminAudit(r.Context(), admin.AuditEvent{Actor: "system", Action: "preview_site.open_first", Target: site.ID.String(), Detail: detail})
	}
	g.setCookie(w, r, site.ID, site.ExpiresAt)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// handlePreviewSiteExit is GET /preview/exit: it clears the cookie and goes to the home page.
func (s *Server) handlePreviewSiteExit(w http.ResponseWriter, r *http.Request) {
	privatePageHeaders(w.Header())
	if g := s.previewSiteGate; g != nil {
		g.clearCookie(w, r)
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// writePasswordPage shows the password form of the site token.
func (g *previewSiteGate) writePasswordPage(w http.ResponseWriter, token, msg string, status int) {
	hd := w.Header()
	privatePageHeaders(hd)
	hd.Set("Content-Type", "text/html; charset=utf-8")
	form := `<h1>Preview site</h1>`
	if msg != "" {
		form += `<p role="alert">` + html.EscapeString(msg) + `</p>`
	}
	form += `<form method="post" action="` + html.EscapeString(previewPathPrefix+token) + `">` +
		`<p><label for="password">Password</label><br><input id="password" type="password" name="password" autocomplete="current-password" required></p>` +
		`<p><button type="submit">Open preview</button></p></form>`
	w.WriteHeader(status)
	_, _ = w.Write(previewShell("Preview site", form))
}
