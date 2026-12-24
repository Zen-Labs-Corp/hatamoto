package server

import (
	"context"
	"errors"
	"net/http"
	"os"

	"hatamoto.dev/core/internal/urlpattern"
)

// mediaPageAt reports whether a request under /media/ is for a page and not
// for a file: the path has the shape of a page's (urlpattern.MediaPagePath)
// and no public file is stored there. A file always wins, and a storage that
// cannot answer counts as a file, so its error is shown as before.
func (s *Server) mediaPageAt(r *http.Request, rel string) bool {
	if s.mediaPage == nil || !urlpattern.MediaPagePath(r.URL.Path) {
		return false
	}
	if rel == "" || s.mediaService == nil {
		return true
	}
	if s.mediaService.ObjectStorage() {
		ctx, cancel := context.WithTimeout(r.Context(), mediaStoreTimeout)
		defer cancel()
		_, err := serviceObjects{s.mediaService}.Stat(ctx, rel)
		return errors.Is(err, os.ErrNotExist)
	}
	f, err := s.mediaService.OpenFile(rel)
	if err != nil {
		return errors.Is(err, os.ErrNotExist)
	}
	defer f.Close()
	st, err := f.Stat()
	return err == nil && st.IsDir() // a folder is never served
}
