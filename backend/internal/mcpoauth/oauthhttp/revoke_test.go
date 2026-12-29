package oauthhttp

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/audit"
	"hatamoto.dev/core/internal/mcpoauth"
)

func (fx *tokenFixture) revoke(v url.Values) (code int, body string) {
	rec := postForm(fx.h, RevokePath, v, "192.0.2.1:1000")
	if rec.Header().Get("Cache-Control") != "no-store" {
		panic("revoke answer is cacheable")
	}
	return rec.Code, rec.Body.String()
}

func TestRevokeOffIsNotFound(t *testing.T) {
	fx := newTokenFixture(t, func(d *Deps) { d.Enabled = off })
	for i := 0; i < RevokeBurst+3; i++ {
		if code, _ := fx.revoke(url.Values{"token": {"hmr_x"}}); code != http.StatusNotFound {
			t.Fatalf("request %d: %d", i, code)
		}
	}
	if len(fx.store.revokeArgs) != 0 {
		t.Fatal("store reached while off")
	}
}

func TestRevokeNilStoreIsNotFound(t *testing.T) {
	fx := newTokenFixture(t, func(d *Deps) { d.Tokens = nil })
	if code, _ := fx.revoke(url.Values{"token": {"hmr_x"}}); code != http.StatusNotFound {
		t.Fatalf("got %d", code)
	}
}

func TestRevokeMissingToken(t *testing.T) {
	fx := newTokenFixture(t, nil)
	code, body := fx.revoke(url.Values{"client_id": {fx.client.String()}})
	if code != 400 || !strings.Contains(body, "invalid_request") {
		t.Fatalf("%d %s", code, body)
	}
}

func TestRevokeUnknownTokenAnswers200WithoutEvent(t *testing.T) {
	fx := newTokenFixture(t, nil)
	code, body := fx.revoke(url.Values{"token": {"nope"}, "token_type_hint": {"access_token"}})
	if code != 200 || body != "" || len(fx.events) != 0 {
		t.Fatalf("%d %q events=%d", code, body, len(fx.events))
	}
	if a := fx.store.revokeArgs[0]; a.token != "nope" || a.client != uuid.Nil {
		t.Fatalf("args %+v", a)
	}
}

func TestRevokeKnownTokenWritesOneEvent(t *testing.T) {
	fx := newTokenFixture(t, nil)
	fx.store.revokedOK = true
	fx.store.revoked = mcpoauth.RevokedGrant{
		GrantID: uuid.New(), UserID: uuid.New(), ClientID: fx.client,
		PersonName: "Dana Editor", ClientName: "Example MCP client",
	}
	if code, _ := fx.revoke(url.Values{"token": {"hmr_x"}, "client_id": {fx.client.String()}}); code != 200 {
		t.Fatalf("got %d", code)
	}
	if a := fx.store.revokeArgs[0]; a.client != fx.client {
		t.Fatalf("client not passed: %+v", a)
	}
	if len(fx.events) != 1 {
		t.Fatalf("events %d", len(fx.events))
	}
	g, ev := fx.store.revoked, fx.events[0]
	if ev.Action != EventRevoke || ev.ActorKind != audit.KindGrant || ev.KeyID != g.GrantID.String() || ev.Target != ev.KeyID ||
		ev.ActorID != g.UserID.String() || ev.Actor != "Dana Editor" ||
		ev.Detail["client"] != "Example MCP client" || ev.Detail["client_id"] != fx.client.String() {
		t.Fatalf("event %+v", ev)
	}
}

func TestRevokeBadClientIDIsNoOp(t *testing.T) {
	fx := newTokenFixture(t, nil)
	fx.store.revokedOK = true
	if code, _ := fx.revoke(url.Values{"token": {"hmr_x"}, "client_id": {"not-a-uuid"}}); code != 200 {
		t.Fatalf("got %d", code)
	}
	if len(fx.store.revokeArgs) != 0 || len(fx.events) != 0 {
		t.Fatal("a bad client_id reached the store")
	}
}

func TestRevokeStoreError(t *testing.T) {
	fx := newTokenFixture(t, nil)
	fx.store.revokeErr = errors.New("database down")
	code, body := fx.revoke(url.Values{"token": {"hmr_secret"}})
	if code != 500 || !strings.Contains(body, "server_error") {
		t.Fatalf("%d %s", code, body)
	}
	if out := fx.logs.String(); !strings.Contains(out, "database down") || strings.Contains(out, "hmr_") {
		t.Fatalf("log %q", out)
	}
}

func TestRevokeRepeatedTokenParameter(t *testing.T) {
	fx := newTokenFixture(t, nil)
	if code, _ := fx.revoke(url.Values{"token": {"a", "b"}}); code != 400 {
		t.Fatalf("got %d", code)
	}
}

func TestRevokeRateLimit(t *testing.T) {
	fx := newTokenFixture(t, nil)
	send := func(remote string) int {
		return postForm(fx.h, RevokePath, url.Values{"token": {"x"}}, remote).Code
	}
	for i := 0; i < RevokeBurst; i++ {
		if send("192.0.2.9:1") == http.StatusTooManyRequests {
			t.Fatalf("limited at %d", i)
		}
	}
	if send("192.0.2.9:1") != http.StatusTooManyRequests {
		t.Fatal("burst exceeded but not limited")
	}
	if send("192.0.2.10:1") == http.StatusTooManyRequests {
		t.Fatal("another IP was limited")
	}
}
