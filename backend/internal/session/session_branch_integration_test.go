//go:build integration

package session

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
)

func TestSessionBranchChoice(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set, skipping integration test")
	}
	ctx := context.Background()
	db, err := database.New(ctx, config.DatabaseConfig{URL: dsn, MaxConnections: 4, MinConnections: 1,
		MaxConnLifetime: time.Minute, MaxConnIdleTime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	pool := db.Pool()

	user, branch := uuid.New(), uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO hatamoto_users (id, email, role) VALUES ($1, $2, 'editor')`, user, "sb-"+user.String()[:8]+"@example.test"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO hatamoto_branches (id, name) VALUES ($1, $2)`, branch, "sb-"+branch.String()[:8]); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_sessions WHERE user_id = $1`, user)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_branches WHERE id = $1`, branch)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_users WHERE id = $1`, user)
	})

	st := NewStore(db)
	token, sess, err := st.IssueAdmin(ctx, user, time.Hour, "ua", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	got, err := st.Validate(ctx, token)
	if err != nil || got.BranchID != nil {
		t.Fatalf("fresh session = %+v (%v), want no branch", got, err)
	}
	if err := st.SetBranch(ctx, sess.ID, &branch); err != nil {
		t.Fatal(err)
	}
	if got, err = st.Validate(ctx, token); err != nil || got.BranchID == nil || *got.BranchID != branch {
		t.Fatalf("after SetBranch = %+v (%v), want the branch", got, err)
	}

	newToken, rotated, err := st.Rotate(ctx, token, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if rotated.BranchID == nil || *rotated.BranchID != branch {
		t.Fatalf("rotated session = %+v, want the branch kept", rotated)
	}
	if got, err = st.Validate(ctx, newToken); err != nil || got.BranchID == nil || *got.BranchID != branch {
		t.Fatalf("validate after rotate = %+v (%v), want the branch kept", got, err)
	}

	if err := st.SetBranch(ctx, rotated.ID, nil); err != nil {
		t.Fatal(err)
	}
	if got, err = st.Validate(ctx, newToken); err != nil || got.BranchID != nil {
		t.Fatalf("after clearing = %+v (%v), want no branch", got, err)
	}

	// An API session is not changed.
	apiToken, api, err := st.IssueAPI(ctx, user, time.Hour, "ua", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetBranch(ctx, api.ID, &branch); err != nil {
		t.Fatal(err)
	}
	if got, err = st.Validate(ctx, apiToken); err != nil || got.BranchID != nil {
		t.Fatalf("api session = %+v (%v), want no branch", got, err)
	}
}

// A failing branch update must not cost the user the rotated session.
func TestRotateKeepsSessionWhenBranchUpdateFails(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set, skipping integration test")
	}
	ctx := context.Background()
	db, err := database.New(ctx, config.DatabaseConfig{URL: dsn, MaxConnections: 4, MinConnections: 1,
		MaxConnLifetime: time.Minute, MaxConnIdleTime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	pool := db.Pool()

	user, branch := uuid.New(), uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO hatamoto_users (id, email, role) VALUES ($1, $2, 'editor')`, user, "rk-"+user.String()[:8]+"@example.test"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO hatamoto_branches (id, name) VALUES ($1, $2)`, branch, "rk-"+branch.String()[:8]); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_sessions WHERE user_id = $1`, user)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_branches WHERE id = $1`, branch)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_users WHERE id = $1`, user)
	})

	st := NewStore(db)
	token, sess, err := st.IssueAdmin(ctx, user, time.Hour, "ua", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetBranch(ctx, sess.ID, &branch); err != nil {
		t.Fatal(err)
	}
	// Make the branch update of Rotate fail: only the rotated row (inserted without a branch) has a null branch_id.
	if _, err := pool.Exec(ctx, `
		CREATE OR REPLACE FUNCTION rk_refuse_branch() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			IF OLD.branch_id IS NULL AND NEW.branch_id IS NOT NULL AND NEW.user_id = '`+user.String()+`' THEN
				RAISE EXCEPTION 'refused';
			END IF;
			RETURN NEW;
		END $$`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `CREATE TRIGGER rk_refuse_branch BEFORE UPDATE ON hatamoto_sessions FOR EACH ROW EXECUTE FUNCTION rk_refuse_branch()`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DROP TRIGGER IF EXISTS rk_refuse_branch ON hatamoto_sessions`)
		_, _ = pool.Exec(ctx, `DROP FUNCTION IF EXISTS rk_refuse_branch()`)
	})

	newToken, rotated, err := st.Rotate(ctx, token, time.Hour)
	if err != nil || newToken == "" || rotated == nil {
		t.Fatalf("Rotate = %q, %+v, %v; want a usable session although the branch could not be kept", newToken, rotated, err)
	}
	if got, err := st.Validate(ctx, newToken); err != nil || got.BranchID != nil {
		t.Fatalf("validate after rotate = %+v (%v), want a live session", got, err)
	}
}
