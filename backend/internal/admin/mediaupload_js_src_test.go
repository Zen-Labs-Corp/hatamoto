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
	// The folder input is server-rendered and buttons come from hm/button.
	for _, bad := range []string{"webkitdirectory", "hm-btn"} {
		if strings.Contains(src, bad) {
			t.Errorf("mediaupload.js must not contain %q", bad)
		}
	}
	if strings.Contains(readContentJS(t), "data-hm-upload-queue") {
		t.Error("content.js must not know the upload queue (builder JS budget)")
	}
}
