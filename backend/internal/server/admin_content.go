package server

import (
	"context"
	"encoding/json/jsontext"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin"
	"hatamoto.dev/core/internal/agents"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/person"
	"hatamoto.dev/core/internal/pluginhost"
	"hatamoto.dev/core/internal/pmlink"
	"hatamoto.dev/core/internal/recovery"
	"hatamoto.dev/core/internal/refindex"
	"hatamoto.dev/core/internal/render"
	"hatamoto.dev/core/internal/schemaimpact"
	"hatamoto.dev/core/internal/taxonomy"
)

// contentDeps hands the entity, schema, taxonomy and media services to the Go
// admin. Each is set only when its service exists (a typed nil would pass a
// nil check later); the route-table build has none and never serves.
func (s *Server) contentDeps() admin.ContentDeps {
	var d admin.ContentDeps
	if s.entityService != nil {
		d.Entities = s.entityService
		d.Unpublish = s.entityService
		d.EntityImport = s.entityService
		d.CSVSpoolDir = filepath.Join(os.TempDir(), "hatamoto-import") // beside the WordPress import's uploads
		d.SchemaImpact = func(ctx context.Context, cur *entity.EntitySchema, proposed jsontext.Value, renames map[string]string) (*schemaimpact.Report, error) {
			return s.schemaImpact().Impact(ctx, cur, proposed, renames)
		}
		if s.previewLinks != nil {
			d.PreviewLinks = s.previewLinks
		}
		if s.db != nil {
			d.EntryRefs = refindex.NewStore(s.db)
			repo := entity.NewPostgresPublicRepository(s.db)
			d.PublicPath = func(ctx context.Context, e *entity.Entity) string {
				return locateEntity(ctx, s.urlSnapshot(ctx), repo, e).Path
			}
			d.PublicPaths = func(ctx context.Context, sc *entity.EntitySchema, rows []*entity.Entity) ([]string, bool) {
				return publicPaths(ctx, s.urlSnapshot(ctx), repo, sc, rows)
			}
		}
	}
	if s.taxonomyService != nil {
		d.Terms = s.taxonomyService
	}
	if s.mediaService != nil {
		d.Media = s.mediaService
		if s.pmSigner != nil {
			d.PrivateMediaLink = s.adminPrivateMediaLink
		}
	}
	if s.db != nil {
		groups := entity.NewGroupStore(s.db.Pool())
		d.Groups = groups
		if s.entityService != nil && s.taxonomyService != nil && s.termGroups != nil {
			d.Copier = entity.NewCopyService(s.entityService, groups, copyTerms{tax: s.taxonomyService, groups: s.termGroups})
			d.Duplicator = entity.NewDuplicator(s.entityService, copyTerms{tax: s.taxonomyService, groups: s.termGroups})
			d.TermGroups = termGrouper{TermGroupStore: s.termGroups, svc: s.taxonomyService}
		}
		d.Ownership = &changeset.OwnershipService{DB: s.db}
		d.Authors = authorPicker{Store: s.people(), Byline: person.NewByline(s.db.Pool())}
	}
	if s.db != nil {
		d.Crawlers = agents.NewStatsRepository(s.db)
		d.Recovery = recovery.New(s.db)
	}
	if s.mediaAccess != nil {
		d.MediaAccess = s.mediaAccess
	}
	if s.sectionTemplateService != nil {
		d.Templates = s.sectionTemplateService
	}
	// The plugin runtime may be set after the admin is mounted: look it up per call.
	d.AccessOptions = func(ctx context.Context) (admin.AccessOptions, bool) {
		got, ok := pluginhost.ListAccessOptions(ctx, s.plugins, s.hooks)
		if !ok {
			return admin.AccessOptions{}, false
		}
		out := admin.AccessOptions{Options: make([]admin.AccessOption, len(got.Options))}
		for i, o := range got.Options {
			out.Options[i] = admin.AccessOption(o)
		}
		return out, true
	}
	// The page editor reads the theme and renders previews through the
	// engine, which may be set after the admin is mounted: look it up per call.
	d.Theme = func() []admin.ThemeSection {
		if s.renderEngine == nil {
			return nil
		}
		info := s.renderEngine.ThemeInfo()
		out := make([]admin.ThemeSection, 0, len(info.Sections))
		for _, sec := range info.Sections {
			out = append(out, admin.ThemeSection{Type: sec.Type, Title: sec.Title, Description: sec.Description, Schema: sec.Schema})
		}
		return out
	}
	d.MenuTheme = func() render.MenuDecl {
		if s.renderEngine == nil {
			return render.MenuDecl{}
		}
		return s.renderEngine.MenuDecl()
	}
	d.MenuLocations = func() (string, []menu.DeclLocation) {
		if s.renderEngine == nil {
			return "", nil
		}
		return s.activeThemeTitle(), s.renderEngine.MenuLocations()
	}
	d.SeedNewSiteMenus = s.SeedNewSiteMenus
	d.MenuPreview = s.renderMenuPreview
	d.Preview = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.renderEngine == nil {
			http.Error(w, "page rendering is off", http.StatusServiceUnavailable)
			return
		}
		s.newRenderAdminHandlers(s.renderEngine).handleRenderPreview(w, r)
	})
	d.RenderNodes = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.renderEngine == nil {
			http.Error(w, "page rendering is off", http.StatusServiceUnavailable)
			return
		}
		s.newRenderAdminHandlers(s.renderEngine).handleRenderNodes(w, r)
	})
	return d
}

// authorPicker is admin.AuthorStore over people: the store lists them, the
// byline resolver turns a typed name into a person or the organisation.
type authorPicker struct {
	*person.Store
	*person.Byline
}

// copyTerms is entity.CopyTerms over taxonomy: a copy takes each of its
// source's terms as that term's copy in the new locale, else the same term.
type copyTerms struct {
	tax    *taxonomy.Service
	groups *taxonomy.TermGroupStore
}

func (c copyTerms) MapTerms(ctx context.Context, entityID uuid.UUID, locale string) ([]uuid.UUID, error) {
	terms, err := c.tax.ListTermsForEntity(ctx, entityID)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(terms))
	for i, t := range terms {
		ids[i] = t.ID
	}
	return c.groups.MapForLocale(ctx, ids, locale)
}

func (c copyTerms) ReplaceEntityTerms(ctx context.Context, entityID uuid.UUID, ids []uuid.UUID) error {
	return c.tax.ReplaceEntityTerms(ctx, entityID, ids)
}

// termGrouper is admin.TermGrouper: the group store plus term copies, which
// live on the service.
type termGrouper struct {
	*taxonomy.TermGroupStore
	svc *taxonomy.Service
}

func (g termGrouper) CreateTermCopy(ctx context.Context, srcID uuid.UUID, locale, name, slug string) (*taxonomy.Term, error) {
	return g.svc.CreateTermCopy(ctx, srcID, locale, name, slug)
}

// activeThemeTitle is the active theme's name for people: "kumo-dark" is
// "Kumo Dark".
func (s *Server) activeThemeTitle() string {
	name := "default"
	if s.packages != nil {
		name = s.packages.ActiveTheme()
	}
	words := strings.Fields(strings.NewReplacer("-", " ", "_", " ").Replace(name))
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

// adminPrivateMediaLinkTTL is how long an admin page's private file links last:
// long enough for a library page left open while images load as it is scrolled.
const adminPrivateMediaLinkTTL = time.Hour

// adminPrivateMediaLink is a /-/pm/ address of a private file for the admin's
// previews and downloads.
func (s *Server) adminPrivateMediaLink(id uuid.UUID, size string, download bool) (string, error) {
	tok, err := s.pmSigner.Sign(pmlink.Claims{Kind: pmlink.KindFile, ID: id, Size: size, Download: download, Exp: time.Now().Add(adminPrivateMediaLinkTTL).Truncate(time.Second)})
	if err != nil {
		return "", err
	}
	return pmlink.Prefix + tok, nil
}
