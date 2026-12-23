package server

import (
	"context"
	"net/http"
	"os"

	"hatamoto.dev/core/internal/importjob"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/wpimport"
)

// newImportManager builds the WordPress import of the admin wizard. It writes
// through its own services (the same ones `hatamoto import wordpress` uses), so
// after a run it clears every cache the server keeps over what it wrote.
// The private-host override is not wired: the wizard cannot reach it.
//
// The key sealing stored credentials is derived from the server secret; it must
// stay stable, or every stored credential becomes unreadable (the wizard then
// asks for it again).
func (s *Server) newImportManager() *importjob.Manager {
	mc, _ := media.ConfigFromServer(s.cfg.Server, os.Getenv, s.logger) // invalid config: Store fails every call
	deps := wpimport.NewDeps(s.db, wpimport.DepsConfig{
		MediaDir: mediaDirOr(s.cfg.Server.MediaUploadDir), MediaBaseURL: s.cfg.Server.MediaBaseURL, MediaMaxMB: s.cfg.Server.MediaMaxSizeMB, MediaMaxAVMB: s.cfg.Server.MediaMaxAVMB,
		Store: mc.Store, Secret: s.cfg.Secret,
	}, s.logger)
	// The server's store is the one a save invalidates; the import's own would lag 60 s.
	if s.siteConfig != nil {
		deps.Media.SetLimitSource(media.OverridesFrom(s.siteConfig.MediaLimits))
	}
	return importjob.New(importjob.Config{
		Pool: s.db.Pool(), Sessions: s.db.Direct(), Deps: deps, Key: importjob.DeriveKey(s.cfg.Secret), Logger: s.logger, AdminPath: s.adminPathValue,
		Handler: func() http.Handler { return s.router },
		Purge: func(ctx context.Context) {
			s.entityService.URLRegistry().Invalidate()
			if s.redirectService != nil {
				s.redirectService.InvalidateCache()
			}
			if s.seoStore != nil {
				s.seoStore.Invalidate()
			}
			s.invalidateRendered(ctx)
		},
	})
}

func mediaDirOr(dir string) string {
	if dir == "" {
		return "./uploads"
	}
	return dir
}
