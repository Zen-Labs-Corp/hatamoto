//go:build integration

package packages

import (
	"context"
	"testing"
)

func formFilesPkg(t *testing.T, version string, perms string) *Package {
	t.Helper()
	raw, err := PackFiles(map[string][]byte{
		PluginManifest: []byte(`{"name":"board","version":"` + version + `","sdk":"^0.32","permissions":[` + perms + `]}`),
		PluginWasm:     []byte("\x00asm\x01\x00\x00\x00"),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return parse(t, raw)
}

func TestFormFilesLinkUpdateNeedsConfirmation(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	if err := r.mgr.store.Put(ctx, formFilesPkg(t, "1.0.0", `"forms.read"`), SourceUpload, true); err != nil {
		t.Fatal(err)
	}
	prev, err := r.mgr.store.Get(ctx, KindPlugin, "board")
	if err != nil {
		t.Fatal(err)
	}
	c, err := r.mgr.needsConfirmation(ctx, formFilesPkg(t, "2.0.0", `"forms.read","forms.files.link"`), prev, SourceUpload)
	if err != nil || c == nil || !c.NewFormsFilesLink || !c.WidenedAccess {
		t.Fatalf("newly asked: %+v, %v", c, err)
	}
	c, err = r.mgr.needsConfirmation(ctx, formFilesPkg(t, "2.0.0", `"forms.read"`), prev, SourceUpload)
	if err != nil || c != nil {
		t.Fatalf("same permissions: %+v, %v", c, err)
	}
}
