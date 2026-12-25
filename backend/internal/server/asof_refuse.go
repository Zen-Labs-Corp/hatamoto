package server

import "net/http"

// refuseAsOf answers 409 when the request comes from a browser viewing the site as of a
// past time (verified cookie and an owner or superadmin session) and reports whether it
// did. Visitors and other sessions are never affected: they carry no valid as-of cookie.
func (s *Server) refuseAsOf(w http.ResponseWriter, r *http.Request) bool {
	if _, ok := s.asOf.verify(r); !ok {
		return false
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Error(w, "Forms are off while viewing the past.", http.StatusConflict)
	return true
}
