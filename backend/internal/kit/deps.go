package kit

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"log/slog"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/comment"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/pluginhost"
)

// The interfaces below are the slices of the core services Plan and Apply
// use. Wire adapts the real services to them; the tests use in-memory fakes.

// Packages is the package manager as a kit sees it.
type Packages interface {
	Registry(ctx context.Context) (*packages.Index, error)
	// Fetch downloads one listed version of a package ("" is the newest).
	Fetch(ctx context.Context, kind packages.Kind, name, version string) ([]byte, error)
	Installed(ctx context.Context, kind packages.Kind, name string) (version string, ok bool, err error)
	// Install stores a package; grant is the permissions approved for a plugin.
	Install(ctx context.Context, raw []byte, grant []string) error
	ActiveTheme(ctx context.Context) (string, error)
	// ActiveThemeLocations lists the menu locations the active theme declares
	// beyond the core ones.
	ActiveThemeLocations(ctx context.Context) ([]string, error)
	Activate(ctx context.Context, name string) error
}

// Schemas is the content type store.
type Schemas interface {
	GetSchemaBySlug(ctx context.Context, slug string) (*entity.EntitySchema, error)
	CreateSchema(ctx context.Context, in *entity.CreateSchemaInput) (*entity.EntitySchema, error)
	UpdateSchema(ctx context.Context, id uuid.UUID, in *entity.UpdateSchemaInput) (*entity.EntitySchema, error)
	// SchemaOrigin is the plugin whose package installed the type, "" for one
	// the owner (or an earlier apply) created.
	SchemaOrigin(ctx context.Context, slug string) (string, error)
}

// Pages is the page store. GetPage looks a slug up under parent (nil = a root page)
// inside one content type and returns (nil, nil) when it is free.
type Pages interface {
	GetPage(ctx context.Context, parent *uuid.UUID, schemaSlug, slug string) (*entity.Entity, error)
	CreatePublished(ctx context.Context, in *entity.CreateEntityInput, by *uuid.UUID) (*entity.Entity, error)
	// ReplacePage rewrites the name and attributes of an existing page (the
	// untouched first-boot home a kit replaces); slug, parent and status stay.
	ReplacePage(ctx context.Context, id uuid.UUID, version int, name string, attrs jsontext.Value, by *uuid.UUID) (*entity.Entity, error)
}

// Menus is the menu store.
type Menus interface {
	GetMenuByLocation(ctx context.Context, location string) (*menu.Menu, error)
	EnsureMenuAtLocation(ctx context.Context, in menu.EnsureInput) (*menu.Menu, bool, error)
	GetMenuWithItems(ctx context.Context, menuID uuid.UUID) (*menu.Menu, error)
	ReplaceMenu(ctx context.Context, id uuid.UUID, fields *menu.UpdateMenuInput, items []menu.ReplaceItem) (*menu.Menu, error)
}

// Site is the site configuration. Homepage returns nil when none is set.
type Site interface {
	Homepage(ctx context.Context) (*entity.Entity, error)
	SetHomepage(ctx context.Context, id uuid.UUID) error
	Address(ctx context.Context) string
	// AgeConfirmOn reports whether the age confirmation gate is on.
	AgeConfirmOn(ctx context.Context) (bool, error)
}

// Comments only reads: turning comments on goes through the caller's
// callback (Options.EnableComments), never through this package.
type Comments interface {
	Enabled(ctx context.Context) (bool, error)
}

// SchemaComments is the comment settings seam of Settings > Comments > Content
// types (admin.CommentsService.SetSchemaComments). It alone validates and writes
// settings.comments.order and .policy; this package reads state and passes values.
type SchemaComments interface {
	// SchemaComments returns entity.ErrSchemaNotFound for an unknown slug.
	SchemaComments(ctx context.Context, slug string) (SchemaCommentState, error)
	// SetSchemaComments rewrites order ("" = site default) and policy, keeping every other key.
	SetSchemaComments(ctx context.Context, slug, order string, p comment.Policy) error
}

// SchemaCommentState is what the seam holds for one content type.
type SchemaCommentState struct {
	ID        string
	Builtin   bool           // a type the seam refuses (built-in, no schema-mode-builtin)
	Order     string         // "" when unset
	Policy    comment.Policy // stored policy, decoded (defaults when unset)
	HasPolicy bool           // settings.comments.policy is stored
}

// Forms creates the kit's forms through the form service (the designer's write path).
type Forms interface {
	GetFormBySlug(ctx context.Context, slug string) (*form.Form, error)
	CreateForm(ctx context.Context, in *form.CreateFormInput) (*form.Form, error)
}

// AppliedLog reads and records applied kits (AppliedStore implements it).
type AppliedLog interface {
	Get(ctx context.Context, name string) (*Applied, error)
	Record(ctx context.Context, a Applied) error
}

// ThemeSettings reads and writes a theme's stored settings (Settings > Theme).
type ThemeSettings interface {
	// StoredThemeSettings is the theme's stored settings object without the
	// schema's defaults (empty, never nil, when none is stored).
	StoredThemeSettings(ctx context.Context, theme string) (map[string]any, error)
	// SaveThemeSettings validates values against the installed theme's
	// settings_schema and stores them; problems come back as field errors.
	SaveThemeSettings(ctx context.Context, theme string, values map[string]any) ([]pluginhost.FieldError, error)
}

// ErrSettingsUnreadable is StoredPluginSettings' error when sealed values
// cannot be opened with this server secret.
var ErrSettingsUnreadable = errors.New("kit: stored plugin settings cannot be read with this server secret")

// PluginSettings reads and writes a plugin's stored settings (its Settings tab).
type PluginSettings interface {
	// StoredPluginSettings is the plugin's stored settings object without the
	// schema's defaults (empty, never nil, when none is stored).
	StoredPluginSettings(ctx context.Context, plugin string) (map[string]any, error)
	// SavePluginSettings validates values against the installed plugin's
	// settings_schema and stores them; problems come back as field errors.
	SavePluginSettings(ctx context.Context, plugin string, values map[string]any) ([]pluginhost.FieldError, error)
}

// Deps are the services Plan and Apply work on.
type Deps struct {
	Packages Packages
	Schemas  Schemas
	Pages    Pages
	Menus    Menus
	// Forms is nil when the site cannot create forms (a kit with forms is refused).
	Forms Forms
	// ThemeSettings is nil when the site cannot store theme settings (a kit
	// with theme_settings is refused).
	ThemeSettings ThemeSettings
	// PluginSettings is nil when the site cannot store plugin settings (a kit
	// with plugin_settings is refused).
	PluginSettings PluginSettings
	Site           Site
	Comments       Comments
	SchemaComments SchemaComments
	Applied        AppliedLog
	Log            *slog.Logger
}
