//go:build integration

package packages

import (
	"context"
	"strings"
	"testing"
)

func sharesIdentityPkg(t *testing.T, version string, extra string) *Package {
	t.Helper()
	raw, err := PackFiles(map[string][]byte{
		PluginManifest: []byte(`{"name":"gate","version":"` + version + `","sdk":"^0.32","permissions":["log"],"access_provider":true` + extra + `}`),
		PluginWasm:     []byte("\x00asm\x01\x00\x00\x00"),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return parse(t, raw)
}

func TestSharesIdentityUpdateNeedsConfirmation(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	if err := r.mgr.store.Put(ctx, sharesIdentityPkg(t, "1.0.0", ``), SourceUpload, true); err != nil {
		t.Fatal(err)
	}
	prev, err := r.mgr.store.Get(ctx, KindPlugin, "gate")
	if err != nil {
		t.Fatal(err)
	}
	c, err := r.mgr.needsConfirmation(ctx, sharesIdentityPkg(t, "2.0.0", `,"shares_identity":true`), prev, SourceUpload)
	if err != nil || c == nil || !c.NewSharesIdentity || !c.WidenedAccess {
		t.Fatalf("newly shares: %+v, %v", c, err)
	}
	if !strings.Contains(c.Error(), "shares_identity") {
		t.Fatalf("refusal does not name shares_identity: %s", c.Error())
	}
	c, err = r.mgr.needsConfirmation(ctx, sharesIdentityPkg(t, "2.0.0", ``), prev, SourceUpload)
	if err != nil || c != nil {
		t.Fatalf("unchanged: %+v, %v", c, err)
	}
	if err := r.mgr.store.Put(ctx, sharesIdentityPkg(t, "2.0.0", `,"shares_identity":true`), SourceUpload, true); err != nil {
		t.Fatal(err)
	}
	prev, err = r.mgr.store.Get(ctx, KindPlugin, "gate")
	if err != nil {
		t.Fatal(err)
	}
	c, err = r.mgr.needsConfirmation(ctx, sharesIdentityPkg(t, "3.0.0", `,"shares_identity":true`), prev, SourceUpload)
	if err != nil || c != nil {
		t.Fatalf("already sharing: %+v, %v", c, err)
	}
}
