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
