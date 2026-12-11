//go:build integration

package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/session"
	"hatamoto.dev/core/internal/user"
)

// The staff bypass of the media gate uses the real session check and the real
// media.update rule, with no stub: an owner or editor session is served, a
// role without the right and a bad cookie are treated as visitors.
//
//	DATABASE_URL=... go test -tags integration ./internal/server -run MediaGateStaff
func TestMediaGateStaffUsesTheRealSessionAndRule(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; needs a migrated Postgres")
	}
	ctx := context.Background()
	db, err := database.New(ctx, config.DatabaseConfig{URL: dsn, MaxConnections: 4, MinConnections: 1, MaxConnLifetime: time.Hour, MaxConnIdleTime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	users := user.NewPostgresRepository(db)
	sessions := session.NewStore(db)
	sctx := database.WithSuperadmin(ctx)
	hash, err := auth.HashPassword("a-long-enough-password")
	if err != nil {
		t.Fatal(err)
	}
	cookieFor := func(role user.Role) string {
		u, err := users.Create(sctx, &user.CreateUserInput{Email: "staff-" + uuid.NewString()[:8] + "@example.test", Role: role, Name: "S"}, hash)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = users.Delete(sctx, u.ID) })
		token, _, err := sessions.IssueAdmin(ctx, u.ID, time.Hour, "ua", "")
		if err != nil {
			t.Fatal(err)
		}
		return token
	}

	// The file belongs to somebody else, so only a role with media.update on
	// any file may open it.
	other := uuid.New()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "p.png"), []byte(gatedPNG), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := rulesMediaRepo{items: map[uuid.UUID]*media.Media{gatedID: {ID: gatedID, UploadedBy: &other}}}
	s := &Server{
		db: db, userRepo: users, sessionStore: sessions,
		authService:  auth.NewService(users, nil, sessions),
		mediaService: media.NewService(repo, media.Config{UploadDir: dir, MaxSizeMB: 1}, slog.New(slog.NewTextHandler(io.Discard, nil))),
		logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	g := testGate(&stubMediaChecker{}) // the provider grants nobody
	g.staff = s.mediaStaff
	s.mediaGate = g
	mux := http.NewServeMux()
	mux.HandleFunc("GET /media/{rest...}", s.handleServeMedia)

	get := func(cookie string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/media/p.png", nil)
		if cookie != "" {
			req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: cookie})
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w
	}
	for _, role := range []user.Role{user.RoleOwner, user.RoleEditor} {
		w := get(cookieFor(role))
		if w.Code != 200 {
			t.Errorf("%s session: %d, want 200", role, w.Code)
		}
		wantPrivate(t, w)
	}
	for _, role := range []user.Role{user.RoleAuthor, user.RoleContributor, user.RoleReviewer} {
		if w := get(cookieFor(role)); w.Code != 403 {
			t.Errorf("%s session on another's file: %d, want 403", role, w.Code)
		}
	}
	for name, cookie := range map[string]string{"invalid cookie": "not-a-session", "no cookie": ""} {
		if w := get(cookie); w.Code != 403 {
			t.Errorf("%s: %d, want 403", name, w.Code)
		}
	}
}
