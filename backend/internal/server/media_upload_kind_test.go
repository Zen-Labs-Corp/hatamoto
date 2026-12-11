package server

import (
	"context"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/middleware"
)

// recordRepo keeps nothing: uploads only need Create to succeed.
type recordRepo struct{ media.Repository }

func (recordRepo) Create(context.Context, *media.Media) error { return nil }

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) { clear(p); return len(p), nil }

// multipartUpload streams a multipart body with one file part (head, then
// zeros up to size bytes) through a pipe, so no test holds the file in memory.
func multipartUpload(t *testing.T, name string, head []byte, size int64) (io.Reader, string) {
	t.Helper()
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		fw, err := mw.CreateFormFile("file", name)
		if err == nil {
			_, err = io.Copy(fw, io.MultiReader(strings.NewReader(string(head)), io.LimitReader(zeroReader{}, size-int64(len(head)))))
		}
		if err == nil {
			err = mw.Close()
		}
		pw.CloseWithError(err)
	}()
	return pr, mw.FormDataContentType()
}

func restUpload(t *testing.T, s *Server, name string, head []byte, size int64) *httptest.ResponseRecorder {
	t.Helper()
	body, ctype := multipartUpload(t, name, head, size)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/media/upload", body)
	req.Header.Set("Content-Type", ctype)
	req = req.WithContext(middleware.ContextWithClaims(req.Context(), &auth.Claims{UserID: uuid.New()}))
	w := httptest.NewRecorder()
	s.handleMediaUpload(w, req)
	return w
}

func restKindServer(t *testing.T) *Server {
	t.Helper()
	svc := media.NewService(recordRepo{}, media.Config{UploadDir: t.TempDir(), MaxSizeMB: 10, MaxAVSizeMB: 300}, slog.Default())
	return &Server{mediaService: svc, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

var (
	testID3Head  = append([]byte("ID3\x03\x00\x00\x00\x00\x00\x00"), make([]byte, 32)...)
	testJPEGHead = []byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01\x01\x00\x00\x01\x00\x01\x00\x00")
)

func TestRESTUploadAVByKind(t *testing.T) {
	s := restKindServer(t)
	const size = 50 << 20
	if w := restUpload(t, s, "song.mp3", testID3Head, size); w.Code != http.StatusCreated {
		t.Fatalf("50 MiB mp3: status %d (%s), want 201", w.Code, w.Body.String())
	}
	w := restUpload(t, s, "photo.jpg", testJPEGHead, size)
	if w.Code != http.StatusRequestEntityTooLarge || !strings.Contains(w.Body.String(), "limit 10 MB") {
		t.Fatalf("50 MiB jpeg: status %d (%s), want 413 naming limit 10 MB", w.Code, w.Body.String())
	}
}

// The multipart memory is fixed (32 MiB; Go's parser grows its buffer by
// doubling, so about four times that is allocated over a call): a larger file
// is spooled to disk, and a file 2.4 times as big allocates no more. No
// t.Parallel: the heap counters are process wide.
func TestRESTUploadStreamsLargeAV(t *testing.T) {
	s := restKindServer(t)
	alloc := func(size int64) uint64 {
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		w := restUpload(t, s, "long.mp3", testID3Head, size)
		runtime.ReadMemStats(&after)
		if w.Code != http.StatusCreated {
			t.Fatalf("%d bytes: status %d (%s), want 201", size, w.Code, w.Body.String())
		}
		return after.TotalAlloc - before.TotalAlloc
	}
	const small, large = 40 << 20, 96 << 20
	a, b := alloc(small), alloc(large)
	// ParseMultipartForm keeps up to its 8 MiB argument (+10 MiB for fields) in memory and
	// grows the buffer by doubling: about 34 MiB allocated, whatever the file size.
	if b > a+8<<20 || b > 40<<20 {
		t.Errorf("allocated %d bytes for %d and %d bytes for %d: the memory grows with the file", a, small, b, large)
	}
}
