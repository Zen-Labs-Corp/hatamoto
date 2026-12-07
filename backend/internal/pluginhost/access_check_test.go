package pluginhost

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"hatamoto.dev/core/internal/pluginhost/plugintest"
	"hatamoto.dev/sdk"
)

var (
	membersReq = sdk.AccessRequirement{Level: sdk.AccessMembers}
	testEntity = sdk.EntityRef{ID: "e1", SchemaSlug: "post", Slug: "hello", Locale: "en"}
)

// providerManifest is the manifest of the accessprovider test plugin.
func providerManifest(name, mode string, maxInstances int) sdk.Manifest {
	m := sdk.Manifest{
		Name: name, Version: "0.1.0", SDK: "^0.31",
		AccessProvider: true,
		Cookies:        []string{"s", "ref"},
		Permissions:    []string{sdk.PermBuilderData},
		BuilderSources: []sdk.BuilderSource{{Name: "access_options", Label: "Access options", Kind: sdk.BuilderSourceItems}},
		Config:         map[string]string{"mode": mode},
	}
	m.Limits.HookTimeoutsMS = map[string]uint64{sdk.AccessCheck.Name: 1000}
	m.Limits.MaxInstances = maxInstances
	return m
}

func (r *commentRig) loadProvider(t *testing.T, name, mode string, maxInstances int) {
	t.Helper()
	if st := r.rt.Load(context.Background(), providerManifest(name, mode, maxInstances), plugintest.Build(t, "accessprovider")); !st.Loaded {
		t.Fatalf("%s not loaded: %s", name, st.Error)
	}
}

func (r *commentRig) checker() *AccessChecker {
	return NewAccessChecker(r.rt, r.engine, nil)
}

func TestAccessProvider_FailClosed(t *testing.T) {
	signedIn := map[string]string{"hmp_members_s": "ok"}
	cases := []struct {
		mode    string
		cookies map[string]string
		want    bool
	}{
		{"error", signedIn, false},
		{"trap", signedIn, false},
		{"malformed", signedIn, false},
		{"empty", signedIn, false},
		{"huge", signedIn, false},
		{"refuse", signedIn, false},
		{"grant-by-cookie", signedIn, true},
		{"grant-by-cookie", map[string]string{"hmp_members_s": "no"}, false},
		{"grant-by-cookie", nil, false},
		{"grant-all", nil, true},
	}
	for _, tc := range cases {
		name := tc.mode
		if tc.mode == "grant-by-cookie" {
			name += "/" + tc.cookies["hmp_members_s"]
		}
		t.Run(name, func(t *testing.T) {
			r := newCommentRig(t)
			r.loadProvider(t, "members", tc.mode, 0)
			if got := r.checker().Granted(context.Background(), tc.cookies, testEntity, membersReq); got != tc.want {
				t.Fatalf("Granted = %v, want %v", got, tc.want)
			}
		})
	}

	t.Run("timeout", func(t *testing.T) {
		r := newCommentRig(t)
		r.loadProvider(t, "members", "sleep", 0)
		start := time.Now()
		if r.checker().Granted(context.Background(), nil, testEntity, membersReq) {
			t.Fatal("a provider that outlasts the timeout was granted")
		}
		if d := time.Since(start); d > 1500*time.Millisecond {
			t.Fatalf("took %v, want under 1.5s", d)
		}
	})

	t.Run("busy plugin", func(t *testing.T) {
		r := newCommentRig(t)
		r.loadProvider(t, "members", "sleep", 1)
		c := r.checker()
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.Granted(context.Background(), nil, testEntity, membersReq) // holds the only instance
		}()
		time.Sleep(100 * time.Millisecond)
		start := time.Now()
		if c.Granted(context.Background(), nil, testEntity, membersReq) {
			t.Fatal("a call on a busy plugin was granted")
		}
		if d := time.Since(start); d > 1500*time.Millisecond {
			t.Fatalf("took %v, want under 1.5s", d)
		}
		wg.Wait()
	})

	t.Run("open breaker", func(t *testing.T) {
		r := newCommentRig(t)
		r.loadProvider(t, "members", "trap", 0)
		c := r.checker()
		for range 4 {
			if c.Granted(context.Background(), nil, testEntity, membersReq) {
				t.Fatal("trap was granted")
			}
		}
		if !strings.Contains(r.logs.String(), "disabled after repeated failures") {
			t.Fatalf("breaker did not open:\n%s", r.logs.String())
		}
	})

	t.Run("finished context", func(t *testing.T) {
		r := newCommentRig(t)
		r.loadProvider(t, "members", "grant-all", 0)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if r.checker().Granted(ctx, nil, testEntity, membersReq) {
			t.Fatal("a finished context was granted")
		}
	})

	t.Run("requirement that cannot be checked", func(t *testing.T) {
		r := newCommentRig(t)
		r.loadProvider(t, "members", "grant-all", 0)
		for _, req := range []sdk.AccessRequirement{
			{}, {Level: "bogus"}, {Level: sdk.AccessPublic}, {Level: sdk.AccessTiers},
		} {
			if r.checker().Granted(context.Background(), nil, testEntity, req) {
				t.Errorf("%+v was granted", req)
			}
		}
		if !r.checker().Granted(context.Background(), nil, testEntity, sdk.AccessRequirement{Level: sdk.AccessTiers, Tiers: []string{"pro"}}) {
			t.Error("a tiers requirement with a slug was not checked")
		}
	})

	t.Run("echo-cookies passes only declared cookies by manifest name", func(t *testing.T) {
		r := newCommentRig(t)
		r.loadProvider(t, "members", "echo-cookies", 0)
		c := r.checker()
		browser := map[string]string{
			"hmp_members_s":   "x",
			"hmp_members_ref": "y",
			"hmp_members_zzz": "undeclared",
			"hmp_other_s":     "another plugin",
			"hm_session":      "core",
			"s":               "bare",
		}
		if !c.Granted(context.Background(), browser, testEntity, membersReq) {
			t.Fatal("the provider received a cookie it did not declare, or none")
		}
		if c.Granted(context.Background(), map[string]string{"hm_session": "core", "s": "bare"}, testEntity, membersReq) {
			t.Fatal("no declared cookie was sent but the provider granted")
		}
	})
}

func TestAccessProvider_Identity(t *testing.T) {
	t.Run("no provider", func(t *testing.T) {
		r := newCommentRig(t)
		if _, ok := r.rt.AccessProvider(); ok {
			t.Fatal("a provider without a plugin")
		}
		if r.checker().Granted(context.Background(), nil, testEntity, membersReq) {
			t.Fatal("granted without a provider")
		}
		var nilChecker *AccessChecker
		if nilChecker.Granted(context.Background(), nil, testEntity, membersReq) {
			t.Fatal("a nil checker granted")
		}
	})

	t.Run("one provider", func(t *testing.T) {
		r := newCommentRig(t)
		r.loadProvider(t, "members", "grant-all", 0)
		got, ok := r.rt.AccessProvider()
		if !ok || got.Plugin != "members" || got.Session != "hmp_members_s" || got.GateType != "members_gate" ||
			strings.Join(got.Cookies, ",") != "s,ref" {
			t.Fatalf("AccessProvider = %+v, %v", got, ok)
		}
	})

	t.Run("no session cookie declared", func(t *testing.T) {
		r := newCommentRig(t)
		m := providerManifest("members", "grant-all", 0)
		m.Cookies = []string{"ref"}
		if st := r.rt.Load(context.Background(), m, plugintest.Build(t, "accessprovider")); !st.Loaded {
			t.Fatalf("not loaded: %s", st.Error)
		}
		if got, ok := r.rt.AccessProvider(); !ok || got.Session != "" {
			t.Fatalf("AccessProvider = %+v, %v; want a provider with no session cookie", got, ok)
		}
		if r.checker().Granted(context.Background(), map[string]string{"hmp_members_ref": "x"}, testEntity, membersReq) {
			t.Fatal("granted although the provider declares no session cookie")
		}
	})

	t.Run("two providers", func(t *testing.T) {
		r := newCommentRig(t)
		r.loadProvider(t, "members", "grant-all", 0)
		r.loadProvider(t, "club", "grant-all", 0)
		if _, ok := r.rt.AccessProvider(); ok {
			t.Fatal("two providers loaded but one was picked")
		}
		if r.checker().Granted(context.Background(), nil, testEntity, membersReq) {
			t.Fatal("granted with two providers")
		}
		r.checker().Granted(context.Background(), nil, testEntity, membersReq)
		if n := strings.Count(r.logs.String(), "more than one plugin is an access provider"); n != 1 {
			t.Fatalf("logged %d times, want once:\n%s", n, r.logs.String())
		}
	})
}
