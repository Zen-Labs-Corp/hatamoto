package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/pluginhost"
	"hatamoto.dev/core/internal/staticexport"
	"hatamoto.dev/sdk"
)

type stubMediaIndex struct {
	gated map[string]media.Gated
	err   error
}

func (x stubMediaIndex) Lookup(_ context.Context, rel string) (media.Gated, bool, error) {
	g, ok := x.gated[rel]
	return g, ok, x.err
}

type stubMediaChecker struct {
	calls  int
	grant  bool
	gotID  string
	gotReq sdk.AccessRequirement
}

func (c *stubMediaChecker) GrantedMedia(_ context.Context, _ map[string]string, id string, req sdk.AccessRequirement) bool {
	c.calls++
	c.gotID, c.gotReq = id, req
	return c.grant
}

const gatedPNG = "\x89PNG\r\n\x1a\n0123456789"

var gatedID = uuid.MustParse("11111111-2222-3333-4444-555555555555")

// gatedRig serves dir through a gate whose index gates p.png and p_large.png.
func gatedRig(t *testing.T, g *mediaGate) http.Handler {
	t.Helper()
	dir := t.TempDir()
	for _, n := range []string{"p.png", "p_large.png", "open.png"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(gatedPNG), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	svc := media.NewService(nil, media.Config{UploadDir: dir, MaxSizeMB: 1}, slog.Default())
	s := &Server{mediaService: svc, mediaGate: g}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /media/{rest...}", s.handleServeMedia)
	mux.HandleFunc("HEAD /media/{rest...}", s.handleServeMedia)
	return mux
}

func testGate(chk *stubMediaChecker) *mediaGate {
	acc := media.Gated{ID: gatedID, Access: entity.Access{Level: entity.LevelMembers}}
	return &mediaGate{
		index: stubMediaIndex{gated: map[string]media.Gated{"p.png": acc, "p_large.png": acc}},
		check: chk,
		provider: func() (pluginhost.AccessProviderInfo, bool) {
			return pluginhost.AccessProviderInfo{Plugin: "x", Session: "hmp_x_s", GateType: "x_gate", SDK: "^0.32"}, true
		},
	}
}

func mediaReq(h http.Handler, method, path string, cookie bool, hdr map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/media/"+path, nil)
	if cookie {
		req.AddCookie(&http.Cookie{Name: "hmp_x_s", Value: "ok"})
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func wantPrivate(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	h := w.Header()
	if h.Get("Cache-Control") != "private, no-store" || h.Get("X-Robots-Tag") != "noindex" || h.Get("ETag") != "" {
		t.Errorf("gated headers = %v", h)
	}
}

func TestMediaGate_AnonymousIsDenied(t *testing.T) {
	chk := &stubMediaChecker{grant: true}
	w := mediaReq(gatedRig(t, testGate(chk)), http.MethodGet, "p.png", false, nil)
	if w.Code != http.StatusForbidden || strings.Contains(w.Body.String(), "0123456789") {
		t.Fatalf("anonymous = %d %q", w.Code, w.Body.String())
	}
	wantPrivate(t, w)
	if w.Header().Get(staticexport.GatedHeader) != "media" {
		t.Errorf("no export marker: %v", w.Header())
	}
	if chk.calls != 0 {
		t.Errorf("checker called %d times without a session cookie", chk.calls)
	}
}

func TestMediaGate_GrantedServesBytesAndRanges(t *testing.T) {
	chk := &stubMediaChecker{grant: true}
	h := gatedRig(t, testGate(chk))
	w := mediaReq(h, http.MethodGet, "p.png", true, nil)
	if w.Code != 200 || w.Body.String() != gatedPNG {
		t.Fatalf("granted = %d %q", w.Code, w.Body.String())
	}
	wantPrivate(t, w)
	if chk.gotID != gatedID.String() || chk.gotReq.Level != "members" {
		t.Errorf("asked %q %+v", chk.gotID, chk.gotReq)
	}
	w = mediaReq(h, http.MethodGet, "p.png", true, map[string]string{"Range": "bytes=0-3"})
	if w.Code != http.StatusPartialContent || w.Body.Len() != 4 {
		t.Errorf("range = %d %q", w.Code, w.Body.String())
	}
	wantPrivate(t, w)
}

func TestMediaGate_RefusedProviderAnswerIsDenied(t *testing.T) {
	chk := &stubMediaChecker{}
	w := mediaReq(gatedRig(t, testGate(chk)), http.MethodGet, "p.png", true, nil)
	if w.Code != http.StatusForbidden || chk.calls != 1 {
		t.Errorf("refused = %d, calls %d", w.Code, chk.calls)
	}
	wantPrivate(t, w)
}

func TestMediaGate_NoProviderIsDenied(t *testing.T) {
	g := testGate(&stubMediaChecker{grant: true})
	g.provider = func() (pluginhost.AccessProviderInfo, bool) { return pluginhost.AccessProviderInfo{}, false }
	if w := mediaReq(gatedRig(t, g), http.MethodGet, "p.png", true, nil); w.Code != http.StatusForbidden {
		t.Errorf("no provider = %d", w.Code)
	}
}

func TestMediaGate_HeadDeniedHasNoSize(t *testing.T) {
	w := mediaReq(gatedRig(t, testGate(&stubMediaChecker{})), http.MethodHead, "p.png", false, nil)
	if w.Code != http.StatusForbidden || w.Header().Get("Content-Length") != "" || w.Body.Len() != 0 {
		t.Errorf("HEAD = %d %v", w.Code, w.Header())
	}
	wantPrivate(t, w)
}

func TestMediaGate_ConditionalRequestIsCheckedFirst(t *testing.T) {
	h := gatedRig(t, testGate(&stubMediaChecker{}))
	open := mediaReq(h, http.MethodGet, "open.png", false, nil)
	etag := open.Header().Get("ETag")
	if etag == "" {
		t.Fatal("ungated file has no ETag")
	}
	w := mediaReq(h, http.MethodGet, "p.png", false, map[string]string{"If-None-Match": etag, "If-Modified-Since": "Mon, 02 Jan 2090 15:04:05 GMT"})
	if w.Code != http.StatusForbidden {
		t.Errorf("conditional = %d, want 403", w.Code)
	}
}

func TestMediaGate_VariantFollowsParentDecision(t *testing.T) {
	chk := &stubMediaChecker{grant: true}
	h := gatedRig(t, testGate(chk))
	if w := mediaReq(h, http.MethodGet, "p_large.png", false, nil); w.Code != http.StatusForbidden {
		t.Errorf("variant anonymous = %d", w.Code)
	}
	if w := mediaReq(h, http.MethodGet, "p_large.png", true, nil); w.Code != 200 {
		t.Errorf("variant granted = %d", w.Code)
	}
}

func TestMediaGate_StaffIsServed(t *testing.T) {
	g := testGate(&stubMediaChecker{})
	var got uuid.UUID
	g.staff = func(_ *http.Request, id uuid.UUID) bool { got = id; return true }
	w := mediaReq(gatedRig(t, g), http.MethodGet, "p.png", false, nil)
	if w.Code != 200 || got != gatedID {
		t.Errorf("staff = %d (id %v)", w.Code, got)
	}
	wantPrivate(t, w)
}

func TestMediaGate_IndexErrorFailsClosed(t *testing.T) {
	g := testGate(&stubMediaChecker{grant: true})
	g.index = stubMediaIndex{err: errors.New("db down")}
	w := mediaReq(gatedRig(t, g), http.MethodGet, "open.png", true, nil)
	if w.Code != http.StatusServiceUnavailable || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Errorf("index error = %d %v", w.Code, w.Header())
	}
}

func TestMediaGate_UngatedIsUntouched(t *testing.T) {
	chk := &stubMediaChecker{grant: true}
	w := mediaReq(gatedRig(t, testGate(chk)), http.MethodGet, "open.png", true, nil)
	h := w.Header()
	if w.Code != 200 || h.Get("ETag") == "" || h.Get("Cache-Control") != "public, max-age=86400, must-revalidate" || h.Get("X-Robots-Tag") != "" {
		t.Errorf("ungated = %d %v", w.Code, h)
	}
	if chk.calls != 0 {
		t.Errorf("checker called for an ungated file")
	}
}

func TestServeMedia_StagedKeyIsNotServed(t *testing.T) {
	dir := t.TempDir()
	key := "2e0b8f2a-0903-4817-a21f-ed8a69a1e6f3/staged/run/abc.png"
	if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(key)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, key), []byte(gatedPNG), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Server{mediaService: media.NewService(nil, media.Config{UploadDir: dir, MaxSizeMB: 1}, slog.Default())}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /media/{rest...}", s.handleServeMedia)
	for _, p := range []string{key} {
		if w := mediaReq(mux, http.MethodGet, p, true, nil); w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "0123456789") {
			t.Errorf("%s = %d %q", p, w.Code, w.Body.String())
		}
	}
}

// deletedRig serves dir with a deleted-media index holding del.png, deleted
// during [delT0, delT0+1h) (both original and variant of one item), and an
// as-of gate with one superadmin session.
func deletedRig(t *testing.T, uid uuid.UUID) (http.Handler, *asOfGate) {
	t.Helper()
	h, g, _ := deletedRigWith(t, uid, []string{"del.png", "live.png"},
		func(context.Context) ([]history.DeletedMediaPath, error) {
			return []history.DeletedMediaPath{{Path: "del.png", Original: true, From: delT0, To: delT0.Add(time.Hour)}}, nil
		})
	return h, g
}

// deletedRigWith is deletedRig with its own files and index loader.
func deletedRigWith(t *testing.T, uid uuid.UUID, files []string, load func(context.Context) ([]history.DeletedMediaPath, error)) (http.Handler, *asOfGate, *Server) {
	t.Helper()
	dir := t.TempDir()
	for _, n := range files {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(gatedPNG), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	g := newTestAsOfGate(map[string]*auth.Claims{"sess": {UserID: uid, IsSuperadmin: true}})
	g.now = func() time.Time { return delT0.Add(24 * time.Hour) }
	s := &Server{
		mediaService: media.NewService(nil, media.Config{UploadDir: dir, MaxSizeMB: 1}, slog.Default()),
		asOf:         g,
		mediaDeleted: newDeletedMediaIndex(load),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /media/{rest...}", s.handleServeMedia)
	return mux, g, s
}

func deletedGet(h http.Handler, path string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/media/"+path, nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestMediaGate_DeletedIsServedOnlyAsOf(t *testing.T) {
	uid := uuid.New()
	h, g := deletedRig(t, uid)
	asOf := func(at time.Time) *http.Cookie {
		return &http.Cookie{Name: asOfCookie, Value: g.sign(at, uid, g.now().Add(time.Hour))}
	}
	sess := &http.Cookie{Name: auth.SessionCookieName, Value: "sess"}

	w := deletedGet(h, "del.png")
	if w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "0123456789") {
		t.Fatalf("anonymous = %d %q", w.Code, w.Body.String())
	}
	if w := deletedGet(h, "nope.png"); w.Code != http.StatusNotFound || w.Body.String() != deletedGet(h, "del.png").Body.String() {
		t.Errorf("a deleted file must look like a missing one: %d %q", w.Code, w.Body.String())
	}

	w = deletedGet(h, "del.png", asOf(delT0.Add(30*time.Minute)), sess)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "0123456789") {
		t.Fatalf("in-span as-of = %d %q", w.Code, w.Body.String())
	}
	wantPrivate(t, w)

	for name, at := range map[string]time.Time{"at delete": delT0.Add(time.Hour), "before upload": delT0.Add(-time.Second)} {
		if w := deletedGet(h, "del.png", asOf(at), sess); w.Code != http.StatusNotFound {
			t.Errorf("%s = %d", name, w.Code)
		}
	}
	if w := deletedGet(h, "del.png", asOf(delT0.Add(time.Minute))); w.Code != http.StatusNotFound {
		t.Errorf("as-of cookie without session = %d", w.Code)
	}
	if w := deletedGet(h, "live.png"); w.Code != http.StatusOK {
		t.Errorf("live file = %d", w.Code)
	}
}

func TestMediaGate_NoDeletedIndexIsUntouched(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "p.png"), []byte(gatedPNG), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Server{mediaService: media.NewService(nil, media.Config{UploadDir: dir, MaxSizeMB: 1}, slog.Default())}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /media/{rest...}", s.handleServeMedia)
	if w := deletedGet(mux, "p.png"); w.Code != http.StatusOK || w.Header().Get("Cache-Control") == "private, no-store" {
		t.Fatalf("no index = %d %v", w.Code, w.Header())
	}
}

func TestMediaGate_DeletedIndexErrorServesLive(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "p.png"), []byte(gatedPNG), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Server{
		mediaService: media.NewService(nil, media.Config{UploadDir: dir, MaxSizeMB: 1}, slog.Default()),
		mediaDeleted: newDeletedMediaIndex(func(context.Context) ([]history.DeletedMediaPath, error) { return nil, errors.New("down") }),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /media/{rest...}", s.handleServeMedia)
	if w := deletedGet(mux, "p.png"); w.Code != http.StatusOK {
		t.Fatalf("index never loaded = %d", w.Code)
	}
}

func TestMediaGate_DeletedVariantContestedStem(t *testing.T) {
	uid := uuid.New()
	h, g, _ := deletedRigWith(t, uid,
		[]string{"photo.png", "photo_large.png", "photo.webp", "photo.svg", "photo_thumb.svg"},
		func(context.Context) ([]history.DeletedMediaPath, error) {
			return []history.DeletedMediaPath{
				{Path: "photo.png", Original: true, From: delT0, To: delT0.Add(time.Hour)},
				{Path: "photo.svg", Original: true, Live: true},
				{Path: "photo_thumb.svg", Live: true},
			}, nil
		})
	for _, p := range []string{"photo_large.png", "photo.webp", "photo.png"} {
		if w := deletedGet(h, p); w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "0123456789") {
			t.Errorf("anonymous %s = %d %q", p, w.Code, w.Body.String())
		}
	}
	for _, p := range []string{"photo.svg", "photo_thumb.svg"} {
		if w := deletedGet(h, p); w.Code != http.StatusOK {
			t.Errorf("live %s = %d", p, w.Code)
		}
	}
	asOf := &http.Cookie{Name: asOfCookie, Value: g.sign(delT0.Add(30*time.Minute), uid, g.now().Add(time.Hour))}
	sess := &http.Cookie{Name: auth.SessionCookieName, Value: "sess"}
	w := deletedGet(h, "photo_large.png", asOf, sess)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "0123456789") {
		t.Fatalf("in-span as-of = %d %q", w.Code, w.Body.String())
	}
	wantPrivate(t, w)
}

func TestMediaGate_StaleIndexAfterFailedReload(t *testing.T) {
	var mu sync.Mutex
	var fail bool
	var rows = []history.DeletedMediaPath{{Path: "del2.png", Original: true, Live: true}}
	var clk = delT0
	h, _, s := deletedRigWith(t, uuid.New(), []string{"del2.png", "live.png"},
		func(context.Context) ([]history.DeletedMediaPath, error) {
			mu.Lock()
			defer mu.Unlock()
			if fail {
				return nil, errors.New("down")
			}
			return rows, nil
		})
	s.mediaDeleted.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return clk }
	set := func(f func()) { mu.Lock(); f(); mu.Unlock() }

	if w := deletedGet(h, "del2.png"); w.Code != http.StatusOK {
		t.Fatalf("live before delete = %d", w.Code)
	}
	set(func() { fail = true })
	s.mediaDeleted.invalidate()
	for _, p := range []string{"del2.png", "live.png"} {
		w := deletedGet(h, p)
		if w.Code != http.StatusServiceUnavailable || strings.Contains(w.Body.String(), "0123456789") ||
			w.Header().Get("Cache-Control") != "private, no-store" {
			t.Errorf("stale %s = %d %v %q", p, w.Code, w.Header(), w.Body.String())
		}
	}
	set(func() {
		fail = false
		rows = []history.DeletedMediaPath{
			{Path: "del2.png", Original: true, From: delT0, To: delT0.Add(time.Hour)},
			{Path: "live.png", Original: true, Live: true},
		}
		clk = clk.Add(deletedMediaRetry)
	})
	if w := deletedGet(h, "del2.png"); w.Code != http.StatusNotFound {
		t.Errorf("deleted after reload = %d", w.Code)
	}
	if w := deletedGet(h, "live.png"); w.Code != http.StatusOK {
		t.Errorf("live after reload = %d", w.Code)
	}
}
