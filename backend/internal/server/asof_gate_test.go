package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/auth"
)

var asOfTestNow = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

// newTestAsOfGate returns a gate whose sessions are the given token -> claims map.
func newTestAsOfGate(sessions map[string]*auth.Claims) *asOfGate {
	return &asOfGate{
		key: previewKeyFor("test-secret", "hatamoto/as-of"),
		validate: func(_ context.Context, tok string) (*auth.Claims, error) {
			if c, ok := sessions[tok]; ok {
				return c, nil
			}
			return nil, errors.New("invalid")
		},
		secure: func(*http.Request) bool { return false },
		now:    func() time.Time { return asOfTestNow },
	}
}

func asOfRequest(target string, cookies ...*http.Cookie) *http.Request {
	r := httptest.NewRequest(http.MethodGet, target, nil)
	for _, c := range cookies {
		r.AddCookie(c)
	}
	return r
}

func TestAsOfSignParse(t *testing.T) {
	g := newTestAsOfGate(nil)
	uid := uuid.New()
	at := asOfTestNow.Add(-48 * time.Hour)
	tok := g.sign(at, uid, asOfTestNow.Add(time.Hour))
	gotAt, gotUID, ok := g.parse(tok)
	if !ok || !gotAt.Equal(at) || gotUID != uid {
		t.Fatalf("round trip = %v %v %v", gotAt, gotUID, ok)
	}

	enc, sig, _ := strings.Cut(tok, ".")
	for name, bad := range map[string]string{
		"tampered sig":  enc + "." + sig[:len(sig)-2] + "AA",
		"tampered body": enc[:len(enc)-2] + "AA." + sig,
		"no dot":        enc,
		"empty":         "",
		"expired":       g.sign(at, uid, asOfTestNow.Add(-time.Second)),
		"future":        g.sign(asOfTestNow.Add(time.Minute), uid, asOfTestNow.Add(time.Hour)),
	} {
		if _, _, ok := g.parse(bad); ok {
			t.Errorf("%s: accepted", name)
		}
	}
	other := &asOfGate{key: previewKeyFor("test-secret", "hatamoto/theme-preview"), now: g.now}
	if _, _, ok := other.parse(tok); ok {
		t.Error("token verified under another key")
	}
}

func TestAsOfVerify(t *testing.T) {
	owner, other, editor, super := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	g := newTestAsOfGate(map[string]*auth.Claims{
		"owner":  {UserID: owner, Role: "owner"},
		"other":  {UserID: other, Role: "owner"},
		"editor": {UserID: editor, Role: "editor"},
		"super":  {UserID: super, Role: "editor", IsSuperadmin: true},
	})
	at := asOfTestNow.Add(-24 * time.Hour)
	cookieFor := func(uid uuid.UUID) *http.Cookie {
		return &http.Cookie{Name: asOfCookie, Value: g.sign(at, uid, asOfTestNow.Add(time.Hour))}
	}
	sess := func(v string) *http.Cookie { return &http.Cookie{Name: auth.SessionCookieName, Value: v} }

	cases := []struct {
		name string
		r    *http.Request
		want bool
	}{
		{"no cookie", asOfRequest("/", sess("owner")), false},
		{"editor", asOfRequest("/", cookieFor(editor), sess("editor")), false},
		{"other owner", asOfRequest("/", cookieFor(owner), sess("other")), false},
		{"no session", asOfRequest("/", cookieFor(owner)), false},
		{"bad session", asOfRequest("/", cookieFor(owner), sess("nope")), false},
		{"owner", asOfRequest("/", cookieFor(owner), sess("owner")), true},
		{"superadmin", asOfRequest("/", cookieFor(super), sess("super")), true},
	}
	for _, c := range cases {
		got, ok := g.verify(c.r)
		if ok != c.want {
			t.Errorf("%s: ok = %v, want %v", c.name, ok, c.want)
		}
		if ok && !got.Equal(at) {
			t.Errorf("%s: at = %v, want %v", c.name, got, at)
		}
	}
}

func TestAsOfVerifyLiveAllocs(t *testing.T) {
	g := newTestAsOfGate(nil)
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Cookie", "a=b; theme=dark")
	if n := testing.AllocsPerRun(100, func() { g.verify(r) }); n != 0 {
		t.Errorf("allocs = %v, want 0", n)
	}
	var nilGate *asOfGate
	if _, ok := nilGate.verify(r); ok {
		t.Error("nil gate verified")
	}
}

func TestAsOfEntry(t *testing.T) {
	owner, editor := uuid.New(), uuid.New()
	g := newTestAsOfGate(map[string]*auth.Claims{
		"owner":  {UserID: owner, Role: "owner"},
		"editor": {UserID: editor, Role: "editor"},
	})
	s := &Server{asOf: g}
	do := func(target, session string) *httptest.ResponseRecorder {
		r := asOfRequest(target)
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		if session != "" {
			r.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: session})
		}
		w := httptest.NewRecorder()
		s.handleAsOfEntry(w, r)
		return w
	}
	at := asOfTestNow.Add(-72 * time.Hour).Format(time.RFC3339)

	if w := do(asOfEntryPath+"?when="+at, "editor"); w.Code != http.StatusNotFound {
		t.Errorf("editor = %d, want 404", w.Code)
	}
	if w := do(asOfEntryPath+"?when="+at, ""); w.Code != http.StatusNotFound {
		t.Errorf("anonymous = %d, want 404", w.Code)
	}

	w := do(asOfEntryPath+"?when="+at+"&next=/news/", "owner")
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/news/" {
		t.Fatalf("owner = %d %q", w.Code, w.Header().Get("Location"))
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q", w.Header().Get("Cache-Control"))
	}
	cs := w.Result().Cookies()
	if len(cs) != 1 || cs[0].Name != asOfCookie || !cs[0].HttpOnly || cs[0].MaxAge != 7200 || cs[0].Path != "/" {
		t.Fatalf("cookie = %+v", cs)
	}
	if got, uid, ok := g.parse(cs[0].Value); !ok || uid != owner || got.Format(time.RFC3339) != at {
		t.Errorf("cookie value parsed as %v %v %v", got, uid, ok)
	}

	if w := do(asOfEntryPath+"?when="+at+"&next=https://evil.test/", "owner"); w.Header().Get("Location") != "/" {
		t.Errorf("open redirect: %q", w.Header().Get("Location"))
	}
	for next, want := range map[string]string{"//evil.test": "/", "/\\evil.test": "/", "": "/", "/news/?a=1": "/news/?a=1"} {
		if w := do(asOfEntryPath+"?when=off&next="+url.QueryEscape(next), "owner"); w.Header().Get("Location") != want {
			t.Errorf("next %q -> %q, want %q", next, w.Header().Get("Location"), want)
		}
	}
	// A time outside the UnixNano range is clamped, not wrapped into a future time.
	w = do(asOfEntryPath+"?when=0001-01-01T00:00:00Z", "owner")
	if cs := w.Result().Cookies(); w.Code != http.StatusSeeOther || len(cs) != 1 {
		t.Fatalf("year 1 = %d %v", w.Code, cs)
	} else if got, _, ok := g.parse(cs[0].Value); !ok || !got.Equal(time.Unix(0, 0)) {
		t.Errorf("year 1 parsed as %v %v, want the epoch", got, ok)
	}
	future := asOfTestNow.Add(time.Hour).Format(time.RFC3339)
	if w := do(asOfEntryPath+"?when="+future, "owner"); w.Code != http.StatusBadRequest {
		t.Errorf("future = %d, want 400", w.Code)
	}
	if w := do(asOfEntryPath+"?when=yesterday", "owner"); w.Code != http.StatusBadRequest {
		t.Errorf("junk = %d, want 400", w.Code)
	}

	w = do(asOfEntryPath+"?when=off", "owner")
	cs = w.Result().Cookies()
	if w.Code != http.StatusSeeOther || len(cs) != 1 || cs[0].MaxAge != -1 || cs[0].Value != "" {
		t.Errorf("off = %d %+v", w.Code, cs)
	}
}

func TestAsOfEntryNeedsSameSite(t *testing.T) {
	g := newTestAsOfGate(map[string]*auth.Claims{
		"owner":  {UserID: uuid.New(), Role: "owner"},
		"editor": {UserID: uuid.New(), Role: "editor"},
	})
	s := &Server{asOf: g}
	at := asOfTestNow.Add(-72 * time.Hour).Format(time.RFC3339)
	set := asOfEntryPath + "?when=" + at
	cases := []struct {
		name, target, session, site, referer string
		code                                 int
		cookie                               string // "set", "clear" or "" for none
	}{
		{"same-site", set, "owner", "same-site", "", http.StatusForbidden, ""},
		{"cross-site", set, "owner", "cross-site", "", http.StatusForbidden, ""},
		{"no signals", set, "owner", "", "", http.StatusForbidden, ""},
		{"foreign referer", set, "owner", "", "https://evil.test/page", http.StatusForbidden, ""},
		{"same-host referer", set, "owner", "", "http://example.com/admin", http.StatusSeeOther, "set"},
		{"off without header", asOfEntryPath + "?when=off", "owner", "", "", http.StatusSeeOther, "clear"},
		{"non-admin cross-site", set, "editor", "cross-site", "", http.StatusNotFound, ""},
	}
	for _, c := range cases {
		r := asOfRequest(c.target, &http.Cookie{Name: auth.SessionCookieName, Value: c.session})
		if c.site != "" {
			r.Header.Set("Sec-Fetch-Site", c.site)
		}
		if c.referer != "" {
			r.Header.Set("Referer", c.referer)
		}
		w := httptest.NewRecorder()
		s.handleAsOfEntry(w, r)
		if w.Code != c.code {
			t.Errorf("%s: status = %d, want %d", c.name, w.Code, c.code)
		}
		cs := w.Result().Cookies()
		switch c.cookie {
		case "":
			if len(cs) != 0 {
				t.Errorf("%s: cookies = %v, want none", c.name, cs)
			}
		case "set":
			if len(cs) != 1 || cs[0].Value == "" {
				t.Errorf("%s: cookies = %v, want a set cookie", c.name, cs)
			}
		case "clear":
			if len(cs) != 1 || cs[0].MaxAge != -1 {
				t.Errorf("%s: cookies = %v, want a clearing cookie", c.name, cs)
			}
		}
	}
}
