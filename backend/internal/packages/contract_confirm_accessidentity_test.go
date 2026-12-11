package packages

import (
	"testing"

	"hatamoto.dev/sdk"
)

func TestContractConfirmAccessIdentity(t *testing.T) {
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
	update := pack(`{"name":"board","version":"2.0.0","sdk":"^0.32","permissions":["access.read","access.identity"]}`)
	if !newlyAsks([]byte(`{"name":"board","version":"1.0.0","sdk":"^0.32","permissions":["access.read"]}`), update, sdk.PermAccessIdentity) {
		t.Error("a newly asked access.identity is not flagged")
	}
	if newlyAsks([]byte(`{"name":"board","version":"1.0.0","sdk":"^0.32","permissions":["access.read","access.identity"]}`), update, sdk.PermAccessIdentity) {
		t.Error("an unchanged access.identity is flagged")
	}
	readOnly := pack(`{"name":"board","version":"2.0.0","sdk":"^0.32","permissions":["access.read"]}`)
	if newlyAsks([]byte(`{"name":"board","version":"1.0.0","sdk":"^0.32"}`), readOnly, sdk.PermAccessIdentity) {
		t.Error("access.read alone is flagged as access.identity")
	}
}
