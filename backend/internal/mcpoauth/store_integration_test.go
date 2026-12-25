//go:build integration

package mcpoauth

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
)

// rig is the shared integration fixture. No test in this package runs in parallel:
// the caps and purge are global.
type rig struct {
	db    *database.DB
	store *Store
}

func newRig(t *testing.T, opt Options) *rig {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set")
	}
	db, err := database.New(context.Background(), config.DatabaseConfig{URL: dsn, MaxConnections: 8, MinConnections: 1, MaxConnLifetime: time.Hour, MaxConnIdleTime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	r := &rig{db: db, store: NewStore(db, opt)}
	r.exec(t, `DELETE FROM hatamoto_mcp_oauth_clients`)
	t.Cleanup(func() { r.exec(t, `DELETE FROM hatamoto_mcp_oauth_clients`) })
	return r
}

func (r *rig) newClient(t *testing.T) Client {
	t.Helper()
	c, err := r.store.RegisterClient(context.Background(), "Example MCP client", []string{"https://client.example/cb"})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (r *rig) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := r.db.Pool().Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func (r *rig) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := r.db.Pool().QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// newUser inserts a person with the given role and removes it (and its grants) afterwards.
func (r *rig) newUser(t *testing.T, role string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	r.exec(t, `INSERT INTO hatamoto_users (id, email, role, name) VALUES ($1, $2, $3, 'Sam Person')`,
		id, id.String()+"@example.com", role)
	t.Cleanup(func() { r.exec(t, `DELETE FROM hatamoto_users WHERE id = $1`, id) })
	return id
}
