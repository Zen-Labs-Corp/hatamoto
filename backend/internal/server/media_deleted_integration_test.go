//go:build integration

package server

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/media"
)

// deletedDBRig serves a temp upload dir over a real database with the deleted
// media index and an as-of gate for one superadmin session.
type deletedDBRig struct {
	h   http.Handler
	g   *asOfGate
	db  *database.DB
	s   *Server
	dir string
	uid uuid.UUID
}

func newDeletedDBRig(t *testing.T) *deletedDBRig {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set, skipping integration test")
	}
	db, err := database.New(context.Background(), config.DatabaseConfig{
		URL: dsn, MaxConnections: 4, MinConnections: 1,
		MaxConnLifetime: 30 * time.Minute, MaxConnIdleTime: 5 * time.Minute,
	})
	must(t, err, "setup")
	t.Cleanup(db.Close)

	r := &deletedDBRig{db: db, dir: t.TempDir(), uid: uuid.New()}
	r.g = newTestAsOfGate(map[string]*auth.Claims{"sess": {UserID: r.uid, IsSuperadmin: true}})
	r.g.now = func() time.Time { return time.Now().Add(time.Minute) } // tolerate DB/Go clock skew
	r.s = &Server{
		mediaService: media.NewService(nil, media.Config{UploadDir: r.dir, MaxSizeMB: 1}, slog.Default()),
		mediaDeleted: newDeletedMediaIndex(history.NewStore(db).DeletedMedia),
		asOf:         r.g,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /media/{rest...}", r.s.handleServeMedia)
	r.h = mux
	return r
}

// item writes a file and inserts a media row for it; the cleanup removes the
// row and its history.
func (r *deletedDBRig) item(t *testing.T, path string) uuid.UUID {
	t.Helper()
	full := filepath.Join(r.dir, filepath.FromSlash(path))
	must(t, os.MkdirAll(filepath.Dir(full), 0o755), "setup")
	must(t, os.WriteFile(full, []byte(gatedPNG), 0o644), "setup")
	id := uuid.New()
	_, err := r.db.Pool().Exec(context.Background(), `INSERT INTO hatamoto_media (id, filename, original_filename, mime_type, file_size, storage_path)
		VALUES ($1, 'f.png', 'f.png', 'image/png', 18, $2)`, id, path)
	must(t, err, "insert media")
	t.Cleanup(func() {
		_, _ = r.db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_media WHERE id = $1`, id)
		_, _ = r.db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_history WHERE kind = 'media_meta' AND object_id = $1`, id.String())
	})
	return id
}

func (r *deletedDBRig) remove(t *testing.T, id uuid.UUID) {
	t.Helper()
	_, err := r.db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_media WHERE id = $1`, id) // the file stays
	must(t, err, "delete media")
	r.s.mediaDeleted.invalidate()
}

func TestDeletedMedia_ServedOnlyAsOf(t *testing.T) {
	r := newDeletedDBRig(t)
	path := "dm/" + uuid.NewString() + ".png"
	id := r.item(t, path)

	var from, to time.Time
	must(t, r.db.Pool().QueryRow(context.Background(),
		`SELECT valid_from FROM hatamoto_history WHERE kind = 'media_meta' AND object_id = $1`, id.String()).Scan(&from), "read valid_from")
	if w := deletedGet(r.h, path); w.Code != http.StatusOK {
		t.Fatalf("live item = %d", w.Code)
	}
	r.remove(t, id)
	must(t, r.db.Pool().QueryRow(context.Background(),
		`SELECT valid_to FROM hatamoto_history WHERE kind = 'media_meta' AND object_id = $1`, id.String()).Scan(&to), "read valid_to")

	asOf := func(at time.Time) *http.Cookie {
		return &http.Cookie{Name: asOfCookie, Value: r.g.sign(at, r.uid, r.g.now().Add(time.Hour))}
	}
	sess := &http.Cookie{Name: auth.SessionCookieName, Value: "sess"}

	w := deletedGet(r.h, path)
	if w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "0123456789") {
		t.Fatalf("anonymous = %d %q", w.Code, w.Body.String())
	}
	w = deletedGet(r.h, path, asOf(from.Add(to.Sub(from)/2)), sess)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "0123456789") {
		t.Fatalf("authorised as-of = %d %q", w.Code, w.Body.String())
	}
	wantPrivate(t, w)
	if w := deletedGet(r.h, path, asOf(to), sess); w.Code != http.StatusNotFound {
		t.Errorf("T at the delete = %d", w.Code)
	}
	if w := deletedGet(r.h, path, asOf(from.Add(-time.Second)), sess); w.Code != http.StatusNotFound {
		t.Errorf("T before the upload = %d", w.Code)
	}
	if w := deletedGet(r.h, path, asOf(from.Add(to.Sub(from)/2))); w.Code != http.StatusNotFound {
		t.Errorf("as-of cookie without a session = %d", w.Code)
	}
}

func TestDeletedMedia_LiveMediaUntouched(t *testing.T) {
	r := newDeletedDBRig(t)
	live := "dm/" + uuid.NewString() + ".png"
	r.item(t, live)
	r.s.mediaDeleted.invalidate()
	if w := deletedGet(r.h, live); w.Code != http.StatusOK || w.Header().Get("Cache-Control") == "private, no-store" {
		t.Fatalf("live item = %d %v", w.Code, w.Header())
	}

	// A deleted item's path that a live item owns again stays public.
	reused := "dm/" + uuid.NewString() + ".png"
	old := r.item(t, reused)
	r.remove(t, old)
	if w := deletedGet(r.h, reused); w.Code != http.StatusNotFound {
		t.Fatalf("deleted before reuse = %d", w.Code)
	}
	r.item(t, reused)
	r.s.mediaDeleted.invalidate()
	if w := deletedGet(r.h, reused); w.Code != http.StatusOK {
		t.Fatalf("path owned by a live item again = %d", w.Code)
	}
}

// A live item whose name shares the stem of a deleted original stays public
// while the deleted file is still gated.
func TestDeletedMedia_LiveStemSiblingsStayServed(t *testing.T) {
	r := newDeletedDBRig(t)
	base := "dm/" + uuid.NewString()
	old := r.item(t, base+".png")
	r.item(t, base+"_2.png")
	r.item(t, base+".svg")
	r.remove(t, old)

	for _, p := range []string{base + "_2.png", base + ".svg"} {
		if w := deletedGet(r.h, p); w.Code != http.StatusOK {
			t.Errorf("live %s = %d", p, w.Code)
		}
	}
	if w := deletedGet(r.h, base+".png"); w.Code != http.StatusNotFound {
		t.Fatalf("deleted anonymous = %d", w.Code)
	}
	var from, to time.Time
	must(t, r.db.Pool().QueryRow(context.Background(),
		`SELECT valid_from, valid_to FROM hatamoto_history WHERE kind = 'media_meta' AND object_id = $1 AND valid_to IS NOT NULL`, old.String()).Scan(&from, &to), "read span")
	c := &http.Cookie{Name: asOfCookie, Value: r.g.sign(from.Add(to.Sub(from)/2), r.uid, r.g.now().Add(time.Hour))}
	sess := &http.Cookie{Name: auth.SessionCookieName, Value: "sess"}
	if w := deletedGet(r.h, base+".png", c, sess); w.Code != http.StatusOK {
		t.Fatalf("deleted authorised as-of = %d", w.Code)
	}
}
