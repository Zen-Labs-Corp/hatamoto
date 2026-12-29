//go:build integration

package server

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/middleware"
	"hatamoto.dev/core/internal/pmlink"
)

// A1 against Postgres: an upload into a private folder gets no public URL,
// lands in the private root, is not served by /media and is served by its link.
//
// DATABASE_URL=... go test -tags integration ./internal/server -run PrivateMediaPostgres
func TestPrivateMediaPostgres(t *testing.T) {
	dsn := os.Getenv("HATAMOTO_TEST_DB_URL")
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}
	if dsn == "" {
		t.Skip("DATABASE_URL not set: skipping (needs Postgres)")
	}
	ctx := context.Background()
	db, err := database.New(ctx, config.DatabaseConfig{URL: scratchMigratedDB(t, dsn), MaxConnections: 4, MinConnections: 1,
		MaxConnLifetime: time.Hour, MaxConnIdleTime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	base := t.TempDir()
	privRoot := filepath.Join(base, "private", "media")
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	repo := media.NewPostgresRepository(db)
	svc := media.NewService(repo, media.Config{UploadDir: filepath.Join(base, "uploads"), BaseURL: "/media", MaxSizeMB: 10, PrivateDir: privRoot}, logger)
	if err := repo.SetFolderPrivate(ctx, "Secret", true, nil); err != nil {
		t.Fatal(err)
	}
	s := &Server{logger: logger, mediaService: svc, pmSigner: pmlink.New("a-test-secret-of-some-length")}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /media/{rest...}", s.handleServeMedia)
	mux.HandleFunc("GET "+pmlink.Prefix+"{token}", s.handlePrivateMediaLink)

	b := testPNG(t)
	m, err := svc.UploadInFolder(ctx, nil, bytes.NewReader(b), "a.png", "Secret", int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	if !m.Private || m.PublicURL != nil {
		t.Fatalf("private = %v public_url = %v", m.Private, m.PublicURL)
	}
	if _, err := os.Stat(filepath.Join(privRoot, filepath.FromSlash(m.StoragePath))); err != nil {
		t.Errorf("bytes are not in the private root: %v", err)
	}
	if rec := serveOn(mux, "/media/"+m.StoragePath); rec != 404 {
		t.Errorf("GET /media/%s = %d, want 404", m.StoragePath, rec)
	}
	tok, err := s.pmSigner.Sign(pmlink.Claims{Kind: pmlink.KindFile, ID: m.ID, Size: "original", Exp: time.Now().Add(time.Hour).Truncate(time.Second)})
	if err != nil {
		t.Fatal(err)
	}
	if rec := serveOn(mux, "/-/pm/"+tok); rec != 200 {
		t.Errorf("link = %d, want 200", rec)
	}
}

// A plugin attaches an audio file with private:true (changeset.media.attach):
// the row is private from birth, /media refuses it and only the signed link
// serves it, with Range, the private headers and a token-free request log.
//
// DATABASE_URL=... go test -tags integration ./internal/server -run PrivateAttachAudio
func TestPrivateAttachAudioPostgres(t *testing.T) {
	dsn := os.Getenv("HATAMOTO_TEST_DB_URL")
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}
	if dsn == "" {
		t.Skip("DATABASE_URL not set: skipping (needs Postgres)")
	}
	ctx := context.Background()
	db, err := database.New(ctx, config.DatabaseConfig{URL: scratchMigratedDB(t, dsn), MaxConnections: 4, MinConnections: 1,
		MaxConnLifetime: time.Hour, MaxConnIdleTime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	base := t.TempDir()
	privRoot := filepath.Join(base, "private", "media")
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	svc := media.NewService(media.NewPostgresRepository(db), media.Config{UploadDir: filepath.Join(base, "uploads"), BaseURL: "/media", MaxSizeMB: 10, PrivateDir: privRoot}, logger)
	s := &Server{logger: logger, mediaService: svc, pmSigner: pmlink.New("a-test-secret-of-some-length")}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /media/{rest...}", s.handleServeMedia)
	mux.HandleFunc("GET "+pmlink.Prefix+"{token}", s.handlePrivateMediaLink)
	h := middleware.RequestLogger(logger, s.redactLogPath)(mux)

	audio := append([]byte("ID3\x03\x00\x00\x00\x00\x00\x00"), bytes.Repeat([]byte("0123456789"), 1000)...)
	key, err := svc.StageBlob(ctx, uuid.New(), bytes.NewReader(audio), "episode.mp3")
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	m, err := svc.AttachStagedTx(ctx, tx, media.MediaOp{StagedKey: key, Filename: "episode.mp3", Origin: "plugin:podcast", Private: true})
	if err != nil {
		_ = tx.Rollback(ctx)
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var private bool
	var publicURL *string
	if err := db.Pool().QueryRow(ctx, `SELECT private, public_url FROM hatamoto_media WHERE id = $1`, m.ID).Scan(&private, &publicURL); err != nil {
		t.Fatal(err)
	}
	if !private || publicURL != nil {
		t.Fatalf("row: private = %v public_url = %v", private, publicURL)
	}
	if _, err := os.Stat(filepath.Join(privRoot, filepath.FromSlash(m.StoragePath))); err != nil {
		t.Errorf("bytes are not in the private root: %v", err)
	}

	get := func(path string, hdr ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		for i := 0; i+1 < len(hdr); i += 2 {
			req.Header.Set(hdr[i], hdr[i+1])
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	if rec := get("/media/" + m.StoragePath); rec.Code != 404 {
		t.Errorf("anonymous GET /media/%s = %d, want 404", m.StoragePath, rec.Code)
	}
	sign := func(exp time.Time) string {
		tok, err := s.pmSigner.Sign(pmlink.Claims{Kind: pmlink.KindFile, ID: m.ID, Size: "original", Exp: exp.Truncate(time.Second)})
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	tok := sign(time.Now().Add(time.Hour))
	link := "/-/pm/" + tok

	rec := get(link)
	if rec.Code != 200 || !bytes.Equal(rec.Body.Bytes(), audio) {
		t.Fatalf("link = %d, %d bytes", rec.Code, rec.Body.Len())
	}
	for k, v := range map[string]string{
		"Content-Type": "audio/mpeg", "Accept-Ranges": "bytes", "Content-Disposition": "inline",
		"Cache-Control": "private, no-store", "X-Robots-Tag": "noindex",
	} {
		if got := rec.Header().Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	n := len(audio)
	rec = get(link, "Range", "bytes=10-19")
	if rec.Code != 206 || rec.Header().Get("Content-Range") != "bytes 10-19/"+strconv.Itoa(n) || !bytes.Equal(rec.Body.Bytes(), audio[10:20]) ||
		rec.Header().Get("Accept-Ranges") != "bytes" || rec.Header().Get("Cache-Control") != "private, no-store" {
		t.Errorf("range = %d %v", rec.Code, rec.Header())
	}
	rec = get(link, "Range", "bytes=-5")
	if rec.Code != 206 || rec.Header().Get("Content-Range") != "bytes "+strconv.Itoa(n-5)+"-"+strconv.Itoa(n-1)+"/"+strconv.Itoa(n) || !bytes.Equal(rec.Body.Bytes(), audio[n-5:]) {
		t.Errorf("suffix range = %d %v", rec.Code, rec.Header())
	}
	if rec = get(link, "Range", "bytes=999999-"); rec.Code != 416 {
		t.Errorf("bad range = %d, want 416", rec.Code)
	}
	expired, forged := sign(time.Now().Add(-time.Minute)), tok[:len(tok)-2]+"xx"
	for name, bad := range map[string]string{"expired": expired, "forged": forged} {
		rec := get("/-/pm/" + bad)
		if rec.Code != 404 || rec.Header().Get("Cache-Control") != "private, no-store" {
			t.Errorf("%s = %d %v", name, rec.Code, rec.Header())
		}
	}
	for _, secret := range []string{tok, expired, forged} {
		if strings.Contains(logs.String(), secret) {
			t.Errorf("the request log holds a token: %s", logs.String())
			break
		}
	}
	if !strings.Contains(logs.String(), "/-/pm/<token>") {
		t.Errorf("no redacted request line in the log: %s", logs.String())
	}
}

func serveOn(h http.Handler, path string) int {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec.Code
}
