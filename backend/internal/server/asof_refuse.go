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

// branchVisit reports whether the browser carries a validly signed, unexpired branch view
// cookie. It reads no database and no session, so it errs on the safe side like previewVisit.
func (s *Server) branchVisit(r *http.Request) bool {
	return s.branchView.verify(r)
}

// refuseAsOf answers 409 when the request comes from a browser viewing the site as of a
// past time (verified cookie and an owner or superadmin session), from a shared preview
// site or from a branch view, and reports whether it did. Other visitors are never
// affected: they carry no valid as-of, preview or branch cookie.
func (s *Server) refuseAsOf(w http.ResponseWriter, r *http.Request) bool {
	past := s.viewingPast(r)
	preview := !past && s.previewVisit(r)
	branch := !past && !preview && s.branchVisit(r)
	if !past && !preview && !branch {
		return false
	}
	w.Header().Set("Cache-Control", "no-store")
	msg := "Forms are off while viewing the past."
	switch {
	case preview:
		msg = "Forms are off in this preview."
	case branch:
		msg = "Forms are off in this branch view."
	}
	http.Error(w, msg, http.StatusConflict)
	return true
}
