package admin

import (
	"os"
	"strings"
	"testing"
)

func TestMediaUploadJSSource(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile("../../web/admin/js/mediaupload.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	for _, want := range []string{`"json", "1"`, "createQueue(", "data-hm-upload-queue"} {
		if !strings.Contains(src, want) {
			t.Errorf("mediaupload.js lacks %q", want)
		}
	}
	// Focus never falls to <body>, the outcome is one live region, progress text is throttled,
	// the folder is read once at submit and a notes-only outcome gets a link onward.
	for _, want := range []string{"text?.focus()", "failuresText", "now - lastPaint >= 1000", "target = folder", "data-hm-upload-next"} {
		if !strings.Contains(src, want) {
			t.Errorf("mediaupload.js lacks %q", want)
		}
	}
	if strings.Contains(src, "folder?.value") && strings.Count(src, "folder?.value") != 1 {
		t.Error("mediaupload.js must read the folder once, at submit")
	}
	// The folder input is server-rendered and buttons come from hm/button.
	// Byte progress needs XMLHttpRequest (fetch has none), which the global CSRF
	// fetch wrapper does not cover, so the token is set by hand.
	for _, want := range []string{"XMLHttpRequest", "upload.onprogress", "X-CSRF-Token", "responseText", "data-hm-upload-rows", "percent(", "formatSize("} {
		if !strings.Contains(src, want) {
			t.Errorf("mediaupload.js lacks %q", want)
		}
	}
	// The live region never carries the percentage; each row's <progress> does.
	if i := strings.Index(src, "let msg ="); i < 0 || strings.Contains(src[i:i+250], "percent(") {
		t.Error("mediaupload.js must keep the percentage out of the live-region text")
	}
	if !strings.Contains(src, "bar.hidden = s.sending.length === 1") {
		t.Error("mediaupload.js must hide the aggregate bar while a lone request shows its own row")
	}
	for _, bad := range []string{"webkitdirectory", "hm-btn", "fetch("} {
		if strings.Contains(src, bad) {
			t.Errorf("mediaupload.js must not contain %q", bad)
		}
	}
	if strings.Contains(readContentJS(t), "data-hm-upload-queue") {
		t.Error("content.js must not know the upload queue (builder JS budget)")
	}
}
