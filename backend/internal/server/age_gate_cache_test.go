package server

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/render"
	"hatamoto.dev/core/internal/siteaccess"
)

// ageCacheFixture is the gate fixture with the age layer on and the real page
// renderer behind it.
type ageCacheFixture struct {
	*gateFixture
	age siteaccess.AgeSettings
}

func newAgeCacheFixture(t *testing.T, on bool) *ageCacheFixture {
	t.Helper()
	x := &ageCacheFixture{gateFixture: newGateFixture(t), age: siteaccess.AgeDefaults()}
	x.age.On, x.age.Epoch = on, 2
	x.f.advance(2 * time.Second)
	x.gate.age = func(context.Context) siteaccess.AgeSettings { return x.age }
	x.gate.ageKey = []byte("age-key")
	return x
}

func (x *ageCacheFixture) confirmedCookie() func(*http.Request) {
	v := siteaccess.SignAge(x.gate.ageKey, x.age.Epoch, time.Now().Add(time.Hour))
	return func(r *http.Request) { r.AddCookie(&http.Cookie{Name: siteaccess.AgeCookieName, Value: v}) }
}

func assertAgeForm(t *testing.T, label, body string) {
	t.Helper()
	form := strings.Index(body, `action="/-/age-confirm"`)
	wrap := strings.Index(body, `class="hm-age-gate__page" inert`)
	main := strings.Index(body, "<main")
	if form < 0 || wrap < 0 || main < 0 || !(form < wrap && wrap < main) {
		t.Fatalf("%s: form %d, inert wrapper %d, <main %d (want form < wrapper < main)", label, form, wrap, main)
	}
}

func assertAgeGatedHeaders(t *testing.T, label string, hd http.Header) {
	t.Helper()
	if got := hd.Get("Cache-Control"); got != cacheGated {
		t.Errorf("%s: Cache-Control = %q, want %q", label, got, cacheGated)
	}
	if !hasVaryCookie(hd) {
		t.Errorf("%s: Vary = %v, want Cookie", label, hd.Values("Vary"))
	}
}

// The anonymous variant is private + revalidated + Vary: Cookie on the miss,
// on the cache hit and on the 304, and is stored under its own key.
func TestAgeGateAnonymousVariantHeaders(t *testing.T) {
	x := newAgeCacheFixture(t, true)

	miss := x.do("GET", "/about", "")
	if miss.Code != 200 {
		t.Fatalf("miss: %d", miss.Code)
	}
	assertAgeGatedHeaders(t, "miss", miss.Header())
	assertAgeForm(t, "miss", miss.Body.String())
	if len(x.f.cache.sets) != 1 || !strings.Contains(x.f.cache.sets[0], "|age") {
		t.Fatalf("cache sets = %v, want one key with the age scope", x.f.cache.sets)
	}
	resolves := x.f.resolves

	hit := x.do("GET", "/about", "")
	if x.f.resolves != resolves || len(x.f.cache.sets) != 1 {
		t.Fatalf("second GET was not a cache hit: resolves %d -> %d, sets %v", resolves, x.f.resolves, x.f.cache.sets)
	}
	assertAgeGatedHeaders(t, "hit", hit.Header())
	assertAgeForm(t, "hit", hit.Body.String())

	x.f.advance(time.Second)
	nm := x.do("GET", "/about", "", func(r *http.Request) { r.Header.Set("If-None-Match", "*") })
	if nm.Code != http.StatusNotModified {
		t.Fatalf("conditional GET: %d, want 304", nm.Code)
	}
	assertAgeGatedHeaders(t, "304", nm.Header())
}

func TestAgeGateConfirmedIsPrivateAndUncached(t *testing.T) {
	x := newAgeCacheFixture(t, true)
	x.do("GET", "/about", "") // anonymous: fills the cache
	sets, resolves := len(x.f.cache.sets), x.f.resolves

	for i := 0; i < 2; i++ {
		w := x.do("GET", "/about", "", x.confirmedCookie())
		if w.Code != 200 {
			t.Fatalf("confirmed: %d", w.Code)
		}
		if got := w.Header().Get("Cache-Control"); got != cachePrivate {
			t.Errorf("Cache-Control = %q, want %q", got, cachePrivate)
		}
		if !hasVaryCookie(w.Header()) || w.Header().Get("ETag") != "" {
			t.Errorf("Vary %v ETag %q", w.Header().Values("Vary"), w.Header().Get("ETag"))
		}
		if body := w.Body.String(); strings.Contains(body, "hm-age-gate") || !strings.Contains(body, "<main") {
			t.Errorf("confirmed body carries the form or lost the page: %.200s", body)
		}
	}
	if len(x.f.cache.sets) != sets || x.f.resolves != resolves+2 {
		t.Errorf("confirmed requests touched the cache: sets %d -> %d, resolves %d -> %d", sets, len(x.f.cache.sets), resolves, x.f.resolves)
	}
	// A conditional request cannot be answered 304 for a confirmed visitor.
	w := x.do("GET", "/about", "", x.confirmedCookie(), func(r *http.Request) { r.Header.Set("If-None-Match", "*") })
	if w.Code != 200 {
		t.Errorf("confirmed conditional GET: %d, want 200", w.Code)
	}
}

func TestAgeGateOffKeepsPublicHeaders(t *testing.T) {
	x := newAgeCacheFixture(t, false)
	miss := x.do("GET", "/about", "")
	hit := x.do("GET", "/about", "")
	for label, w := range map[string]*httptest.ResponseRecorder{"miss": miss, "hit": hit} {
		if got := w.Header().Get("Cache-Control"); got != cachePublic {
			t.Errorf("%s: Cache-Control = %q, want %q", label, got, cachePublic)
		}
		if hasVaryCookie(w.Header()) || strings.Contains(w.Body.String(), "hm-age-gate") {
			t.Errorf("%s: age layer left a trace: Vary %v", label, w.Header().Values("Vary"))
		}
	}
	if strings.Contains(x.f.cache.sets[0], "|age") {
		t.Errorf("cache key %q carries the age scope", x.f.cache.sets[0])
	}
}

// A page cached before the setting was turned on never reaches an anonymous
// visitor: that variant reads only the age scope.
func TestAgeGateIgnoresPlainCacheEntry(t *testing.T) {
	x := newAgeCacheFixture(t, false)
	x.do("GET", "/about", "")
	if len(x.f.cache.sets) != 1 {
		t.Fatalf("sets = %v", x.f.cache.sets)
	}
	x.age.On = true
	w := x.do("GET", "/about", "")
	assertAgeForm(t, "after turning on", w.Body.String())
	assertAgeGatedHeaders(t, "after turning on", w.Header())
}

func TestAgeGateCountryPreselectOnHit(t *testing.T) {
	x := newAgeCacheFixture(t, true)
	x.f.h.encodeCached = func() bool { return true }
	x.f.next = okPage(strings.Repeat("About us and more words. ", 120))
	gz := func(r *http.Request) { r.Header.Set("Accept-Encoding", "gzip") }
	read := func(w *httptest.ResponseRecorder) string {
		if w.Header().Get("Content-Encoding") != "gzip" {
			return w.Body.String()
		}
		gr, err := gzip.NewReader(bytes.NewReader(w.Body.Bytes()))
		if err != nil {
			t.Fatalf("gzip: %v", err)
		}
		b, _ := io.ReadAll(gr)
		return string(b)
	}

	x.do("GET", "/about", "", gz)           // miss
	plain := x.do("GET", "/about", "", gz)  // first hit builds the variant
	packed := x.do("GET", "/about", "", gz) // served from the variant
	if packed.Header().Get("Content-Encoding") != "gzip" || strings.Contains(read(packed), "selected") {
		t.Fatalf("variant hit: encoding %q", packed.Header().Get("Content-Encoding"))
	}
	au := x.do("GET", "/about", "", gz, func(r *http.Request) { r.Header.Set("Accept-Language", "en-AU,en;q=0.8") })
	body := read(au)
	if !strings.Contains(body, `<option value="AU" selected>`) || strings.Count(body, " selected>") != 1 {
		t.Fatalf("no preselect in the filled hit: %d bytes", len(body))
	}
	assertAgeForm(t, "filled hit", body)
	assertAgeGatedHeaders(t, "filled hit", au.Header())
	if au.Header().Get("ETag") != plain.Header().Get("ETag") || au.Header().Get("ETag") == "" {
		t.Errorf("ETag changed with the language: %q vs %q", au.Header().Get("ETag"), plain.Header().Get("ETag"))
	}
	if cl := au.Header().Get("Content-Length"); cl != "" && cl != strconv.Itoa(len(au.Body.Bytes())) {
		t.Errorf("Content-Length %q does not match the body (%d)", cl, au.Body.Len())
	}
}

// A refused answer shows the same page again: private, never stored, no cookie.
func TestAgeGateRefusedAnswerIsPrivateAndUncached(t *testing.T) {
	x := newAgeCacheFixture(t, true)
	x.do("GET", "/about", "")
	sets := len(x.f.cache.sets)

	d := time.Now().UTC().AddDate(-3, 0, 0)
	form := url.Values{
		"dob_day": {strconv.Itoa(d.Day())}, "dob_month": {strconv.Itoa(int(d.Month()))}, "dob_year": {strconv.Itoa(d.Year())},
		"country": {"AU"}, "next": {"/about"},
	}
	w := x.do("POST", siteaccess.AgeSubmitPath, form.Encode())
	if w.Code != 200 {
		t.Fatalf("status %d: %.200s", w.Code, w.Body.String())
	}
	if got := w.Header().Get("Cache-Control"); got != cachePrivate || !hasVaryCookie(w.Header()) {
		t.Errorf("Cache-Control %q Vary %v", got, w.Header().Values("Vary"))
	}
	if w.Header().Get("Set-Cookie") != "" || w.Header().Get("ETag") != "" {
		t.Errorf("refusal set %v", w.Header())
	}
	body := w.Body.String()
	assertAgeForm(t, "refusal", body)
	if !strings.Contains(body, `role="alert"`) || !strings.Contains(body, `<option value="AU" selected>`) {
		t.Errorf("no alert or no country kept: %.300s", body)
	}
	if len(x.f.cache.sets) != sets {
		t.Errorf("refusal was stored: %v", x.f.cache.sets)
	}
}

func TestSpliceAgeGate(t *testing.T) {
	splice := func(page string) (string, bool) {
		out, ok := spliceAgeGate([]byte(page), []byte("<F>"))
		return string(out), ok
	}
	got, ok := splice(`<html><head></HEAD><body class="a>b" id=x><main>m</main></BODY></html>`)
	want := `<html><head></HEAD><body class="a>b" id=x><F>` + ageWrapOpen + `<main>m</main></div></BODY></html>`
	if !ok || got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	// No real body tag: the page is not served, only the form is.
	for name, page := range map[string]string{
		"no body":          "<html><head></head><p>x</p></html>",
		"no head":          "<p>x</p>",
		"bodyguard":        "<html><head></head><bodyguard>x",
		"comment in head":  "<html><head><!-- <body> --></head><p>secret</p></html>",
		"script in head":   `<html><head><script>"<body>"</script></head><p>secret</p></html>`,
		"unterminated tag": "<html><head></head><body class=",
	} {
		got, ok := splice(page)
		if ok || strings.Contains(got, "secret") || strings.Contains(got, "<p>x</p>") || !strings.Contains(got, "<F>") {
			t.Errorf("%s: ok=%v, not failed closed: %s", name, ok, got)
		}
	}
	// A stray "<body" in the head must not capture the splice.
	got, ok = splice(`<html><head><!-- <body> --></head><body><main>m</main></body></html>`)
	want = `<html><head><!-- <body> --></head><body><F>` + ageWrapOpen + `<main>m</main></div></body></html>`
	if !ok || got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestInjectAgeGateNoBodyIsUncacheable(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r = r.WithContext(withAgeGate(r.Context(), &ageGateReq{Next: "/"}))
	v := &render.PageView{Uncacheable: new(bool)}
	out := (&renderHandlers{}).injectAgeGate(r, v, []byte("<html><head></head><p>secret</p></html>"))
	if strings.Contains(string(out), "secret") || !*v.Uncacheable {
		t.Errorf("uncacheable=%v out=%s", *v.Uncacheable, out)
	}
}

// The hidden next field is part of the cached gate page, so it must come from
// the cache key's path and not from how the first visitor wrote the request.
func TestAgeGateNextIgnoresRequestLineSpelling(t *testing.T) {
	for _, target := range []string{"/%61bout", "http://example.test/about"} {
		x := newAgeCacheFixture(t, true)
		first := x.do("GET", target, "")
		if got := first.Body.String(); !strings.Contains(got, `name="next" value="/about"`) {
			t.Errorf("%s: next is not /about: %.600s", target, got)
		}
		later := x.do("GET", "/about", "")
		if got := later.Body.String(); !strings.Contains(got, `name="next" value="/about"`) {
			t.Errorf("%s then /about: next is not /about: %.600s", target, got)
		}
	}
}

// Request-derived values never reach the age form response unescaped: the
// Accept-Language tag, the path and query, and the posted next and country.
func TestAgeGateHostileRequestValuesAreEscaped(t *testing.T) {
	x := newAgeCacheFixture(t, true)
	const evil = `"><script>alert(1)</script>`
	check := func(label string, w *httptest.ResponseRecorder) {
		t.Helper()
		body := w.Body.String()
		assertAgeForm(t, label, body)
		if strings.Contains(body, "<script>alert(1)") || strings.Contains(body, `"><script`) {
			t.Errorf("%s: hostile value reached the response unescaped", label)
		}
	}
	check("accept-language", x.do("GET", "/about", "", func(r *http.Request) {
		r.Header.Set("Accept-Language", `en-`+evil)
	}))
	check("path and query", x.do("GET", "/about/"+url.PathEscape(evil)+"?q="+url.QueryEscape(evil), ""))
	d := time.Now().UTC().AddDate(-3, 0, 0)
	form := url.Values{
		"dob_day": {strconv.Itoa(d.Day())}, "dob_month": {strconv.Itoa(int(d.Month()))}, "dob_year": {strconv.Itoa(d.Year())},
		"country": {evil}, "next": {"/about?x=" + evil},
	}
	check("submit", x.do("POST", siteaccess.AgeSubmitPath, form.Encode()))
}

// A tracking query shares the cached gate page, so its parameters must not
// reach the stored next field and leak to the next visitor.
func TestAgeGateNextDropsTrackingQuery(t *testing.T) {
	x := newAgeCacheFixture(t, true)
	first := x.do("GET", "/about?utm_source=a", "")
	if got := first.Body.String(); strings.Contains(got, "utm_source") {
		t.Errorf("first body carries the tracking query: %.600s", got)
	}
	later := x.do("GET", "/about", "")
	if got := later.Body.String(); strings.Contains(got, "utm_source") || !strings.Contains(got, `name="next" value="/about"`) {
		t.Errorf("second body leaks or lost next: %.600s", got)
	}
}
