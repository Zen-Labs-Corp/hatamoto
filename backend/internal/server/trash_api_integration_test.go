//go:build integration

package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/trash"
)

// TestTrashAPI_Integration covers A4 for the REST API: deleting an entry or a media item with
// an owner session moves it to Trash with the same response as before, the files of a trashed media
// item stay on disk but are not served, and a restore or a purge does the rest.
func TestTrashAPI_Integration(t *testing.T) {
	upload := t.TempDir()
	t.Setenv("MEDIA_UPLOAD_DIR", upload)
	e := entAuditNew(t)
	k := e.key("trash", auth.ScopeWriteEntities, auth.ScopeReadEntities, auth.ScopeWriteMedia, auth.ScopeReadMedia)
	hdr := map[string]string{"X-API-Key": k.PlainKey}
	// API keys cannot delete over REST (the key route list has no delete), so an owner session does.
	del := e.bearer()

	// An entry: delete answers as before, the row is trashed, versions stay, reads answer 404.
	code, raw := e.restCreate(k.PlainKey, "gone-"+e.sfx)
	if code != http.StatusCreated {
		t.Fatalf("POST entity = %d %s", code, raw)
	}
	entID := entAuditID(t, raw)
	e.targets = append(e.targets, entID)
	versions := e.count(`SELECT count(*) FROM hatamoto_entity_versions WHERE entity_id = $1`, entID)
	if code, raw := e.do(http.MethodDelete, "/api/v1/entities/"+entID, nil, del); code != http.StatusOK || string(raw) == "" ||
		!jsonContains(raw, "message", "entity deleted") {
		t.Fatalf("DELETE entity = %d %s", code, raw)
	}
	if n := e.count(`SELECT count(*) FROM hatamoto_entities WHERE id = $1 AND status = 'trashed'`, entID); n != 1 {
		t.Fatalf("trashed entity rows = %d, want 1", n)
	}
	if n := e.count(`SELECT count(*) FROM hatamoto_entity_versions WHERE entity_id = $1`, entID); n != versions {
		t.Fatalf("versions after trash = %d, want %d", n, versions)
	}
	if code, raw := e.do(http.MethodGet, "/api/v1/entities/"+entID, nil, hdr); code != http.StatusNotFound {
		t.Fatalf("GET trashed entity = %d %s", code, raw)
	}

	// A media item with a variant on disk.
	mediaID := uuid.New()
	name := "m-" + e.sfx + ".png"
	variant := "m-" + e.sfx + "_large.png"
	for _, f := range []string{name, variant} {
		if err := os.WriteFile(filepath.Join(upload, f), []byte("png"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e.exec(`INSERT INTO hatamoto_media (id, filename, original_filename, mime_type, file_size, storage_path, variants)
		VALUES ($1, $2, $2, 'image/png', 3, $2, $3::jsonb)`, mediaID, name,
		`[{"size":"large","path":"`+variant+`","url":"/media/`+variant+`","width":1,"height":1}]`)
	onDisk := func(f string) bool { _, err := os.Stat(filepath.Join(upload, f)); return err == nil }
	serve := func(f string) int {
		req := httptest.NewRequest(http.MethodGet, "/media/"+f, nil)
		rec := httptest.NewRecorder()
		e.srv.router.ServeHTTP(rec, req)
		return rec.Code
	}
	if got := serve(name); got != http.StatusOK {
		t.Fatalf("live media = %d, want 200", got)
	}

	if code, raw := e.do(http.MethodDelete, "/api/v1/media/"+mediaID.String(), nil, del); code != http.StatusOK || !jsonContains(raw, "message", "media deleted") {
		t.Fatalf("DELETE media = %d %s", code, raw)
	}
	if !onDisk(name) || !onDisk(variant) {
		t.Fatal("trashing a media item removed its files")
	}
	if got := serve(name); got != http.StatusNotFound {
		t.Fatalf("trashed media file = %d, want 404", got)
	}
	if code, raw := e.do(http.MethodGet, "/api/v1/media/"+mediaID.String(), nil, del); code != http.StatusNotFound {
		t.Fatalf("GET trashed media = %d %s", code, raw)
	}

	if _, err := e.srv.mediaService.Restore(e.ctx, mediaID); err != nil {
		t.Fatal(err)
	}
	if got := serve(name); got != http.StatusOK {
		t.Fatalf("restored media file = %d, want 200", got)
	}

	if code, raw := e.do(http.MethodDelete, "/api/v1/media/"+mediaID.String(), nil, del); code != http.StatusOK {
		t.Fatalf("second DELETE media = %d %s", code, raw)
	}
	if err := e.srv.trash.Purge(e.ctx, trash.KindMedia, mediaID); err != nil {
		t.Fatal(err)
	}
	if onDisk(name) || onDisk(variant) {
		t.Fatal("purging a media item left its files")
	}
	if err := e.srv.trash.Purge(e.ctx, trash.KindEntity, uuid.MustParse(entID)); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM hatamoto_entities WHERE id = $1`, entID); n != 0 {
		t.Fatalf("purged entity rows = %d, want 0", n)
	}
}

// jsonContains reports whether the JSON object raw has the string value want under key.
func jsonContains(raw []byte, key, want string) bool {
	var m map[string]any
	return jsonx.Unmarshal(raw, &m) == nil && m[key] == want
}
