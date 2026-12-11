package pluginhost

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/pluginhost/plugintest"
	"hatamoto.dev/sdk"
)

// visitorOpts shapes the rig: the provider's visitor mode and manifest, and
// which of the caller's permissions are granted.
type visitorOpts struct {
	mode        string
	shares      bool
	providerSDK string // default ^0.32
	noProvider  bool
	noRead      bool // access.read not granted
	noIdentity  bool // access.identity not granted
	noDeriver   bool // no server secret: no VisitorSubject
}

// okCookies is a visitor holding the provider's session cookie.
var okCookies = map[string]string{"hmp_members_s": "ok"}

func testSubject(provider, plugin, subject string) string {
	h := sha256.Sum256([]byte(provider + ":" + plugin + ":" + subject))
	return hex.EncodeToString(h[:8])
}

func visitorCallerManifest(m *sdk.Manifest) {
	m.SDK = "^0.32"
	m.Cookies = nil
	m.Permissions = append(m.Permissions, sdk.PermAccessRead, sdk.PermAccessIdentity)
	for i := range m.Routes {
		switch m.Routes[i].Path {
		case "/cache": // a public route that sends a shared-cache policy
			m.Routes[i].Public, m.Routes[i].Roles = true, nil
		}
	}
	m.Routes = append(m.Routes, sdk.Route{Method: "GET", Path: "/visitor", Public: true})
}

// visitorRig loads capa (the caller) and, unless noProvider, a provider named
// members.
func visitorRig(t *testing.T, o visitorOpts) *capaRig {
	t.Helper()
	r := newCapaRig(t)
	if !o.noDeriver {
		r.rt.caps.api.visitorSubject = testSubject
	}
	r.load(t, visitorCallerManifest)
	var perms []sdk.Permission
	if !o.noRead {
		perms = append(perms, sdk.PermAccessRead)
	}
	if !o.noIdentity {
		perms = append(perms, sdk.PermAccessIdentity)
	}
	r.grant(t, perms...)
	if !o.noProvider {
		psdk := o.providerSDK
		if psdk == "" {
			psdk = "^0.32"
		}
		m := providerManifest("members", "refuse", 0)
		m.SDK, m.SharesIdentity = psdk, o.shares
		m.Config["visitor"] = o.mode
		m.Limits.HookTimeoutsMS[sdk.AccessVisitor.Name] = 1000
		if st := r.rt.Load(context.Background(), m, plugintest.Build(t, "accessprovider")); !st.Loaded {
			t.Fatalf("provider not loaded: %s", st.Error)
		}
	}
	return r
}

// visitorAs calls access.visitor as plugin inside a scope for scopePlugin.
func (r *capaRig) visitorAs(t *testing.T, ctx context.Context, plugin, scopePlugin string, cookies map[string]string) outcome {
	t.Helper()
	if scopePlugin != "" {
		ctx, _ = withVisitorScope(ctx, scopePlugin, func(n string) (string, bool) { v, ok := cookies[n]; return v, ok })
	}
	raw, _ := jsonx.MarshalPinned(map[string]any{})
	in, _ := jsonx.MarshalPinned(sdk.CallRequest{Fn: sdk.FnAccessVisitor, Args: raw})
	out, err := r.rt.Host().Call(ctx, plugin, "call_host", in)
	if err != nil {
		t.Fatalf("call_host access.visitor: %v", err)
	}
	var o outcome
	if err := jsonx.UnmarshalPinned(out, &o); err != nil {
		t.Fatalf("outcome %q: %v", out, err)
	}
	return o
}

func (r *capaRig) visitor(t *testing.T, cookies map[string]string) (sdk.AccessVisitorResult, outcome) {
	t.Helper()
	o := r.visitorAs(t, context.Background(), "capa", "capa", cookies)
	var res sdk.AccessVisitorResult
	if o.Code == "" {
		if err := jsonx.UnmarshalPinned(o.Result, &res); err != nil {
			t.Fatalf("result %s: %v", o.Result, err)
		}
	}
	return res, o
}

const publicJSON = `{"level":"public","tiers":[]}`

func TestAccessVisitorLevelAndTiers(t *testing.T) {
	r := visitorRig(t, visitorOpts{mode: "gold", shares: true, noIdentity: true})
	res, o := r.visitor(t, okCookies)
	if o.Code != "" || res.Level != sdk.AccessMembers || !slices.Equal(res.Tiers, []string{"gold"}) {
		t.Fatalf("got %+v %s", o, o.Result)
	}
	if string(o.Result) != `{"level":"members","tiers":["gold"]}` {
		t.Fatalf("without access.identity the result carries no identity: %s", o.Result)
	}
}

func TestAccessVisitorIdentity(t *testing.T) {
	r := visitorRig(t, visitorOpts{mode: "gold", shares: true})
	res, _ := r.visitor(t, okCookies)
	if res.Subject == "" || res.Email != "a@example.com" || res.Subject == "u-1" {
		t.Fatalf("identity = %+v", res)
	}
	again, _ := r.visitor(t, okCookies)
	if again.Subject != res.Subject {
		t.Fatalf("one plugin must see one subject: %q vs %q", res.Subject, again.Subject)
	}

	// A second plugin, same visitor: another subject.
	r.loadAs(t, "capb", visitorCallerManifest)
	if _, err := r.rt.Grant(context.Background(), "capb", []sdk.Permission{sdk.PermAccessRead, sdk.PermAccessIdentity}); err != nil {
		t.Fatal(err)
	}
	o := r.visitorAs(t, context.Background(), "capb", "capb", okCookies)
	var other sdk.AccessVisitorResult
	if err := jsonx.UnmarshalPinned(o.Result, &other); err != nil || other.Subject == "" {
		t.Fatalf("capb: %+v %v", o, err)
	}
	if other.Subject == res.Subject {
		t.Fatalf("two plugins got the same subject %q", res.Subject)
	}
}

func TestAccessVisitorNoIdentityWithoutShares(t *testing.T) {
	for name, o := range map[string]visitorOpts{
		"provider does not share": {mode: "gold", shares: false},
		"no server secret":        {mode: "gold", shares: true, noDeriver: true},
	} {
		t.Run(name, func(t *testing.T) {
			r := visitorRig(t, o)
			res, out := r.visitor(t, okCookies)
			if res.Level != sdk.AccessMembers || !slices.Equal(res.Tiers, []string{"gold"}) || res.Subject != "" || res.Email != "" {
				t.Fatalf("got %+v %s", res, out.Result)
			}
		})
	}

	// An email the host cannot trust is dropped, the subject stays.
	r := visitorRig(t, visitorOpts{mode: "bad-email", shares: true})
	res, _ := r.visitor(t, okCookies)
	if res.Subject == "" || res.Email != "" {
		t.Fatalf("bad-email: %+v", res)
	}
}

func TestAccessVisitorFailsToPublic(t *testing.T) {
	for name, c := range map[string]struct {
		o       visitorOpts
		cookies map[string]string
	}{
		"no cookie":        {visitorOpts{mode: "gold", shares: true}, nil},
		"bad session":      {visitorOpts{mode: "gold", shares: true}, map[string]string{"hmp_members_s": "bad"}},
		"error":            {visitorOpts{mode: "error"}, okCookies},
		"trap":             {visitorOpts{mode: "trap"}, okCookies},
		"huge":             {visitorOpts{mode: "huge"}, okCookies},
		"malformed":        {visitorOpts{mode: "malformed"}, okCookies},
		"tiers level":      {visitorOpts{mode: "tiers-level"}, okCookies},
		"unknown level":    {visitorOpts{mode: "unknown-level"}, okCookies},
		"no provider":      {visitorOpts{mode: "gold", noProvider: true}, okCookies},
		"provider too old": {visitorOpts{mode: "gold", providerSDK: "^0.31"}, okCookies},
	} {
		t.Run(name, func(t *testing.T) {
			r := visitorRig(t, c.o)
			_, o := r.visitor(t, c.cookies)
			if string(o.Result) != publicJSON {
				t.Fatalf("got %+v %s, want %s", o, o.Result, publicJSON)
			}
		})
	}

	t.Run("timeout", func(t *testing.T) {
		r := visitorRig(t, visitorOpts{mode: "sleep"})
		start := time.Now()
		_, o := r.visitor(t, okCookies)
		if string(o.Result) != publicJSON || time.Since(start) > 1500*time.Millisecond {
			t.Fatalf("got %s after %s", o.Result, time.Since(start))
		}
	})

	// The provider asking about its own visitor is not called (no re-entry).
	t.Run("caller is the provider", func(t *testing.T) {
		r := visitorRig(t, visitorOpts{mode: "gold"})
		v, _, shares := r.rt.askVisitor(context.Background(), "members", func(n string) (string, bool) { c, ok := okCookies[n]; return c, ok })
		if v.Level != sdk.AccessPublic || len(v.Tiers) != 0 || shares {
			t.Fatalf("got %+v shares=%v", v, shares)
		}
	})

	t.Run("sanitized tiers", func(t *testing.T) {
		r := visitorRig(t, visitorOpts{mode: "bad-tiers"})
		res, _ := r.visitor(t, okCookies)
		if res.Level != sdk.AccessMembers || !slices.Equal(res.Tiers, []string{"gold"}) {
			t.Fatalf("got %+v", res)
		}
	})

	t.Run("only declared cookies reach the provider", func(t *testing.T) {
		r := visitorRig(t, visitorOpts{mode: "echo-cookies"})
		res, _ := r.visitor(t, map[string]string{"hmp_members_s": "ok", "hmp_members_x": "1", "hmp_capa_unlock": "1"})
		if res.Level != sdk.AccessMembers {
			t.Fatalf("an undeclared cookie reached the provider: %+v", res)
		}
	})
}

func TestSanitizeVisitor(t *testing.T) {
	many := make([]string, sdk.MaxVisitorTiers+1)
	for i := range many {
		many[i] = "t" + strings.Repeat("a", i%5) + string(rune('a'+i%26)) + string(rune('a'+i/26))
	}
	if got := sanitizeVisitor(sdk.AccessVisitorValue{Level: sdk.AccessPaid, Tiers: many}); got.Level != sdk.AccessPublic || len(got.Tiers) != 0 {
		t.Fatalf("too many tiers: %+v", got)
	}
	if got := sanitizeVisitor(sdk.AccessVisitorValue{Level: sdk.AccessPublic, Tiers: []string{"gold"}, Subject: "u"}); got.Level != sdk.AccessPublic || got.Tiers == nil || len(got.Tiers) != 0 || got.Subject != "" {
		t.Fatalf("public keeps nothing: %+v", got)
	}
}

// TestAccessVisitorMemoPerScope: N calls in one request scope cost one
// provider call; a new scope (a new request) asks again, and each call still
// derives the subject from the memoised raw answer.
func TestAccessVisitorMemoPerScope(t *testing.T) {
	r := visitorRig(t, visitorOpts{mode: "gold", shares: true})
	api := r.rt.caps.api
	inner, calls := api.visitor, 0
	api.visitor = func(ctx context.Context, caller string, cookie func(string) (string, bool)) (sdk.AccessVisitorValue, string, bool) {
		calls++
		return inner(ctx, caller, cookie)
	}
	cookie := func(n string) (string, bool) { v, ok := okCookies[n]; return v, ok }
	ctx, _ := withVisitorScope(context.Background(), "capa", cookie)
	raw, _ := jsonx.MarshalPinned(map[string]any{})
	in, _ := jsonx.MarshalPinned(sdk.CallRequest{Fn: sdk.FnAccessVisitor, Args: raw})
	var first []byte
	for i := 0; i < 3; i++ {
		out, err := r.rt.Host().Call(ctx, "capa", "call_host", in)
		if err != nil {
			t.Fatal(err)
		}
		if first == nil {
			first = out
		} else if string(out) != string(first) {
			t.Fatalf("call %d differs: %s vs %s", i, out, first)
		}
	}
	if calls != 1 {
		t.Fatalf("provider asked %d times in one scope, want 1", calls)
	}
	if res, _ := r.visitor(t, okCookies); res.Subject == "" || calls != 2 {
		t.Fatalf("a new scope must ask again: calls=%d res=%+v", calls, res)
	}
}

// TestAccessVisitorReentrantCallDoesNotBlock: the provider runs inside the
// scope's memo, so the ctx it gets must carry no scope; a nested access.visitor
// is phase_denied instead of waiting on the memo forever.
func TestAccessVisitorReentrantCallDoesNotBlock(t *testing.T) {
	r := visitorRig(t, visitorOpts{mode: "gold", shares: true})
	api := r.rt.caps.api
	inner := api.visitor
	var nested outcome
	api.visitor = func(ctx context.Context, caller string, cookie func(string) (string, bool)) (sdk.AccessVisitorValue, string, bool) {
		if visitorScopeFrom(ctx) != nil {
			t.Error("the provider ctx still carries the visitor scope")
		}
		nested = r.visitorAs(t, ctx, "capa", "", okCookies)
		return inner(ctx, caller, cookie)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.visitor(t, okCookies)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("re-entrant access.visitor deadlocked")
	}
	if nested.Code != string(sdk.ErrPhaseDenied) {
		t.Fatalf("nested call = %+v, want phase_denied", nested)
	}
}
