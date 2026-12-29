package server

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/middleware"
)

// historyReader is what the history API reads; *history.Store in production.
type historyReader interface {
	List(ctx context.Context, q history.ListQuery) (history.ListPage, error)
	AsOf(ctx context.Context, k history.Kind, objectID string, at time.Time) (*history.Version, error)
	Timeline(ctx context.Context, q history.TimelineQuery) (history.TimelinePage, error)
}

// mountHistoryAPIRoutes mounts the read-only history API: raw versions, one object as of a
// time, and the site timeline. Owner sessions, and owner-created keys with write:settings; each
// kind is further limited to callers that may read it on its live route (historyKindAction).
func (s *Server) mountHistoryAPIRoutes(r *httpx.Group) {
	r = r.Group("", middleware.RequireCan(authz.ActionHistoryRead))
	r.HandleFunc("GET /history", s.handleHistoryList)
	r.HandleFunc("GET /history/{kind}/{id}", s.handleHistoryAsOf)
	r.HandleFunc("GET /timeline", s.handleTimeline)
}

type historyVersionDTO struct {
	ID        int64          `json:"id"`
	Kind      string         `json:"kind"`
	ObjectID  string         `json:"object_id"`
	Op        string         `json:"op"`
	ValidFrom time.Time      `json:"valid_from"`
	ValidTo   *time.Time     `json:"valid_to"`
	ChangedBy *uuid.UUID     `json:"changed_by"`
	EndedBy   *uuid.UUID     `json:"ended_by"`
	Snapshot  jsontext.Value `json:"snapshot,omitempty"`
}

type historyChangeDTO struct {
	Kind     string     `json:"kind"`
	Verb     string     `json:"verb"`
	At       time.Time  `json:"at,omitzero"`
	Label    string     `json:"label"`
	ObjectID string     `json:"object_id"`
	Count    int        `json:"count"`
	Actor    *uuid.UUID `json:"actor"`
}

type historyMeta struct {
	NextCursor *string `json:"next_cursor"`
}

// historyKindAction is the action the live API route of each kind needs; a history read of a
// kind needs the same, so history never shows more than the live routes. A kind missing here is
// unreadable (fail closed).
var historyKindAction = map[history.Kind]authz.Action{
	history.KindMenu:            authz.ActionMenuRead,
	history.KindMenuItem:        authz.ActionMenuRead,
	history.KindTerm:            authz.ActionTermRead,
	history.KindRedirect:        authz.ActionRedirectRead,
	history.KindSiteConfig:      authz.ActionSettingsManage,
	history.KindThemeSettings:   authz.ActionThemeManage,
	history.KindThemeActive:     authz.ActionThemeManage,
	history.KindEntitySchema:    authz.ActionSchemaRead,
	history.KindMediaMeta:       authz.ActionMediaRead,
	history.KindEntityPublished: authz.ActionEntityRead,
}

func canReadKind(ctx context.Context, k history.Kind) bool {
	act, ok := historyKindAction[k]
	return ok && middleware.Can(ctx, act, authz.Object{})
}

// readableKinds is nil when the caller reads every kind (no restriction), else the kinds it may read.
func readableKinds(ctx context.Context) []history.Kind {
	all := history.Kinds()
	out := make([]history.Kind, 0, len(all))
	for _, k := range all {
		if canReadKind(ctx, k) {
			out = append(out, k)
		}
	}
	if len(out) == len(all) {
		return nil
	}
	return out
}

// historyFloor is the oldest instant the kept history answers for; capped is false when the
// owner keeps history forever (or no site config is wired).
func (s *Server) historyFloor(ctx context.Context) (floor time.Time, capped bool, err error) {
	read := s.historyYears
	if read == nil {
		if s.siteConfig == nil {
			return time.Time{}, false, nil
		}
		read = s.siteConfig.HistoryRetentionYears
	}
	years, err := read(ctx)
	if err != nil {
		return time.Time{}, false, err
	}
	floor, capped = history.RetentionFloor(time.Now(), years)
	return floor, capped, nil
}

func toHistoryVersionDTO(v history.Version, withSnapshot bool) historyVersionDTO {
	d := historyVersionDTO{
		ID: v.ID, Kind: string(v.Kind), ObjectID: v.ObjectID, Op: v.Op,
		ValidFrom: v.ValidFrom, ValidTo: v.ValidTo, ChangedBy: v.ChangedBy, EndedBy: v.EndedBy,
	}
	if withSnapshot {
		d.Snapshot = v.Snapshot
	}
	return d
}

// historyAvailable answers 503 and returns false when no history reader is wired.
func (s *Server) historyAvailable(w http.ResponseWriter) bool {
	if s.historyAPI == nil {
		writeError(w, http.StatusServiceUnavailable, "history is not available")
		return false
	}
	return true
}

// historyTimeParam reads an optional RFC 3339 query parameter; ok is false after a 400.
func historyTimeParam(w http.ResponseWriter, q url.Values, name string) (t time.Time, ok bool) {
	v := q.Get(name)
	if v == "" {
		return time.Time{}, true
	}
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		writeError(w, http.StatusBadRequest, name+" must be RFC 3339")
		return time.Time{}, false
	}
	return t.UTC(), true
}

func (s *Server) handleHistoryList(w http.ResponseWriter, r *http.Request) {
	if !s.historyAvailable(w) {
		return
	}
	q := r.URL.Query()
	lq := history.ListQuery{Kind: history.Kind(q.Get("kind")), ObjectID: q.Get("object_id"), Cursor: q.Get("cursor")}
	if lq.Kind != "" && !lq.Kind.Valid() {
		writeError(w, http.StatusBadRequest, "unknown kind")
		return
	}
	if lq.ObjectID != "" && lq.Kind == "" {
		writeError(w, http.StatusBadRequest, "object_id needs kind")
		return
	}
	var ok bool
	if lq.From, ok = historyTimeParam(w, q, "from"); !ok {
		return
	}
	if lq.To, ok = historyTimeParam(w, q, "to"); !ok {
		return
	}
	pp := httpx.NewPaging(q, 200)
	lq.Limit = pp.Size("limit", "per_page", 50)
	if pp.Err() != nil {
		writeError(w, http.StatusBadRequest, pp.Err().Error())
		return
	}

	if lq.Kind != "" {
		if !canReadKind(r.Context(), lq.Kind) {
			// Filtered, not refused: the store is not asked (it needs Kind when object_id is set).
			writeJSON(w, http.StatusOK, map[string]any{"data": []historyVersionDTO{}, "meta": historyMeta{}})
			return
		}
	} else {
		lq.Kinds = readableKinds(r.Context())
	}
	floor, capped, err := s.historyFloor(r.Context())
	if err != nil {
		s.logger.Error("history retention", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to read history")
		return
	}
	if capped {
		// Hide what Prune would delete; clamping From would also hide current states that began earlier.
		lq.Floor = floor
	}

	page, err := s.historyAPI.List(r.Context(), lq)
	switch {
	case errors.Is(err, history.ErrBadCursor):
		writeError(w, http.StatusBadRequest, "invalid cursor")
		return
	case err != nil:
		s.logger.Error("history list failed", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to read history")
		return
	}
	data := make([]historyVersionDTO, 0, len(page.Versions))
	for _, v := range page.Versions {
		data = append(data, toHistoryVersionDTO(v, false))
	}
	meta := historyMeta{}
	if page.Next != "" {
		meta.NextCursor = &page.Next
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": data, "meta": meta})
}

func (s *Server) handleHistoryAsOf(w http.ResponseWriter, r *http.Request) {
	if !s.historyAvailable(w) {
		return
	}
	kind := history.Kind(r.PathValue("kind"))
	if !kind.Valid() {
		writeError(w, http.StatusBadRequest, "unknown kind")
		return
	}
	if !canReadKind(r.Context(), kind) {
		// Same answer as "no state at that time", before any retention check: no oracle.
		writeError(w, http.StatusNotFound, "no state at that time")
		return
	}
	now := time.Now().UTC()
	at := now
	if v := r.URL.Query().Get("as_of"); v != "" {
		var err error
		if at, err = history.ParseAsOf(v, s.siteLocation(r.Context())); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if at.After(now) {
			writeError(w, http.StatusBadRequest, "as_of must not be in the future")
			return
		}
	}
	floor, capped, err := s.historyFloor(r.Context())
	if err != nil {
		s.logger.Error("history retention", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to read history")
		return
	}
	if capped && at.Before(floor) {
		writeError(w, http.StatusGone, "as_of is outside the kept history")
		return
	}
	v, err := s.historyAPI.AsOf(r.Context(), kind, r.PathValue("id"), at)
	switch {
	case errors.Is(err, history.ErrNotFound):
		writeError(w, http.StatusNotFound, "no state at that time")
		return
	case err != nil:
		s.logger.Error("history as-of failed", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to read history")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": toHistoryVersionDTO(*v, true)})
}

func (s *Server) handleTimeline(w http.ResponseWriter, r *http.Request) {
	if !s.historyAvailable(w) {
		return
	}
	q := r.URL.Query()
	tq := history.TimelineQuery{}
	for _, k := range q["kind"] {
		if !history.Kind(k).Valid() {
			writeError(w, http.StatusBadRequest, "unknown kind")
			return
		}
		tq.Kinds = append(tq.Kinds, history.Kind(k))
	}
	if v := q.Get("before"); v != "" {
		if tq.Before = history.DecodeCursor(v); tq.Before == nil {
			writeError(w, http.StatusBadRequest, "invalid cursor")
			return
		}
	}
	var ok bool
	if tq.From, ok = historyTimeParam(w, q, "from"); !ok {
		return
	}
	if tq.To, ok = historyTimeParam(w, q, "to"); !ok {
		return
	}
	pp := httpx.NewPaging(q, 200)
	tq.Limit = pp.Size("limit", "per_page", 50)
	if pp.Err() != nil {
		writeError(w, http.StatusBadRequest, pp.Err().Error())
		return
	}

	if len(tq.Kinds) > 0 {
		// Non-nil even when nothing is left: a nil slice would mean every kind to the store.
		readable := make([]history.Kind, 0, len(tq.Kinds))
		for _, k := range tq.Kinds {
			if canReadKind(r.Context(), k) {
				readable = append(readable, k)
			}
		}
		tq.Kinds = readable
	} else {
		tq.Kinds = readableKinds(r.Context())
	}

	floor, capped, err := s.historyFloor(r.Context())
	if err != nil {
		s.logger.Error("history retention", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to read history")
		return
	}
	if capped && (tq.From.IsZero() || tq.From.Before(floor)) {
		tq.From = floor
	}

	// An empty Kinds means every kind to the store, so "no readable kind" never reaches it.
	var page history.TimelinePage
	if tq.Kinds == nil || len(tq.Kinds) > 0 {
		if page, err = s.historyAPI.Timeline(r.Context(), tq); err != nil {
			s.logger.Error("history timeline failed", "error", err)
			writeError(w, http.StatusInternalServerError, "failed to read history")
			return
		}
	}
	data := make([]historyChangeDTO, 0, len(page.Changes))
	for _, c := range page.Changes {
		data = append(data, historyChangeDTO{
			Kind: string(c.Kind), Verb: string(c.Verb), At: c.At, Label: c.Label,
			ObjectID: c.ObjectID, Count: c.Count, Actor: c.Actor,
		})
	}
	meta := historyMeta{}
	if page.Next != nil {
		next := page.Next.Encode()
		meta.NextCursor = &next
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": data, "meta": meta})
}
