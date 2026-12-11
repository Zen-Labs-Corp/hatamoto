package pluginhost

import (
	"context"
	"testing"
	"time"

	"hatamoto.dev/core/internal/pluginhost/plugintest"
	"hatamoto.dev/sdk"
)

// gateManifest is the manifest of the accessprovider test plugin as a 0.33
// provider whose access.gate answer follows mode.
func gateManifest(mode, sdkRange string, provider bool) sdk.Manifest {
	m := providerManifest("club", "grant-all", 0)
	m.SDK = sdkRange
	m.AccessProvider = provider
	m.Config["gate"] = mode
	if sdkRange == "^0.33" {
		m.Limits.HookTimeoutsMS[sdk.AccessGate.Name] = 1000
	}
	return m
}

// gateRig loads the test provider with m and returns its checker.
func gateRig(t *testing.T, m sdk.Manifest) (*commentRig, *AccessChecker) {
	t.Helper()
	r := newCommentRig(t)
	if st := r.rt.Load(context.Background(), m, plugintest.Build(t, "accessprovider")); !st.Loaded {
		t.Fatalf("club not loaded: %s", st.Error)
	}
	return r, r.checker()
}

func TestAccessGate_Anonymous(t *testing.T) {
	_, c := gateRig(t, gateManifest("plans", "^0.33", true))
	out, ok := c.Gate(context.Background(), nil, testEntity, membersReq)
	if !ok {
		t.Fatal("anonymous visitor got no gate data")
	}
	if len(out.Plans) != 3 || out.Plans[1].Currency != "EUR" || out.SignedIn || out.ViewerPlan != "" {
		t.Fatalf("out = %+v", out)
	}
	if out.CheckoutAction != "/p/club/checkout" || out.SignupAction != "/p/club/signup" {
		t.Fatalf("actions = %q %q", out.CheckoutAction, out.SignupAction)
	}
}

func TestAccessGate_SignedInFree(t *testing.T) {
	_, c := gateRig(t, gateManifest("plans", "^0.33", true))
	out, ok := c.Gate(context.Background(), map[string]string{"hmp_club_s": "free"}, testEntity, membersReq)
	if !ok || out.ViewerPlan != "free" || !out.SignedIn {
		t.Fatalf("ok = %v, out = %+v", ok, out)
	}
}

func TestAccessGate_DeclaredCookiesOnly(t *testing.T) {
	_, c := gateRig(t, gateManifest("echo-cookies", "^0.33", true))
	cookies := map[string]string{"hmp_club_s": "free", "hmp_other_x": "1", "hmp_club_zz": "1"}
	if out, ok := c.Gate(context.Background(), cookies, testEntity, membersReq); !ok || len(out.Plans) != 3 {
		t.Fatalf("an undeclared cookie reached the plugin: ok = %v, out = %+v", ok, out)
	}
}

func TestAccessGate_OlderRange(t *testing.T) {
	_, c := gateRig(t, gateManifest("sleep", "^0.32", true))
	start := time.Now()
	if _, ok := c.Gate(context.Background(), nil, testEntity, membersReq); ok {
		t.Fatal("a provider on ^0.32 was asked")
	}
	if d := time.Since(start); d > 200*time.Millisecond {
		t.Fatalf("took %v: the plugin was called", d)
	}
}

func TestAccessGate_NotProvider(t *testing.T) {
	r, c := gateRig(t, gateManifest("plans", "^0.33", false))
	if n := r.engine.FilterCount(sdk.AccessGate.Name); n != 0 {
		t.Fatalf("FilterCount = %d, want 0", n)
	}
	if _, ok := c.Gate(context.Background(), nil, testEntity, membersReq); ok {
		t.Fatal("a plugin that is not the provider was asked")
	}
}

func TestAccessGate_FailOpen(t *testing.T) {
	for _, mode := range []string{"error", "trap", "sleep", "bad-action", "too-many", "none"} {
		t.Run(mode, func(t *testing.T) {
			_, c := gateRig(t, gateManifest(mode, "^0.33", true))
			start := time.Now()
			if out, ok := c.Gate(context.Background(), nil, testEntity, membersReq); ok {
				t.Fatalf("answer used: %+v", out)
			}
			if d := time.Since(start); d > 1500*time.Millisecond {
				t.Fatalf("took %v, want under 1.5s", d)
			}
		})
	}
}

func TestAccessGate_NotCheckable(t *testing.T) {
	_, c := gateRig(t, gateManifest("sleep", "^0.33", true))
	start := time.Now()
	for _, req := range []sdk.AccessRequirement{{Level: sdk.AccessTiers}, {Level: sdk.AccessPublic}, {}} {
		if _, ok := c.Gate(context.Background(), nil, testEntity, req); ok {
			t.Fatalf("requirement %+v asked", req)
		}
	}
	if d := time.Since(start); d > 200*time.Millisecond {
		t.Fatalf("took %v: the plugin was called", d)
	}
}
