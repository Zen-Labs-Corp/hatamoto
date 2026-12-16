package gallery

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/siteconfig"
	"hatamoto.dev/core/internal/taxonomy"
)

// ServiceTarget writes a seed into a throwaway site database through the real services, so the
// server later renders it like any site. Two things the services do not do (the empty site row a first boot would create, and the
// published_at and created_at dates) are done with one statement each, as the reference seeder does. It must never be pointed
// at a site's own database: it creates the first owner and overwrites the site identity.
type ServiceTarget struct {
	DB       *database.DB
	Entities *entity.Service
	Menus    *menu.Service
	Site     *siteconfig.Store
	Terms    *taxonomy.Service
	Media    *media.Service
	Packages *packages.Manager // saves theme settings; may be nil when the seed has none
	Users    *auth.Bootstrap
	// Theme is the theme under build; settings the seed lists for other themes are ignored.
	Theme string
	Log   *slog.Logger

	mu    sync.Mutex
	owner uuid.UUID
	terms map[string]uuid.UUID
}

var _ SeedTarget = (*ServiceTarget)(nil)

// NewServiceTarget wires the services over db. Media files are stored under mediaDir.
func NewServiceTarget(ctx context.Context, db *database.DB, m *packages.Manager, theme, mediaDir string, logger *slog.Logger) (*ServiceTarget, error) {
	if logger == nil {
		logger = slog.Default()
	}
	// A migrated database has no site row; the server creates it at first boot, which a
	// build never runs, so the settings below would have nothing to update.
	if _, err := db.Pool().Exec(ctx, `INSERT INTO hatamoto_site_config (company_name) VALUES ('') ON CONFLICT (id) DO NOTHING`); err != nil {
		return nil, fmt.Errorf("create site row: %w", err)
	}
	sites := siteconfig.NewStore(db, logger)
	ents := entity.NewService(entity.NewPostgresSchemaRepository(db), entity.NewPostgresEntityRepository(db), logger)
	ents.URLRegistry().SetLocales(sites.LocaleSource())
	mc := media.DefaultConfig()
	mc.UploadDir = mediaDir
	return &ServiceTarget{
		DB: db, Entities: ents, Site: sites, Packages: m, Theme: theme, Log: logger,
		Menus: menu.NewService(menu.NewPostgresRepository(db), logger),
		Terms: taxonomy.NewService(taxonomy.NewPostgresRepository(db), logger),
		Media: media.NewService(media.NewPostgresRepository(db), mc, logger),
		Users: auth.NewBootstrap(db),
		terms: map[string]uuid.UUID{},
	}, nil
}

// CreateOwner implements SeedTarget. The owner's author profile fields are not applied in stage 1.
func (t *ServiceTarget) CreateOwner(ctx context.Context, o SeedOwner) (uuid.UUID, error) {
	password := o.Password
	if password == "" {
		// The throwaway site is never signed in to, but the service insists on a password.
		password = uuid.NewString()
	}
	u, err := t.Users.CreateFirstOwner(ctx, o.Name, o.Email, password)
	if err != nil {
		return uuid.Nil, err
	}
	t.mu.Lock()
	t.owner = u.ID
	t.mu.Unlock()
	return u.ID, nil
}

// SetSite implements SeedTarget.
func (t *ServiceTarget) SetSite(ctx context.Context, s SeedSite, homepage *uuid.UUID) error {
	lang, tz := s.Language, "UTC"
	if lang == "" {
		lang = "en"
	}
	in := siteconfig.UpdateInput{
		CompanyName: &s.Name, Tagline: &s.Tagline, Language: &lang, Timezone: &tz,
		HomepageEntityID: homepage, SetupCompleted: true,
	}
	if s.Colour != "" {
		in.PrimaryColor = &s.Colour
	}
	if hb := s.HeaderButton; hb != nil {
		if hb.Text == "" || hb.URL == "" {
			return errors.New("header_button needs text and url")
		}
		raw, err := jsonx.Marshal(map[string]siteconfig.ThemeCTA{"headerCta": {Text: hb.Text, URL: hb.URL}})
		if err != nil {
			return err
		}
		in.ThemeExtra = raw
	}
	_, err := t.Site.Update(ctx, in)
	return err
}

// UploadMedia implements SeedTarget.
func (t *ServiceTarget) UploadMedia(ctx context.Context, name string, data []byte, mime string) (string, error) {
	owner := t.ownerID()
	m, err := t.Media.Upload(ctx, &owner, bytes.NewReader(data), name, mime, int64(len(data)))
	if err != nil {
		return "", err
	}
	if m.PublicURL == nil || *m.PublicURL == "" {
		return "", errors.New("the media service returned no public URL")
	}
	return *m.PublicURL, nil
}

// CreateTerm implements SeedTarget.
func (t *ServiceTarget) CreateTerm(ctx context.Context, kind, slug, name string) (string, error) {
	term, err := t.Terms.CreateTerm(ctx, taxonomy.CreateTermInput{Kind: kind, Slug: slug, Name: name})
	if err != nil {
		return "", err
	}
	t.mu.Lock()
	t.terms[term.Kind+"/"+term.Slug] = term.ID
	t.mu.Unlock()
	return "/" + term.Kind + "/" + term.Slug, nil
}

// CreatePerson implements SeedTarget. A person's visibility follows its public attribute, so it is
// not published.
func (t *ServiceTarget) CreatePerson(ctx context.Context, p SeedPerson) (uuid.UUID, string, error) {
	attrs := map[string]any{"public": p.Public == nil || *p.Public}
	for k, v := range map[string]string{"job_title": p.JobTitle, "short_bio": p.ShortBio, "bio": p.Bio, "photo": p.Photo} {
		if v != "" {
			attrs[k] = v
		}
	}
	if p.OnTeam != nil {
		attrs["on_team"] = *p.OnTeam
	}
	e, err := t.createEntity(ctx, "person", p.Name, p.Slug, attrs, nil, false)
	if err != nil {
		return uuid.Nil, "", err
	}
	return e.ID, "/author/" + e.Slug, nil
}

// CreateEntry implements SeedTarget.
func (t *ServiceTarget) CreateEntry(ctx context.Context, in EntryInput) (uuid.UUID, string, error) {
	e, err := t.createEntity(ctx, in.Schema, in.Name, in.Slug, in.Attrs, in.BylinePerson, true)
	if err != nil {
		return uuid.Nil, "", err
	}
	if !in.PublishedAt.IsZero() {
		// The services stamp the creation time; the demo wants spread-out dates.
		err := t.DB.WithTx(database.WithSuperadmin(ctx), func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE hatamoto_entities SET published_at = $2, created_at = $2 WHERE id = $1`,
				e.ID, in.PublishedAt.UTC())
			return err
		})
		if err != nil {
			return uuid.Nil, "", fmt.Errorf("set dates of %q: %w", in.Name, err)
		}
	}
	if len(in.CategorySlugs) > 0 {
		ids := make([]uuid.UUID, 0, len(in.CategorySlugs))
		t.mu.Lock()
		for _, s := range in.CategorySlugs {
			ids = append(ids, t.terms["category/"+s])
		}
		t.mu.Unlock()
		if err := t.Terms.ReplaceEntityTerms(ctx, e.ID, ids); err != nil {
			return uuid.Nil, "", fmt.Errorf("link categories of %q: %w", in.Name, err)
		}
	}
	snap, err := t.Entities.URLRegistry().Snapshot(ctx)
	if err != nil {
		return uuid.Nil, "", err
	}
	return e.ID, snap.Public(snap.EntityPath(e, nil)), nil
}

// createEntity creates one entity of schemaSlug, published when publish is set.
func (t *ServiceTarget) createEntity(ctx context.Context, schemaSlug, name, slug string, attrs map[string]any, byline *uuid.UUID, publish bool) (*entity.Entity, error) {
	sc, err := t.Entities.GetSchemaBySlug(ctx, schemaSlug)
	if err != nil {
		return nil, fmt.Errorf("content type %q: %w", schemaSlug, err)
	}
	raw, err := jsonx.Marshal(attrs)
	if err != nil {
		return nil, err
	}
	owner := t.ownerID()
	e, err := t.Entities.CreateEntity(ctx, &owner, &entity.CreateEntityInput{
		SchemaID: sc.ID, Name: name, Slug: slug, Attributes: raw, BylinePersonID: byline,
	})
	if err != nil {
		return nil, fmt.Errorf("create %s %q: %w", schemaSlug, name, err)
	}
	if publish {
		if e, err = t.Entities.UpdateEntityStatus(ctx, e.ID, &owner, entity.StatusPublished); err != nil {
			return nil, fmt.Errorf("publish %s %q: %w", schemaSlug, name, err)
		}
	}
	e.Schema = sc
	return e, nil
}

// ArchivePath implements SeedTarget. It reads the routing snapshot, which also covers the
// built-in post archive that has no stored schema setting.
func (t *ServiceTarget) ArchivePath(ctx context.Context, schema string) (string, error) {
	snap, err := t.Entities.URLRegistry().Snapshot(ctx)
	if err != nil {
		return "", err
	}
	cfg, ok := snap.Config(schema)
	if !ok || cfg.ArchivePath == "" {
		return "", fmt.Errorf("content type %q has no archive path", schema)
	}
	return snap.Public(cfg.ArchivePath), nil
}

// BindMenu implements SeedTarget. An existing menu at the location is replaced.
func (t *ServiceTarget) BindMenu(ctx context.Context, location string, items []MenuItemInput) error {
	var flat []menu.ReplaceItem
	var add func(items []MenuItemInput, parent int)
	add = func(items []MenuItemInput, parent int) {
		for _, it := range items {
			u := it.URL
			ri := menu.ReplaceItem{Label: it.Label, LinkType: menu.LinkTypeCustom, URL: &u, Parent: parent}
			flat = append(flat, ri)
			add(it.Children, len(flat)-1)
		}
	}
	add(items, -1)
	m, created, err := t.Menus.EnsureMenuAtLocation(ctx, menu.EnsureInput{
		Name: location, Slug: location, Location: location, Items: flat,
	})
	if err != nil || created {
		return err
	}
	_, err = t.Menus.ReplaceMenu(ctx, m.ID, nil, flat)
	return err
}

// SaveThemeSettings implements SeedTarget.
func (t *ServiceTarget) SaveThemeSettings(ctx context.Context, theme string, values map[string]any) error {
	if theme != t.Theme {
		return nil
	}
	if t.Packages == nil {
		return errors.New("no package manager to save theme settings")
	}
	fields, err := t.Packages.SaveThemeSettings(ctx, theme, values)
	if err != nil {
		return err
	}
	if len(fields) > 0 {
		return fmt.Errorf("theme settings rejected: %v", fields)
	}
	return nil
}

func (t *ServiceTarget) ownerID() uuid.UUID {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.owner
}
