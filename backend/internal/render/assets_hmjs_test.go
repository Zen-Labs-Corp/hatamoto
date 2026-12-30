package render

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestAssetsJSServedAndReferenced(t *testing.T) {
	t.Parallel()
	e, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	e.AssetHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, AssetPrefix+"hm.js", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "data-hm-form") {
		t.Fatalf("hm.js: status %d", rec.Code)
	}

	// The pageview beacon is the core hm-track.js (engine_track_test.go), not the theme script.
	if strings.Contains(rec.Body.String(), "/api/v1/track") {
		t.Fatal("hm.js still sends a beacon")
	}

	// Spam checks: timing token, provider widgets, and the 422 handling that
	// keeps a failed check from falling back to a native re-post.
	js := rec.Body.String()
	for _, want := range []string{
		"/token", "hm_ts", "hm_captcha", "data-hm-captcha", "challenges.cloudflare.com/turnstile/v0/api.js",
		"js.hcaptcha.com/1/api.js", "google.com/recaptcha/api.js", "action: 'hm_form'", "res.status === 422",
		"'cf-turnstile-response': 1", "'g-recaptcha-response': 1", "'h-captcha-response': 1",
		"CAPTCHA_TIMEOUT", "Promise.race", "catch (e) { resolve(false); }", "could not be completed. Please try again.",
		// A 422 on a form without a widget reloads once, guarded per form slug.
		"delete scriptLoads[src]", "function mount()", "if (widget !== undefined) return Promise.resolve()", "Promise.race([mount(), timeout])", "staleCachedPage", "body.code !== 'captcha_required'", "hm-form-draft-", "restoreDraft(form", "hm-form-reload-", "sessionStorage.getItem(RELOAD_KEY + slug)", "location.reload()",
		// Draft restore keeps the original timing token and is safe per field.
		"setHidden(form, 'hm_ts', draft.hm_ts)", "!(form.elements.hm_ts && form.elements.hm_ts.value)", "form.elements.namedItem(name)",
		"field.type === 'hidden'", "field.type !== 'file'", "field.type === 'radio'",
		// The form's own success message replaces the form (the fixed sentence is the fallback).
		"(body && body.message) || say('sent', 'Thank you, your message has been sent.')",
	} {
		if !strings.Contains(js, want) {
			t.Errorf("hm.js lacks %q", want)
		}
	}

	var page strings.Builder
	if err := e.RenderPage(&page, &PageView{Path: "/", BaseURL: "https://x.io"}); err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`<script src="(` + AssetPrefix + `hm\.js\?v=[0-9a-f]{12})" defer>`).FindStringSubmatch(page.String())
	if m == nil {
		t.Fatalf("page does not reference a versioned hm.js:\n%s", page.String())
	}
	// The address the page links is the one served with the year-long cache.
	linked := httptest.NewRecorder()
	e.AssetHandler().ServeHTTP(linked, httptest.NewRequest(http.MethodGet, m[1], nil))
	if cc := linked.Header().Get("Cache-Control"); linked.Code != 200 || cc != "public, max-age=31536000, immutable" {
		t.Fatalf("linked hm.js: %d %q", linked.Code, cc)
	}

	// Editor frames run no theme script: the preview and canvas renders omit it.
	for name, v := range map[string]*PageView{
		"preview": {Path: "/", BaseURL: "https://x.io", Preview: true},
		"canvas":  {Path: "/", BaseURL: "https://x.io", Canvas: true},
	} {
		var editor strings.Builder
		if err := e.RenderPage(&editor, v); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(editor.String(), "hm.js") {
			t.Errorf("%s render references hm.js", name)
		}
	}
}

// A theme's own form without the hm-form class still gets the captcha widget
// when it carries the slot the server asked for.
func TestAssetsJSCaptchaOnThemeForms(t *testing.T) {
	t.Parallel()
	e, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	e.AssetHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, AssetPrefix+"hm.js", nil))
	js := rec.Body.String()
	for _, want := range []string{
		"form:not(.hm-form) [data-hm-captcha]", "box.closest('form')", "holdNativeSubmit(form, captcha)",
		// A native post waits for a token instead of sending one the server refuses.
		"!(form.elements.hm_captcha || {}).value",
	} {
		if !strings.Contains(js, want) {
			t.Errorf("hm.js lacks %q", want)
		}
	}
}

func TestAssetsJSPluginDirectorySearch(t *testing.T) {
	t.Parallel()
	e, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	e.AssetHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, AssetPrefix+"hm.js", nil))
	js := rec.Body.String()
	for _, want := range []string{"function enhancePluginDirectory()", "[data-hm-plugin-search]", "[data-hm-plugin-count]", "enhancePluginDirectory();", "input.hidden = false", "data-noun", "' ' + noun + (shown === 1"} {
		if !strings.Contains(js, want) {
			t.Errorf("hm.js lacks %q", want)
		}
	}
	// Card text is only ever written through textContent: no markup injection.
	if strings.Contains(js, "innerHTML") {
		t.Error("hm.js must not assign innerHTML")
	}
}

// Not parallel: the prefix is process-wide.
func TestHmJSPublicAPIPrefix(t *testing.T) {
	serve := func() string {
		e, err := New(Options{})
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		e.AssetHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, AssetPrefix+"hm.js", nil))
		return rec.Body.String()
	}
	t.Cleanup(func() { SetPublicAPIPrefix("") })

	SetPublicAPIPrefix("/x/v1")
	js := serve()
	for _, want := range []string{"'/x/v1/forms/'"} {
		if !strings.Contains(js, want) {
			t.Errorf("hm.js lacks %s", want)
		}
	}
	if strings.Contains(js, "/api/v1/") {
		t.Error("hm.js still calls /api/v1")
	}

	SetPublicAPIPrefix("")
	if js := serve(); !strings.Contains(js, "/api/v1/public/forms/") {
		t.Error("default hm.js changed")
	}
}

func TestHmJSDispatchesConversionOnSuccess(t *testing.T) {
	t.Parallel()
	e, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	e.AssetHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, AssetPrefix+"hm.js", nil))
	js := rec.Body.String()
	if n := strings.Count(js, "'hm:conversion'"); n != 1 {
		t.Fatalf("hm.js dispatches hm:conversion %d times, want once", n)
	}
	for _, want := range []string{"detail: { id: body.submission_id, form: slug, value: null }", "if (body && body.submission_id)"} {
		if !strings.Contains(js, want) {
			t.Errorf("hm.js lacks %q", want)
		}
	}
	// The honeypot path returns before the fetch, so a bot never dispatches.
	hp := strings.Index(js, "form.elements.hm_website")
	ev := strings.Index(js, "'hm:conversion'")
	if hp < 0 || ev < hp {
		t.Error("the conversion event must sit after the honeypot early return")
	}
}

// hmJS returns the served theme script.
func hmJS(t *testing.T) string {
	t.Helper()
	e, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	e.AssetHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, AssetPrefix+"hm.js", nil))
	return rec.Body.String()
}

// A second submit while the first post is in flight is ignored, so a double
// click sends one enquiry and one hm:conversion event.
func TestHmJSIgnoresSubmitWhileSending(t *testing.T) {
	t.Parallel()
	js := hmJS(t)
	for _, want := range []string{"var sending = false;", "if (sending) return;", "sending = true;", "sending = false;"} {
		if !strings.Contains(js, want) {
			t.Errorf("hm.js lacks %q", want)
		}
	}
	// The guard sits after preventDefault: a repeat must not fall through to a native post.
	pd, g := strings.Index(js, "event.preventDefault();\n      if (sending) return;"), strings.Index(js, "sending = true;")
	if pd < 0 || g < pd {
		t.Error("the in-flight guard must follow event.preventDefault()")
	}
	// A refused message or a failed spam check lets the visitor send again.
	if n := strings.Count(js, "sending = false;"); n < 3 {
		t.Errorf("sending is released %d times, want at least 3 (initial, captcha failure, 422)", n)
	}
}

// A form with settings.success_redirect_url answers {"redirect_url": ...}; the
// script follows it (http and https only, like the form widget) after the
// conversion event, and shows the inline message otherwise.
func TestHmJSFollowsSuccessRedirect(t *testing.T) {
	t.Parallel()
	js := hmJS(t)
	for _, want := range []string{"body.redirect_url", "new URL(target, location.href).protocol", "/^https?:$/", "location.assign(target)"} {
		if !strings.Contains(js, want) {
			t.Errorf("hm.js lacks %q", want)
		}
	}
	ev, nav, msg := strings.Index(js, "'hm:conversion'"), strings.Index(js, "location.assign(target)"), strings.Index(js, "hm-form__success")
	if ev < 0 || nav < ev {
		t.Error("the redirect must follow the hm:conversion dispatch")
	}
	if msg < nav {
		t.Error("the inline message must come after the redirect branch, as the fallback")
	}
	// A malformed redirect_url must not throw into the native-post fallback: that
	// would send the enquiry a second time.
	if !strings.Contains(js, "} catch (e) { /* not a URL: keep the inline message */ }") {
		t.Error("an unparsable redirect_url must fall back to the inline message")
	}
}

// Before the native-post fallback the typed values go to sessionStorage, so a
// failed native post (server down) does not lose them: restoreDraft refills the
// form on the page the no-JS handler sends the visitor back to (?form_error=1).
// After a successful native post (?submitted=1) the draft is forgotten.
func TestHmJSKeepsDraftBeforeNativeFallback(t *testing.T) {
	t.Parallel()
	js := hmJS(t)
	for _, want := range []string{
		"sessionStorage.setItem(DRAFT_KEY + slug, JSON.stringify(collect(form)))",
		"HTMLFormElement.prototype.submit.call(form);",
		"/[?&]submitted=1(&|$)/.test(location.search)",
		"var FALLBACK_KEY = 'hm-form-fallback-';",
		"sessionStorage.setItem(FALLBACK_KEY + slug, '1');",
		"/[?&]form_error=1(&|$)/.test(location.search)",
		"(fallback && !failed)",
		"sessionStorage.removeItem(FALLBACK_KEY + slug);",
	} {
		if !strings.Contains(js, want) {
			t.Errorf("hm.js lacks %q", want)
		}
	}
	// The draft is saved in the catch, right before the native post.
	save := strings.LastIndex(js, "sessionStorage.setItem(DRAFT_KEY + slug, JSON.stringify(collect(form)))")
	sub := strings.Index(js, "HTMLFormElement.prototype.submit.call(form);")
	catch := -1
	if save >= 0 {
		catch = strings.LastIndex(js[:save], ".catch(function () {")
	}
	if catch < 0 || sub < save {
		t.Error("the draft must be saved in the fallback catch, before the native submit")
	}
	// A successful no-JS submit forgets the draft instead of restoring it.
	rd := strings.Index(js, "function restoreDraft(")
	sm := strings.Index(js, "/[?&]submitted=1(&|$)/")
	pr := strings.Index(js, "JSON.parse(sessionStorage.getItem(DRAFT_KEY + slug)")
	if rd < 0 || sm < rd || pr < sm {
		t.Error("restoreDraft must check ?submitted=1 before it reads the draft")
	}
	// A fallback draft is restored only on ?form_error=1; the reload draft
	// (no marker, no query) must stay restorable as before.
	if fb := strings.Index(js, "(fallback && !failed)"); fb < rd || fb > pr {
		t.Error("restoreDraft must decide on the fallback marker before it reads the draft")
	}
	if strings.Contains(js[strings.Index(js, "function staleCachedPage("):rd], "FALLBACK_KEY") {
		t.Error("staleCachedPage must not set the fallback marker")
	}
}

// The inline success message replaces the form, which drops focus to the page:
// the message is focusable and takes it.
func TestHmJSFocusesSuccessMessage(t *testing.T) {
	t.Parallel()
	js := hmJS(t)
	if !strings.Contains(js, "ok.setAttribute('tabindex', '-1');") {
		t.Error("the success message must be focusable (tabindex -1)")
	}
	replace, focus := strings.Index(js, "form.replaceWith(ok);"), strings.Index(js, "ok.focus();")
	if replace < 0 || focus < replace {
		t.Error("ok.focus() must follow form.replaceWith(ok)")
	}
}
