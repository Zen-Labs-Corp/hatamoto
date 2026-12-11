package admin

import (
	"strings"
	"testing"
)

// The file is not named *_js_test.go: a _js suffix is a GOOS constraint, so the go tool would skip it on linux.

func TestPluginFrameOpensAdminThroughCore(t *testing.T) {
	t.Parallel()

	js := string(readFileT(t, "../../web/admin/js/pluginframe.js"))
	b := strings.Index(js, `m.op === "admin.open"`)
	f := strings.Index(js, `async function openAdmin(`)
	if b < 0 || f < 0 {
		t.Fatal("pluginframe.js lost the admin.open op")
	}
	fn := js[f:b]
	for _, want := range []string{`navigator.userActivation?.isActive`, `"form.submission"`, `"entity.edit"`, `op: "admin.open"`, `window.location.assign(`, `hm:toast`, `kind: "error"`} {
		if !strings.Contains(fn, want) {
			t.Errorf("openAdmin lost %q", want)
		}
	}
	// The page gets {ok} only: the address stays in the host.
	i := strings.Index(fn, `window.location.assign(out.url);`) + len(`window.location.assign(out.url);`)
	if j := strings.Index(fn[i:], `return { ok: true };`); j < 0 || strings.Contains(fn[i:i+j], "url") {
		t.Error("the success reply must be {ok:true} with no address")
	}
	if strings.Contains(fn, "window.open") || strings.Contains(fn, "frame.src") {
		t.Error("openAdmin must navigate the admin window only")
	}
	// Source, dead, load-count and nonce checks run before any op is forwarded.
	if n, fw := strings.Index(js, `m.nonce !== nonce`), strings.Index(js, `await forward(m)`); n < 0 || fw < 0 || n > fw {
		t.Error("the nonce check must come before forward")
	}
}

func TestPluginSDKOpenAdmin(t *testing.T) {
	t.Parallel()

	js := string(readFileT(t, "../../web/admin/js/pluginsdk.js"))
	if !strings.Contains(js, `openAdmin:`) || !strings.Contains(js, `op: "admin.open"`) {
		t.Error("pluginsdk.js lost hatamoto.openAdmin")
	}
	if strings.Contains(js, `item: target?.id`) == false {
		t.Error("the target id must travel as item, so it cannot replace the request id")
	}
}
