//go:build integration

package app

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/user"
)

func TestInstallOpsAPIKey_Integration(t *testing.T) {
	dsn := scratchDSN(t)
	t.Setenv("DATABASE_URL", dsn)
	ctx := database.WithSuperadmin(context.Background())
	db, err := database.New(ctx, config.DatabaseConfig{URL: dsn, MaxConnections: 4, MinConnections: 1, MaxConnLifetime: time.Hour, MaxConnIdleTime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := migrateUp(ctx, db.Pool(), quietLogger()); err != nil {
		t.Fatal(err)
	}
	var owners int
	_ = db.Pool().QueryRow(ctx, `SELECT count(*) FROM hatamoto_users WHERE role='owner'`).Scan(&owners)
	if owners == 0 {
		if _, err := user.NewPostgresRepository(db).Create(ctx, &user.CreateUserInput{Email: "owner-keys@example.test", Role: user.RoleOwner}, "hash"); err != nil {
			t.Fatal(err)
		}
	}

	// A1: without --out the key is the only thing on stdout; the service log is on stderr.
	var stdout, stderr bytes.Buffer
	logger := loggerFor(cmdPackages, &stdout, &stderr)
	create := func(name string) string {
		t.Helper()
		stdout.Reset()
		ok, err := runInstallOps(ctx, []string{"apikey", "create", "--name", name, "--scopes", "read:entities"}, logger, &stdout)
		if !ok || err != nil {
			t.Fatalf("create %s: %v %v", name, ok, err)
		}
		return strings.TrimSpace(stdout.String())
	}
	keyA := create("list-a")
	if strings.Count(stdout.String(), "\n") != 1 || !strings.HasPrefix(keyA, "nxk_") {
		t.Fatalf("stdout = %q, want exactly the key", stdout.String())
	}
	if !strings.Contains(stderr.String(), "created api key") {
		t.Fatalf("stderr lacks the service log: %q", stderr.String())
	}
	keyB := create("list-b")

	idOf := func(name string) string {
		var id string
		if err := db.Pool().QueryRow(ctx, `SELECT id::text FROM hatamoto_api_keys WHERE name=$1`, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	idB := idOf("list-b")

	// A3: revoke, then revoke again.
	var out bytes.Buffer
	if err := runAPIKeyRevoke(ctx, []string{idB}, logger, &out); err != nil || !strings.Contains(out.String(), "revoked API key "+idB+" (list-b)") {
		t.Fatalf("revoke: %v %q", err, out.String())
	}
	var active, revokedAt bool
	if err := db.Pool().QueryRow(ctx, `SELECT is_active, revoked_at IS NOT NULL FROM hatamoto_api_keys WHERE id=$1`, idB).Scan(&active, &revokedAt); err != nil || active || !revokedAt {
		t.Fatalf("row after revoke: active=%v revoked_at set=%v err=%v", active, revokedAt, err)
	}
	out.Reset()
	if err := runAPIKeyRevoke(ctx, []string{idB}, logger, &out); err != nil || !strings.Contains(out.String(), "is already revoked") {
		t.Fatalf("second revoke: %v %q", err, out.String())
	}
	var n int
	_ = db.Pool().QueryRow(ctx, `SELECT count(*) FROM hatamoto_admin_audit WHERE action='api_key.revoked' AND actor='cli'`).Scan(&n)
	if n != 1 {
		t.Fatalf("api_key.revoked audit rows = %d, want 1", n)
	}
	if err := runAPIKeyRevoke(ctx, []string{"not-a-uuid"}, logger, &out); err == nil || !strings.Contains(err.Error(), "apikey revoke: not-a-uuid is not a valid id") {
		t.Fatalf("bad id: %v", err)
	}
	const zero = "00000000-0000-0000-0000-000000000000"
	if err := runAPIKeyRevoke(ctx, []string{zero}, logger, &out); err == nil || err.Error() != "no API key with id "+zero {
		t.Fatalf("unknown id: %v", err)
	}

	// A2: list shows both keys, never a key or hash.
	var hashA, hashB string
	_ = db.Pool().QueryRow(ctx, `SELECT key_hash FROM hatamoto_api_keys WHERE name='list-a'`).Scan(&hashA)
	_ = db.Pool().QueryRow(ctx, `SELECT key_hash FROM hatamoto_api_keys WHERE name='list-b'`).Scan(&hashB)
	out.Reset()
	if err := runAPIKeyList(ctx, nil, logger, &out); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if !strings.Contains(text, "LAST USED") || !lineHas(text, "list-a", "active") || !lineHas(text, "list-b", "revoked") {
		t.Fatalf("list text:\n%s", text)
	}
	out.Reset()
	if err := runAPIKeyList(ctx, []string{"--json"}, logger, &out); err != nil {
		t.Fatal(err)
	}
	var got struct {
		APIKeys []struct {
			Name  string `json:"name"`
			State string `json:"state"`
		} `json:"api_keys"`
	}
	if err := jsonx.Unmarshal(out.Bytes(), &got); err != nil || len(got.APIKeys) != 2 {
		t.Fatalf("list json: %v %q", err, out.String())
	}
	states := map[string]string{}
	for _, k := range got.APIKeys {
		states[k.Name] = k.State
	}
	if states["list-a"] != "active" || states["list-b"] != "revoked" {
		t.Fatalf("states = %v", states)
	}
	for _, secret := range []string{keyA, keyB, hashA, hashB} {
		if secret == "" || strings.Contains(text, secret) || strings.Contains(out.String(), secret) {
			t.Fatalf("list output holds a key or hash (%q)", secret)
		}
	}

	// A paused key (is_active=false, no revoked_at) is inactive, not revoked, and can still be revoked.
	create("list-c")
	idC := idOf("list-c")
	if _, err := db.Pool().Exec(ctx, `UPDATE hatamoto_api_keys SET is_active=false WHERE id=$1`, idC); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := runAPIKeyList(ctx, nil, logger, &out); err != nil || !lineHas(out.String(), "list-c", "inactive") {
		t.Fatalf("paused key list: %v\n%s", err, out.String())
	}
	out.Reset()
	if err := runAPIKeyRevoke(ctx, []string{idC}, logger, &out); err != nil || !strings.Contains(out.String(), "revoked API key "+idC+" (list-c)") {
		t.Fatalf("revoke paused: %v %q", err, out.String())
	}
	var revoked bool
	if err := db.Pool().QueryRow(ctx, `SELECT revoked_at IS NOT NULL FROM hatamoto_api_keys WHERE id=$1`, idC).Scan(&revoked); err != nil || !revoked {
		t.Fatalf("paused key revoked_at set=%v err=%v", revoked, err)
	}
	var pausedAudit int
	if err := db.Pool().QueryRow(ctx, `SELECT count(*) FROM hatamoto_admin_audit WHERE action='api_key.revoked' AND actor='cli' AND target='api_key:'||$1::text`, idC).Scan(&pausedAudit); err != nil {
		t.Fatal(err)
	}
	if pausedAudit != 1 {
		t.Fatalf("api_key.revoked audit rows for paused key = %d, want 1", pausedAudit)
	}

	// Key names are source text: control characters never reach the terminal.
	if _, err := db.Pool().Exec(ctx, `UPDATE hatamoto_api_keys SET name=E'esc\x1b[31mred' WHERE id=$1`, idC); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := runAPIKeyList(ctx, nil, logger, &out); err != nil || strings.Contains(out.String(), "\x1b") || !strings.Contains(out.String(), "esc[31mred") {
		t.Fatalf("list with control name: %v %q", err, out.String())
	}
	out.Reset()
	if err := runAPIKeyRevoke(ctx, []string{idC}, logger, &out); err != nil || strings.Contains(out.String(), "\x1b") || !strings.Contains(out.String(), "(esc[31mred)") {
		t.Fatalf("already-revoked with control name: %v %q", err, out.String())
	}
}

func lineHas(text, a, b string) bool {
	for _, l := range strings.Split(text, "\n") {
		if strings.Contains(l, a) && strings.Contains(l, b) {
			return true
		}
	}
	return false
}
