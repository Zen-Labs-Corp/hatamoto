package server

import "net/http"

// viewingPast reports whether the request comes from a browser viewing the site as of a
// past time: a verified as-of cookie with the matching owner or superadmin session.
func (s *Server) viewingPast(r *http.Request) bool {
	_, ok := s.asOf.verify(r)
	return ok
}

// refuseAsOf answers 409 when the request comes from a browser viewing the site as of a
// past time (verified cookie and an owner or superadmin session) and reports whether it
// did. Visitors and other sessions are never affected: they carry no valid as-of cookie.
func (s *Server) refuseAsOf(w http.ResponseWriter, r *http.Request) bool {
	if !s.viewingPast(r) {
		return false
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Error(w, "Forms are off while viewing the past.", http.StatusConflict)
	return true
}
