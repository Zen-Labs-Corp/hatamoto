package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/s3/s3test"
)

var policyPNG = "\x89PNG\r\n\x1a\n0123456789abcdef"

var privatePolicy = servePolicy{CacheControl: "private, no-store", NoIndex: true}

// policyStores returns a local and an object-storage store holding key.
func policyStores(t *testing.T, key, body string) map[string]media.BlobStore {
	t.Helper()
	local, err := media.NewLocalStore(t.TempDir(), "/x")
	if err != nil {
		t.Fatal(err)
	}
	fake := s3test.NewServer(t)
	s3, err := media.NewS3Store(media.S3Target{Endpoint: fake.URL, Region: s3test.Region, Bucket: s3test.Bucket,
		Prefix: "site/media-private/", AccessKey: s3test.AccessKey, SecretKey: s3test.SecretKey}, "/x", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range []media.BlobStore{local, s3} {
		if _, err := st.Put(context.Background(), key, strings.NewReader(body)); err != nil {
			t.Fatal(err)
		}
	}
	return map[string]media.BlobStore{"local": local, "s3": s3}
}

func serveWith(s *Server, st media.BlobStore, key, method string, hdr map[string]string, p servePolicy) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/x", nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	s.serveObject(w, req, st, key, p)
	return w
}

// The private policy replaces the public Cache-Control on every answer.
func TestServeObjectPrivatePolicyPinsCacheControl(t *testing.T) {
	s := &Server{}
	for name, st := range policyStores(t, "a/p.png", policyPNG) {
		t.Run(name, func(t *testing.T) {
			full := serveWith(s, st, "a/p.png", http.MethodGet, nil, privatePolicy)
			etag := full.Header().Get("ETag")
			if full.Code != 200 || etag == "" {
				t.Fatalf("GET: %d etag %q", full.Code, etag)
			}
			cases := map[string]*httptest.ResponseRecorder{
				"200":  full,
				"206":  serveWith(s, st, "a/p.png", http.MethodGet, map[string]string{"Range": "bytes=2-5"}, privatePolicy),
				"304":  serveWith(s, st, "a/p.png", http.MethodGet, map[string]string{"If-None-Match": etag}, privatePolicy),
				"HEAD": serveWith(s, st, "a/p.png", http.MethodHead, nil, privatePolicy),
			}
			for label, w := range cases {
				if want := map[string]int{"200": 200, "206": 206, "304": 304, "HEAD": 200}[label]; w.Code != want {
					t.Errorf("%s: status %d", label, w.Code)
				}
				h := w.Header()
				if got := h.Get("Cache-Control"); got != "private, no-store" {
					t.Errorf("%s: Cache-Control = %q", label, got)
				}
				if h.Get("X-Robots-Tag") != "noindex" || h.Get("Referrer-Policy") != "no-referrer" {
					t.Errorf("%s: noindex/referrer headers missing: %v", label, h)
				}
			}
			if cases["206"].Body.String() != policyPNG[2:6] {
				t.Errorf("range body = %q", cases["206"].Body.String())
			}
			// The zero policy still sends the public value.
			if got := serveWith(s, st, "a/p.png", http.MethodGet, nil, servePolicy{}).Header().Get("Cache-Control"); got != "public, max-age=86400, must-revalidate" {
				t.Errorf("zero policy Cache-Control = %q", got)
			}
		})
	}
}

// A forced attachment (a type outside the allowlist) stays an attachment
// whatever Download and Filename say; filename* is only appended.
func TestServeObjectPolicyNeverDowngradesAttachment(t *testing.T) {
	s := &Server{}
	for name, st := range policyStores(t, "a/x.bin", "<!doctype html><script>1</script>") {
		t.Run(name, func(t *testing.T) {
			p := privatePolicy
			p.Filename = "r\u00e9sum\u00e9 1.html"
			w := serveWith(s, st, "a/x.bin", http.MethodGet, nil, p)
			want := "attachment; filename*=UTF-8''r%C3%A9sum%C3%A9%201.html"
			if got := w.Header().Get("Content-Disposition"); got != want {
				t.Errorf("Content-Disposition = %q, want %q", got, want)
			}
		})
	}
	for name, st := range policyStores(t, "a/p.png", policyPNG) {
		t.Run(name+"/image", func(t *testing.T) {
			if got := serveWith(s, st, "a/p.png", http.MethodGet, nil, privatePolicy).Header().Get("Content-Disposition"); got != "inline" {
				t.Errorf("inline image: %q", got)
			}
			p := privatePolicy
			p.Download = true
			p.Filename = "a.png"
			if got := serveWith(s, st, "a/p.png", http.MethodGet, nil, p).Header().Get("Content-Disposition"); got != "attachment; filename*=UTF-8''a.png" {
				t.Errorf("download: %q", got)
			}
		})
	}
}

func TestServeObjectHEICIsAllowListed(t *testing.T) {
	heic := "\x00\x00\x00\x28ftypheic\x00\x00\x00\x00mif1MiHEMiPrmiafMiHBheic" + strings.Repeat("\x00", 64)
	for name, st := range policyStores(t, "a/p.heic", heic) {
		t.Run(name, func(t *testing.T) {
			w := serveWith(&Server{}, st, "a/p.heic", http.MethodGet, nil, servePolicy{})
			h := w.Header()
			if w.Code != 200 || h.Get("Content-Type") != "image/heic" ||
				h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Content-Disposition") != "" {
				t.Fatalf("heic: %d type %q nosniff %q disposition %q", w.Code,
					h.Get("Content-Type"), h.Get("X-Content-Type-Options"), h.Get("Content-Disposition"))
			}
		})
	}
	for name, st := range policyStores(t, "a/p.heic", "<html><script>1</script></html>") {
		t.Run(name+"/html", func(t *testing.T) {
			h := serveWith(&Server{}, st, "a/p.heic", http.MethodGet, nil, servePolicy{}).Header()
			if h.Get("Content-Type") != "application/octet-stream" || h.Get("Content-Disposition") != "attachment" {
				t.Fatalf("html as heic: type %q disposition %q", h.Get("Content-Type"), h.Get("Content-Disposition"))
			}
		})
	}
}
