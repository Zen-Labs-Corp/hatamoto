package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hatamoto.dev/core/internal/adminpath"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/server"
)

// galleryPGEnv names the server a gallery build may create throwaway databases on. It is never
// derived from DATABASE_URL, so a site database server is not used by accident.
const galleryPGEnv = "HATAMOTO_GALLERY_PG_URL"

// galleryEnv is the throwaway site a gallery build renders: a migrated database, temp
// directories and the environment of this process pointed at them.
type galleryEnv struct {
	dbName string
	dsn    string
	// origDSN is the caller's DATABASE_URL before it was overridden ("" when unset); the ledger
	// lives there.
	origDSN string
	admin   *pgx.Conn
	tmp     string
	restore []savedEnv
}

type savedEnv struct {
	key, val string
	set      bool
}

// openGalleryEnv creates hatamoto_gallery_<8 hex> on the HATAMOTO_GALLERY_PG_URL server, migrates
// it and points this process at it (DATABASE_URL, HATAMOTO_DATA, MEDIA_UPLOAD_DIR,
// PUBLIC_BASE_URL, HATAMOTO_WORKER=off, ENVIRONMENT=development, HATAMOTO_DEMO unset). The
// returned close drops the database WITH (FORCE), removes the temp directories and restores the
// environment; it is safe to call after a failed build, and the error path cleans up itself.
func openGalleryEnv(ctx context.Context, baseURL string) (*galleryEnv, func(), error) {
	pgURL := os.Getenv(galleryPGEnv)
	if pgURL == "" {
		return nil, nil, fmt.Errorf("%s is required: a Postgres URL whose role may create databases", galleryPGEnv)
	}
	siteURL := os.Getenv("DATABASE_URL")
	if sameDatabase(pgURL, siteURL) {
		return nil, nil, fmt.Errorf("%s points at the database in DATABASE_URL; use a separate scratch server or database", galleryPGEnv)
	}
	u, err := url.Parse(pgURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, nil, fmt.Errorf("%s is not a postgres URL", galleryPGEnv)
	}

	if err := checkPGURLQuery(u); err != nil {
		return nil, nil, err
	}

	var raw [4]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, nil, fmt.Errorf("random database name: %w", err)
	}
	e := &galleryEnv{dbName: "hatamoto_gallery_" + hex.EncodeToString(raw[:]), origDSN: siteURL}
	du := *u
	du.Path = "/" + e.dbName
	du.RawPath = ""
	e.dsn = du.String()

	e.admin, err = pgx.Connect(ctx, pgURL)
	if err != nil {
		return nil, nil, fmt.Errorf("connect to %s: %w", galleryPGEnv, err)
	}
	if _, err := e.admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{e.dbName}.Sanitize()); err != nil {
		_ = e.admin.Close(ctx)
		return nil, nil, fmt.Errorf("create throwaway database: %w", err)
	}
	closeEnv := func() { e.close() }

	if err := e.migrate(ctx); err != nil {
		closeEnv()
		return nil, nil, err
	}
	if e.tmp, err = os.MkdirTemp("", "hatamoto-gallery-"); err != nil {
		closeEnv()
		return nil, nil, fmt.Errorf("temp directory: %w", err)
	}
	secret, err := throwawaySecret()
	if err != nil {
		closeEnv()
		return nil, nil, err
	}
	for _, kv := range [][2]string{
		{"DATABASE_URL", e.dsn},
		{"DATABASE_DIRECT_URL", ""},
		{"HATAMOTO_DATA", e.tmp + "/data"},
		{"MEDIA_UPLOAD_DIR", e.tmp + "/media"},
		{"PUBLIC_BASE_URL", baseURL},
		{"HATAMOTO_WORKER", "off"},
		{"ENVIRONMENT", "development"},
		{"HATAMOTO_DEMO", ""},
		{secretEnv, secret},
	} {
		if err := e.setenv(kv[0], kv[1]); err != nil {
			closeEnv()
			return nil, nil, err
		}
	}
	return e, closeEnv, nil
}

// checkPGURLQuery refuses libpq keywords that override the database in the URL path, because the
// throwaway DSN only replaces the path: a "dbname" in the query would send the build to that
// database instead.
func checkPGURLQuery(u *url.URL) error {
	for k := range u.Query() {
		switch strings.ToLower(k) {
		case "dbname", "database", "service":
			return fmt.Errorf("%s must not set %q in its query: the build chooses the database", galleryPGEnv, k)
		}
	}
	return nil
}

// throwawaySecret returns a fresh random server secret. The site renders public pages, so it
// must never sign with the secret of a real install on the same host.
func throwawaySecret() (string, error) {
	var s [32]byte
	if _, err := rand.Read(s[:]); err != nil {
		return "", fmt.Errorf("random secret: %w", err)
	}
	return hex.EncodeToString(s[:]), nil
}

// sameDatabase reports whether two Postgres URLs name the same database on the same host.
func sameDatabase(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	ua, errA := url.Parse(a)
	ub, errB := url.Parse(b)
	if errA != nil || errB != nil {
		return false
	}
	return strings.EqualFold(ua.Host, ub.Host) && strings.Trim(ua.Path, "/") == strings.Trim(ub.Path, "/")
}

func (e *galleryEnv) migrate(ctx context.Context) error {
	cfg, err := pgxpool.ParseConfig(e.dsn)
	if err != nil {
		return fmt.Errorf("throwaway database URL: %w", err)
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return fmt.Errorf("connect to throwaway database: %w", err)
	}
	defer pool.Close()
	if err := migrateUp(ctx, pool, slog.New(slog.DiscardHandler)); err != nil {
		return fmt.Errorf("migrate throwaway database: %w", err)
	}
	return nil
}

// setenv sets key (unsetting it for "") and remembers the old value for close. HATAMOTO_DEMO and
// DATABASE_DIRECT_URL are unset, not emptied: the config reads them with different rules.
func (e *galleryEnv) setenv(key, val string) error {
	old, had := os.LookupEnv(key)
	e.restore = append(e.restore, savedEnv{key, old, had})
	if val == "" {
		return os.Unsetenv(key)
	}
	return os.Setenv(key, val)
}

// close drops the database, removes the temp directories and restores the environment. It uses
// a fresh context because the build context may already be spent.
func (e *galleryEnv) close() {
	for i := len(e.restore) - 1; i >= 0; i-- {
		r := e.restore[i]
		if r.set {
			_ = os.Setenv(r.key, r.val)
		} else {
			_ = os.Unsetenv(r.key)
		}
	}
	e.restore = nil
	if e.tmp != "" {
		_ = os.RemoveAll(e.tmp)
	}
	if e.admin != nil {
		ctx := context.WithoutCancel(context.Background())
		_, _ = e.admin.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{e.dbName}.Sanitize()+" WITH (FORCE)")
		_ = e.admin.Close(ctx)
		e.admin = nil
	}
}

// installTheme installs raw as a dev package and activates it.
func installTheme(ctx context.Context, m *packages.Manager, raw []byte) (*packages.Installed, error) {
	inst, err := m.Install(ctx, raw, packages.InstallRequest{Source: packages.SourceDev})
	if err != nil {
		return nil, fmt.Errorf("install theme: %w", err)
	}
	if inst.Kind != packages.KindTheme {
		return nil, fmt.Errorf("package %s is a %s, not a theme", inst.Name, inst.Kind)
	}
	if err := m.Activate(ctx, inst.Name, false); err != nil {
		return nil, fmt.Errorf("activate theme: %w", err)
	}
	return inst, nil
}

// newGalleryServer is the one-shot setup of `static export`: the admin address and cookie names
// are resolved without writing, and the server is returned without being started, so there is no
// listener and no worker. The caller closes the database.
func newGalleryServer(ctx context.Context, logger *slog.Logger) (*server.Server, *database.DB, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, nil, fmt.Errorf("load configuration: %w", err)
	}
	cfg.Server.EnableWorker = false
	if err := cfg.Validate(); err != nil {
		return nil, nil, fmt.Errorf("invalid configuration: %w", err)
	}
	db, err := database.New(ctx, cfg.Database)
	if err != nil {
		return nil, nil, fmt.Errorf("connect to database: %w", err)
	}
	admin, err := staticAdminPath(ctx, cfg, adminpath.NewStore(db.Pool()))
	if err == nil {
		cfg.Admin.Resolved = admin
		err = config.CheckPrefixAgainstAdmin(cfg.PublicSite.APIPrefix, admin)
	}
	if err != nil {
		db.Close()
		return nil, nil, err
	}
	useNeutralCookieNames(cfg.AdminCookieSecure)
	return server.New(cfg, db, logger), db, nil
}
