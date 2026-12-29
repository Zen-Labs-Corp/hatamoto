package server

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/middleware"
)

// fakeHistory records the last query of each call and answers from its fields.
type fakeHistory struct {
	list     history.ListQuery
	listPage history.ListPage
	listErr  error
	asOfAt   time.Time
	asOfKind history.Kind
	asOfID   string
	version  *history.Version
	asOfErr  error
	timeline history.TimelineQuery
	tlPage   history.TimelinePage

	listCalls, asOfCalls, timelineCalls int
}

func (f *fakeHistory) List(_ context.Context, q history.ListQuery) (history.ListPage, error) {
	f.list = q
	f.listCalls++
	return f.listPage, f.listErr
}

func (f *fakeHistory) AsOf(_ context.Context, k history.Kind, id string, at time.Time) (*history.Version, error) {
	f.asOfKind, f.asOfID, f.asOfAt = k, id, at
	f.asOfCalls++
	return f.version, f.asOfErr
}

func (f *fakeHistory) Timeline(_ context.Context, q history.TimelineQuery) (history.TimelinePage, error) {
	f.timeline = q
	f.timelineCalls++
	return f.tlPage, nil
}

// historyAPIMux mounts the history routes as server_core does: key or session
// authentication, then the subject, then the RequireCan group. A session's role comes from
// the X-Test-Role header.
func historyAPIMux(f historyReader) http.Handler { return historyAPIMuxRetention(f, nil) }

// historyAPIMuxYears is historyAPIMux with a retention cap in years.
func historyAPIMuxYears(f historyReader, years int) http.Handler {
	return historyAPIMuxRetention(f, func(context.Context) (*int, error) { return &years, nil })
}

// historyAPIMuxRetention is historyAPIMux with the retention-cap read replaced (nil = kept forever).
func historyAPIMuxRetention(f historyReader, retention func(context.Context) (*int, error)) http.Handler {
	s := &Server{logger: slog.New(slog.NewTextHandler(io.Discard, nil)), historyYears: retention}
	if f != nil {
		s.historyAPI = f
	}
	keys := matrixKeys{
		"owner-read":            matrixKey("owner", auth.ScopeReadEntities),
		"owner-settings":        matrixKey("owner", auth.ScopeWriteSettings),
		"owner-menus":           matrixKey("owner", auth.ScopeWriteMenus),
		"owner-settings-themes": matrixKey("owner", auth.ScopeWriteSettings, auth.ScopeWriteThemes),
		"editor-all":            matrixKey("editor", auth.ScopeAll),
		"editor-read":           matrixKey("editor", auth.ScopeReadEntities),
		"owner-all-key":         matrixKey("owner", auth.ScopeAll),
	}
	session := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			injectRole(r.Header.Get("X-Test-Role"))(next).ServeHTTP(w, r)
		})
	}
	mux := http.NewServeMux()
	g := httpx.NewGroup(mux, "")
	r := g.Group("/api/v1", middleware.AuthOrAPIKey(keys, allowAll{}, session), middleware.AttachSubject)
	s.mountHistoryAPIRoutes(r)
	return mux
}

func historyGet(h http.Handler, target string, hdr ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

type historyBody struct {
	Data []map[string]any `json:"data"`
	Meta struct {
		NextCursor *string `json:"next_cursor"`
	} `json:"meta"`
}

func TestHistoryAPIListOwnerSession(t *testing.T) {
	next := "123.4"
	f := &fakeHistory{listPage: history.ListPage{
		Versions: []history.Version{{ID: 7, Kind: history.KindMenu, ObjectID: "m1", Op: "update", ValidFrom: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)}},
		Next:     next,
	}}
	rec := historyGet(historyAPIMux(f), "/api/v1/history?kind=menu&object_id=m1&from=2026-01-01T00:00:00Z&limit=5&cursor=abc", "X-Test-Role", "owner")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var body historyBody
	if err := jsonx.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Data) != 1 || body.Data[0]["kind"] != "menu" || body.Data[0]["object_id"] != "m1" {
		t.Errorf("data = %v", body.Data)
	}
	if _, has := body.Data[0]["snapshot"]; has {
		t.Error("list rows must not carry a snapshot")
	}
	if body.Meta.NextCursor == nil || *body.Meta.NextCursor != next {
		t.Errorf("next_cursor = %v", body.Meta.NextCursor)
	}
	q := f.list
	if q.Kind != history.KindMenu || q.ObjectID != "m1" || q.Limit != 5 || q.Cursor != "abc" || !q.From.Equal(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)) || !q.To.IsZero() {
		t.Errorf("query = %+v", q)
	}
}

func TestHistoryAPIKeysAndRoles(t *testing.T) {
	f := &fakeHistory{version: &history.Version{Kind: history.KindMenu, ObjectID: "x", Snapshot: jsontext.Value(`{}`)}}
	h := historyAPIMux(f)
	paths := []string{"/api/v1/history", "/api/v1/history/site_config/site", "/api/v1/timeline"}
	cases := []struct {
		name string
		hdr  []string
		want int
	}{
		{"owner session", []string{"X-Test-Role", "owner"}, 200},
		{"owner key write:settings", []string{"X-API-Key", "owner-settings"}, 200},
		{"owner key read:entities only", []string{"X-API-Key", "owner-read"}, 403},
		{"owner key *", []string{"X-API-Key", "owner-all-key"}, 200},
		{"editor session", []string{"X-Test-Role", "editor"}, 403},
		{"editor key *", []string{"X-API-Key", "editor-all"}, 403},
		{"editor key read:entities", []string{"X-API-Key", "editor-read"}, 403},
		{"owner key write:menus only", []string{"X-API-Key", "owner-menus"}, 403},
		{"anonymous", nil, 401},
	}
	for _, c := range cases {
		for _, p := range paths {
			if rec := historyGet(h, p, c.hdr...); rec.Code != c.want {
				t.Errorf("%s GET %s: %d, want %d", c.name, p, rec.Code, c.want)
			}
		}
	}
}

func TestHistoryKindActionsCoverEveryKind(t *testing.T) {
	for _, k := range history.Kinds() {
		if _, ok := historyKindAction[k]; !ok {
			t.Errorf("history kind %q has no entry in historyKindAction", k)
		}
	}
}

func TestHistoryAPIThemeKindsNeedWriteThemes(t *testing.T) {
	themeVer := history.Version{ID: 1, Kind: history.KindThemeSettings, ObjectID: "aurora", Op: "update", Snapshot: jsontext.Value(`{"accent":"#123"}`)}
	f := &fakeHistory{
		version:  &themeVer,
		listPage: history.ListPage{Versions: []history.Version{themeVer}},
		tlPage:   history.TimelinePage{Changes: []history.Change{{Kind: history.KindThemeActive, Verb: "update", ObjectID: "site"}}},
	}
	h := historyAPIMux(f)
	settings := []string{"X-API-Key", "owner-settings"}
	themes := []string{"X-API-Key", "owner-settings-themes"}
	rows := func(rec *httptest.ResponseRecorder) int {
		t.Helper()
		var body historyBody
		if err := jsonx.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return len(body.Data)
	}

	// Explicit kind filters the caller cannot read answer 200 with no rows, without asking the store.
	for _, p := range []string{
		"/api/v1/history?kind=theme_settings",
		"/api/v1/history?kind=theme_active&object_id=site",
		"/api/v1/timeline?kind=theme_settings",
		"/api/v1/timeline?kind=theme_active&kind=theme_settings",
	} {
		*f = fakeHistory{version: f.version, listPage: f.listPage, tlPage: f.tlPage}
		rec := historyGet(h, p, settings...)
		if rec.Code != 200 || rows(rec) != 0 || f.listCalls+f.timelineCalls != 0 {
			t.Errorf("write:settings GET %s = %d, %d rows, %d store calls; want 200, 0, 0", p, rec.Code, rows(rec), f.listCalls+f.timelineCalls)
		}
		if rec := historyGet(h, p, themes...); rec.Code != 200 || rows(rec) != 1 {
			t.Errorf("write:settings+write:themes GET %s = %d, %d rows, want 200, 1", p, rec.Code, rows(rec))
		}
	}

	// Mixed timeline filter: the readable kind survives, the store never sees the theme kind.
	rec := historyGet(h, "/api/v1/timeline?kind=site_config&kind=theme_active", settings...)
	if rec.Code != 200 || !slices.Equal(f.timeline.Kinds, []history.Kind{history.KindSiteConfig}) {
		t.Errorf("mixed timeline = %d, store kinds %v, want 200, [site_config]", rec.Code, f.timeline.Kinds)
	}
	historyGet(h, "/api/v1/timeline?kind=site_config&kind=theme_active", themes...)
	if !slices.Equal(f.timeline.Kinds, []history.Kind{history.KindSiteConfig, history.KindThemeActive}) {
		t.Errorf("themes key timeline kinds = %v", f.timeline.Kinds)
	}

	// As-of of a kind the caller cannot read is "no state", and the store is not asked.
	for _, p := range []string{"/api/v1/history/theme_settings/aurora", "/api/v1/history/theme_active/site"} {
		f.asOfCalls = 0
		rec := historyGet(h, p, settings...)
		if rec.Code != 404 || !strings.Contains(rec.Body.String(), "no state at that time") || f.asOfCalls != 0 {
			t.Errorf("write:settings GET %s = %d %s, %d store calls; want 404, 0", p, rec.Code, rec.Body, f.asOfCalls)
		}
		if rec := historyGet(h, p, themes...); rec.Code != 200 {
			t.Errorf("write:settings+write:themes GET %s = %d, want 200", p, rec.Code)
		}
	}

	// The allowed caller gets the snapshot, same shape as before.
	rec = historyGet(h, "/api/v1/history/theme_settings/aurora", themes...)
	var body struct {
		Data struct {
			Snapshot jsontext.Value `json:"snapshot"`
		} `json:"data"`
	}
	if err := jsonx.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body.Data.Snapshot), `"accent"`) {
		t.Errorf("body = %s", rec.Body)
	}

	// Unfiltered list and timeline ask the store only for readable kinds.
	themeKinds := []history.Kind{history.KindThemeSettings, history.KindThemeActive}
	for _, c := range []struct {
		path string
		got  func() []history.Kind
	}{
		{"/api/v1/history", func() []history.Kind { return f.list.Kinds }},
		{"/api/v1/timeline", func() []history.Kind { return f.timeline.Kinds }},
	} {
		if rec := historyGet(h, c.path, settings...); rec.Code != 200 {
			t.Fatalf("write:settings GET %s = %d", c.path, rec.Code)
		}
		kinds := c.got()
		if !slices.Contains(kinds, history.KindSiteConfig) {
			t.Errorf("%s write:settings kinds = %v, want site_config in it", c.path, kinds)
		}
		for _, k := range themeKinds {
			if slices.Contains(kinds, k) {
				t.Errorf("%s write:settings kinds = %v, must omit %s", c.path, kinds, k)
			}
		}

		historyGet(h, c.path, themes...)
		kinds = c.got()
		for _, k := range themeKinds {
			if !slices.Contains(kinds, k) {
				t.Errorf("%s write:settings+write:themes kinds = %v, want %s", c.path, kinds, k)
			}
		}
	}

	// Owner session and owner * key: no restriction.
	historyGet(h, "/api/v1/history", "X-Test-Role", "owner")
	if f.list.Kinds != nil {
		t.Errorf("owner session list kinds = %v, want nil", f.list.Kinds)
	}
	historyGet(h, "/api/v1/timeline", "X-API-Key", "owner-all-key")
	if f.timeline.Kinds != nil {
		t.Errorf("owner * key timeline kinds = %v, want nil", f.timeline.Kinds)
	}
}

func TestHistoryAPIRetentionFloor(t *testing.T) {
	owner := []string{"X-Test-Role", "owner"}
	now := time.Now().UTC()
	day := func(t time.Time) string { return t.Format("2006-01-02") }
	near := func(t *testing.T, what string, got, want time.Time) {
		t.Helper()
		if d := got.Sub(want); d < -time.Minute || d > time.Minute {
			t.Errorf("%s = %v, want about %v", what, got, want)
		}
	}
	floor := now.AddDate(-1, 0, 0)
	newFake := func() *fakeHistory {
		return &fakeHistory{version: &history.Version{ID: 1, Kind: history.KindMenu, ObjectID: "m1", Snapshot: jsontext.Value(`{}`)}}
	}

	f := newFake()
	h := historyAPIMuxYears(f, 1)
	rec := historyGet(h, "/api/v1/history/menu/m1?as_of="+day(now.AddDate(-2, 0, 0)), owner...)
	if rec.Code != 410 || !strings.Contains(rec.Body.String(), "as_of is outside the kept history") {
		t.Errorf("as_of before the floor: %d %s", rec.Code, rec.Body)
	}
	if f.asOfKind != "" {
		t.Error("the store was asked for a state outside the kept history")
	}
	if rec := historyGet(h, "/api/v1/history/menu/m1?as_of="+day(now.AddDate(0, -6, 0)), owner...); rec.Code != 200 {
		t.Errorf("as_of inside the cap: %d", rec.Code)
	}

	historyGet(h, "/api/v1/timeline", owner...)
	near(t, "timeline from, none given", f.timeline.From, floor)
	historyGet(h, "/api/v1/timeline?from="+now.AddDate(-3, 0, 0).Format(time.RFC3339), owner...)
	near(t, "timeline from before the floor", f.timeline.From, floor)
	week := now.AddDate(0, 0, -7)
	historyGet(h, "/api/v1/timeline?from="+week.Format(time.RFC3339), owner...)
	near(t, "timeline from after the floor", f.timeline.From, week)

	historyGet(h, "/api/v1/history", owner...)
	near(t, "list floor", f.list.Floor, floor)
	if !f.list.From.IsZero() {
		t.Errorf("list from = %v, want it left open", f.list.From)
	}

	// No cap: nothing changes.
	f = newFake()
	h = historyAPIMux(f)
	historyGet(h, "/api/v1/history", owner...)
	historyGet(h, "/api/v1/timeline", owner...)
	if !f.list.Floor.IsZero() || !f.timeline.From.IsZero() {
		t.Errorf("no cap: list floor %v, timeline from %v", f.list.Floor, f.timeline.From)
	}
	if rec := historyGet(h, "/api/v1/history/menu/m1?as_of="+day(now.AddDate(-2, 0, 0)), owner...); rec.Code != 200 {
		t.Errorf("no cap as_of: %d", rec.Code)
	}

	// A failed cap read is a 500 on every route.
	h = historyAPIMuxRetention(newFake(), func(context.Context) (*int, error) { return nil, errors.New("boom") })
	for _, p := range []string{"/api/v1/history", "/api/v1/history/menu/m1", "/api/v1/timeline"} {
		rec := historyGet(h, p, owner...)
		if rec.Code != 500 || !strings.Contains(rec.Body.String(), "failed to read history") {
			t.Errorf("GET %s with a failing cap read: %d %s", p, rec.Code, rec.Body)
		}
	}
}

func TestHistoryAPIAsOf(t *testing.T) {
	snap := jsontext.Value(`{"name":"Main"}`)
	f := &fakeHistory{version: &history.Version{ID: 3, Kind: history.KindMenu, ObjectID: "m1", Op: "insert", Snapshot: snap}}
	h := historyAPIMux(f)
	owner := []string{"X-Test-Role", "owner"}

	rec := historyGet(h, "/api/v1/history/menu/m1?as_of=2026-03-14T09:30:00%2B01:00", owner...)
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if want := time.Date(2026, 3, 14, 8, 30, 0, 0, time.UTC); !f.asOfAt.Equal(want) || f.asOfAt.Location() != time.UTC {
		t.Errorf("fake got %v, want %v", f.asOfAt, want)
	}
	if f.asOfKind != history.KindMenu || f.asOfID != "m1" {
		t.Errorf("fake got %s %s", f.asOfKind, f.asOfID)
	}
	var body struct {
		Data struct {
			Snapshot jsontext.Value `json:"snapshot"`
			Op       string         `json:"op"`
		} `json:"data"`
	}
	if err := jsonx.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body.Data.Snapshot), `"name"`) || body.Data.Op != "insert" {
		t.Errorf("body = %s", rec.Body)
	}

	// No as_of: now.
	before := time.Now().UTC()
	if rec := historyGet(h, "/api/v1/history/menu/m1", owner...); rec.Code != 200 || f.asOfAt.Before(before) {
		t.Errorf("default as_of: %d at %v", rec.Code, f.asOfAt)
	}
	// A date is the end of that day (UTC here: no site config).
	if rec := historyGet(h, "/api/v1/history/menu/m1?as_of=2026-03-14", owner...); rec.Code != 200 || !f.asOfAt.Equal(time.Date(2026, 3, 14, 23, 59, 59, 999999000, time.UTC)) {
		t.Errorf("date as_of: %d at %v", rec.Code, f.asOfAt)
	}

	for target, want := range map[string]int{
		"/api/v1/history/nope/m1":                        400,
		"/api/v1/history/menu/m1?as_of=garbage":          400,
		"/api/v1/history/menu/m1?as_of=2999-01-01":       400,
		"/api/v1/history/menu/m1?as_of=2999-01-01T00:00": 400,
	} {
		if rec := historyGet(h, target, owner...); rec.Code != want {
			t.Errorf("GET %s: %d, want %d", target, rec.Code, want)
		}
	}

	f.asOfErr = history.ErrNotFound
	if rec := historyGet(h, "/api/v1/history/menu/m1?as_of=2026-03-14", owner...); rec.Code != 404 {
		t.Errorf("not found: %d", rec.Code)
	}
}

func TestHistoryAPIListParams(t *testing.T) {
	f := &fakeHistory{}
	h := historyAPIMux(f)
	owner := []string{"X-Test-Role", "owner"}

	if rec := historyGet(h, "/api/v1/history?limit=500", owner...); rec.Code != 200 || f.list.Limit != 200 {
		t.Errorf("limit=500: %d, fake saw %d", rec.Code, f.list.Limit)
	}
	if rec := historyGet(h, "/api/v1/history", owner...); rec.Code != 200 || f.list.Limit != 50 {
		t.Errorf("default limit: %d, fake saw %d", rec.Code, f.list.Limit)
	}
	for _, target := range []string{
		"/api/v1/history?kind=nope",
		"/api/v1/history?object_id=x",
		"/api/v1/history?from=yesterday",
		"/api/v1/history?to=2026-01-01",
		"/api/v1/history?limit=0",
		"/api/v1/history?per_page=5",
		"/api/v1/timeline?kind=nope",
		"/api/v1/timeline?before=junk",
		"/api/v1/timeline?from=x",
	} {
		if rec := historyGet(h, target, owner...); rec.Code != 400 {
			t.Errorf("GET %s: %d, want 400", target, rec.Code)
		}
	}

	f.listErr = history.ErrBadCursor
	if rec := historyGet(h, "/api/v1/history?cursor=zzz", owner...); rec.Code != 400 {
		t.Errorf("bad cursor: %d", rec.Code)
	}
	f.listErr = errors.New("boom")
	if rec := historyGet(h, "/api/v1/history", owner...); rec.Code != 500 || strings.Contains(rec.Body.String(), "boom") {
		t.Errorf("internal error: %d %s", rec.Code, rec.Body)
	}
}

func TestHistoryAPITimeline(t *testing.T) {
	at := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	actor := uuid.New()
	cur := history.Cursor{At: at, ID: 9}
	f := &fakeHistory{tlPage: history.TimelinePage{
		Changes: []history.Change{{Kind: history.KindMenu, Verb: history.VerbChanged, At: at, Label: "Main", ObjectID: "m1", Count: 2, Actor: &actor}},
		Next:    &cur,
	}}
	rec := historyGet(historyAPIMux(f), "/api/v1/timeline?kind=menu&kind=term&limit=10&before="+cur.Encode(), "X-Test-Role", "owner")
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var body struct {
		Data []historyChangeDTO `json:"data"`
		Meta historyMeta        `json:"meta"`
	}
	if err := jsonx.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	d := body.Data[0]
	if d.Verb != "changed" || d.Label != "Main" || d.Count != 2 || d.Actor == nil || *d.Actor != actor || !d.At.Equal(at) {
		t.Errorf("data = %+v", d)
	}
	if body.Meta.NextCursor == nil || *body.Meta.NextCursor != cur.Encode() {
		t.Errorf("next_cursor = %v", body.Meta.NextCursor)
	}
	q := f.timeline
	if len(q.Kinds) != 2 || q.Limit != 10 || q.Before == nil || q.Before.ID != 9 {
		t.Errorf("query = %+v", q)
	}
}

func TestHistoryAPIUnavailable(t *testing.T) {
	h := historyAPIMux(nil)
	for _, p := range []string{"/api/v1/history", "/api/v1/history/site_config/site", "/api/v1/timeline"} {
		if rec := historyGet(h, p, "X-Test-Role", "owner"); rec.Code != http.StatusServiceUnavailable {
			t.Errorf("GET %s: %d, want 503", p, rec.Code)
		}
	}
}
