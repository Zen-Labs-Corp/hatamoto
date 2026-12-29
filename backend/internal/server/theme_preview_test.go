package server

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/render"
)

func TestPreviewTokenSignatureAndExpiry(t *testing.T) {
	p := &themePreview{key: []byte("k1")}
	now := time.Now()
	tok := p.Token("sunrise", now)
	if theme, ok := p.verify(tok, now); !ok || theme != "sunrise" {
		t.Fatalf("verify = %q, %v", theme, ok)
	}
	if _, ok := p.verify(tok, now.Add(previewTTL+time.Minute)); ok {
		t.Error("an expired token verified")
	}
	other := &themePreview{key: []byte("k2")}
	if _, ok := other.verify(tok, now); ok {
		t.Error("a token signed with another key verified")
	}
	enc, sig, _ := strings.Cut(tok, ".")
	if _, ok := p.verify(enc+"A."+sig, now); ok {
		t.Error("a tampered payload verified")
	}
	for _, bad := range []string{"", "x", "a.b", "off"} {
		if _, ok := p.verify(bad, now); ok {
			t.Errorf("%q verified", bad)
		}
	}
}

func TestPreviewStartSetsCookieAndRedirects(t *testing.T) {
	p := &themePreview{key: []byte("k")}
	tok := p.Token("sunrise", time.Now())

	w := httptest.NewRecorder()
	if !p.start(w, httptest.NewRequest(http.MethodGet, "/blog?x=1&"+previewParam+"="+tok, nil)) {
		t.Fatal("start did not answer")
	}
	res := w.Result()
	c := res.Cookies()
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/blog?x=1" || len(c) != 1 || !c[0].HttpOnly || c[0].MaxAge <= 0 {
		t.Fatalf("status %d location %q cookies %+v", res.StatusCode, res.Header.Get("Location"), c)
	}
	if !strings.Contains(res.Header.Get("Cache-Control"), "no-store") {
		t.Errorf("Cache-Control = %q", res.Header.Get("Cache-Control"))
	}

	// A forged token or "off" clears instead of setting.
	for _, v := range []string{"forged.value", "off"} {
		w := httptest.NewRecorder()
		p.start(w, httptest.NewRequest(http.MethodGet, "/?"+previewParam+"="+v, nil))
		if c := w.Result().Cookies(); len(c) != 1 || c[0].MaxAge >= 0 {
			t.Errorf("%s: cookie %+v", v, c)
		}
	}
	if p.start(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/blog", nil)) {
		t.Error("a request without the parameter was answered")
	}
	var none *themePreview
	if none.start(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/?"+previewParam+"=x", nil)) || none.engine(httptest.NewRequest(http.MethodGet, "/", nil)) != nil {
		t.Error("a nil preview must be inert")
	}
}

// A preview request builds its view in the previewed theme's name, so the
// active theme's string overrides do not leak into it.
func TestPreviewBuildViewCarriesTheme(t *testing.T) {
	var seen string
	build := inPreviewTheme(func(ctx context.Context, _ *http.Request, _ *routeResult) (*render.PageView, error) {
		seen = stringsTheme(ctx, "active")
		return nil, nil
	}, "previewed")
	if _, err := build(context.Background(), nil, nil); err != nil {
		t.Fatal(err)
	}
	if seen != "previewed" {
		t.Errorf("theme seen by the view build = %q", seen)
	}
}

func TestPreviewStartRejectsSchemeRelativeTarget(t *testing.T) {
	p := &themePreview{key: []byte("k")}
	for _, target := range []string{
		"/%2Fevil.example?" + previewParam + "=x",
		"/%2Fevil.example/a?" + previewParam + "=off",
	} {
		w := httptest.NewRecorder()
		if !p.start(w, httptest.NewRequest(http.MethodGet, target, nil)) {
			t.Fatalf("%s: start did not answer", target)
		}
		if loc := w.Result().Header.Get("Location"); loc != "/" {
			t.Errorf("%s: Location = %q, want /", target, loc)
		}
	}
}

func TestPrivateAssetsKeepsNoStore(t *testing.T) {
	old := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=300")
		_, _ = w.Write([]byte("old"))
	})
	w := httptest.NewRecorder()
	privateAssets(old, nil).ServeHTTP(w, httptest.NewRequest("GET", "/theme/assets/img/logo.png", nil))
	if got := w.Header().Get("Cache-Control"); got != cachePrivate {
		t.Fatalf("Cache-Control = %q, want %q", got, cachePrivate)
	}
	if w.Body.String() != "old" {
		t.Fatalf("body = %q", w.Body.String())
	}
}

func TestPrivateAssetsFallsBackToToday(t *testing.T) {
	old := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	today := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=300")
		_, _ = w.Write([]byte("today css"))
	})
	w := httptest.NewRecorder()
	privateAssets(old, func() http.Handler { return today }).ServeHTTP(w, httptest.NewRequest("GET", "/theme/assets/theme.abc.css", nil))
	if w.Code != 200 || w.Body.String() != "today css" || w.Header().Get("Cache-Control") != cachePrivate {
		t.Fatalf("got %d %q cc=%q", w.Code, w.Body.String(), w.Header().Get("Cache-Control"))
	}
	w = httptest.NewRecorder()
	privateAssets(old, func() http.Handler { return nil }).ServeHTTP(w, httptest.NewRequest("GET", "/theme/assets/x.css", nil))
	if w.Code != 404 {
		t.Fatalf("no today engine: code %d, want 404", w.Code)
	}
}

func TestPrivateAssetsRetryServesItsOwnContentType(t *testing.T) {
	old := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Old", "1")
		http.NotFound(w, r)
	})
	pngBytes := []byte("\x89PNG\r\n\x1a\n" + "rest")
	today := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "logo", time.Time{}, bytes.NewReader(pngBytes))
	})
	w := httptest.NewRecorder()
	w.Header().Set("Vary", "Cookie")
	privateAssets(old, func() http.Handler { return today }).ServeHTTP(w, httptest.NewRequest("GET", "/theme/assets/logo", nil))
	if w.Code != 200 {
		t.Fatalf("code = %d", w.Code)
	}
	for k, want := range map[string]string{
		"Content-Type":           "image/png",
		"X-Old":                  "",
		"Vary":                   "Cookie",
		"Cache-Control":          cachePrivate,
		"X-Content-Type-Options": "nosniff",
	} {
		if got := w.Header().Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	if !bytes.Equal(w.Body.Bytes(), pngBytes) {
		t.Fatalf("body = %q", w.Body.String())
	}
}

func TestPrivateAssetsDoesNotReflectMarkup(t *testing.T) {
	const payload = "<script>alert(1)</script>"
	// http.FileServer answers a path ending in /index.html with an HTML redirect
	// body that echoes the request path; the handler below stands in for it.
	echo := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusMovedPermanently)
		_, _ = w.Write([]byte(`<a href="` + r.URL.Path + "?" + r.URL.RawQuery + `">Moved</a>`))
	})
	r := httptest.NewRequest("GET", "/theme/assets/x", nil)
	r.URL.Path = "/theme/assets/" + payload
	r.URL.RawQuery = payload
	w := httptest.NewRecorder()
	privateAssets(echo, nil).ServeHTTP(w, r)
	if strings.Contains(w.Body.String(), "<script>") {
		t.Fatalf("markup reflected unescaped: %q", w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("Content-Type = %q, want text/plain", ct)
	}
	if w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("missing nosniff")
	}
}

func TestPrivateAssetsEscapesBodyWithoutContentType(t *testing.T) {
	const payload = "<script>alert(1)</script>"
	echo := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(r.URL.Path))
	})
	r := httptest.NewRequest("GET", "/theme/assets/x", nil)
	r.URL.Path = "/theme/assets/" + payload
	w := httptest.NewRecorder()
	privateAssets(echo, nil).ServeHTTP(w, r)
	body := w.Body.String()
	if strings.Contains(body, "<script>") || !strings.Contains(body, "&lt;script&gt;") {
		t.Fatalf("body = %q, want escaped markup", body)
	}
}

func TestPrivateAssetsEscapesSVG(t *testing.T) {
	const payload = "<script>alert(1)</script>"
	svg := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		_, _ = w.Write([]byte("<svg>" + payload + "</svg>"))
	})
	w := httptest.NewRecorder()
	privateAssets(svg, nil).ServeHTTP(w, httptest.NewRequest("GET", "/theme/assets/x.svg", nil))
	if strings.Contains(w.Body.String(), "<script>") || !strings.Contains(w.Body.String(), "&lt;script&gt;") {
		t.Fatalf("body = %q, want escaped markup", w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("Content-Type = %q, want text/plain", ct)
	}
}

func TestPrivateAssetsReleasedNotFoundHasEmptyBody(t *testing.T) {
	old := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	w := httptest.NewRecorder()
	privateAssets(old, func() http.Handler { return nil }).ServeHTTP(w, httptest.NewRequest("GET", "/theme/assets/x.css", nil))
	if w.Code != 404 || w.Body.Len() != 0 {
		t.Fatalf("got %d body %q, want empty 404", w.Code, w.Body.String())
	}
}
