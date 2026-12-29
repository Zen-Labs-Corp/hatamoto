package admin

import (
	"context"
	"encoding/json/jsontext"
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/person"
	"hatamoto.dev/core/internal/recovery"
	"hatamoto.dev/core/internal/refindex"
	"hatamoto.dev/core/internal/render"
	"hatamoto.dev/core/internal/schemaimpact"
	"hatamoto.dev/core/internal/sectiontemplate"
	"hatamoto.dev/core/internal/taxonomy"
)

// EntityStore is entity.Service as the entity and schema screens use it.
type EntityStore interface {
	ListSchemas(ctx context.Context) ([]*entity.EntitySchema, error)
	GetSchema(ctx context.Context, id uuid.UUID) (*entity.EntitySchema, error)
	CreateSchema(ctx context.Context, in *entity.CreateSchemaInput) (*entity.EntitySchema, error)
	UpdateSchema(ctx context.Context, id uuid.UUID, in *entity.UpdateSchemaInput) (*entity.EntitySchema, error)
	DeleteSchema(ctx context.Context, id uuid.UUID) error

	GetEntity(ctx context.Context, id uuid.UUID) (*entity.Entity, error)
	// GetEntityBySlug finds the entity with the slug, or entity.ErrEntityNotFound.
	GetEntityBySlug(ctx context.Context, slug string) (*entity.Entity, error)
	CreateEntity(ctx context.Context, userID *uuid.UUID, in *entity.CreateEntityInput) (*entity.Entity, error)
	UpdateEntity(ctx context.Context, id uuid.UUID, userID *uuid.UUID, in *entity.UpdateEntityInput) (*entity.Entity, error)
	UpdateEntityStatus(ctx context.Context, id uuid.UUID, userID *uuid.UUID, status entity.EntityStatus) (*entity.Entity, error)
	ScheduleEntity(ctx context.Context, id uuid.UUID, userID *uuid.UUID, at time.Time) (*entity.Entity, error)
	DeleteEntity(ctx context.Context, id uuid.UUID) error
	// MoveEntity and OrderRows serve the Order page.
	MoveEntity(ctx context.Context, id uuid.UUID, userID *uuid.UUID, in entity.MoveInput) (*entity.MoveResult, error)
	OrderRows(ctx context.Context, schemaID uuid.UUID, locale string) ([]*entity.Entity, error)
	ListEntitiesWithOffset(ctx context.Context, f *entity.ListEntitiesFilter, p *entity.OffsetPage) (*entity.OffsetPagedResult[*entity.Entity], error)
	CountEntitiesBySchemaStatus(ctx context.Context) ([]entity.SchemaStatusCount, error)
	CountEntitiesByParent(ctx context.Context, limit int) ([]entity.ParentCount, error)
	CountEntityChildren(ctx context.Context, parentIDs []uuid.UUID) (map[uuid.UUID]int, error)
	// RefUsers lists what embeds a block (a block's usage list).
	RefUsers(ctx context.Context, blockID uuid.UUID, limit int) (users []entity.RefUser, capped bool, err error)

	ListVersions(ctx context.Context, id uuid.UUID, limit int) ([]*entity.EntityVersion, error)
	GetVersion(ctx context.Context, id uuid.UUID, version int) (*entity.EntityVersion, error)
	RestoreVersion(ctx context.Context, id uuid.UUID, userID *uuid.UUID, version int) (*entity.Entity, error)
}

// GroupStore is entity.GroupStore as the Translations screens use it.
type GroupStore interface {
	Members(ctx context.Context, id uuid.UUID) ([]entity.Member, error)
	LinkCandidates(ctx context.Context, id uuid.UUID, q string, limit int) ([]entity.Candidate, error)
	Link(ctx context.Context, ids ...uuid.UUID) (uuid.UUID, error)
	Unlink(ctx context.Context, id uuid.UUID) error
	SetOriginal(ctx context.Context, id uuid.UUID) error
}

// EntityCopier is entity.CopyService as the Create copy screens use it.
type EntityCopier interface {
	CreateCopy(ctx context.Context, userID, srcID uuid.UUID, o entity.CopyOptions) (*entity.Entity, error)
	MissingParents(ctx context.Context, srcID uuid.UUID, locale string) ([]entity.MissingParent, error)
}

// EntityDuplicator is entity.Duplicator as the Duplicate action uses it.
type EntityDuplicator interface {
	Duplicate(ctx context.Context, userID, srcID uuid.UUID) (*entity.Entity, error)
}

// EntityImporter is entity.Service.Import as the CSV import wizard uses it.
type EntityImporter interface {
	Import(ctx context.Context, actor *uuid.UUID, batch entity.ImportBatch) (*entity.ImportResult, error)
}

// EntityOwnership is changeset.OwnershipService as the entity editors use it:
// who owns a page, and the hand-back to the plugin that imported it.
type EntityOwnership interface {
	Get(ctx context.Context, id uuid.UUID) (*changeset.Ownership, error)
	HandBack(ctx context.Context, id uuid.UUID) (plugin string, err error)
}

// TermGrouper is the locale and translation links of terms, with creating a
// term copy, as the term page uses them. Admin-only: nothing public reads it.
type TermGrouper interface {
	Locale(ctx context.Context, id uuid.UUID) (string, error)
	SetLocale(ctx context.Context, id uuid.UUID, locale string) error
	Members(ctx context.Context, id uuid.UUID) ([]taxonomy.TermMember, error)
	Candidates(ctx context.Context, id uuid.UUID, q string, limit int) ([]taxonomy.TermMember, error)
	Link(ctx context.Context, ids ...uuid.UUID) (uuid.UUID, error)
	Unlink(ctx context.Context, id uuid.UUID) error
	CreateTermCopy(ctx context.Context, srcID uuid.UUID, locale, name, slug string) (*taxonomy.Term, error)
}

// TermStore is taxonomy.Service as the taxonomy screens and the term picker use it.
type TermStore interface {
	ListTerms(ctx context.Context, kind, search string, page, perPage int) (*taxonomy.TermListResult, error)
	GetTerm(ctx context.Context, id uuid.UUID) (*taxonomy.Term, error)
	CreateTerm(ctx context.Context, in taxonomy.CreateTermInput) (*taxonomy.Term, error)
	UpdateTerm(ctx context.Context, in taxonomy.UpdateTermInput) (*taxonomy.Term, error)
	DeleteTerm(ctx context.Context, id uuid.UUID) error
	MergeTerms(ctx context.Context, from, into uuid.UUID) error
	MoveTerm(ctx context.Context, id uuid.UUID, in taxonomy.MoveInput) (*taxonomy.MoveResult, error)
	ListTermsForEntity(ctx context.Context, entityID uuid.UUID) ([]*taxonomy.Term, error)
	ReplaceEntityTerms(ctx context.Context, entityID uuid.UUID, termIDs []uuid.UUID) error
}

// MediaStore is media.Service as the library and the picker use it.
type MediaStore interface {
	Upload(ctx context.Context, userID *uuid.UUID, file io.Reader, filename, mimeType string, size int64) (*media.Media, error)
	// UploadInFolder stores the file in folder; a private folder keeps it in private storage.
	UploadInFolder(ctx context.Context, userID *uuid.UUID, file io.Reader, filename, folder string, fileSize int64) (*media.Media, error)
	Get(ctx context.Context, id uuid.UUID) (*media.Media, error)
	List(ctx context.Context, f *media.ListMediaFilter, limit, offset int) (*media.PagedResult, error)
	Update(ctx context.Context, id uuid.UUID, in *media.UpdateMediaInput) (*media.Media, error)
	Delete(ctx context.Context, id uuid.UUID) error
	Folders(ctx context.Context) ([]media.FolderCount, error)
	Replace(ctx context.Context, id uuid.UUID, file io.Reader, filename string, size int64) (*media.Media, error)
	Usage(ctx context.Context, m *media.Media) ([]media.Usage, error)
	Config() media.Config                    // host ceilings (transport body caps)
	Limits(ctx context.Context) media.Config // effective limits for this request
	// PrivateAvailable is nil when private folders can be used, else why not.
	PrivateAvailable() error
	// SetFolderPrivate turns a folder private (or public) and moves its files within budget.
	SetFolderPrivate(ctx context.Context, folder string, private bool, by *uuid.UUID, budget time.Duration) (media.MoveResult, error)
	// FolderUsage lists the pages that use the files of a folder (at most limit) and the total found.
	FolderUsage(ctx context.Context, folder string, limit int) ([]media.Usage, int, error)
}

// AuthorStore feeds the author picker: the people a byline can credit, and the
// resolver behind "Or add a new author". A name that is the site organisation
// resolves to Org, never to a person.
type AuthorStore interface {
	List(ctx context.Context) ([]*person.Person, error)
	Resolve(ctx context.Context, name string) (entity.Byline, error)
}

// ThemeSection is one section type of the active theme: what the page editor
// offers in "Add section" and builds the section form from.
type ThemeSection struct {
	Type, Title, Description string
	Schema                   jsontext.Value
}

// TemplateStore is sectiontemplate.Service as the page editor uses it: saving a
// section as a template and inserting one.
type TemplateStore interface {
	List(ctx context.Context, f *sectiontemplate.ListFilter, limit, offset int) (*sectiontemplate.ListResult, error)
	Get(ctx context.Context, id uuid.UUID) (*sectiontemplate.SectionTemplate, error)
	Create(ctx context.Context, userID *uuid.UUID, in *sectiontemplate.CreateInput) (*sectiontemplate.SectionTemplate, error)
	RecordUsage(ctx context.Context, id uuid.UUID) error
}

// AccessOption is one thing an access provider lets an editor require of a
// reader: a level (members, paid or tiers), the tier slug of a tier item, and
// the label to show.
type AccessOption struct{ Level, Tier, Label string }

// MediaAccessStore reads and sets the access level of a media item. OffSite
// reports that files are served from another address, where a gated level
// cannot be enforced.
type MediaAccessStore interface {
	Get(ctx context.Context, id uuid.UUID) (entity.Access, error)
	Set(ctx context.Context, id uuid.UUID, a entity.Access) error
	OffSite() bool
}

// AccessOptions are the options of the access provider. The editor adds Public.
type AccessOptions struct{ Options []AccessOption }

// EntryRefStore is refindex.Store as the entry editors use it: where an entry
// is used. Nil hides the Used in card and the delete and unpublish warnings.
type EntryRefStore interface {
	Uses(ctx context.Context, target uuid.UUID, limit int) ([]refindex.UseView, int, error)
	CountByTargets(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]int, error)
}

// ContentDeps are the services behind the entity, schema, taxonomy and media
// screens. Any may be nil only in route-table builds.
type ContentDeps struct {
	Entities EntityStore
	// SchemaImpact reports what installed plugins and templates use a type,
	// and what a proposed schema (empty: none) would break; renames maps old
	// field names to new ones. Nil hides the Used by card. The save gate of a
	// breaking change still runs, from the field diff alone.
	SchemaImpact func(ctx context.Context, cur *entity.EntitySchema, proposed jsontext.Value, renames map[string]string) (*schemaimpact.Report, error)
	// Unpublish stores the scheduled unpublish of an entity. Nil hides the
	// Unpublish at fields.
	Unpublish UnpublishStore
	// PreviewLinks makes, lists and revokes shared draft preview links. Nil
	// hides the Share preview page and its links.
	PreviewLinks PreviewLinkStore
	// Groups links the translated copies of an entry. Nil hides the
	// Translations tab and page.
	Groups GroupStore
	// Copier creates linked copies in other locales. Nil turns Create copy
	// off everywhere (dialog, bulk, Start with).
	Copier EntityCopier
	// Duplicator copies an entry into a new draft. Nil turns Duplicate off.
	Duplicator EntityDuplicator
	// EntityImport stores the rows of the CSV import. Nil turns the CSV import off.
	EntityImport EntityImporter
	// CSVSpoolDir keeps uploaded CSV files between the wizard steps. Empty
	// turns the CSV import off.
	CSVSpoolDir string
	// Ownership shows which plugin tracks a page and hands a page back to it.
	// Nil hides the ownership card and turns the hand-back off.
	Ownership EntityOwnership
	// EntryRefs lists where an entry is used. Nil hides the Used in card and
	// the usage warnings of the save, unpublish and delete confirmations.
	EntryRefs EntryRefStore
	// TermGroups gives terms a locale and translated copies. Nil hides the
	// term page's Locale and copies.
	TermGroups TermGrouper
	Terms      TermStore
	Media      MediaStore
	// PrivateMediaLink is a short-lived /-/pm/ address of a private file, for
	// previews and downloads in the admin. Nil hides those previews.
	PrivateMediaLink func(id uuid.UUID, size string, download bool) (string, error)
	Authors          AuthorStore
	// MediaAccess reads and sets a media item's access level. Nil hides the
	// "Who can open this file" select.
	MediaAccess MediaAccessStore
	// AccessOptions asks the access provider what an entry may require of its
	// readers. It reports false without a provider or when the provider does not
	// answer. Nil hides the choices: the editor then keeps the stored access.
	AccessOptions func(ctx context.Context) (AccessOptions, bool)
	// PublicPath is the public URL path of an entity ("" when unknown).
	PublicPath func(ctx context.Context, e *entity.Entity) string
	// PublicPaths is PublicPath for many entities of one schema at once (one
	// ancestor query for all of rows, none without nested URLs). routable is
	// false, with nil paths, when the schema has no public URL; rows may be nil
	// to ask only that. Nil falls back to PublicPath per entity.
	PublicPaths func(ctx context.Context, sc *entity.EntitySchema, rows []*entity.Entity) (paths []string, routable bool)
	// Theme lists the active theme's section types; nil (or empty) when page
	// rendering is off, which leaves the page editor without "Add section" and
	// without a preview.
	Theme func() []ThemeSection
	// MenuTheme is what the active theme declares for menu items (styles,
	// colours, badges, icons, class suggestions). Nil, or a zero value, leaves
	// the menu editor with only the class and advanced fields.
	MenuTheme func() render.MenuDecl
	// MenuLocations is the active theme's title and the menu locations it
	// declares (theme.json "menus"). Nil leaves only the core locations.
	// SeedNewSiteMenus gives a new site its Header and Footer menus (minus the
	// locations the active theme seeds itself). Setup calls it once, before the
	// content choice; an error is logged and never blocks setup. Nil skips it.
	SeedNewSiteMenus func(ctx context.Context) error
	MenuLocations    func() (themeTitle string, locs []menu.DeclLocation)
	// MenuPreview renders the unsaved menu m, shown at location, inside the
	// site's page as a full HTML document with the Content-Security-Policy to
	// serve it under. It returns ErrMenuPreviewOff when rendering is off. Nil
	// turns the menu preview off.
	MenuPreview func(r *http.Request, location string, m *menu.Menu) (html []byte, csp string, err error)
	// Preview renders unsaved attributes: it answers a POST with the JSON body
	// of /api/v1/render/preview (entity_id, schema, attributes, path, canvas)
	// with the full HTML document. Nil turns the live preview off.
	Preview http.Handler
	// RenderNodes applies builder ops to a draft page doc and renders node
	// fragments for the canvas: it answers a POST with the JSON body of the
	// node render request (the preview body plus ops, render, css, seq).
	// Nil turns the in-place canvas patching off (the editor reloads the frame).
	RenderNodes http.Handler
	// Templates are the section templates; nil hides saving and inserting them.
	Templates TemplateStore
	// Crawlers reads AI-crawler activity for the blog editor's "AI crawlers"
	// card; nil hides the card.
	Crawlers CrawlerStore
	// Recovery keeps the unsaved work of a published post or page per user, so
	// it can be offered back after a closed tab. Nil turns recovery copies
	// off: the routes answer 204 and the editors get no copy.
	Recovery RecoveryStore
}

// RecoveryCopy is one saved recovery copy (see internal/recovery).
type RecoveryCopy = recovery.Copy

// RecoveryStore keeps recovery copies, one per (user, entity).
type RecoveryStore interface {
	Put(ctx context.Context, user, entity uuid.UUID, c RecoveryCopy) error
	// Get returns nil, nil when there is no copy.
	Get(ctx context.Context, user, entity uuid.UUID) (*RecoveryCopy, error)
	Delete(ctx context.Context, user, entity uuid.UUID) error
}
