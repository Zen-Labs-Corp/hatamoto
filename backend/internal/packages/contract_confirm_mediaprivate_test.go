package packages

import (
	"testing"

	"hatamoto.dev/sdk"
)

func TestContractConfirmMediaPrivate(t *testing.T) {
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
	update := pack(`{"name":"board","version":"2.0.0","sdk":"^0.32","permissions":["media.private"]}`)
	if !newlyAsks([]byte(`{"name":"board","version":"1.0.0","sdk":"^0.32","permissions":[]}`), update, sdk.PermMediaPrivate) {
		t.Error("a newly asked media.private is not flagged")
	}
	if newlyAsks([]byte(`{"name":"board","version":"1.0.0","sdk":"^0.32","permissions":["media.private"]}`), update, sdk.PermMediaPrivate) {
		t.Error("an unchanged media.private is flagged")
	}
	unrelated := pack(`{"name":"board","version":"2.0.0","sdk":"^0.32","permissions":[]}`)
	if newlyAsks([]byte(`{"name":"board","version":"1.0.0","sdk":"^0.32"}`), unrelated, sdk.PermMediaPrivate) {
		t.Error("an unrelated permission is flagged")
	}
}
