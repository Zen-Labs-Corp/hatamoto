package oauthhttp

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/audit"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/mcpoauth"
)

const (
	testRedirect = "https://client.example/cb"
	testResource = testOrigin + "/mcp"
)

// fakeTokens is a TokenStore with canned answers; it records what the handler asks.
type fakeTokens struct {
	mu        sync.Mutex
	client    mcpoauth.Client
	clientErr error

	pair        mcpoauth.Pair
	exchangeErr error
	rotateErrs  []error // consumed in order; then success
	exchanged   []mcpoauth.ExchangeInput
	rotated     []mcpoauth.RotateInput
	allowErr    error // what the hook gave the last call

	revoked    mcpoauth.RevokedGrant
	revokedOK  bool
	revokeErr  error
	revokeArgs []revokeArg
}

type revokeArg struct {
	token  string
	client uuid.UUID
}

func (f *fakeTokens) GetClient(context.Context, uuid.UUID) (mcpoauth.Client, error) {
	return f.client, f.clientErr
}

func (f *fakeTokens) ExchangeCode(ctx context.Context, in mcpoauth.ExchangeInput, allow mcpoauth.AllowFunc) (mcpoauth.Pair, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.exchanged = append(f.exchanged, in)
	if allow != nil {
		f.allowErr = allow(ctx, f.pair.Person)
	}
	return f.pair, f.exchangeErr
}

func (f *fakeTokens) Rotate(ctx context.Context, in mcpoauth.RotateInput, allow mcpoauth.AllowFunc) (mcpoauth.Pair, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rotated = append(f.rotated, in)
	if allow != nil {
		f.allowErr = allow(ctx, f.pair.Person)
	}
	if len(f.rotateErrs) > 0 {
		err := f.rotateErrs[0]
		f.rotateErrs = f.rotateErrs[1:]
		return mcpoauth.Pair{}, err
	}
	return f.pair, nil
}

func (f *fakeTokens) RevokeByToken(_ context.Context, token string, client uuid.UUID) (mcpoauth.RevokedGrant, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.revokeArgs = append(f.revokeArgs, revokeArg{token, client})
	return f.revoked, f.revokedOK, f.revokeErr
}

type tokenFixture struct {
	h      http.Handler
	store  *fakeTokens
	events []audit.Event
	logs   *bytes.Buffer
	clk    *fakeClock
	client uuid.UUID
}

func newTokenFixture(t *testing.T, mod func(*Deps)) *tokenFixture {
	t.Helper()
	clk := &fakeClock{t: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	fx := &tokenFixture{logs: &bytes.Buffer{}, clk: clk, client: uuid.New()}
	fx.store = &fakeTokens{
		client: mcpoauth.Client{ID: fx.client, Name: "Example MCP client", RedirectURIs: []string{testRedirect}},
		pair: mcpoauth.Pair{
			Access: "hmo_access1", Refresh: "hmr_refresh1",
			AccessExpires: clk.now().Add(time.Hour), GrantID: uuid.New(),
			Scopes: []string{"read:entities", "read:seo", "write:entities", "write:seo", "write:terms"},
			Person: mcpoauth.Person{UserID: uuid.New(), Name: "Dana Editor", Role: "editor"},
		},
	}
	d := Deps{
		Tokens: fx.store, Origin: testOrigin, Enabled: on, Now: clk.now,
		Allow:  func(context.Context, mcpoauth.Person) error { return nil },
		Audit:  func(_ context.Context, ev audit.Event) { fx.events = append(fx.events, ev) },
		Logger: slog.New(slog.NewTextHandler(fx.logs, nil)),
	}
	if mod != nil {
		mod(&d)
	}
	fx.h = mount(d)
	return fx
}

func postForm(h http.Handler, path string, v url.Values, remote string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(v.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.RemoteAddr = remote
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func (fx *tokenFixture) codeForm() url.Values {
	return url.Values{
		"grant_type": {"authorization_code"}, "client_id": {fx.client.String()}, "code": {"codevalue123"},
		"redirect_uri": {testRedirect}, "code_verifier": {"verifiervalue123"}, "resource": {testResource},
	}
}

func (fx *tokenFixture) refreshForm(refresh string) url.Values {
	return url.Values{"grant_type": {"refresh_token"}, "client_id": {fx.client.String()}, "refresh_token": {refresh}}
}

func (fx *tokenFixture) post(v url.Values) *httptest.ResponseRecorder {
	return postForm(fx.h, TokenPath, v, "192.0.2.1:1000")
}

func decodeTokens(t *testing.T, rec *httptest.ResponseRecorder) tokenResponse {
	t.Helper()
	var tr tokenResponse
	if err := jsonx.Unmarshal(rec.Body.Bytes(), &tr); err != nil {
		t.Fatalf("body %q: %v", rec.Body.String(), err)
	}
	return tr
}

func TestTokenOffIsNever429(t *testing.T) {
	fx := newTokenFixture(t, func(d *Deps) { d.Enabled = off })
	for i := 0; i < TokenBurst+5; i++ {
		rec := fx.post(fx.codeForm())
		if rec.Code != http.StatusNotFound || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("request %d: %d %q", i, rec.Code, rec.Header().Get("Cache-Control"))
		}
	}
	if len(fx.store.exchanged) != 0 {
		t.Fatal("store reached while off")
	}
}

func TestTokenNilStoreIsNotFound(t *testing.T) {
	fx := newTokenFixture(t, func(d *Deps) { d.Tokens = nil })
	if rec := fx.post(fx.codeForm()); rec.Code != http.StatusNotFound {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestTokenRequestRefusals(t *testing.T) {
	fx := newTokenFixture(t, nil)
	without := func(key string) url.Values { v := fx.codeForm(); v.Del(key); return v }
	repeated := fx.codeForm()
	repeated.Add("code", "second")
	cases := []struct {
		name   string
		form   url.Values
		status int
		code   string
	}{
		{"repeated code", repeated, 400, "invalid_request"},
		{"no code", without("code"), 400, "invalid_request"},
		{"no redirect", without("redirect_uri"), 400, "invalid_request"},
		{"no verifier", without("code_verifier"), 400, "invalid_request"},
		{"no resource", without("resource"), 400, "invalid_request"},
		{"no grant type", without("grant_type"), 400, "invalid_request"},
		{"bad client id", func() url.Values { v := fx.codeForm(); v.Set("client_id", "nope"); return v }(), 401, "invalid_client"},
		{"no client id", without("client_id"), 401, "invalid_client"},
		{"foreign resource", func() url.Values { v := fx.codeForm(); v.Set("resource", "https://other.example/mcp"); return v }(), 400, "invalid_target"},
		{"unregistered redirect", func() url.Values { v := fx.codeForm(); v.Set("redirect_uri", "https://client.example/other"); return v }(), 400, "invalid_grant"},
		{"other grant type", func() url.Values { v := fx.codeForm(); v.Set("grant_type", "password"); return v }(), 400, "unsupported_grant_type"},
		{"refresh without token", func() url.Values { v := fx.refreshForm(""); return v }(), 400, "invalid_request"},
		{"refresh foreign resource", func() url.Values {
			v := fx.refreshForm("hmr_x")
			v.Set("resource", "https://other.example/mcp")
			return v
		}(), 400, "invalid_target"},
	}
	for _, c := range cases {
		rec := fx.post(c.form)
		if rec.Code != c.status || errCode(t, rec) != c.code {
			t.Errorf("%s: %d %s", c.name, rec.Code, rec.Body.String())
		}
	}
	if len(fx.store.exchanged) != 0 || len(fx.store.rotated) != 0 {
		t.Fatal("a refused request reached the store")
	}
}

func TestTokenContentTypeAndSize(t *testing.T) {
	fx := newTokenFixture(t, nil)
	req := httptest.NewRequest(http.MethodPost, TokenPath, strings.NewReader(fx.codeForm().Encode()))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	fx.h.ServeHTTP(rec, req)
	if rec.Code != 400 || errCode(t, rec) != "invalid_request" {
		t.Fatalf("json body: %d %s", rec.Code, rec.Body.String())
	}
	big := fx.codeForm()
	big.Set("pad", strings.Repeat("a", 17<<10))
	rec = fx.post(big)
	if rec.Code != 400 || errCode(t, rec) != "invalid_request" {
		t.Fatalf("17 KiB body: %d", rec.Code)
	}
}

func TestTokenUnknownClient(t *testing.T) {
	fx := newTokenFixture(t, nil)
	fx.store.clientErr = mcpoauth.ErrNotFound
	rec := fx.post(fx.codeForm())
	if rec.Code != 401 || errCode(t, rec) != "invalid_client" {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestTokenCodeSuccess(t *testing.T) {
	fx := newTokenFixture(t, nil)
	rec := fx.post(fx.codeForm())
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	tr := decodeTokens(t, rec)
	if tr.AccessToken != "hmo_access1" || tr.RefreshToken != "hmr_refresh1" || tr.TokenType != "Bearer" || tr.ExpiresIn != 3600 {
		t.Fatalf("response %+v", tr)
	}
	// An editor holds no owner-only scope, however the grant was stored.
	if tr.Scope != "read:entities write:entities" {
		t.Fatalf("scope %q", tr.Scope)
	}
	in := fx.store.exchanged[0]
	if in.Resource != testResource || in.RedirectURI != testRedirect || in.ClientID != fx.client {
		t.Fatalf("exchange input %+v", in)
	}
	if len(fx.events) != 1 {
		t.Fatalf("events %d", len(fx.events))
	}
	ev := fx.events[0]
	if ev.Action != EventConnect || ev.ActorKind != audit.KindGrant || ev.KeyID != fx.store.pair.GrantID.String() ||
		ev.Target != ev.KeyID || ev.ActorID != fx.store.pair.Person.UserID.String() || ev.Detail["client"] != "Example MCP client" {
		t.Fatalf("event %+v", ev)
	}
	for _, v := range ev.Detail {
		if s, ok := v.(string); ok && (strings.HasPrefix(s, "hmo_") || strings.HasPrefix(s, "hmr_")) {
			t.Fatalf("token in detail: %v", ev.Detail)
		}
	}
}

func TestTokenExpiresInClamped(t *testing.T) {
	fx := newTokenFixture(t, nil)
	fx.store.pair.AccessExpires = fx.clk.now().Add(90*time.Minute + time.Second)
	if tr := decodeTokens(t, fx.post(fx.codeForm())); tr.ExpiresIn != 3600 {
		t.Fatalf("long: %d", tr.ExpiresIn)
	}
	fx.store.pair.AccessExpires = fx.clk.now().Add(-time.Minute)
	if tr := decodeTokens(t, fx.post(fx.codeForm())); tr.ExpiresIn != 1 {
		t.Fatalf("past: %d", tr.ExpiresIn)
	}
	fx.store.pair.AccessExpires = fx.clk.now().Add(10*time.Second + time.Millisecond)
	if tr := decodeTokens(t, fx.post(fx.codeForm())); tr.ExpiresIn != 11 {
		t.Fatalf("ceil: %d", tr.ExpiresIn)
	}
}

func TestTokenCodeStoreErrors(t *testing.T) {
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{mcpoauth.ErrCodeInvalid, 400, "invalid_grant"},
		{mcpoauth.ErrCodeReused, 400, "invalid_grant"},
		{mcpoauth.ErrUserGone, 400, "invalid_grant"},
		{mcpoauth.ErrNotAllowed, 400, "invalid_grant"},
		{mcpoauth.ErrInvalidInput, 400, "invalid_request"},
		{errors.New("boom hmo_secret"), 500, "server_error"},
	}
	for _, c := range cases {
		fx := newTokenFixture(t, nil)
		fx.store.exchangeErr = c.err
		rec := fx.post(fx.codeForm())
		if rec.Code != c.status || errCode(t, rec) != c.code {
			t.Errorf("%v: %d %s", c.err, rec.Code, rec.Body.String())
		}
		if len(fx.events) != 0 {
			t.Errorf("%v: event on failure", c.err)
		}
	}
}

func TestTokenNilAllowRefuses(t *testing.T) {
	fx := newTokenFixture(t, func(d *Deps) { d.Allow = nil })
	fx.post(fx.codeForm())
	if !errors.Is(fx.store.allowErr, mcpoauth.ErrNotAllowed) {
		t.Fatalf("hook gave %v", fx.store.allowErr)
	}
}

func TestTokenRefreshSuccessAndGrace(t *testing.T) {
	fx := newTokenFixture(t, nil)
	first := fx.post(fx.refreshForm("hmr_old"))
	if first.Code != 200 {
		t.Fatalf("%d %s", first.Code, first.Body.String())
	}
	if got := fx.store.rotated[0]; got.Resource != testResource || got.Refresh != "hmr_old" || got.ClientID != fx.client {
		t.Fatalf("rotate input %+v", got)
	}
	// The store now reports a replay inside the window: the cached pair comes back.
	fx.store.rotateErrs = []error{&mcpoauth.RefreshError{GrantID: fx.store.pair.GrantID, Role: "editor", Err: mcpoauth.ErrRefreshGrace}}
	fx.clk.advance(10 * time.Second)
	again := fx.post(fx.refreshForm("hmr_old"))
	a, f := decodeTokens(t, again), decodeTokens(t, first)
	if again.Code != 200 || a.AccessToken != f.AccessToken || a.RefreshToken != f.RefreshToken || a.Scope != f.Scope {
		t.Fatalf("replay %d %s", again.Code, again.Body.String())
	}
	if len(fx.events) != 0 {
		t.Fatal("grace replay wrote an event")
	}
	// A replay of another client's token does not share the cache entry.
	other := fx.refreshForm("hmr_old")
	other.Set("client_id", uuid.NewString())
	fx.store.rotateErrs = []error{&mcpoauth.RefreshError{Err: mcpoauth.ErrRefreshGrace}}
	if rec := fx.post(other); rec.Code != 400 || errCode(t, rec) != "invalid_grant" {
		t.Fatalf("other client: %d %s", rec.Code, rec.Body.String())
	}
}

func TestTokenGraceClampsWithLiveRole(t *testing.T) {
	fx := newTokenFixture(t, nil)
	fx.store.pair.Person.Role = "owner"
	first := decodeTokens(t, fx.post(fx.refreshForm("hmr_old")))
	if !strings.Contains(first.Scope, "read:seo") {
		t.Fatalf("owner scope = %q, want read:seo", first.Scope)
	}
	fx.store.rotateErrs = []error{&mcpoauth.RefreshError{GrantID: fx.store.pair.GrantID, Role: "editor", Err: mcpoauth.ErrRefreshGrace}}
	rec := fx.post(fx.refreshForm("hmr_old"))
	again := decodeTokens(t, rec)
	if rec.Code != 200 || again.RefreshToken != first.RefreshToken || strings.Contains(again.Scope, "read:seo") {
		t.Fatalf("replay %d scope %q", rec.Code, again.Scope)
	}
	fx.store.rotateErrs = []error{&mcpoauth.RefreshError{GrantID: fx.store.pair.GrantID, Err: mcpoauth.ErrRefreshGrace}}
	if rec := fx.post(fx.refreshForm("hmr_old")); rec.Code != 400 || errCode(t, rec) != "invalid_grant" {
		t.Fatalf("empty role: %d %s", rec.Code, rec.Body.String())
	}
}

func TestTokenGraceMissIsInvalidGrant(t *testing.T) {
	fx := newTokenFixture(t, nil)
	fx.store.rotateErrs = []error{&mcpoauth.RefreshError{GrantID: uuid.New(), Err: mcpoauth.ErrRefreshGrace}}
	rec := fx.post(fx.refreshForm("hmr_old"))
	if rec.Code != 400 || errCode(t, rec) != "invalid_grant" || len(fx.events) != 0 {
		t.Fatalf("%d %s events=%d", rec.Code, rec.Body.String(), len(fx.events))
	}
}

func TestTokenGraceExpires(t *testing.T) {
	fx := newTokenFixture(t, nil)
	fx.post(fx.refreshForm("hmr_old"))
	fx.clk.advance(mcpoauth.RefreshGrace + time.Second)
	fx.store.rotateErrs = []error{&mcpoauth.RefreshError{Err: mcpoauth.ErrRefreshGrace}}
	if rec := fx.post(fx.refreshForm("hmr_old")); rec.Code != 400 {
		t.Fatalf("after the window: %d", rec.Code)
	}
}

func TestTokenRefreshReuseWritesOneEvent(t *testing.T) {
	fx := newTokenFixture(t, nil)
	grant, person := uuid.New(), uuid.New()
	fx.store.rotateErrs = []error{&mcpoauth.RefreshError{GrantID: grant, UserID: person, Err: mcpoauth.ErrRefreshReuse}}
	rec := fx.post(fx.refreshForm("hmr_old"))
	if rec.Code != 400 || errCode(t, rec) != "invalid_grant" || len(fx.events) != 1 {
		t.Fatalf("%d %s events=%d", rec.Code, rec.Body.String(), len(fx.events))
	}
	ev := fx.events[0]
	if ev.Action != EventRefreshReuse || ev.ActorKind != audit.KindSystem || ev.Target != grant.String() || ev.Detail["person_id"] != person.String() {
		t.Fatalf("event %+v", ev)
	}
}

func TestTokenRefreshStoreErrors(t *testing.T) {
	for _, c := range []struct {
		err    error
		status int
		code   string
	}{
		{mcpoauth.ErrInvalidToken, 400, "invalid_grant"},
		{mcpoauth.ErrUserGone, 400, "invalid_grant"},
		{mcpoauth.ErrNotAllowed, 400, "invalid_grant"},
		{errors.New("boom"), 500, "server_error"},
	} {
		fx := newTokenFixture(t, nil)
		fx.store.rotateErrs = []error{c.err}
		rec := fx.post(fx.refreshForm("hmr_old"))
		if rec.Code != c.status || errCode(t, rec) != c.code {
			t.Errorf("%v: %d %s", c.err, rec.Code, rec.Body.String())
		}
	}
}

func TestTokenRateLimitPerIP(t *testing.T) {
	fx := newTokenFixture(t, nil)
	for i := 0; i < TokenBurst; i++ {
		if rec := postForm(fx.h, TokenPath, fx.codeForm(), "192.0.2.7:1"); rec.Code == http.StatusTooManyRequests {
			t.Fatalf("limited at %d", i)
		}
	}
	if rec := postForm(fx.h, TokenPath, fx.codeForm(), "192.0.2.7:1"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("burst exceeded: %d", rec.Code)
	}
	if rec := postForm(fx.h, TokenPath, fx.codeForm(), "192.0.2.8:1"); rec.Code == http.StatusTooManyRequests {
		t.Fatal("another IP was limited")
	}
}

func TestTokenLogsHoldNoSecrets(t *testing.T) {
	fx := newTokenFixture(t, nil)
	fx.store.exchangeErr = errors.New("database down")
	fx.post(fx.codeForm())
	fx.store.rotateErrs = []error{errors.New("database down")}
	fx.post(fx.refreshForm("hmr_secretrefresh"))
	out := fx.logs.String()
	if !strings.Contains(out, "database down") {
		t.Fatalf("error not logged: %q", out)
	}
	for _, s := range []string{"hmo_", "hmr_", "codevalue123", "verifiervalue123"} {
		if strings.Contains(out, s) {
			t.Fatalf("log holds %q: %s", s, out)
		}
	}
}
