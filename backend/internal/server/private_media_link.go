package server

import (
	"errors"
	"net/http"
	"time"

	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/pmlink"
)

// privateMediaCacheControl is the final Cache-Control of every /-/pm/ answer:
// it replaces the public value setMediaHeaders sets.
const privateMediaCacheControl = "private, no-store"

// setPrivateMediaHeaders is what every /-/pm/ answer carries, refusals too.
func setPrivateMediaHeaders(h http.Header) {
	h.Set("Cache-Control", privateMediaCacheControl)
	h.Set("X-Robots-Tag", "noindex")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
}

// withPrivateMediaHeaders sets them before next runs, so an answer that comes
// from a wrapper around the handler (the rate limiter's 429) has them too.
func withPrivateMediaHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setPrivateMediaHeaders(w.Header())
		next.ServeHTTP(w, r)
	})
}

// handlePrivateMediaLink serves one file of a private folder to the holder of
// a link a plugin minted. The token is the credential, so every answer is
// uncacheable and carries no referrer, and every refusal is the same plain
// 404: an expired, tampered or unknown token, a public row and a missing
// file look alike. Nothing here logs the token or the file name.
func (s *Server) handlePrivateMediaLink(w http.ResponseWriter, r *http.Request) {
	setPrivateMediaHeaders(w.Header())

	if s.pmSigner == nil || s.mediaService == nil {
		http.NotFound(w, r)
		return
	}
	c, ok := s.pmSigner.Verify(r.PathValue("token"), time.Now())
	if !ok {
		http.NotFound(w, r)
		return
	}
	if c.Kind == pmlink.KindBundle {
		s.handlePrivateMediaBundle(w, r, c)
		return
	}
	m, err := s.mediaService.Get(r.Context(), c.ID)
	if errors.Is(err, media.ErrMediaNotFound) || (err == nil && !m.Private) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.logger.Error("private media link: load item", "err", err, "media", c.ID)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	store, key, err := s.mediaService.PrivateObject(m, c.Size)
	if err != nil {
		if !errors.Is(err, media.ErrSizeNotAvailable) && !errors.Is(err, media.ErrPrivateUnavailable) {
			s.logger.Error("private media link: locate object", "err", err, "media", c.ID)
		}
		http.NotFound(w, r)
		return
	}
	// A large file can take longer to send than the server's write timeout.
	if err := http.NewResponseController(w).SetWriteDeadline(time.Time{}); err != nil && !errors.Is(err, http.ErrNotSupported) {
		s.logger.Warn("private media link: clear write deadline", "err", err)
	}
	s.serveObject(w, r, store, key, servePolicy{
		CacheControl: privateMediaCacheControl, Download: c.Download, Filename: c.Filename, NoIndex: true,
	})
}
