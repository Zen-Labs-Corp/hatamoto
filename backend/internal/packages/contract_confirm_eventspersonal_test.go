package packages

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestContractConfirmEventsPersonal(t *testing.T) {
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
	update := pack(`{"name":"board","version":"2.0.0","sdk":"^0.35","subscribes":["emitter.ping"],"permissions":["events.personal"]}`)
	if !newlyAsks([]byte(`{"name":"board","version":"1.0.0","sdk":"^0.35","subscribes":["emitter.ping"],"permissions":[]}`), update, sdk.PermEventsPersonal) {
		t.Error("a newly asked events.personal is not flagged")
	}
	if newlyAsks([]byte(`{"name":"board","version":"1.0.0","sdk":"^0.35","subscribes":["emitter.ping"],"permissions":["events.personal"]}`), update, sdk.PermEventsPersonal) {
		t.Error("an unchanged events.personal is flagged")
	}
	unrelated := pack(`{"name":"board","version":"2.0.0","sdk":"^0.35","permissions":[]}`)
	if newlyAsks([]byte(`{"name":"board","version":"1.0.0","sdk":"^0.35"}`), unrelated, sdk.PermEventsPersonal) {
		t.Error("an unrelated permission is flagged")
	}
}

func TestConfirmationRequiredNamesEventsPersonal(t *testing.T) {
	e := &ConfirmationRequired{Kind: KindPlugin, Name: "board", WidenedAccess: true, NewEventsPersonal: true}
	if msg := e.Error(); !strings.Contains(msg, "events.personal") {
		t.Fatalf("the confirmation text does not name events.personal: %s", msg)
	}
}
