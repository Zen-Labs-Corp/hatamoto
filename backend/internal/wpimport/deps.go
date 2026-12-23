package wpimport

import (
	"context"
	"log/slog"

	"hatamoto.dev/core/internal/comment"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/person"
	"hatamoto.dev/core/internal/redirect"
	"hatamoto.dev/core/internal/seo"
	"hatamoto.dev/core/internal/siteconfig"
	"hatamoto.dev/core/internal/taxonomy"
)

// Deps are the Hatamoto services the importer writes through, built the same
// way the server builds them so an import and an editor save behave alike.
type Deps struct {
	DB         *database.DB
	Entities   *entity.Service
	SchemaRepo entity.SchemaRepository
	Media      *media.Service
	Taxonomy   *taxonomy.Service
	TermRepo   taxonomy.Repository
	Menus      *menu.Service
	People     *person.Store
	Redirects  *redirect.Service
	Site       *siteconfig.Store
	SEO        *seo.Store
	Comments   *comment.Importer // nil without a server secret: comments are not imported
	Forms      *form.Service     // nil: Contact Form 7 forms are not imported (warning)
	Logger     *slog.Logger
}

// DepsConfig is the media storage configuration.
type DepsConfig struct {
	MediaDir     string
	MediaBaseURL string
	MediaMaxMB   int
	MediaMaxAVMB int // MEDIA_MAX_AV_MB; 0 = default
	// Store holds the media bytes; nil = local disk under MediaDir.
	Store media.BlobStore
	// Secret is the server secret the comment hashes and sealed emails derive from.
	Secret string
}

// NewDeps wires the services over db. Call Close when done.
func NewDeps(db *database.DB, cfg DepsConfig, logger *slog.Logger) *Deps {
	schemaRepo := entity.NewPostgresSchemaRepository(db)
	ents := entity.NewService(schemaRepo, entity.NewPostgresEntityRepository(db), logger)
	ents.SetBylines(person.NewByline(db.Pool()))
	site := siteconfig.NewStore(db, logger)
	// {year}/{month}/{day} tokens are read in the site time zone, as the server does.
	ents.URLRegistry().SetTimezone(func(ctx context.Context) string {
		if c, err := site.Get(ctx); err == nil {
			return c.Timezone
		}
		return ""
	})
	// The public locale set and the shared-type default, as the server wires them.
	ents.URLRegistry().SetLocales(site.LocaleSource())
	mc := media.DefaultConfig()
	if cfg.MediaDir != "" {
		mc.UploadDir = cfg.MediaDir
	}
	if cfg.MediaBaseURL != "" {
		mc.BaseURL = cfg.MediaBaseURL
	}
	mc.SetHostLimits(cfg.MediaMaxMB, cfg.MediaMaxAVMB)
	mc.Store = cfg.Store
	termRepo := taxonomy.NewPostgresRepository(db)
	var comments *comment.Importer
	if cfg.Secret != "" {
		comments = comment.NewImporter(db, cfg.Secret)
	}
	mediaSvc := media.NewService(media.NewPostgresRepository(db), mc, logger)
	mediaSvc.SetLimitSource(media.OverridesFrom(site.MediaLimits))
	return &Deps{
		Comments: comments,
		Forms:    form.NewService(form.NewPostgresRepository(db), logger),
		DB:       db, Entities: ents, SchemaRepo: schemaRepo,
		Media:    mediaSvc,
		Taxonomy: taxonomy.NewService(termRepo, logger), TermRepo: termRepo,
		Menus:  menu.NewService(menu.NewPostgresRepository(db), logger),
		People: person.NewPoolStore(db.Pool()), Redirects: redirect.NewService(db, logger), Site: site, SEO: seo.NewStore(db.Pool()), Logger: logger,
	}
}

// Close stops the background work of the redirect service.
func (d *Deps) Close() { d.Redirects.Close() }
