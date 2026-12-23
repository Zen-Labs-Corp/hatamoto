package platformimport

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/safefetch"
	"hatamoto.dev/core/internal/wpimport"
)

func TestDownloadOverLimitIsTooLarge(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(64<<20))
	}))
	defer srv.Close()
	client := safefetch.NewClient(safefetch.ClientOptions{AllowPrivate: true})
	_, _, _, err := download(context.Background(), client, srv.URL+"/brochure.pdf", t.TempDir(), 50<<20)
	var te *wpimport.TooLargeError
	if !errors.As(err, &te) || te.SizeBytes != 64<<20 || te.LimitMB != 50 || te.Name != "brochure.pdf" {
		t.Fatalf("err = %v", err)
	}
	if !errors.Is(err, media.ErrFileTooLarge) || strings.Contains(err.Error(), "byte") {
		t.Errorf("message %q", err)
	}
}

func TestDownloadStreamedOverLimitIsTooLarge(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.(http.Flusher).Flush()
		_, _ = w.Write(make([]byte, 3<<20))
	}))
	defer srv.Close()
	client := safefetch.NewClient(safefetch.ClientOptions{AllowPrivate: true})
	_, _, _, err := download(context.Background(), client, srv.URL+"/a.mp3", t.TempDir(), 2<<20)
	var te *wpimport.TooLargeError
	if !errors.As(err, &te) || te.SizeBytes != 0 || te.LimitMB != 2 {
		t.Fatalf("err = %v", err)
	}
}
