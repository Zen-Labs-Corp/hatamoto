//go:build integration

package server

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/session"
	"hatamoto.dev/core/internal/user"
)

// The as-of gate reads the admin session cookie, so it accepts admin sessions only; an API
// session token in that cookie is not an owner session.
func TestAsOfGateAcceptsAdminSessionsOnly_Integration(t *testing.T) {
	dsn := scratchMigratedDB(t, budgetDBURL(t))
	ctx := context.Background()
	db, err := database.New(ctx, config.DatabaseConfig{URL: dsn, MaxConnections: 4, MinConnections: 1, MaxConnLifetime: time.Hour, MaxConnIdleTime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	users, sessions := user.NewPostgresRepository(db), session.NewStore(db)
	hash, err := auth.HashPassword("a-long-enough-password")
	if err != nil {
		t.Fatal(err)
	}
	u, err := users.Create(database.WithSuperadmin(ctx), &user.CreateUserInput{
		Email: "owner-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:10] + "@example.test", Role: user.RoleOwner, Name: "O"}, hash)
	if err != nil {
		t.Fatal(err)
	}
	adminTok, _, err := sessions.IssueAdmin(ctx, u.ID, time.Hour, "ua", "")
	if err != nil {
		t.Fatal(err)
	}
	apiTok, _, err := sessions.IssueAPI(ctx, u.ID, time.Hour, "ua", "")
	if err != nil {
		t.Fatal(err)
	}

	s := &Server{cfg: &config.Config{Secret: strings.Repeat("s", 40)}, authService: auth.NewService(users, nil, sessions)}
	g := s.newAsOfGate()
	if g == nil {
		t.Fatal("no gate")
	}
	req := func(tok string) *http.Request {
		return asOfRequest("/", &http.Cookie{Name: auth.SessionCookieName, Value: tok})
	}
	if _, ok := g.adminClaims(req(adminTok)); !ok {
		t.Error("an admin session was refused")
	}
	if _, ok := g.adminClaims(req(apiTok)); ok {
		t.Error("an API session was accepted by the as-of gate")
	}
}
