package server

import "net/http"

// viewingPast reports whether the request comes from a browser viewing the site as of a
// past time: a verified as-of cookie with the matching owner or superadmin session.
func (s *Server) viewingPast(r *http.Request) bool {
	_, ok := s.asOf.verify(r)
	return ok
}

// previewVisit reports whether the browser carries a validly signed, unexpired shared
// preview cookie. It reads no database: a revoked site still refuses writes until its
// cookie is cleared, which is the safe side.
func (s *Server) previewVisit(r *http.Request) bool {
	return s.previewSiteGate.verify(r)
}

// refuseAsOf answers 409 when the request comes from a browser viewing the site as of a
// past time (verified cookie and an owner or superadmin session) or from a shared preview
// site, and reports whether it did. Other visitors are never affected: they carry no
// valid as-of or preview cookie.
func (s *Server) refuseAsOf(w http.ResponseWriter, r *http.Request) bool {
	past := s.viewingPast(r)
	if !past && !s.previewVisit(r) {
		return false
	}
	w.Header().Set("Cache-Control", "no-store")
	msg := "Forms are off while viewing the past."
	if !past {
		msg = "Forms are off in this preview."
	}
	http.Error(w, msg, http.StatusConflict)
	return true
}
