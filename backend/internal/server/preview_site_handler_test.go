package server

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/previewsite"
)

const previewSiteTestToken = "abcdefghijklmnopqrstuvwxyzabcdefghijklmnopq" // 43 characters

type previewSiteHarness struct {
	s     *Server
	store *fakePreviewSites
	logs  *bytes.Buffer
	site  *previewsite.Site
}

func newPreviewSiteHarness(t *testing.T, hasPassword bool) *previewSiteHarness {
	t.Helper()
	site := &previewsite.Site{ID: uuid.New(), Name: "Round one", TokenTail: "mnopq", ExpiresAt: previewSiteTestNow.Add(48 * time.Hour), HasPassword: hasPassword}
	store := &fakePreviewSites{site: site, state: previewsite.Active}
	g := newTestPreviewSiteGate(store)

	g.checkPassword = func(_ context.Context, _ *previewsite.Site, pw string) bool { return pw == "open sesame" }
	logs := &bytes.Buffer{}
	return &previewSiteHarness{
		s:     &Server{previewSiteGate: g, logger: slog.New(slog.NewTextHandler(logs, nil))},
		store: store, logs: logs, site: site,
	}
}

func (h *previewSiteHarness) get(path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.s.handlePreviewShare(w, previewSitePathRequest(http.MethodGet, path, nil))
	return w
}

func (h *previewSiteHarness) post(token, password string) *httptest.ResponseRecorder {
	form := url.Values{"password": {password}}
	r := previewSitePathRequest(http.MethodPost, previewPathPrefix+token, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.s.handlePreviewSitePassword(w, r)
	return w
}

func previewSitePathRequest(method, path string, body *strings.Reader) *http.Request {
	var r *http.Request
	if body != nil {
		r = httptest.NewRequest(method, path, body)
	} else {
		r = httptest.NewRequest(method, path, nil)
	}
	r.SetPathValue("token", strings.TrimPrefix(path, previewPathPrefix))
	return r
}

func (h *previewSiteHarness) audits() int {
	return strings.Count(h.logs.String(), "preview_site.open_first")
}

func assertPrivate(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	hd := w.Header()
	if hd.Get("Cache-Control") != "no-store" || hd.Get("X-Robots-Tag") != "noindex" || hd.Get("Referrer-Policy") != "no-referrer" {
		t.Errorf("headers %v", hd)
	}
}

func TestPreviewSiteHandlerUnknownFallsThrough(t *testing.T) {
	h := newPreviewSiteHarness(t, false)
	h.store.state = previewsite.Unknown
	if h.s.servePreviewSite(httptest.NewRecorder(), previewSitePathRequest("GET", previewPathPrefix+previewSiteTestToken, nil), previewSiteTestToken) {
		t.Error("an unknown token was taken")
	}
	// handlePreviewShare reaches the per-entry code, which answers a bare 404.
	if w := h.get(previewPathPrefix + previewSiteTestToken); w.Code != 404 {
		t.Errorf("status %d", w.Code)
	}
	if w := h.get(previewPathPrefix + "short"); w.Code != 404 {
		t.Errorf("short token: status %d", w.Code)
	}
}

func TestPreviewSiteHandlerEnded(t *testing.T) {
	h := newPreviewSiteHarness(t, false)
	h.store.state = previewsite.Ended
	w := h.get(previewPathPrefix + previewSiteTestToken)
	if w.Code != 410 || !strings.Contains(w.Body.String(), "This preview has ended") {
		t.Fatalf("status %d body %s", w.Code, w.Body.String())
	}
	assertPrivate(t, w)
	if c := w.Result().Cookies(); len(c) != 1 || c[0].MaxAge >= 0 {
		t.Errorf("cookie not cleared: %v", c)
	}
	if w := h.post(previewSiteTestToken, "x"); w.Code != 410 {
		t.Errorf("POST status %d", w.Code)
	}
}

func TestPreviewSiteHandlerOpen(t *testing.T) {
	h := newPreviewSiteHarness(t, false)
	w := h.get(previewPathPrefix + previewSiteTestToken)
	if w.Code != 303 || w.Header().Get("Location") != "/" {
		t.Fatalf("status %d location %q", w.Code, w.Header().Get("Location"))
	}
	assertPrivate(t, w)
	c := w.Result().Cookies()
	if len(c) != 1 || c[0].Name != previewSiteCookie || !c[0].HttpOnly || c[0].SameSite != http.SameSiteLaxMode || !c[0].Expires.Equal(h.site.ExpiresAt) {
		t.Fatalf("cookie %+v", c)
	}
	if !h.s.previewSiteGate.verify(previewSiteRequest(c[0].Value)) {
		t.Error("issued cookie does not verify")
	}
	if h.audits() != 1 {
		t.Errorf("first open audited %d times", h.audits())
	}
	if strings.Contains(h.logs.String(), previewSiteTestToken) {
		t.Error("the token was logged")
	}
	h.get(previewPathPrefix + previewSiteTestToken)
	if h.audits() != 1 {
		t.Errorf("second open audited: %d rows", h.audits())
	}
}

func TestPreviewSiteHandlerPassword(t *testing.T) {
	h := newPreviewSiteHarness(t, true)
	w := h.get(previewPathPrefix + previewSiteTestToken)
	if w.Code != 200 || len(w.Result().Cookies()) != 0 || !strings.Contains(w.Body.String(), `action="/preview/`+previewSiteTestToken+`"`) {
		t.Fatalf("password page: status %d cookies %v body %s", w.Code, w.Result().Cookies(), w.Body.String())
	}
	assertPrivate(t, w)
	if !strings.Contains(w.Body.String(), `content="noindex"`) {
		t.Error("page is not noindex")
	}

	w = h.post(previewSiteTestToken, "wrong")
	if w.Code != 401 || !strings.Contains(w.Body.String(), "That password is not right.") || len(w.Result().Cookies()) != 0 {
		t.Fatalf("wrong password: status %d", w.Code)
	}
	assertPrivate(t, w)
	if h.audits() != 0 {
		t.Error("a failed attempt was audited as an open")
	}

	w = h.post(previewSiteTestToken, "open sesame")
	if w.Code != 303 || len(w.Result().Cookies()) != 1 || h.audits() != 1 {
		t.Fatalf("right password: status %d cookies %v audits %d", w.Code, w.Result().Cookies(), h.audits())
	}

	// With the cookie the GET opens without the page.
	r := previewSitePathRequest("GET", previewPathPrefix+previewSiteTestToken, nil)
	r.AddCookie(w.Result().Cookies()[0])
	w2 := httptest.NewRecorder()
	h.s.handlePreviewShare(w2, r)
	if w2.Code != 303 {
		t.Errorf("with cookie: status %d", w2.Code)
	}
}

func TestPreviewSiteHandlerPasswordLimit(t *testing.T) {
	h := newPreviewSiteHarness(t, true)
	for i := 1; i <= 10; i++ {
		if w := h.post(previewSiteTestToken, "wrong"); w.Code != 401 {
			t.Fatalf("attempt %d: status %d", i, w.Code)
		}
	}
	if w := h.post(previewSiteTestToken, "wrong"); w.Code != 429 {
		t.Fatalf("11th attempt: status %d", w.Code)
	}
	if w := h.post(previewSiteTestToken, "open sesame"); w.Code != 429 {
		t.Errorf("the right password after the limit: status %d", w.Code)
	}
	other := strings.Repeat("z", shareTokenLen)
	if w := h.post(other, "open sesame"); w.Code != 303 {
		t.Errorf("another token: status %d", w.Code)
	}
}

func TestPreviewSiteHandlerPasswordUnknown(t *testing.T) {
	h := newPreviewSiteHarness(t, true)
	h.store.state = previewsite.Unknown
	if w := h.post(previewSiteTestToken, "x"); w.Code != 404 {
		t.Errorf("status %d", w.Code)
	}
	if w := h.post("short", "x"); w.Code != 404 {
		t.Errorf("short token: status %d", w.Code)
	}
}

func TestPreviewSiteHandlerExit(t *testing.T) {
	h := newPreviewSiteHarness(t, false)
	w := httptest.NewRecorder()
	h.s.handlePreviewSiteExit(w, httptest.NewRequest("GET", "/preview/exit", nil))
	if w.Code != 303 || w.Header().Get("Location") != "/" {
		t.Fatalf("status %d location %q", w.Code, w.Header().Get("Location"))
	}
	assertPrivate(t, w)
	if c := w.Result().Cookies(); len(c) != 1 || c[0].Name != previewSiteCookie || c[0].MaxAge >= 0 {
		t.Errorf("cookie not cleared: %v", c)
	}
}

func TestPreviewSitePasswordLimitFailsClosed(t *testing.T) {
	h := newPreviewSiteHarness(t, true)
	h.store.attemptErr = errors.New("database unavailable")
	if w := h.post(previewSiteTestToken, "open sesame"); w.Code != 503 || len(w.Result().Cookies()) != 0 {
		t.Fatalf("status %d cookies %v", w.Code, w.Result().Cookies())
	}
	if h.store.opens != 0 {
		t.Fatal("opened preview after limiter error")
	}
}
