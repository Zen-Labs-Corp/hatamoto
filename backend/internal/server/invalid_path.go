package server

import (
	"net/http"
	"strings"
	"unicode/utf8"
)

// rejectInvalidPath answers 400 for a path with a NUL byte (no text column or
// file name takes one) and 404 for a path that is not valid UTF-8 (no route can
// match it); handlers further in pass the path to code that refuses such text.
// Every path shape gets the same answer.
func rejectInvalidPath(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.IndexByte(r.URL.Path, 0) >= 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad request"})
			return
		}
		if !utf8.ValidString(r.URL.Path) {
			notFoundHandler(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}
