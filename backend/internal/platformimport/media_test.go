package platformimport

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"hatamoto.dev/core/internal/safefetch"
)

func TestDownloadRefusesPrivateHostByDefault(t *testing.T) {
	hit := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hit = true }))
	defer srv.Close()
	client := safefetch.NewClient(safefetch.ClientOptions{})
	if _, _, _, err := download(context.Background(), client, srv.URL+"/x.png", t.TempDir(), 1<<20); err == nil {
		t.Fatal("a loopback address was fetched")
	}
	if hit {
		t.Fatal("the loopback server was reached")
	}
	if _, _, _, err := download(context.Background(), client, "http://127.0.0.1:1/x.png", t.TempDir(), 1<<20); err == nil {
		t.Fatal("a loopback address was fetched")
	}
}

func TestFileNameFitsTheSniffedType(t *testing.T) {
	for _, c := range []struct{ url, mime, want string }{
		{"https://cdn.example.test/img/1.png", "image/png", "1.png"},
		{"https://cdn.example.test/img/photo", "image/jpeg", "photo.jpg"},
		{"https://cdn.example.test/img/pic.jpg?w=300", "image/png", "pic.png"},
		{"https://cdn.example.test/", "image/gif", "image.gif"},
	} {
		if got := fileName(c.url, c.mime); got != c.want {
			t.Errorf("fileName(%q, %q) = %q, want %q", c.url, c.mime, got, c.want)
		}
	}
}
