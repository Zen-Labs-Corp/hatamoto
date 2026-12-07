//go:build integration

package packages

import (
	"context"
	"errors"
	"testing"
)

func TestAccessProvider_SecondInstallRefused(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	install := func(name string, provider bool) error {
		r.t.Helper()
		return r.installPack(providerPack(name, "1.0.0", provider))
	}
	if err := install("alpha", true); err != nil {
		t.Fatal(err)
	}
	if err := install("beta", true); !errors.Is(err, ErrAccessProviderTaken) {
		t.Fatalf("second provider: %v, want ErrAccessProviderTaken", err)
	}
	// A plugin that is not a provider is unaffected.
	if err := install("beta", false); err != nil {
		t.Fatal(err)
	}
	// An upgrade of the provider itself is not a conflict.
	if err := r.installPack(providerPack("alpha", "1.1.0", true)); err != nil {
		t.Fatalf("provider upgrade: %v", err)
	}
	// A disabled provider still holds the role.
	if err := r.mgr.SetEnabled(ctx, "alpha", false); err != nil {
		t.Fatal(err)
	}
	if err := install("gamma", true); !errors.Is(err, ErrAccessProviderTaken) {
		t.Fatalf("install over a disabled provider: %v, want ErrAccessProviderTaken", err)
	}
	// Enabling re-checks: plant a second provider row, as a stale store could.
	raw, err := PackFiles(providerPack("beta", "1.0.0", true), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.mgr.store.put(ctx, r.pool, parse(t, raw), SourceDev, false, ""); err != nil {
		t.Fatal(err)
	}
	if err := r.mgr.SetEnabled(ctx, "beta", true); !errors.Is(err, ErrAccessProviderTaken) {
		t.Fatalf("enable a second provider: %v, want ErrAccessProviderTaken", err)
	}
	// Once the providers are uninstalled the role is free.
	for _, name := range []string{"alpha", "beta"} {
		if err := r.mgr.Uninstall(ctx, KindPlugin, name, UninstallOpts{}); err != nil {
			t.Fatal(err)
		}
	}
	if err := install("gamma", true); err != nil {
		t.Fatalf("install after the provider is gone: %v", err)
	}
}
