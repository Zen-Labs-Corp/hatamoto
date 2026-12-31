package admin

import (
	"bytes"
	"io"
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

// readCounter is an fs.FS whose files count the bytes read from them.
type readCounter struct {
	fs.FS
	n *int
}

func (r readCounter) Open(name string) (fs.File, error) {
	f, err := r.FS.Open(name)
	if err != nil {
		return nil, err
	}
	return countingFile{f, r.n}, nil
}

type countingFile struct {
	fs.File
	n *int
}

func (c countingFile) Read(p []byte) (int, error) {
	n, err := c.File.Read(p)
	*c.n += n
	return n, err
}

func (c countingFile) Seek(off int64, whence int) (int64, error) {
	return c.File.(io.Seeker).Seek(off, whence)
}

func serveAsset(h http.Handler, method, name string, hdr map[string]string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, "/admin/_/"+name, nil)
	req.SetPathValue("path", name)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	h.ServeHTTP(rec, req)
	return rec
}

// TestAssetRevalidationReadsNothing pins that a 304 and a HEAD do not read the
// file, and that a GET still serves it whole.
func TestAssetRevalidationReadsNothing(t *testing.T) {
	t.Parallel()
	as, err := BuildAssets(web.Admin(), web.Vendor())
	if err != nil {
		t.Fatal(err)
	}
	var name string
	for n, a := range as.files {
		if strings.HasSuffix(n, ".js") && a.fsys != nil {
			name = n
			break
		}
	}
	var read int
	a := as.files[name]
	a.fsys = readCounter{a.fsys, &read}
	as.files[name] = a
	h := as.Handler()

	rec := serveAsset(h, http.MethodGet, name, map[string]string{"If-None-Match": a.etag})
	if rec.Code != http.StatusNotModified {
		t.Fatalf("revalidation: status %d, want 304", rec.Code)
	}
	if rec = serveAsset(h, http.MethodHead, name, nil); rec.Code != http.StatusOK || rec.Header().Get("Content-Type") == "" {
		t.Fatalf("HEAD: status %d, type %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if read != 0 {
		t.Fatalf("304 and HEAD read %d bytes", read)
	}
	if rec = serveAsset(h, http.MethodGet, name, nil); rec.Code != http.StatusOK || read != rec.Body.Len() || read == 0 {
		t.Fatalf("GET: status %d, %d bytes served, %d read", rec.Code, rec.Body.Len(), read)
	}
}

// TestAssetReadErrorIsNotCacheable pins that a 500 does not carry the
// immutable header of a good asset.
func TestAssetReadErrorIsNotCacheable(t *testing.T) {
	t.Parallel()
	as, err := BuildAssets(web.Admin(), web.Vendor())
	if err != nil {
		t.Fatal(err)
	}
	var name string
	for n, a := range as.files {
		if a.fsys != nil {
			name = n
			break
		}
	}
	a := as.files[name]
	a.name = "missing/" + a.name
	as.files[name] = a
	rec := serveAsset(as.Handler(), http.MethodGet, name, nil)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status %d, want 500", rec.Code)
	}
	if cc := rec.Header().Get("Cache-Control"); strings.Contains(cc, "immutable") {
		t.Errorf("500 has Cache-Control %q", cc)
	}
}
