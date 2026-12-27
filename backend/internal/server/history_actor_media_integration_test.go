//go:build integration

package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin"
	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/media"
)

// mediaMetaChangedBy returns changed_by of the newest media_meta history row
// of the file whose alt text is alt.
func mediaMetaChangedBy(t *testing.T, srv *Server, ctx context.Context, id uuid.UUID, alt string) *uuid.UUID {
	t.Helper()
	var got *uuid.UUID
	err := srv.db.Pool().QueryRow(ctx, `SELECT changed_by FROM hatamoto_history
		WHERE kind = 'media_meta' AND object_id = $1 AND snapshot->>'alt_text' = $2
		ORDER BY id DESC LIMIT 1`, id.String(), alt).Scan(&got)
	if err != nil {
		t.Fatalf("media_meta history row for %q: %v", alt, err)
	}
	return got
}

// An admin save of a file's alt text stamps the signed-in user on the
// media_meta history row; a write with no user records none.
func TestHistoryActor_AdminMediaSave_Integration(t *testing.T) {
	srv, ctx := localeCheckServer(t)
	pool := srv.db.Pool()
	actor := uuid.New()

	id := uuid.New()
	name := "actor-it-" + actor.String()[:8] + ".png"
	if _, err := pool.Exec(ctx, `INSERT INTO hatamoto_media
		(id, filename, original_filename, mime_type, file_size, storage_provider, storage_path, public_url)
		VALUES ($1, $2::text, $2::text, 'image/png', 1, 'local', $2::text, '/uploads/' || $2::text)`, id, name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM hatamoto_media WHERE id = $1`, id)
		_, _ = pool.Exec(context.Background(), `DELETE FROM hatamoto_history WHERE kind = 'media_meta' AND object_id = $1`, id.String())
	})

	d := srv.adminDeps
	d.Sessions, d.Users, d.AdminPath = fixedSess{id: uuid.New()}, actorUsers{id: actor}, "/admin"
	d.People = nil // no profile-completion detour
	a, err := admin.New(d)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	a.Mount(httpx.NewGroup(mux, ""))

	do := func(method, path string, body url.Values) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body.Encode()))
		req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: "good"})
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		if method == http.MethodGet {
			req.Header.Set("Sec-Fetch-Mode", "navigate")
			req.Header.Set("Sec-Fetch-Dest", "document")
		} else {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	page := do(http.MethodGet, "/admin/media/"+id.String(), nil)
	if page.Code != http.StatusOK {
		t.Fatalf("GET media: %d %s", page.Code, page.Body)
	}
	m := regexp.MustCompile(`name="_csrf" value="([^"]+)"`).FindStringSubmatch(page.Body.String())
	if m == nil {
		t.Fatal("no csrf token in the media page")
	}
	alt := "Actor IT " + actor.String()[:8]
	rec := do(http.MethodPost, "/admin/media/"+id.String(), url.Values{
		"_csrf": {m[1]}, "alt_text": {alt}, "caption": {""}, "credit": {""},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST media: %d %s", rec.Code, rec.Body)
	}
	if got := mediaMetaChangedBy(t, srv, ctx, id, alt); got == nil || *got != actor {
		t.Fatalf("changed_by = %v, want %s", got, actor)
	}

	// A background write (no user on the context) records no actor.
	jobAlt := "Job IT " + actor.String()[:8]
	if _, err := srv.mediaService.Update(context.Background(), id, &media.UpdateMediaInput{AltText: &jobAlt}); err != nil {
		t.Fatal(err)
	}
	if got := mediaMetaChangedBy(t, srv, ctx, id, jobAlt); got != nil {
		t.Fatalf("background changed_by = %s, want NULL", got)
	}
}
