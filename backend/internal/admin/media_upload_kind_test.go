package admin

import (
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/media"
)

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) { clear(p); return len(p), nil }

// uploadStreamJSON posts one file part (head, then zeros up to size bytes)
// through a pipe, so the test never holds the file in memory.
func (c *contentRig) uploadStreamJSON(t *testing.T, name string, head []byte, size int64) (int, uploadAnswer) {
	t.Helper()
	pr, pw := io.Pipe()
	w := multipart.NewWriter(pw)
	go func() {
		fw, err := w.CreateFormFile("file", name)
		if err == nil {
			_, err = io.Copy(fw, io.MultiReader(strings.NewReader(string(head)), io.LimitReader(zeroReader{}, size-int64(len(head)))))
		}
		if err == nil {
			err = w.Close()
		}
		pw.CloseWithError(err)
	}()
	req := httptest.NewRequest("POST", "/admin/media/upload?json=1", pr)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.AddCookie(&http.Cookie{Name: "hatamoto_session", Value: "owner-token"})
	c.addFetchMeta(req, "owner-token", nil)
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	var ans uploadAnswer
	if err := jsonx.Unmarshal(rec.Body.Bytes(), &ans, jsonx.StoredLoose); err != nil {
		t.Fatalf("answer is not JSON (%d): %v\n%s", rec.Code, err, rec.Body.String())
	}
	return rec.Code, ans
}

func TestAdminUploadAVByKind(t *testing.T) {
	t.Parallel()
	c := newContentRig(t)
	const size = 50 << 20
	id3 := append([]byte("ID3\x03\x00\x00\x00\x00\x00\x00"), make([]byte, 32)...)
	if code, ans := c.uploadStreamJSON(t, "song.mp3", id3, size); code != 200 || len(ans.Results) != 1 || !ans.Results[0].OK {
		t.Fatalf("50 MiB mp3: %d %+v", code, ans)
	}
	jpeg := []byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01\x01\x00\x00\x01\x00\x01\x00\x00")
	code, ans := c.uploadStreamJSON(t, "photo.jpg", jpeg, size)
	if code != 422 || len(ans.Results) != 1 || ans.Results[0].OK || !strings.Contains(ans.Results[0].Error, "the limit is 10 MB") {
		t.Fatalf("50 MiB jpg: %d %+v", code, ans)
	}
}

func TestAdminUploadErrorTextUsesKindLimit(t *testing.T) {
	t.Parallel()
	got := uploadErrorText(adminEnglish(), "a.mp3", &media.FileTooLargeError{LimitMB: 300}, 10)
	if !strings.Contains(got, "the limit is 300 MB") {
		t.Errorf("text = %q", got)
	}
	if got := uploadErrorText(adminEnglish(), "a.jpg", media.ErrFileTooLarge, 10); !strings.Contains(got, "the limit is 10 MB") {
		t.Errorf("fallback text = %q", got)
	}
}
