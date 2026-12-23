package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/media"
)

func serveMediaNamed(t *testing.T, dir, rel string, names mediaNameFunc) *httptest.ResponseRecorder {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := media.NewService(nil, media.Config{UploadDir: dir, MaxSizeMB: 1}, log)
	s := &Server{mediaService: svc, mediaNames: names, logger: log}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /media/{rest...}", s.handleServeMedia)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/media/"+rel, nil))
	return w
}

func TestServeMedia_DocumentKeepsOriginalName(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.pdf"), []byte("%PDF-1.4\n%abcdefghijklmnop"), 0o644)
	var got string
	w := serveMediaNamed(t, dir, "a.pdf", func(_ context.Context, rel string) (string, error) {
		got = rel
		return "Product-Brochure-2025.pdf", nil
	})
	want := "inline; filename*=UTF-8''Product-Brochure-2025.pdf"
	if w.Code != 200 || w.Header().Get("Content-Disposition") != want || got != "a.pdf" {
		t.Errorf("code %d, disposition %q (want %q), looked up %q", w.Code, w.Header().Get("Content-Disposition"), want, got)
	}
}

func TestServeMedia_HEICKeepsOriginalName(t *testing.T) {
	dir := t.TempDir()
	head := "\x00\x00\x00\x18ftypheic\x00\x00\x00\x00mif1heic"
	for _, rel := range []string{"a.heic", "b.heif"} {
		os.WriteFile(filepath.Join(dir, rel), []byte(head), 0o644)
		w := serveMediaNamed(t, dir, rel, func(context.Context, string) (string, error) { return "IMG_0412" + rel[1:], nil })
		want := "inline; filename*=UTF-8''IMG_0412" + rel[1:]
		if w.Code != 200 || w.Header().Get("Content-Disposition") != want {
			t.Errorf("%s: code %d, disposition %q (want %q)", rel, w.Code, w.Header().Get("Content-Disposition"), want)
		}
	}
}

func TestServeMedia_ImageNeverLooksUpName(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "p.png"), []byte("\x89PNG\r\n\x1a\n"), 0o644)
	called := false
	w := serveMediaNamed(t, dir, "p.png", func(context.Context, string) (string, error) {
		called = true
		return "photo.png", nil
	})
	if called || w.Header().Get("Content-Disposition") != "" {
		t.Errorf("image: lookup called=%v, disposition %q", called, w.Header().Get("Content-Disposition"))
	}
}

func TestServeMedia_NameLookupFailsOpen(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.pdf"), []byte("%PDF-1.4\n%abcdefghijklmnop"), 0o644)
	w := serveMediaNamed(t, dir, "a.pdf", func(context.Context, string) (string, error) {
		return "", errors.New("db down")
	})
	if w.Code != 200 || w.Header().Get("Content-Disposition") != "" {
		t.Errorf("code %d, disposition %q", w.Code, w.Header().Get("Content-Disposition"))
	}
}

func TestServeMedia_NoLookupFor404Or304(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.pdf"), []byte("%PDF-1.4\n%abcdefghijklmnop"), 0o644)
	calls := 0
	names := func(context.Context, string) (string, error) { calls++; return "A.pdf", nil }
	if w := serveMediaNamed(t, dir, "missing.pdf", names); w.Code != 404 || calls != 0 {
		t.Errorf("404: code %d, %d lookups", w.Code, calls)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := media.NewService(nil, media.Config{UploadDir: dir, MaxSizeMB: 1}, log)
	s := &Server{mediaService: svc, mediaNames: names, logger: log}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /media/{rest...}", s.handleServeMedia)
	first := httptest.NewRecorder()
	mux.ServeHTTP(first, httptest.NewRequest(http.MethodGet, "/media/a.pdf", nil))
	if calls != 1 {
		t.Fatalf("200: %d lookups, want 1", calls)
	}
	req := httptest.NewRequest(http.MethodGet, "/media/a.pdf", nil)
	req.Header.Set("If-None-Match", first.Header().Get("ETag"))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != 304 || calls != 1 {
		t.Errorf("304: code %d, %d lookups, want 1 in total", w.Code, calls)
	}
}

func TestCachedMediaName(t *testing.T) {
	now := time.Unix(1000, 0)
	calls := 0
	lookup := cachedMediaName(func(_ context.Context, rel string) (string, error) {
		calls++
		if rel == "err.pdf" {
			return "", errors.New("db down")
		}
		if rel == "known.pdf" {
			return "Known.pdf", nil
		}
		return "", nil
	}, func() time.Time { return now })
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		if got, _ := lookup(ctx, "known.pdf"); got != "Known.pdf" {
			t.Fatalf("known = %q", got)
		}
		lookup(ctx, "unknown.pdf") // a miss is cached too
		lookup(ctx, "err.pdf")     // an error is not
	}
	if calls != 2+3 {
		t.Errorf("%d lookups, want 5", calls)
	}
	now = now.Add(mediaNameTTL + time.Second)
	lookup(ctx, "known.pdf")
	if calls != 6 {
		t.Errorf("after TTL: %d lookups, want 6", calls)
	}
}

func TestReadableName_LongNameKeepsExtension(t *testing.T) {
	got := readableName("Report v2.1 – "+strings.Repeat("x", 200)+".pdf", ".pdf")
	if !strings.HasSuffix(got, "xx.pdf") || len([]rune(got)) != 124 {
		t.Errorf("got %q (%d runes)", got, len([]rune(got)))
	}
}

func TestReadableName(t *testing.T) {
	for _, c := range []struct{ in, ext, want string }{
		{"Product-Brochure-2025.pdf", ".pdf", "Product-Brochure-2025.pdf"},
		{"Brochure", ".pdf", "Brochure.pdf"},
		{"Brochure.PDF", ".pdf", "Brochure.PDF"},
		{"Brochure.doc", ".pdf", "Brochure.pdf"},
		{"a/b.pdf", ".pdf", "b.pdf"},
		{`C:\docs\b.pdf`, ".pdf", "b.pdf"},
		{`x"y.pdf`, ".pdf", "xy.pdf"},
		{".pdf", ".pdf", ""},
		{"", ".pdf", ""},
		{"Prospekt-Übersicht.pdf", ".pdf", "Prospekt-Übersicht.pdf"},
	} {
		if got := readableName(c.in, c.ext); got != c.want {
			t.Errorf("readableName(%q, %q) = %q, want %q", c.in, c.ext, got, c.want)
		}
	}
}

func TestReadableName_CapsLength(t *testing.T) {
	if n := len([]rune(readableName(strings.Repeat("a", 300)+".pdf", ".pdf"))); n > 124 {
		t.Errorf("%d runes", n)
	}
}

func TestReadableName_EncodesNonASCII(t *testing.T) {
	p := servePolicy{Filename: readableName("Prospekt-Übersicht.pdf", ".pdf")}
	w := httptest.NewRecorder()
	p.apply(w, true)
	if got, want := w.Header().Get("Content-Disposition"), "inline; filename*=UTF-8''Prospekt-%C3%9Cbersicht.pdf"; got != want {
		t.Errorf("disposition %q, want %q", got, want)
	}
}
