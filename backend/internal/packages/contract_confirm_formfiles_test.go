package packages

import (
	"testing"

	"hatamoto.dev/sdk"
)

func TestContractConfirmFormFilesLink(t *testing.T) {
	pack := func(manifest string) *Package {
		t.Helper()
		raw, err := PackFiles(map[string][]byte{
			PluginManifest: []byte(manifest),
			PluginWasm:     []byte("\x00asm\x01\x00\x00\x00"),
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return parse(t, raw)
	}
	update := pack(`{"name":"board","version":"2.0.0","sdk":"^0.32","permissions":["forms.read","forms.files.link"]}`)
	if !newlyAsks([]byte(`{"name":"board","version":"1.0.0","sdk":"^0.32","permissions":["forms.read"]}`), update, sdk.PermFormsFilesLink) {
		t.Error("a newly asked forms.files.link is not flagged")
	}
	if newlyAsks([]byte(`{"name":"board","version":"1.0.0","sdk":"^0.32","permissions":["forms.read","forms.files.link"]}`), update, sdk.PermFormsFilesLink) {
		t.Error("an unchanged forms.files.link is flagged")
	}
	unrelated := pack(`{"name":"board","version":"2.0.0","sdk":"^0.32","permissions":["forms.read"]}`)
	if newlyAsks([]byte(`{"name":"board","version":"1.0.0","sdk":"^0.32"}`), unrelated, sdk.PermFormsFilesLink) {
		t.Error("an unrelated permission is flagged")
	}
}
