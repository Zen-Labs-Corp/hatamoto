//go:build integration

package backup

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hatamoto.dev/core/internal/pluginhost"
)

// liveSite is a seeded site that stays up: its database and cluster roles are kept, so a backup can be
// restored over it.
type liveSite struct {
	appURL, adminURL, db string
	media, secrets, data string
	id8                  string
	entityID             string
	admin                *pgx.Conn
}

// siteState is what the tests compare between the states S1 (seeded) and S2 (mutated).
type siteState struct {
	entity  string
	rows    int
	media   string
	second  bool
	mediaOK bool
}

const secondMediaKey = "second.png"

var webhooksMigration = []pluginhost.Migration{{Version: 1, Name: "1.sql",
	Stmts: []string{`CREATE TABLE deliveries (id int PRIMARY KEY, url text)`, `INSERT INTO deliveries VALUES (1, 'a'), (2, 'b')`}}}

// seedLive seeds the same site as seedAndDestroy (entity, media file, plugin rows, secrets.env) and keeps it.
func seedLive(t *testing.T) *liveSite {
	t.Helper()
	ctx := context.Background()
	pool, appURL := scratchDB(t, modeBootstrap)
	needRestoreTools(t, pool)
	base := t.TempDir()
	l := &liveSite{
		appURL: appURL, adminURL: os.Getenv("DATABASE_URL"), db: dbOf(t, appURL),
		media: filepath.Join(base, "uploads"), secrets: filepath.Join(base, "secrets"), data: filepath.Join(base, "data"),
	}
	if err := pool.QueryRow(ctx, `SELECT left(id::text, 8) FROM hatamoto_instance`).Scan(&l.id8); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO hatamoto_entities (schema_id, name, slug, status, attributes, published_at)
		SELECT id, 'Restored Person', 'restored-person', 'published', jsonb_build_object('public', true), now()
		FROM hatamoto_entity_schemas WHERE slug = 'person' RETURNING id::text`).Scan(&l.entityID); err != nil {
		t.Fatalf("seeding an entity: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO hatamoto_offsite_settings (enabled, schedule) VALUES (true, 'daily')`); err != nil {
		t.Fatalf("seeding off-site settings: %v", err)
	}
	l.writeMedia(t, mediaKey, mediaBytes)
	if _, err := pool.Exec(ctx, `INSERT INTO hatamoto_media (filename, original_filename, mime_type, file_size, storage_path, public_url)
		VALUES ('photo.png', 'photo.png', 'image/png', $1, $2, $3)`, len(mediaBytes), mediaKey, mediaURL); err != nil {
		t.Fatalf("seeding media: %v", err)
	}
	pdb := pluginhost.NewPluginDB(pool, quiet())
	if err := pdb.Provision(ctx, "webhooks"); err != nil {
		t.Fatalf("provision: %v", err)
	}
	if _, err := pdb.Migrate(ctx, "webhooks", webhooksMigration); err != nil {
		t.Fatalf("plugin migrate: %v", err)
	}
	pdb.Close()
	pool.Close()
	if err := os.MkdirAll(l.secrets, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(l.secrets, "secrets.env"), []byte("HATAMOTO_SECRET=abc123\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	admin, err := pgx.Connect(ctx, l.adminURL)
	if err != nil {
		t.Fatal(err)
	}
	l.admin = admin
	t.Cleanup(func() {
		_, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{l.db + "_pre_restore"}.Sanitize()+" WITH (FORCE)")
		admin.Close(ctx)
	})
	return l
}

func (l *liveSite) writeMedia(t *testing.T, key string, body []byte) {
	t.Helper()
	p := filepath.Join(l.media, key)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, body, 0o644); err != nil {
		t.Fatal(err)
	}
}

// pool opens the application pool on the live database; it is closed when the test ends.
func (l *liveSite) pool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(context.Background(), l.appURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// backup takes a backup of the live site and returns the archive path.
func (l *liveSite) backup(t *testing.T, kind Kind) string {
	t.Helper()
	pool := l.pool(t)
	e := New(Options{Data: l.data, MediaDir: l.media, DatabaseURL: l.appURL, Pool: pool, Version: restoreVersion, Log: quiet(),
		SecretsDir: l.secrets, Secret: func() (string, error) { return "abc123", nil }})
	info, err := e.Create(context.Background(), Request{Kind: kind})
	if err != nil || info.State != StateOK {
		t.Fatalf("Create: %+v, %v", info, err)
	}
	return filepath.Join(l.data, "backups", info.ID+".tar")
}

// mutate moves the live site from S1 to S2.
func (l *liveSite) mutate(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	pool := l.pool(t)
	if _, err := pool.Exec(ctx, `UPDATE hatamoto_entities SET name = 'Mutated Person' WHERE id::text = $1`, l.entityID); err != nil {
		t.Fatal(err)
	}
	l.writeMedia(t, mediaKey, []byte("changed bytes"))
	l.writeMedia(t, secondMediaKey, []byte("second"))
	if _, err := pool.Exec(ctx, `INSERT INTO hatamoto_media (filename, original_filename, mime_type, file_size, storage_path, public_url)
		VALUES ('second.png', 'second.png', 'image/png', 6, $1, '/media/second.png')`, secondMediaKey); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, withDatabase(t, l.adminURL, l.db))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, `INSERT INTO plugin_webhooks.deliveries VALUES (3, 'c')`); err != nil {
		t.Fatal(err)
	}
}

// state reads the live site.
func (l *liveSite) state(t *testing.T) siteState {
	t.Helper()
	ctx := context.Background()
	var s siteState
	conn, err := pgx.Connect(ctx, withDatabase(t, l.adminURL, l.db))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if err := conn.QueryRow(ctx, `SELECT name FROM hatamoto_entities WHERE id::text = $1`, l.entityID).Scan(&s.entity); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM plugin_webhooks.deliveries`).Scan(&s.rows); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(l.media, mediaKey)); err == nil {
		s.media, s.mediaOK = string(b), true
	}
	_, err = os.Stat(filepath.Join(l.media, secondMediaKey))
	s.second = err == nil
	return s
}

func (l *liveSite) wantState(t *testing.T, want siteState) {
	t.Helper()
	if got := l.state(t); got != want {
		t.Fatalf("site state = %+v, want %+v", got, want)
	}
}

// inPlace is the in-place restore of this site.
func (l *liveSite) inPlace() InPlace {
	return InPlace{
		AdminURL: l.adminURL, DatabaseURL: l.appURL,
		MediaDir: l.media, PrivateDir: filepath.Join(filepath.Dir(l.media), "private"), SecretsDir: l.secrets,
		Data: l.data, Version: restoreVersion, Log: quiet(),
	}
}

func (l *liveSite) exists(t *testing.T, name string) bool {
	t.Helper()
	var ok bool
	if err := l.admin.QueryRow(context.Background(), `SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)`, name).Scan(&ok); err != nil {
		t.Fatal(err)
	}
	return ok
}

func (l *liveSite) roleExists(t *testing.T, role string) bool {
	t.Helper()
	var ok bool
	if err := l.admin.QueryRow(context.Background(), `SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = $1)`, role).Scan(&ok); err != nil {
		t.Fatal(err)
	}
	return ok
}

func (l *liveSite) wantRoles(t *testing.T) {
	t.Helper()
	for _, r := range []string{"hatamoto_role_admin_" + l.id8, "hm_p_" + l.id8 + "_webhooks"} {
		if !l.roleExists(t, r) {
			t.Errorf("cluster role %s is gone", r)
		}
	}
}

func (l *liveSite) wantNoAside(t *testing.T, p InPlace) {
	t.Helper()
	if l.exists(t, p.asideDB()) {
		t.Errorf("database %s is still there", p.asideDB())
	}
	for _, d := range p.dirs() {
		if _, err := os.Stat(p.asideDir(d)); !os.IsNotExist(err) {
			t.Errorf("%s is still there (%v)", p.asideDir(d), err)
		}
	}
}

var (
	stateS1 = siteState{entity: "Restored Person", rows: 2, media: string(mediaBytes), mediaOK: true}
	stateS2 = siteState{entity: "Mutated Person", rows: 3, media: "changed bytes", mediaOK: true, second: true}
)

func TestInPlaceRestoreIntegration(t *testing.T) {
	ctx := context.Background()
	l := seedLive(t)
	b1 := l.backup(t, KindManual)
	l.mutate(t)
	l.wantState(t, stateS2)

	p := l.inPlace()
	if _, err := p.Run(ctx, b1); err != nil {
		t.Fatalf("Run: %v", err)
	}
	l.wantState(t, stateS1)
	if !l.exists(t, p.asideDB()) {
		t.Errorf("database %s does not exist after the restore", p.asideDB())
	}
	if err := p.Finish(ctx); err != nil {
		t.Fatalf("Finish: %v", err)
	}
	l.wantNoAside(t, p)
	l.wantRoles(t)
	l.wantState(t, stateS1)

	// The plugin role logs in with the credentials the restored database stores.
	pool := l.pool(t)
	pdb := pluginhost.NewPluginDB(pool, quiet())
	defer pdb.Close()
	if err := pdb.Provision(ctx, "webhooks"); err != nil {
		t.Fatalf("provision on the restored database: %v", err)
	}
	if _, err := pdb.Migrate(ctx, "webhooks", webhooksMigration); err != nil {
		t.Fatalf("plugin role cannot work on the restored database: %v", err)
	}
	if err := p.Finish(ctx); err != nil {
		t.Fatalf("second Finish: %v", err)
	}
}

func TestInPlaceRestoreOfRestoreIntegration(t *testing.T) {
	ctx := context.Background()
	l := seedLive(t)
	b1 := l.backup(t, KindManual)
	l.mutate(t)
	b2 := l.backup(t, KindPreRestore)
	p := l.inPlace()

	for _, step := range []struct {
		archive string
		want    siteState
	}{{b1, stateS1}, {b2, stateS2}} {
		if _, err := p.Run(ctx, step.archive); err != nil {
			t.Fatalf("Run %s: %v", filepath.Base(step.archive), err)
		}
		if err := p.Finish(ctx); err != nil {
			t.Fatalf("Finish: %v", err)
		}
		l.wantState(t, step.want)
		l.wantNoAside(t, p)
		l.wantRoles(t)
	}
}

func TestInPlacePutBackIntegration(t *testing.T) {
	ctx := context.Background()
	l := seedLive(t)
	b1 := l.backup(t, KindManual)
	l.mutate(t)
	p := l.inPlace()
	if _, err := p.Run(ctx, b1); err != nil {
		t.Fatalf("Run: %v", err)
	}
	l.wantState(t, stateS1)
	for range 2 {
		if err := p.PutBack(ctx); err != nil {
			t.Fatalf("PutBack: %v", err)
		}
		l.wantState(t, stateS2)
		l.wantNoAside(t, p)
		l.wantRoles(t)
	}
}

func TestInPlaceFailedRestoreKeepsRoles(t *testing.T) {
	ctx := context.Background()
	l := seedLive(t)
	b1 := l.backup(t, KindManual)
	l.mutate(t)
	p := l.inPlace()
	var o RestoreOptions
	failingPluginRestore(&o)
	p.Exec = o.Run
	if _, err := p.Run(ctx, b1); err == nil {
		t.Fatal("the forced failure did not stop the restore")
	}
	l.wantRoles(t)
	if err := p.PutBack(ctx); err != nil {
		t.Fatalf("PutBack: %v", err)
	}
	l.wantRoles(t)
	l.wantState(t, stateS2)
	l.wantNoAside(t, p)
}

func TestInPlacePrepareRefusesLeftover(t *testing.T) {
	ctx := context.Background()
	l := seedLive(t)
	b1 := l.backup(t, KindManual)
	l.mutate(t)
	p := l.inPlace()
	if _, err := l.admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{p.asideDB()}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	_, err := p.Run(ctx, b1)
	if err == nil || !strings.Contains(err.Error(), "previous restore") {
		t.Fatalf("Run err = %v, want a refusal", err)
	}
	l.wantState(t, stateS2)
	if _, err := os.Stat(p.asideDir(p.MediaDir)); !os.IsNotExist(err) {
		t.Errorf("media dir was moved: %v", err)
	}
}
