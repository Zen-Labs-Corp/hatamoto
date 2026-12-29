package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/pressly/goose/v3"

	"hatamoto.dev/core/internal/adminpath"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/server"
)

// inProcess is a server built for a one-shot CLI render: never Start()ed, so it has no
// listener and no worker.
type inProcess struct {
	cfg *config.Config
	db  *database.DB
	srv *server.Server
}

// openInProcess boots what a one-shot render needs: configuration, the database (never
// migrated: the schema must be the one this binary expects) and a server that renders
// through its router. The returned func closes the database.
func openInProcess(ctx context.Context, logger *slog.Logger) (*inProcess, func(), error) {
	// The worker must not start for a one-shot render.
	if err := os.Setenv("HATAMOTO_WORKER", "off"); err != nil {
		return nil, nil, err
	}
	if err := exportServerSecret(); err != nil {
		return nil, nil, err
	}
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
	ip, err := bootInProcess(ctx, cfg, db, logger)
	if err != nil {
		db.Close()
		return nil, nil, err
	}
	return ip, db.Close, nil
}

func bootInProcess(ctx context.Context, cfg *config.Config, db *database.DB, logger *slog.Logger) (*inProcess, error) {
	pool, closeDirect, err := db.Direct().Pool(ctx, 2)
	if err != nil {
		return nil, err
	}
	var pending bool
	err = withProvider(pool, func(p *goose.Provider) error {
		var herr error
		pending, herr = p.HasPending(ctx)
		return herr
	})
	closeDirect()
	if err != nil {
		return nil, fmt.Errorf("check migrations: %w", err)
	}
	if pending {
		return nil, errors.New("database schema is behind this binary: run `hatamoto migrate` first")
	}

	admin, err := staticAdminPath(ctx, cfg, adminpath.NewStore(db.Pool()))
	if err != nil {
		return nil, err
	}
	cfg.Admin.Resolved = admin
	if err := config.CheckPrefixAgainstAdmin(cfg.PublicSite.APIPrefix, admin); err != nil {
		return nil, err
	}
	useNeutralCookieNames(cfg.AdminCookieSecure)
	return &inProcess{cfg: cfg, db: db, srv: server.New(cfg, db, logger)}, nil
}
