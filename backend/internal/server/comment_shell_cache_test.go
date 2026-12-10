package server

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/render"
)

// assertTokenlessShell checks a served page holds the placeholder and nothing
// postable: a token-less form would silently drop the comment.
func assertTokenlessShell(t *testing.T, body string) {
	t.Helper()
	if !strings.Contains(body, "data-hm-live-form") || !strings.Contains(body, "/theme/assets/hm-live.js") {
		t.Errorf("no placeholder or loader in %s", body)
	}
	for _, bad := range []string{"<form", "<input", "<textarea", "data-hm-cform", "__hmcf_", "hm_ct"} {
		if strings.Contains(body, bad) {
			t.Errorf("shared page contains %q: %s", bad, body)
		}
	}
}

// An anonymous reader gets the shared policy and a validator, and no token.
func TestCommentPagePublicShell(t *testing.T) {
	f := newBypassFixture(t)
	first := f.get("/go")
	if got := first.Header().Get("Cache-Control"); got != cachePublic {
		t.Fatalf("Cache-Control = %q, want %q", got, cachePublic)
	}
	etag := first.Header().Get("ETag")
	if etag == "" {
		t.Fatal("no ETag")
	}
	assertTokenlessShell(t, first.Body.String())
	if len(f.cache.sets) != 1 {
		t.Fatalf("sets = %v", f.cache.sets)
	}
	for k, v := range f.cache.data {
		if !strings.Contains(string(v), "__hmcf_tok__") {
			t.Fatalf("stored %s is not the template", k)
		}
	}

	second := f.get("/go")
	if f.resolves != 1 {
		t.Fatalf("resolves = %d, want a cache hit", f.resolves)
	}
	if second.Body.String() != first.Body.String() || second.Header().Get("ETag") != etag {
		t.Fatal("hit differs from the miss")
	}
	if got := second.Header().Get("Cache-Control"); got != cachePublic {
		t.Fatalf("hit Cache-Control = %q", got)
	}
	cond := func(r *http.Request) { r.Header.Set("If-None-Match", etag) }
	if w := f.get("/go", cond); w.Code != http.StatusNotModified {
		t.Fatalf("If-None-Match on a hit = %d, want 304", w.Code)
	}
	if w := f.get("/go?page=2", cond); w.Code == http.StatusNotModified {
		t.Fatal("a conditional request for another key must not 304 on this ETag")
	}
}

// Personal views keep the inline form with its own token and private headers.
func TestCommentPagePersonalViews(t *testing.T) {
	f := newBypassFixture(t)
	f.get("/go") // primes the cache with the template
	for _, path := range []string{"/go?cform=1", "/go?utm_source=x"} {
		w := f.get(path)
		if got := w.Header().Get("Cache-Control"); got != "private, no-cache, no-store" {
			t.Errorf("%s: Cache-Control = %q", path, got)
		}
		if w.Header().Get("ETag") != "" || !hasVaryCookie(w.Header()) {
			t.Errorf("%s: ETag %q, Vary %v", path, w.Header().Get("ETag"), w.Header().Values("Vary"))
		}
		body := w.Body.String()
		if !slotTokRe.MatchString(body) || strings.Contains(body, "__hmcf_") || strings.Contains(body, "data-hm-live-form") {
			t.Errorf("%s: want the filled form, got %s", path, body)
		}
	}
}

// With the page cache off the shell and its public policy are the same.
func TestCommentPageShellWithoutCache(t *testing.T) {
	f := newBypassFixture(t)
	f.h.cache = nil
	w := f.get("/go")
	if got := w.Header().Get("Cache-Control"); got != cachePublic {
		t.Fatalf("Cache-Control = %q, want %q", got, cachePublic)
	}
	assertTokenlessShell(t, w.Body.String())

	f = newBypassFixture(t)
	f.h.baseURLPinned = false
	w = f.get("/go")
	if got := w.Header().Get("Cache-Control"); got != cachePublic {
		t.Fatalf("unpinned: Cache-Control = %q, want %q", got, cachePublic)
	}
	assertTokenlessShell(t, w.Body.String())
}

// gatedFormEngine adds the comment form to a page the real theme rendered.
type gatedFormEngine struct {
	pageRenderer
	entity uuid.UUID
}

func (e gatedFormEngine) RenderPage(w io.Writer, v *render.PageView) error {
	if err := e.pageRenderer.RenderPage(w, v); err != nil {
		return err
	}
	_, err := io.WriteString(w, `<form method="post" action="/-/comments/`+e.entity.String()+`" data-hm-cform>`+
		`<input type="hidden" name="hm_ct" value="__hmcf_tok__"><textarea name="__hmcf_body__"></textarea></form>`)
	return err
}

// A gated teaser with a form keeps the #627 policy exactly, is never stored,
// and carries no token.
func TestCommentPageGatedShell(t *testing.T) {
	f := accessFixture(t, &fakeChecker{}, accessProviderInfo)
	f.h.engine = gatedFormEngine{pageRenderer: f.h.engine, entity: uuid.New()}
	slot, _ := slotFixture(true)
	f.h.slot = slot

	w := f.get(accessGatedPage)
	if got := w.Header().Get("Cache-Control"); got != cacheGated {
		t.Fatalf("Cache-Control = %q, want %q", got, cacheGated)
	}
	if !hasVaryCookie(w.Header()) {
		t.Errorf("Vary = %v, want Cookie", w.Header().Values("Vary"))
	}
	if body := w.Body.String(); !strings.Contains(body, accessTeaserText) || strings.Contains(body, accessGatedText) {
		t.Errorf("not the teaser: %s", body)
	}
	assertTokenlessShell(t, w.Body.String())
	if len(f.cache.sets) != 0 {
		t.Fatalf("gated teaser was stored: %v", f.cache.sets)
	}
}

// captchaFormEngine renders a form that carries the captcha box.
type captchaFormEngine struct {
	pageRenderer
	entity uuid.UUID
}

func (e captchaFormEngine) RenderPage(w io.Writer, _ *render.PageView) error {
	_, err := io.WriteString(w, `<html><body><form method="post" action="/-/comments/`+e.entity.String()+`" data-hm-cform>`+
		`<input type="hidden" name="hm_ct" value="__hmcf_tok__"><textarea name="__hmcf_body__"></textarea>`+
		`<div data-hm-captcha="turnstile" data-sitekey="k"></div></form></body></html>`)
	return err
}

// hm.js mounts the captcha at load only, so a captcha page keeps the inline form
// (private) instead of the lazily loaded one.
func TestCommentPageCaptchaStaysInlineAndPrivate(t *testing.T) {
	f := newBypassFixture(t)
	f.h.engine = captchaFormEngine{pageRenderer: f.h.engine, entity: uuid.New()}
	for i := 0; i < 2; i++ { // a miss, then a would-be hit
		w := f.get("/go")
		if got := w.Header().Get("Cache-Control"); got != "private, no-cache, no-store" {
			t.Fatalf("Cache-Control = %q", got)
		}
		body := w.Body.String()
		if !strings.Contains(body, "data-hm-captcha") || !slotTokRe.MatchString(body) || strings.Contains(body, "data-hm-live-form") {
			t.Fatalf("want the filled inline form with the captcha box, got %s", body)
		}
	}
}
