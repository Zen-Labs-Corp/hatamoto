package server

import (
	"net/http"
	"unicode/utf8"
)

// rejectInvalidPath answers 404 for a path that is not valid UTF-8: no route
// can match it, and handlers further in pass the path to code that refuses
// such text. Every path shape gets the same answer.
func rejectInvalidPath(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !utf8.ValidString(r.URL.Path) {
			notFoundHandler(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}
