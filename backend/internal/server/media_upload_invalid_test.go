package server

import (
	"bytes"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/middleware"
)

// A file whose structure the location strip cannot walk is the caller's
// error (400), not a server failure.
func TestMediaUploadInvalidImageIs400(t *testing.T) {
	svc := media.NewService(nil, media.Config{UploadDir: t.TempDir(), MaxSizeMB: 1}, slog.Default())
	s := &Server{mediaService: svc, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "a.jpg")
	fw.Write([]byte("\xff\xd8\xff\xe1\x00\x00 not a real segment"))
	mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/media/upload", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req = req.WithContext(middleware.ContextWithClaims(req.Context(), &auth.Claims{UserID: uuid.New()}))
	w := httptest.NewRecorder()
	s.handleMediaUpload(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d (%s), want 400", w.Code, w.Body.String())
	}
}
