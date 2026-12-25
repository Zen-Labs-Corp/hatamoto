package server

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/core/internal/contentsource"
	"hatamoto.dev/core/internal/history"
)

const (
	publicAsOfParam  = "as_of"
	publicAsOfHeader = "Hatamoto-As-Of"
)

// publicContentAsOfEnabled reads the owner's ?as_of switch (Settings > Integrations >
// Public content API). Any error reads as off.
func (s *Server) publicContentAsOfEnabled(ctx context.Context) bool {
	if s.publicContentAsOfOn != nil {
		return s.publicContentAsOfOn(ctx)
	}
	if s.siteConfig == nil {
		return false
	}
	c, err := s.siteConfig.Get(ctx)
	return err == nil && c.PublicContentAPIAsOf
}

// publicAsOf serves ?as_of on the public content API: the handlers read the content as it
// was at that time through the as-of content source. Without the parameter the request
// passes untouched. The Hatamoto-As-Of header carries the time actually shown (the
// requested one, or where history starts when that is later).
func (s *Server) publicAsOf(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// An encoded name (as%5Fof, %61s_of) needs a "%", so a query with neither is skipped
		// without parsing; the decoded map below decides everything else.
		if raw := r.URL.RawQuery; !strings.Contains(raw, publicAsOfParam) && !strings.Contains(raw, "%") {
			next.ServeHTTP(w, r)
			return
		}
		q := r.URL.Query()
		if !q.Has(publicAsOfParam) {
			next.ServeHTTP(w, r)
			return
		}
		ctx := r.Context()
		if !s.publicContentAsOfEnabled(ctx) {
			notFoundHandler(w, r)
			return
		}
		at, err := history.ParseAsOf(q.Get(publicAsOfParam), s.siteLocation(ctx))
		if err != nil {
			writeError(w, http.StatusBadRequest, history.ErrAsOfFormat.Error())
			return
		}
		now := time.Now()
		if at.After(now) {
			writeError(w, http.StatusBadRequest, "as_of is in the future")
			return
		}
		if s.siteConfig == nil {
			writePublicUnavailable(w)
			return
		}
		years, err := s.siteConfig.HistoryRetentionYears(ctx)
		if err != nil {
			s.logger.Error("public content api: history retention", "error", err)
			writePublicUnavailable(w)
			return
		}
		if floor, capped := history.RetentionFloor(now, years); capped && at.Before(floor) {
			writeError(w, http.StatusGone, "as_of is outside the kept history")
			return
		}
		src, err := s.publicAsOfSource(ctx, at)
		if err != nil {
			s.logger.Error("public content api: as-of source", "error", err)
			writePublicUnavailable(w)
			return
		}
		w.Header().Set(publicAsOfHeader, src.at.Format(time.RFC3339Nano))
		next.ServeHTTP(w, r.WithContext(contentsource.With(ctx, src)))
	})
}

// publicAsOfSource finds or builds the source for at in the public cache (its own, never
// shared with the cookie gate's).
func (s *Server) publicAsOfSource(ctx context.Context, at time.Time) (*asOfSource, error) {
	key := strconv.FormatInt(at.UnixNano(), 10) + "|api"
	if s.publicAsOfSources != nil {
		if src := s.publicAsOfSources.get(key); src != nil {
			return src, nil
		}
	}
	src, err := s.asOfSourceFor(ctx, at, asOfTheme{Key: "api"})
	if err != nil {
		return nil, err
	}
	if s.publicAsOfSources != nil {
		s.publicAsOfSources.put(key, src)
	}
	return src, nil
}
