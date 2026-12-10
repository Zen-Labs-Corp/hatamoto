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
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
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
