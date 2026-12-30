package kit

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"hatamoto.dev/core/internal/comment"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/pluginhost"
	"hatamoto.dev/core/internal/plugmanifest"
	"hatamoto.dev/core/internal/siteaccess"
	"hatamoto.dev/core/internal/siteconfig"
	"hatamoto.dev/sdk"
)

// Services are the real services Wire adapts.
type Services struct {
	Manager  *packages.Manager
	Entities *entity.Service
	Menus    *menu.Service
	Forms    *form.Service
	Site     *siteconfig.Store
	Comments *comment.Service
	// SchemaComments is nil when the site cannot write comment settings.
	SchemaComments SchemaComments
	// PluginSettings is nil when the site cannot store plugin settings (a kit
	// with plugin_settings is refused).
	PluginSettings *pluginhost.SettingsStore
	Pool           *pgxpool.Pool
	// Address returns the site address ("" when none is set).
	Address func(ctx context.Context) string
	Log     *slog.Logger
}

// Wire adapts the services to Deps. The adapters only translate calls.
func Wire(s Services) Deps {
	return Deps{
		Packages:       packagesAdapter{m: s.Manager},
		Schemas:        schemasAdapter{Service: s.Entities, pool: s.Pool},
		Pages:          pagesAdapter{e: s.Entities},
		Menus:          s.Menus,
		Forms:          formsOrNil(s.Forms),
		ThemeSettings:  themeSettingsAdapter{m: s.Manager},
		PluginSettings: pluginSettingsOrNil(s.Manager, s.PluginSettings),
		Site:           siteAdapter{site: s.Site, entities: s.Entities, address: s.Address},
		Comments:       commentsAdapter{c: s.Comments},
		SchemaComments: s.SchemaComments,
		Applied:        AppliedStore{Pool: s.Pool},
		Log:            s.Log,
	}
}

// formsOrNil keeps a nil *form.Service from becoming a non-nil interface.
func formsOrNil(f *form.Service) Forms {
	if f == nil {
		return nil
	}
	return f
}

// pluginSettingsOrNil keeps a nil *pluginhost.SettingsStore from becoming a
// non-nil interface.
func pluginSettingsOrNil(m *packages.Manager, st *pluginhost.SettingsStore) PluginSettings {
	if st == nil {
		return nil
	}
	return pluginSettingsAdapter{m: m, st: st}
}

// Available lists the kits the registry offers.
func Available(ctx context.Context, d Deps) ([]packages.Entry, error) {
	idx, err := d.Packages.Registry(ctx)
	if err != nil {
		return nil, err
	}
	var out []packages.Entry
	for _, e := range idx.Packages {
		if e.Kind == packages.KindKit {
			out = append(out, e)
		}
	}
	return out, nil
}

type pluginSettingsAdapter struct {
	m  *packages.Manager
	st *pluginhost.SettingsStore
}

func (a pluginSettingsAdapter) StoredPluginSettings(ctx context.Context, plugin string) (map[string]any, error) {
	raw, unreadable, err := a.st.GetChecked(ctx, plugin)
	if err != nil {
		return nil, err
	}
	if len(unreadable) > 0 {
		return nil, ErrSettingsUnreadable
	}
	return decodeSettings(raw)
}

// decodeSettings reads a stored settings object keeping numbers as raw text,
// so writing the object back does not round integers the kit never touched.
func decodeSettings(raw []byte) (map[string]any, error) {
	out := map[string]any{}
	if err := jsonx.Unmarshal(raw, &out, jsonx.ExactNumbers); err != nil {
		return nil, err
	}
	if out == nil {
		out = map[string]any{}
	}
	return out, nil
}

// SavePluginSettings validates against the installed plugin's schema (a kept
// older plugin may differ from the registry's) the way the Settings tab does.
func (a pluginSettingsAdapter) SavePluginSettings(ctx context.Context, plugin string, values map[string]any) ([]pluginhost.FieldError, error) {
	row, err := a.m.Store().Get(ctx, packages.KindPlugin, plugin)
	if err != nil {
		return nil, err
	}
	var man sdk.Manifest
	if err := plugmanifest.Decode(row.Manifest, &man); err != nil {
		return nil, err
	}
	if len(man.SettingsSchema) == 0 {
		return []pluginhost.FieldError{{Path: "/", Message: "the installed plugin declares no settings"}}, nil
	}
	body, err := jsonx.Marshal(values)
	if err != nil {
		return nil, err
	}
	old, err := a.st.Get(ctx, plugin)
	if err != nil {
		return nil, err
	}
	merged := pluginhost.PreserveWriteOnly(man.SettingsSchema, old, body)
	compiled, err := pluginhost.CompileSchema(man.SettingsSchema)
	if err != nil {
		return []pluginhost.FieldError{{Path: "/", Message: "the installed plugin's settings schema is invalid"}}, nil
	}
	if fields := pluginhost.Validate(compiled, pluginhost.MergeDefaults(man.SettingsSchema, merged)); len(fields) > 0 {
		return fields, nil
	}
	return nil, a.st.Put(ctx, plugin, man.SettingsSchema, merged)
}

type themeSettingsAdapter struct{ m *packages.Manager }

func (a themeSettingsAdapter) StoredThemeSettings(ctx context.Context, theme string) (map[string]any, error) {
	raw, err := a.m.Store().ThemeSettings(ctx, theme)
	if err != nil {
		return nil, err
	}
	return decodeSettings(raw)
}

func (a themeSettingsAdapter) SaveThemeSettings(ctx context.Context, theme string, values map[string]any) ([]pluginhost.FieldError, error) {
	schema, err := a.m.ThemeSettingsSchema(ctx, theme)
	if err != nil {
		return nil, err
	}
	if len(schema) == 0 {
		// An installed (kept) older theme may declare no settings: a note, not an error.
		return []pluginhost.FieldError{{Path: "/", Message: "the installed theme declares no settings"}}, nil
	}
	return a.m.SaveThemeSettings(ctx, theme, values)
}

type packagesAdapter struct{ m *packages.Manager }

func (a packagesAdapter) Registry(ctx context.Context) (*packages.Index, error) {
	if a.m.Registry == nil {
		return nil, packages.ErrRegistryOff
	}
	return a.m.Registry.Fetch(ctx)
}

func (a packagesAdapter) Fetch(ctx context.Context, kind packages.Kind, name, version string) ([]byte, error) {
	return a.m.FetchVersionFromRegistry(ctx, kind, name, version)
}

func (a packagesAdapter) Installed(ctx context.Context, kind packages.Kind, name string) (string, bool, error) {
	row, err := a.m.Store().Get(ctx, kind, name)
	if errors.Is(err, packages.ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return row.Version, true, nil
}

func (a packagesAdapter) Install(ctx context.Context, raw []byte, grant []string) error {
	if grant == nil {
		grant = []string{}
	}
	_, err := a.m.Install(ctx, raw, packages.InstallRequest{Source: packages.SourceRegistry, Grant: grant})
	return err
}

func (a packagesAdapter) ActiveTheme(ctx context.Context) (string, error) {
	cfg, err := a.m.Store().Config(ctx)
	return cfg.ActiveTheme, err
}

func (a packagesAdapter) ActiveThemeLocations(ctx context.Context) ([]string, error) {
	name, err := a.ActiveTheme(ctx)
	if err != nil || name == "" || name == packages.DefaultTheme {
		return nil, err
	}
	p, _, err := a.m.Store().Load(ctx, packages.KindTheme, name)
	if err != nil {
		return nil, err
	}
	return themeLocations(p), nil
}

func (a packagesAdapter) Activate(ctx context.Context, name string) error {
	return a.m.Activate(ctx, name, false)
}

// schemasAdapter embeds the entity service for the three content type calls and
// adds the origin lookup, which the service does not expose.
type schemasAdapter struct {
	*entity.Service
	pool *pgxpool.Pool
}

func (a schemasAdapter) SchemaOrigin(ctx context.Context, slug string) (string, error) {
	var origin string
	err := a.pool.QueryRow(ctx, `SELECT COALESCE(origin_plugin, '') FROM hatamoto_entity_schemas WHERE slug = $1`, slug).Scan(&origin)
	return origin, err
}

type pagesAdapter struct{ e *entity.Service }

func (a pagesAdapter) GetPage(ctx context.Context, parent *uuid.UUID, schemaSlug, slug string) (*entity.Entity, error) {
	e, err := a.e.GetEntityByParentSlug(ctx, parent, slug, schemaSlug)
	if errors.Is(err, entity.ErrEntityNotFound) {
		return nil, nil
	}
	return e, err
}

func (a pagesAdapter) CreatePublished(ctx context.Context, in *entity.CreateEntityInput, by *uuid.UUID) (*entity.Entity, error) {
	e, err := a.e.CreateEntity(ctx, by, in)
	if err != nil {
		return nil, err
	}
	return a.e.UpdateEntityStatus(ctx, e.ID, by, entity.StatusPublished)
}

func (a pagesAdapter) ReplacePage(ctx context.Context, id uuid.UUID, version int, name string, attrs jsontext.Value, by *uuid.UUID) (*entity.Entity, error) {
	return a.e.UpdateEntity(ctx, id, by, &entity.UpdateEntityInput{Name: &name, Attributes: &attrs, ExpectedVersion: &version})
}

type siteAdapter struct {
	site     *siteconfig.Store
	entities *entity.Service
	address  func(ctx context.Context) string
}

// Homepage is the page the site serves at "/": the one set in the site
// settings, else the page with the slug "home", as the public site resolves it
// (a fresh site has no explicit homepage and serves its first-boot "home" page).
func (a siteAdapter) Homepage(ctx context.Context) (*entity.Entity, error) {
	cfg, err := a.site.Get(ctx)
	if err != nil {
		return nil, err
	}
	if cfg.HomepageEntityID == uuid.Nil {
		e, err := a.entities.GetEntityBySlug(ctx, "home")
		if errors.Is(err, entity.ErrEntityNotFound) || (err == nil && e.Status != entity.StatusPublished) {
			return nil, nil
		}
		return e, err
	}
	e, err := a.entities.GetEntity(ctx, cfg.HomepageEntityID)
	if errors.Is(err, entity.ErrEntityNotFound) {
		return nil, nil
	}
	return e, err
}

func (a siteAdapter) SetHomepage(ctx context.Context, id uuid.UUID) error {
	_, err := a.site.Update(ctx, siteconfig.UpdateInput{HomepageEntityID: &id})
	return err
}

func (a siteAdapter) AgeConfirmOn(ctx context.Context) (bool, error) {
	if a.site == nil {
		return false, nil
	}
	cfg, err := a.site.Get(ctx)
	if err != nil {
		return false, err
	}
	return siteaccess.ParseAge(cfg.ThemeExtra).On, nil
}

func (a siteAdapter) Address(ctx context.Context) string {
	if a.address == nil {
		return ""
	}
	return a.address(ctx)
}

type commentsAdapter struct{ c *comment.Service }

func (a commentsAdapter) Enabled(ctx context.Context) (bool, error) {
	s, err := a.c.Settings(ctx)
	return s.Enabled, err
}
