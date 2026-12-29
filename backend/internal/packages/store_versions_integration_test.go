//go:build integration

package packages

import (
	"context"
	"errors"
	"testing"
)

// The bytes of every installed theme version outlive an upgrade and an
// uninstall, and the same archive installs again afterwards.
func TestThemeVersionsKeptAcrossUpgradeUninstallReinstall(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	install := func(version string) string {
		t.Helper()
		e := r.publish(KindTheme, r.theme(version), &r.key)
		if _, err := r.mgr.InstallFromRegistry(ctx, KindTheme, "sunrise", InstallRequest{}); err != nil {
			t.Fatalf("install %s: %v", version, err)
		}
		return e.SHA256
	}
	listed := func() bool {
		t.Helper()
		rows, err := r.mgr.Store().List(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			if row.Name == "sunrise" {
				return true
			}
		}
		return false
	}
	kept := func(sha, version string) {
		t.Helper()
		p, row, err := r.mgr.Store().Version(ctx, KindTheme, "sunrise", sha)
		if err != nil {
			t.Fatalf("version %s: %v", version, err)
		}
		if p.Version != version || row.Version != version || row.SHA256 != sha || row.Source != SourceRegistry || row.SignerKeyID == "" {
			t.Fatalf("version %s: package %q row %+v", version, p.Version, row)
		}
	}

	v1 := install("1.0.0")
	v2 := install("2.0.0")
	kept(v1, "1.0.0")
	kept(v2, "2.0.0")

	if err := r.mgr.Uninstall(ctx, KindTheme, "sunrise", UninstallOpts{}); err != nil {
		t.Fatal(err)
	}
	if listed() {
		t.Fatal("an uninstalled theme is still listed")
	}
	kept(v1, "1.0.0")
	kept(v2, "2.0.0")

	if got := install("2.0.0"); got != v2 {
		t.Fatalf("reinstall sha %s, want %s", got, v2)
	}
	if !listed() {
		t.Fatal("the reinstalled theme is not listed")
	}
	if _, _, err := r.mgr.Store().Version(ctx, KindTheme, "sunrise", "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown sha: %v", err)
	}
}
