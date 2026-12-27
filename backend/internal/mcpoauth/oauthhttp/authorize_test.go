package oauthhttp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"html"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/mcpoauth"
)

type fakeAuthorizeStore struct {
	clients   map[uuid.UUID]mcpoauth.Client
	created   []mcpoauth.PendingInput
	createErr error
}

func (f *fakeAuthorizeStore) GetClient(_ context.Context, id uuid.UUID) (mcpoauth.Client, error) {
	c, ok := f.clients[id]
	if !ok {
		return mcpoauth.Client{}, mcpoauth.ErrNotFound
	}
	return c, nil
}

func (f *fakeAuthorizeStore) CreatePending(_ context.Context, in mcpoauth.PendingInput) (string, error) {
	f.created = append(f.created, in)
	if f.createErr != nil {
		return "", f.createErr
	}
	return "pending-id_1", nil
}

func signInURL(req string) string {
	return "/admin/login?next=" + url.QueryEscape("/admin/consent?req="+req)
}

func authorizeRig(redirects ...string) (*fakeAuthorizeStore, mcpoauth.Client) {
	c := mcpoauth.Client{ID: uuid.New(), Name: "Example MCP client", RedirectURIs: redirects}
	return &fakeAuthorizeStore{clients: map[uuid.UUID]mcpoauth.Client{c.ID: c}}, c
}

func authorizeHandler(st *fakeAuthorizeStore, log *slog.Logger) http.Handler {
	return mount(Deps{Authorize: st, SignInURL: signInURL, Origin: testOrigin, Enabled: on, Logger: log})
}

func validQuery(c mcpoauth.Client) url.Values {
	sum := sha256.Sum256([]byte(strings.Repeat("v", 43)))
	return url.Values{
		"client_id":             {c.ID.String()},
		"redirect_uri":          {"https://client.example/cb"},
		"response_type":         {"code"},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(sum[:])},
		"code_challenge_method": {"S256"},
		"resource":              {testOrigin + "/mcp"},
		"state":                 {"s t&ü"},
		"scope":                 {"read:entities other"},
	}
}

func getAuthorize(h http.Handler, rawQuery, remote string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, AuthorizePath+"?"+rawQuery, nil)
	if remote != "" {
		req.RemoteAddr = remote
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestAuthorizeValid(t *testing.T) {
	st, c := authorizeRig("https://client.example/cb")
	q := validQuery(c)
	rec := getAuthorize(authorizeHandler(st, nil), q.Encode(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	want := mcpoauth.PendingInput{
		ClientID: c.ID, RedirectURI: "https://client.example/cb", State: "s t&ü",
		CodeChallenge: q.Get("code_challenge"), Resource: testOrigin + "/mcp", Scope: "read:entities other",
	}
	if len(st.created) != 1 || st.created[0] != want {
		t.Fatalf("created %+v, want %+v", st.created, want)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `href="`+html.EscapeString(signInURL("pending-id_1"))+`"`) {
		t.Errorf("no sign-in link in %s", body)
	}
	for _, leak := range []string{"s t", "client.example", "Example MCP client", "read:entities"} {
		if strings.Contains(body, leak) {
			t.Errorf("body echoes %q", leak)
		}
	}
	h := rec.Header()
	for k, v := range map[string]string{
		"Cache-Control":           "no-store",
		"Content-Type":            "text/html; charset=utf-8",
		"Content-Security-Policy": "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'",
		"X-Frame-Options":         "DENY",
		"Referrer-Policy":         "no-referrer",
		"X-Content-Type-Options":  "nosniff",
	} {
		if h.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, h.Get(k), v)
		}
	}
	if h.Get("Location") != "" {
		t.Errorf("Location set: %q", h.Get("Location"))
	}
}

func TestAuthorizeLoopbackPort(t *testing.T) {
	st, c := authorizeRig("http://127.0.0.1:8123/cb")
	q := validQuery(c)
	q.Set("redirect_uri", "http://127.0.0.1:9999/cb")
	rec := getAuthorize(authorizeHandler(st, nil), q.Encode(), "")
	if rec.Code != http.StatusOK || len(st.created) != 1 {
		t.Fatalf("status %d created %d", rec.Code, len(st.created))
	}
}

func TestAuthorizeRefuses(t *testing.T) {
	set := func(k, v string) func(url.Values) { return func(q url.Values) { q.Set(k, v) } }
	del := func(k string) func(url.Values) { return func(q url.Values) { q.Del(k) } }
	cases := []struct {
		name   string
		mutate func(url.Values)
		raw    string // appended to the encoded query
	}{
		{"client_id missing", del("client_id"), ""},
		{"client_id not uuid", set("client_id", "x"), ""},
		{"client_id unknown", set("client_id", uuid.NewString()), ""},
		{"redirect missing", del("redirect_uri"), ""},
		{"redirect other", set("redirect_uri", "https://client.example/other"), ""},
		{"response_type token", set("response_type", "token"), ""},
		{"method missing", del("code_challenge_method"), ""},
		{"method plain", set("code_challenge_method", "plain"), ""},
		{"challenge short", set("code_challenge", strings.Repeat("a", 42)), ""},
		{"challenge plus", set("code_challenge", strings.Repeat("a", 42)+"+"), ""},
		{"resource missing", del("resource"), ""},
		{"resource other", set("resource", "https://other.example/mcp"), ""},
		{"state missing", del("state"), ""},
		{"state long", set("state", strings.Repeat("a", 1025)), ""},
		{"scope long", set("scope", strings.Repeat("a", 1025)), ""},
		{"state invalid utf8", set("state", "a\xff"), ""},
		{"state nul", set("state", "a\x00b"), ""},
		{"scope nul", set("scope", "read\x00"), ""},
		{"state repeated", set("state", "a"), "&state=b"},
	}
	for _, tc := range cases {
		st, c := authorizeRig("https://client.example/cb")
		q := validQuery(c)
		tc.mutate(q)
		rec := getAuthorize(authorizeHandler(st, nil), q.Encode()+tc.raw, "")
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d", tc.name, rec.Code)
		}
		if rec.Header().Get("Location") != "" {
			t.Errorf("%s: redirected", tc.name)
		}
		if len(st.created) != 0 {
			t.Errorf("%s: pending request stored", tc.name)
		}
		if !strings.Contains(rec.Body.String(), "This sign-in link is not valid") {
			t.Errorf("%s: body %q", tc.name, rec.Body.String())
		}
	}
}

func TestAuthorizeStoreErrors(t *testing.T) {
	st, c := authorizeRig("https://client.example/cb")
	st.createErr = mcpoauth.ErrNotFound
	rec := getAuthorize(authorizeHandler(st, nil), validQuery(c).Encode(), "")
	if rec.Code != http.StatusBadRequest {
		t.Errorf("not found: status %d", rec.Code)
	}

	st, c = authorizeRig("https://client.example/cb")
	st.createErr = errors.New("db down")
	var logs bytes.Buffer
	rec = getAuthorize(authorizeHandler(st, slog.New(slog.NewTextHandler(&logs, nil))), validQuery(c).Encode(), "")
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "Something went wrong") {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(logs.String(), "db down") {
		t.Errorf("error not logged: %q", logs.String())
	}
	for _, leak := range []string{"client.example", "s t", "read:entities"} {
		if strings.Contains(logs.String(), leak) {
			t.Errorf("log holds %q", leak)
		}
	}
}

func TestAuthorizeOff(t *testing.T) {
	st, c := authorizeRig("https://client.example/cb")
	raw := validQuery(c).Encode()
	cases := map[string]Deps{
		"switch off":   {Authorize: st, SignInURL: signInURL, Origin: testOrigin, Enabled: off},
		"empty origin": {Authorize: st, SignInURL: signInURL, Enabled: on},
		"no store":     {SignInURL: signInURL, Origin: testOrigin, Enabled: on},
		"no sign-in":   {Authorize: st, Origin: testOrigin, Enabled: on},
	}
	for name, d := range cases {
		nf := &recordingNotFound{}
		d.NotFound = nf
		rec := getAuthorize(mount(d), raw, "")
		if rec.Code != http.StatusNotFound || nf.n != 1 {
			t.Errorf("%s: status %d, not-found calls %d", name, rec.Code, nf.n)
		}
	}
	if len(st.created) != 0 {
		t.Errorf("pending request stored while off")
	}
}

func TestAuthorizeRateLimit(t *testing.T) {
	st, c := authorizeRig("https://client.example/cb")
	h := authorizeHandler(st, nil)
	raw := validQuery(c).Encode()
	var last *httptest.ResponseRecorder
	for i := 0; i < AuthorizeBurst+1; i++ {
		last = getAuthorize(h, raw, "192.0.2.7:4000")
	}
	if last.Code != http.StatusTooManyRequests {
		t.Fatalf("last status %d", last.Code)
	}
	if len(st.created) > AuthorizeBurst {
		t.Errorf("store saw %d calls", len(st.created))
	}
}
