package admin

import (
	"strings"
	"testing"
)

// The file is not named *_js_test.go: a _js suffix is a GOOS constraint, so the go tool would skip it on linux.

func TestPluginFrameDownloadsThroughCore(t *testing.T) {
	t.Parallel()

	js := string(readFileT(t, "../../web/admin/js/pluginframe.js"))
	b := strings.Index(js, `m.op === "download"`)
	f := strings.Index(js, `async function download(`)
	if b < 0 || f < 0 || f > b {
		t.Fatal("pluginframe.js lost the download op")
	}
	fn := js[f:b]
	for _, want := range []string{`navigator.userActivation?.isActive`, `op: "download"`, `res.blob()`, `URL.createObjectURL`, `URL.revokeObjectURL`, `.download =`, `hm:toast`, `kind: "error"`, `return { ok: true };`} {
		if !strings.Contains(fn, want) {
			t.Errorf("download lost %q", want)
		}
	}
	// The click is read before the first await: activation can expire across the fetch.
	if c, a := strings.Index(fn, "userActivation"), strings.Index(fn, "await "); c < 0 || a < 0 || c > a {
		t.Error("the click check must come before the first await")
	}
	if !strings.Contains(fn, "revokeObjectURL(u), 60000)") {
		t.Error("the object URL must be revoked after a delay, not on the next tick")
	}
	// One click pays for one download.
	if !strings.Contains(fn, "performance.now() - lastDownload < ACTIVATION_MS") || !strings.Contains(fn, "lastDownload = performance.now()") {
		t.Error("download lost the one-download-per-activation guard")
	}
	// The bytes stay in the host: the page gets {ok} only.
	for _, bad := range []string{"postMessage", "reply(", "frame."} {
		if strings.Contains(fn, bad) {
			t.Errorf("download must not use %q: the file never goes to the page", bad)
		}
	}
	for _, line := range strings.Split(fn, "\n") {
		if strings.Contains(line, "return { ok: true }") && (strings.Contains(line, "blob") || strings.Contains(line, "url") || strings.Contains(line, "u ")) {
			t.Errorf("the success reply must be {ok:true} only: %q", line)
		}
	}
	if !strings.Contains(js, `op:"download", path, query`) {
		t.Error("the op list comment lost the download line")
	}
	if n, fw := strings.Index(js, `m.nonce !== nonce`), strings.Index(js, `await forward(m)`); n < 0 || fw < 0 || n > fw {
		t.Error("the nonce check must come before forward")
	}
}

func TestPluginSDKDownload(t *testing.T) {
	t.Parallel()

	js := string(readFileT(t, "../../web/admin/js/pluginsdk.js"))
	var line string
	for _, l := range strings.Split(js, "\n") {
		if strings.Contains(l, "download:") {
			line = l
		}
	}
	for _, want := range []string{`op: "download"`, `path: target?.path`, `query: target?.query`} {
		if !strings.Contains(line, want) {
			t.Errorf("pluginsdk.js download line lost %q: %q", want, line)
		}
	}
	// send() spreads the message after id and nonce, so these keys must not appear.
	if strings.Contains(line, "id:") || strings.Contains(line, "nonce:") {
		t.Errorf("the download message must not carry id or nonce keys: %q", line)
	}
}
