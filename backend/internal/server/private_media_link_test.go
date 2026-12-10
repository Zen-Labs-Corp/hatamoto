package server

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/middleware"
	"hatamoto.dev/core/internal/pmlink"
	"hatamoto.dev/core/internal/s3/s3test"
)

// pmRepo is an in-memory media repository with private folders.
type pmRepo struct {
	media.Repository
	items   map[uuid.UUID]*media.Media
	private map[string]bool
}

func pmKey(folder string) string { return strings.ToLower(strings.TrimPrefix(folder, "/")) }

func (r *pmRepo) Create(_ context.Context, m *media.Media) error {
	c := *m
	r.items[m.ID] = &c
	return nil
}

func (r *pmRepo) GetByID(_ context.Context, id uuid.UUID) (*media.Media, error) {
	m, ok := r.items[id]
	if !ok {
		return nil, media.ErrMediaNotFound
	}
	c := *m
	return &c, nil
}

func (r *pmRepo) Update(_ context.Context, m *media.Media) error {
	c := *m
	r.items[m.ID] = &c
	return nil
}

func (r *pmRepo) List(_ context.Context, f *media.ListMediaFilter, limit, offset int) (*media.PagedResult, error) {
	res := &media.PagedResult{}
	for _, m := range r.items {
		if m.Private && (f == nil || !f.IncludePrivate) {
			continue
		}
		res.Items = append(res.Items, m)
	}
	res.Total = len(res.Items)
	return res, nil
}

func (r *pmRepo) Folders(context.Context) ([]media.FolderCount, error) { return nil, nil }

func (r *pmRepo) FolderPrivate(_ context.Context, folder string) (bool, error) {
	return r.private[pmKey(folder)], nil
}

func (r *pmRepo) SetFolderPrivate(_ context.Context, folder string, on bool, _ *uuid.UUID) error {
	r.private[pmKey(folder)] = on
	return nil
}

func (r *pmRepo) FolderIDs(context.Context, string, bool) ([]uuid.UUID, error) { return nil, nil }
func (r *pmRepo) SetLocation(context.Context, *media.Media) error              { return nil }
func (r *pmRepo) ReferencedPrivateKeys(context.Context) (map[string]struct{}, error) {
	return map[string]struct{}{}, nil
}

func testPNG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 40, 30))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// pmWorld is a server over local storage with one private folder, "Secret".
type pmWorld struct {
	s        *Server
	repo     *pmRepo
	uploads  string
	privRoot string
	h        http.Handler
}

func newPMWorld(t *testing.T, cfg func(*media.Config)) *pmWorld {
	t.Helper()
	base := t.TempDir()
	w := &pmWorld{repo: &pmRepo{items: map[uuid.UUID]*media.Media{}, private: map[string]bool{"secret": true}},
		uploads: filepath.Join(base, "uploads"), privRoot: filepath.Join(base, "private", "media")}
	c := media.Config{UploadDir: w.uploads, BaseURL: "/media", MaxSizeMB: 10, PrivateDir: w.privRoot}
	if cfg != nil {
		cfg(&c)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	w.s = &Server{logger: logger, mediaService: media.NewService(w.repo, c, logger), pmSigner: pmlink.New("a-test-secret-of-some-length")}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /media/{rest...}", w.s.handleServeMedia)
	mux.HandleFunc("GET "+pmlink.Prefix+"{token}", w.s.handlePrivateMediaLink)
	w.h = mux
	return w
}

func (w *pmWorld) upload(t *testing.T, folder, name string) *media.Media {
	t.Helper()
	b := testPNG(t)
	m, err := w.s.mediaService.UploadInFolder(context.Background(), nil, bytes.NewReader(b), name, folder, int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func (w *pmWorld) token(t *testing.T, c pmlink.Claims) string {
	t.Helper()
	if c.Kind == 0 {
		c.Kind = pmlink.KindFile
	}
	if c.Size == "" {
		c.Size = "original"
	}
	if c.Exp.IsZero() {
		c.Exp = time.Now().Add(time.Hour).Truncate(time.Second)
	}
	tok, err := w.s.pmSigner.Sign(c)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func (w *pmWorld) get(method, path string, hdr map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	w.h.ServeHTTP(rec, req)
	return rec
}

// A1: a file uploaded into a private folder is not public.
func TestPrivateUploadIsNotServedFromMedia(t *testing.T) {
	w := newPMWorld(t, nil)
	m := w.upload(t, "Secret", "a.png")
	if !m.Private || m.PublicURL != nil {
		t.Fatalf("private = %v public_url = %v", m.Private, m.PublicURL)
	}
	if rec := w.get("GET", "/media/"+m.StoragePath, nil); rec.Code != 404 {
		t.Errorf("GET /media/%s = %d, want 404", m.StoragePath, rec.Code)
	}
	if _, err := os.Stat(filepath.Join(w.privRoot, filepath.FromSlash(m.StoragePath))); err != nil {
		t.Errorf("bytes are not in the private root: %v", err)
	}
	if _, err := os.Stat(filepath.Join(w.uploads, filepath.FromSlash(m.StoragePath))); err == nil {
		t.Error("bytes were written to the public upload dir")
	}
}

// A2: signed links answer 200 and 206 with the private headers; expired,
// tampered and public-row links answer 404.
func TestPrivateMediaLink(t *testing.T) {
	w := newPMWorld(t, nil)
	m := w.upload(t, "Secret", "a.png")
	pub := w.upload(t, "", "b.png")
	want := testPNG(t)

	tok := w.token(t, pmlink.Claims{ID: m.ID, Filename: "my photo.png"})
	rec := w.get("GET", "/-/pm/"+tok, nil)
	if rec.Code != 200 || !bytes.Equal(rec.Body.Bytes(), want) {
		t.Fatalf("GET = %d, %d bytes", rec.Code, rec.Body.Len())
	}
	h := rec.Header()
	for k, v := range map[string]string{
		"Cache-Control": "private, no-store", "X-Robots-Tag": "noindex", "Referrer-Policy": "no-referrer",
		"X-Content-Type-Options": "nosniff", "Content-Type": "image/png", "Content-Disposition": "inline; filename*=UTF-8''my%20photo.png",
	} {
		if h.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, h.Get(k), v)
		}
	}
	if h.Get("ETag") == "" {
		t.Error("no ETag")
	}
	if r := w.get("GET", "/-/pm/"+tok, map[string]string{"Range": "bytes=1-3"}); r.Code != 206 ||
		r.Header().Get("Cache-Control") != "private, no-store" || r.Body.String() != string(want[1:4]) {
		t.Errorf("range = %d %q %v", r.Code, r.Body.String(), r.Header())
	}
	if r := w.get("GET", "/-/pm/"+tok, map[string]string{"If-None-Match": h.Get("ETag")}); r.Code != 304 ||
		r.Header().Get("Cache-Control") != "private, no-store" {
		t.Errorf("304 = %d %v", r.Code, r.Header())
	}
	if r := w.get("HEAD", "/-/pm/"+tok, nil); r.Code != 200 || r.Header().Get("Cache-Control") != "private, no-store" {
		t.Errorf("HEAD = %d %v", r.Code, r.Header())
	}
	dl := w.get("GET", "/-/pm/"+w.token(t, pmlink.Claims{ID: m.ID, Download: true}), nil)
	if dl.Header().Get("Content-Disposition") != "attachment" {
		t.Errorf("download disposition = %q", dl.Header().Get("Content-Disposition"))
	}

	expired := w.token(t, pmlink.Claims{ID: m.ID, Exp: time.Now().Add(-time.Minute).Truncate(time.Second)})
	cases := map[string]string{
		"expired":  expired,
		"tampered": tok[:len(tok)-2] + "xx",
		"public":   w.token(t, pmlink.Claims{ID: pub.ID}),
		"unknown":  w.token(t, pmlink.Claims{ID: uuid.New()}),
		"garbage":  "nope",
	}
	for name, bad := range cases {
		r := w.get("GET", "/-/pm/"+bad, nil)
		if r.Code != 404 || r.Header().Get("Cache-Control") != "private, no-store" {
			t.Errorf("%s: %d %v", name, r.Code, r.Header())
		}
	}
	// A thumbnail of an image with no copies falls back to the original.
	if r := w.get("GET", "/-/pm/"+w.token(t, pmlink.Claims{ID: m.ID, Size: "thumbnail"}), nil); r.Code != 200 {
		t.Errorf("thumbnail = %d", r.Code)
	}
}

// A5: on object storage a private object lives under the sibling prefix and
// is not served by /media.
func TestPrivateMediaObjectStorage(t *testing.T) {
	fake := s3test.NewServer(t)
	mk := func(prefix string) media.BlobStore {
		st, err := media.NewS3Store(media.S3Target{Endpoint: fake.URL, Region: s3test.Region, Bucket: s3test.Bucket,
			Prefix: prefix, AccessKey: s3test.AccessKey, SecretKey: s3test.SecretKey}, "/media", nil)
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	w := newPMWorld(t, func(c *media.Config) {
		c.PrivateDir = ""
		c.Store = mk("site/media/")
		c.PrivateStore = mk("site/media-private/")
	})
	m := w.upload(t, "Secret", "a.png")
	if !m.Private {
		t.Fatal("not private")
	}
	objs := fake.Objects()
	if _, ok := objs["site/media-private/"+m.StoragePath]; !ok {
		t.Errorf("object is not under the private prefix: %v", objs)
	}
	for k := range objs {
		if !strings.HasPrefix(k, "site/media-private/") {
			t.Errorf("object %q outside the private prefix", k)
		}
	}
	if rec := w.get("GET", "/media/"+m.StoragePath, nil); rec.Code != 404 {
		t.Errorf("GET /media/%s = %d, want 404", m.StoragePath, rec.Code)
	}
	rec := w.get("GET", "/-/pm/"+w.token(t, pmlink.Claims{ID: m.ID}), nil)
	if rec.Code != 200 || !bytes.Equal(rec.Body.Bytes(), testPNG(t)) || rec.Header().Get("Cache-Control") != "private, no-store" {
		t.Errorf("link = %d %v", rec.Code, rec.Header())
	}
}

// Without a signer or media service every link is a plain 404.
func TestPrivateMediaLinkWithoutSecret(t *testing.T) {
	s := &Server{}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/-/pm/x.y", nil)
	req.SetPathValue("token", "x.y")
	s.handlePrivateMediaLink(rec, req)
	if rec.Code != 404 {
		t.Errorf("code = %d", rec.Code)
	}
}

// The rate limiter's 429 comes from outside the handler and still carries the
// private headers.
func TestPrivateMediaRateLimitedAnswerIsPrivate(t *testing.T) {
	h := withPrivateMediaHeaders(middleware.NewRateLimiter(0.001, 1).Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})))
	var rec *httptest.ResponseRecorder
	for i := 0; i < 2; i++ {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/-/pm/x", nil))
	}
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("second request = %d, want 429", rec.Code)
	}
	for k, v := range map[string]string{
		"Cache-Control": "private, no-store", "X-Robots-Tag": "noindex", "Referrer-Policy": "no-referrer", "X-Content-Type-Options": "nosniff",
	} {
		if rec.Header().Get(k) != v {
			t.Errorf("%s = %q, want %q", k, rec.Header().Get(k), v)
		}
	}
}
