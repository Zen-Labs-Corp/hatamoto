//go:build integration

package redirect

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	"hatamoto.dev/core/internal/agents"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
)

// DATABASE_URL=... go test -tags=integration ./internal/redirect -run Visitor
func TestList404VisitorParity_Integration(t *testing.T) {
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
	repo := NewRepository(db)

	if _, err := db.Pool().Exec(ctx, `DELETE FROM hatamoto_404_log WHERE path LIKE '/visitor-parity/%'`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.Pool().Exec(ctx, `DELETE FROM hatamoto_404_log WHERE path LIKE '/visitor-parity/%'`)
	})

	uas := []string{
		"", "Mozilla/5.0 Chrome/124 Safari/537.36", "node-fetch/1.0", "GPTBot/1.1",
		"Mozilla/5.0 (compatible; Googlebot/2.1)", "SOMETHING CRAWLER 1.0", "a%b_c\\d",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 17_0)", "CURL/8.0",
	}
	wantBots := map[string]bool{}
	for i, ua := range uas {
		path := "/visitor-parity/" + string(rune('a'+i))
		if err := repo.Upsert404Entry(ctx, path, "", ua); err != nil {
			t.Fatal(err)
		}
		wantBots[path] = agents.Default().LooksLikeBot(ua)
	}

	for _, visitor := range []string{VisitorBots, VisitorPeople} {
		// PerPage 2 proves count and pagination agree with the filter.
		got := map[string]bool{}
		for page := 1; ; page++ {
			rows, total, err := repo.List404Entries(ctx, NotFoundListParams{Search: "/visitor-parity/", Visitor: visitor, Page: page, PerPage: 2})
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range rows {
				got[e.Path] = true
			}
			if len(rows) == 0 || len(got) >= total {
				if len(got) != total {
					t.Fatalf("%s: total %d, listed %d", visitor, total, len(got))
				}
				break
			}
		}
		for path, isBot := range wantBots {
			if got[path] != (isBot == (visitor == VisitorBots)) {
				t.Errorf("%s: %s listed=%v, LooksLikeBot=%v", visitor, path, got[path], isBot)
			}
		}
	}
}

// Empties the whole 404 log: run against a scratch database only.
func TestDeleteAll404Entries_Integration(t *testing.T) {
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
	repo := NewRepository(db)
	if _, err := repo.DeleteAll404Entries(ctx); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/del-all/a", "/del-all/b", "/del-all/c"} {
		if err := repo.Upsert404Entry(ctx, p, "", "ua"); err != nil {
			t.Fatal(err)
		}
	}
	n, err := repo.DeleteAll404Entries(ctx)
	if err != nil || n != 3 {
		t.Fatalf("deleted %d, err %v", n, err)
	}
	if _, total, err := repo.List404Entries(ctx, NotFoundListParams{}); err != nil || total != 0 {
		t.Fatalf("left %d, err %v", total, err)
	}
}

// DATABASE_URL=... go test -tags=integration ./internal/redirect -run RowCap
func TestUpsert404EntryRowCap_Integration(t *testing.T) {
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
	repo := NewRepository(db)

	clean := func() {
		_, _ = db.Pool().Exec(ctx, `DELETE FROM hatamoto_404_log WHERE path LIKE '/rowcap/%'`)
	}
	clean()
	t.Cleanup(clean)

	var existing int
	if err := db.Pool().QueryRow(ctx, `SELECT count(*) FROM hatamoto_404_log`).Scan(&existing); err != nil {
		t.Fatal(err)
	}
	repo.maxRows = existing + 2

	for _, p := range []string{"/rowcap/a", "/rowcap/b", "/rowcap/c"} {
		if err := repo.Upsert404Entry(ctx, p, "", "ua"); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
	}
	var stored int
	if err := db.Pool().QueryRow(ctx, `SELECT count(*) FROM hatamoto_404_log WHERE path LIKE '/rowcap/%'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != 2 {
		t.Fatalf("stored %d rowcap paths, want 2", stored)
	}
	var cHits int
	err = db.Pool().QueryRow(ctx, `SELECT count(*) FROM hatamoto_404_log WHERE path = '/rowcap/c'`).Scan(&cHits)
	if err != nil || cHits != 0 {
		t.Fatalf("/rowcap/c stored: n=%d err=%v", cHits, err)
	}

	if err := repo.Upsert404Entry(ctx, "/rowcap/a", "", "ua"); err != nil {
		t.Fatal(err)
	}
	var hits int
	if err := db.Pool().QueryRow(ctx, `SELECT hit_count FROM hatamoto_404_log WHERE path = '/rowcap/a'`).Scan(&hits); err != nil {
		t.Fatal(err)
	}
	if hits != 2 {
		t.Fatalf("hit_count = %d, want 2", hits)
	}
}

func TestCreateRedirect_TagAndInactive_Integration(t *testing.T) {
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
	clean := func() {
		_, _ = db.Pool().Exec(ctx, `DELETE FROM hatamoto_redirects WHERE source_path LIKE '/wpimp-%'`)
	}
	clean()
	t.Cleanup(clean)
	svc := NewService(db, slog.Default())

	mk := func(path, tag string, inactive bool) {
		t.Helper()
		if _, err := svc.CreateRedirect(ctx, &CreateRedirectInput{SourcePath: path, TargetURL: "/t", StatusCode: 301, SourceTag: tag, Inactive: inactive}); err != nil {
			t.Fatalf("create %s: %v", path, err)
		}
	}
	mk("/wpimp-active", ImportTag, false)
	mk("/wpimp-off", ImportTag, true)
	mk("/wpimp-owner", "", false)

	row := func(path string) (tag string, active bool) {
		t.Helper()
		if err := db.Pool().QueryRow(ctx, `SELECT source_tag, is_active FROM hatamoto_redirects WHERE source_path = $1`, path).Scan(&tag, &active); err != nil {
			t.Fatal(err)
		}
		return
	}
	if tag, active := row("/wpimp-active"); tag != ImportTag || !active {
		t.Errorf("active import row = %q, %v", tag, active)
	}
	if tag, active := row("/wpimp-off"); tag != ImportTag || active {
		t.Errorf("inactive import row = %q, %v", tag, active)
	}
	if tag, active := row("/wpimp-owner"); tag != "admin-ui" || !active {
		t.Errorf("default row = %q, %v", tag, active)
	}

	active, err := svc.repo.GetActiveRedirects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, r := range active {
		seen[r.SourcePath] = true
	}
	if !seen["/wpimp-active"] || seen["/wpimp-off"] {
		t.Errorf("GetActiveRedirects: active=%v off=%v", seen["/wpimp-active"], seen["/wpimp-off"])
	}

	if err := svc.RetireEntityMoves(ctx, []string{"/wpimp-active", "/wpimp-owner"}); err != nil {
		t.Fatal(err)
	}
	if _, a := row("/wpimp-active"); a {
		t.Error("import row still active after retire")
	}
	if _, a := row("/wpimp-owner"); !a {
		t.Error("owner row was retired")
	}
}

// Rules written in one transaction share created_at; paging must still see
// every rule once (the export pages through ListRedirects).
func TestListRedirects_TiedCreatedAtPagesOnce_Integration(t *testing.T) {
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
	clean := func() {
		_, _ = db.Pool().Exec(ctx, `DELETE FROM hatamoto_redirects WHERE source_path LIKE '/tied-%'`)
	}
	clean()
	t.Cleanup(clean)
	const n = 60
	if _, err := db.Pool().Exec(ctx, `
		INSERT INTO hatamoto_redirects (source_path, target_url, status_code, created_at)
		SELECT '/tied-' || g, '/t', 301, '2024-01-01T00:00:00Z' FROM generate_series(1, $1) g`, n); err != nil {
		t.Fatal(err)
	}
	repo := NewRepository(db)
	seen := map[string]int{}
	for page := 1; page <= n; page++ {
		rows, _, err := repo.ListRedirects(ctx, RedirectListParams{Search: "/tied-", Page: page, PerPage: 7})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			seen[r.SourcePath]++
		}
	}
	if len(seen) != n {
		t.Errorf("paging saw %d distinct rules, want %d", len(seen), n)
	}
	for p, c := range seen {
		if c != 1 {
			t.Errorf("%s listed %d times", p, c)
		}
	}
}
