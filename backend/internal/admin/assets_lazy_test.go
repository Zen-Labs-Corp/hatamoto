package admin

import (
	"bytes"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hatamoto.dev/core/web"
)

// TestAssetsKeepNoCopyOfEmbeddedFiles pins that the modules, fonts and vendored
// files are read from the embedded tree when served instead of being held in
// the heap next to it, and that the served bytes are still the file's.
func TestAssetsKeepNoCopyOfEmbeddedFiles(t *testing.T) {
	t.Parallel()
	as, err := BuildAssets(web.Admin(), web.Vendor())
	if err != nil {
		t.Fatal(err)
	}
	var js string
	for n, a := range as.files {
		if strings.HasPrefix(n, "js/") && strings.HasSuffix(n, ".js") {
			js = n
		}
		if a.fsys != nil && a.body != nil {
			t.Errorf("%s keeps a copy of %s", n, a.name)
		}
	}
	if js == "" {
		t.Fatal("no js module registered")
	}
	a := as.files[js]
	if a.body != nil || a.fsys == nil {
		t.Fatalf("%s is not read lazily", js)
	}
	want, err := fs.ReadFile(a.fsys, a.name)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/admin/_/"+js, nil)
	req.SetPathValue("path", js)
	as.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), want) {
		t.Fatalf("%s: status %d, %d bytes, want %d", js, rec.Code, rec.Body.Len(), len(want))
	}
}

// assetText is the content of a served asset as a string.
func assetText(t *testing.T, a asset) string {
	t.Helper()
	b, err := a.bytes()
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
