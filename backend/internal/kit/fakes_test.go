package kit

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/comment"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/firstboot"
	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/pluginhost"
)

// zipOf packs files into a zip.
func zipOf(t testing.TB, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func pluginZip(t testing.TB, name, version, extra string) []byte {
	perms := `"db","settings","site.scripts"`
	if strings.Contains(extra, "entity_schema") { // an entity_schema needs the matching write permission
		perms += `,"entities.write.own"`
	}
	manifest := fmt.Sprintf(`{"name":%q,"version":%q,"sdk":"^0.27","permissions":[%s]%s}`, name, version, perms, extra)
	return zipOf(t, map[string]string{"plugin.json": manifest, "plugin.wasm": "\x00asm\x01\x00\x00\x00"})
}

func themeZip(t testing.TB, name, version, menus string) []byte {
	manifest := fmt.Sprintf(`{"name":%q,"version":%q%s}`, name, version, menus)
	return zipOf(t, map[string]string{"theme.json": manifest})
}

// kitPackage parses testdata/community/kit.json (after edit, when given) as a
// kit package.
func kitPackage(t testing.TB, edit func(*packages.Kit)) *packages.Package {
	t.Helper()
	b, err := os.ReadFile("testdata/community/kit.json")
	if err != nil {
		t.Fatal(err)
	}
	if edit != nil {
		var k packages.Kit
		if err := jsonx.Unmarshal(b, &k); err != nil {
			t.Fatal(err)
		}
		edit(&k)
		if b, err = jsonx.Marshal(k); err != nil {
			t.Fatal(err)
		}
	}
	p, err := packages.ParseNew(zipOf(t, map[string]string{"kit.json": string(b)}), packages.DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

type schemaRec struct {
	s      *entity.EntitySchema
	origin string
}

// fake implements every Deps service in memory and records each write.
type fake struct {
	t testing.TB

	registry    []packages.Entry
	blobs       map[string][]byte // kind/name
	installed   map[string]string // kind/name -> version
	grants      map[string][]string
	activeTheme string
	themeLocs   []string
	versionBump bool      // GetPage hands out the page, then an edit bumps its version
	homeID      uuid.UUID // the page the site serves at "/"
	activated   []string
	installErr  error
	// fetchErr fails Fetch; fetches and registryCalls count the reads.
	fetchErr               error
	fetches, registryCalls int

	schemas map[string]*schemaRec
	pages   map[string]*entity.Entity // schema/slug
	menus   map[string]*menu.Menu
	forms   map[string]*form.Form
	home    *entity.Entity
	address string
	comOn   bool
	// ageOn is what AgeConfirmOn reports; ageErr fails it.
	ageOn  bool
	ageErr error
	// noSeam leaves Deps.SchemaComments nil; builtin lists slugs the seam refuses.
	noSeam bool
	// failPolicy names a slug whose policy switch-on write fails.
	failPolicy string
	builtin    map[string]bool
	applied    map[string]Applied

	// pluginCreates makes installing a plugin that declares entity_schema
	// create that content type (what its package does at install).
	pluginCreates bool
	// failPage makes CreatePublished of that slug fail once.
	failPage string

	// themeSettings is the stored settings per theme; noThemeSettings leaves
	// Deps.ThemeSettings nil; themeSettingsFields is what SaveThemeSettings reports.
	themeSettings       map[string]map[string]any
	noThemeSettings     bool
	themeSettingsFields []pluginhost.FieldError
	// pluginSettings is the stored settings per plugin; noPluginSettings leaves
	// Deps.PluginSettings nil; pluginSettingsFields is what SavePluginSettings
	// reports; pluginUnreadable makes StoredPluginSettings fail as sealed.
	pluginSettings       map[string]map[string]any
	noPluginSettings     bool
	pluginSettingsFields []pluginhost.FieldError
	pluginUnreadable     bool

	writes []string
}

func newFake(t testing.TB) *fake {
	f := &fake{
		t: t, blobs: map[string][]byte{}, installed: map[string]string{}, grants: map[string][]string{},
		schemas: map[string]*schemaRec{"page": {s: &entity.EntitySchema{ID: uuid.New(), Slug: "page"}}},
		pages:   map[string]*entity.Entity{}, menus: map[string]*menu.Menu{}, forms: map[string]*form.Form{}, applied: map[string]Applied{}, themeSettings: map[string]map[string]any{}, pluginSettings: map[string]map[string]any{},
		address: "https://example.com", pluginCreates: true,
	}
	f.home = &entity.Entity{ID: uuid.New(), Slug: "home", Name: "Site", Attributes: seedAttrs(t, "Site")}
	f.homeID = f.home.ID
	return f
}

// withRegistry lists and serves the fixture's plugin and theme.
func (f *fake) withRegistry(t testing.TB) *fake {
	f.publish(packages.KindPlugin, "community-plug", "1.2.0", pluginZip(t, "community-plug", "1.2.0", ""))
	f.publish(packages.KindTheme, "community-look", "1.0.0", themeZip(t, "community-look", "1.0.0", ""))
	return f
}

func (f *fake) publish(kind packages.Kind, name, version string, raw []byte) {
	f.registry = slices.DeleteFunc(f.registry, func(e packages.Entry) bool { return e.Kind == kind && e.Name == name })
	f.registry = append(f.registry, packages.Entry{Kind: kind, Name: name, Version: version})
	f.blobs[string(kind)+"/"+name] = raw
}

// publishOlder lists an older version of an already published package in the
// entry's versions list, as a registry that keeps the last versions does.
func (f *fake) publishOlder(kind packages.Kind, name, version string, raw []byte) {
	for i := range f.registry {
		if e := &f.registry[i]; e.Kind == kind && e.Name == name {
			e.Versions = append(e.Versions, packages.VersionRef{Version: version})
		}
	}
	f.blobs[string(kind)+"/"+name+"@"+version] = raw
}

func (f *fake) write(format string, a ...any) { f.writes = append(f.writes, fmt.Sprintf(format, a...)) }

func (f *fake) deps() Deps {
	d := Deps{Packages: f, Schemas: f, Pages: f, Menus: f, Forms: f, Site: f, Comments: f, Applied: f}
	if !f.noSeam {
		d.SchemaComments = f
	}
	if !f.noThemeSettings {
		d.ThemeSettings = f
	}
	if !f.noPluginSettings {
		d.PluginSettings = f
	}
	return d
}

// Plugin settings

func (f *fake) StoredPluginSettings(_ context.Context, plugin string) (map[string]any, error) {
	if f.pluginUnreadable {
		return nil, ErrSettingsUnreadable
	}
	out := maps.Clone(f.pluginSettings[plugin])
	if out == nil {
		out = map[string]any{}
	}
	return out, nil
}

func (f *fake) SavePluginSettings(_ context.Context, plugin string, values map[string]any) ([]pluginhost.FieldError, error) {
	if len(f.pluginSettingsFields) > 0 {
		return f.pluginSettingsFields, nil
	}
	f.write("save plugin settings %s", plugin)
	f.pluginSettings[plugin] = maps.Clone(values)
	return nil, nil
}

// Theme settings

func (f *fake) StoredThemeSettings(_ context.Context, theme string) (map[string]any, error) {
	out := maps.Clone(f.themeSettings[theme])
	if out == nil {
		out = map[string]any{}
	}
	return out, nil
}

func (f *fake) SaveThemeSettings(_ context.Context, theme string, values map[string]any) ([]pluginhost.FieldError, error) {
	if len(f.themeSettingsFields) > 0 {
		return f.themeSettingsFields, nil
	}
	f.write("save theme settings %s", theme)
	f.themeSettings[theme] = maps.Clone(values)
	return nil, nil
}

// Forms

func (f *fake) GetFormBySlug(_ context.Context, slug string) (*form.Form, error) {
	if x := f.forms[slug]; x != nil {
		return x, nil
	}
	return nil, form.ErrFormNotFound
}

func (f *fake) CreateForm(_ context.Context, in *form.CreateFormInput) (*form.Form, error) {
	if f.forms[in.Slug] != nil {
		return nil, form.ErrSlugAlreadyExists
	}
	f.write("create form %s", in.Slug)
	for i := range in.Fields {
		in.Fields[i].Position = i + 1 // what the real service does: touch the fields it is given
	}
	x := &form.Form{ID: uuid.New(), Slug: in.Slug, Name: in.Name, Fields: in.Fields, Settings: in.Settings, Status: form.StatusActive}
	f.forms[in.Slug] = x
	return x, nil
}

// Packages

func (f *fake) Registry(context.Context) (*packages.Index, error) {
	f.registryCalls++
	return &packages.Index{Packages: f.registry}, nil
}
func (f *fake) Fetch(_ context.Context, kind packages.Kind, name, version string) ([]byte, error) {
	f.fetches++
	if f.fetchErr != nil {
		return nil, f.fetchErr
	}
	raw, ok := f.blobs[string(kind)+"/"+name+"@"+version]
	if !ok {
		raw, ok = f.blobs[string(kind)+"/"+name]
	}
	if !ok {
		return nil, packages.ErrNotListed
	}
	return raw, nil
}
func (f *fake) Installed(_ context.Context, kind packages.Kind, name string) (string, bool, error) {
	v, ok := f.installed[string(kind)+"/"+name]
	return v, ok, nil
}
func (f *fake) Install(_ context.Context, raw []byte, grant []string) error {
	if f.installErr != nil {
		return f.installErr
	}
	p, err := packages.ParseNew(raw, packages.DefaultLimits)
	if err != nil {
		return err
	}
	f.write("install %s %s grant=%v", p.Kind, p.Name, grant)
	f.installed[string(p.Kind)+"/"+p.Name] = p.Version
	f.grants[p.Name] = grant
	if p.Kind == packages.KindPlugin && f.pluginCreates {
		if man, err := p.PluginManifest(); err == nil && man.EntitySchema != "" {
			f.schemas[man.EntitySchema] = &schemaRec{s: &entity.EntitySchema{ID: uuid.New(), Slug: man.EntitySchema, Settings: jsontext.Value(`{}`)}, origin: p.Name}
		}
	}
	return nil
}
func (f *fake) ActiveTheme(context.Context) (string, error)            { return f.activeTheme, nil }
func (f *fake) ActiveThemeLocations(context.Context) ([]string, error) { return f.themeLocs, nil }
func (f *fake) Activate(_ context.Context, name string) error {
	f.write("activate %s", name)
	f.activeTheme = name
	f.activated = append(f.activated, name)
	return nil
}

// Schemas

func (f *fake) GetSchemaBySlug(_ context.Context, slug string) (*entity.EntitySchema, error) {
	if r, ok := f.schemas[slug]; ok {
		return r.s, nil
	}
	return nil, entity.ErrSchemaNotFound
}
func (f *fake) CreateSchema(_ context.Context, in *entity.CreateSchemaInput) (*entity.EntitySchema, error) {
	f.write("create schema %s", in.Slug)
	s := &entity.EntitySchema{ID: uuid.New(), Name: in.Name, Slug: in.Slug, Schema: in.Schema, Settings: in.Settings}
	f.schemas[in.Slug] = &schemaRec{s: s, origin: in.OriginPlugin}
	return s, nil
}
func (f *fake) UpdateSchema(_ context.Context, id uuid.UUID, in *entity.UpdateSchemaInput) (*entity.EntitySchema, error) {
	for slug, r := range f.schemas {
		if r.s.ID == id {
			f.write("update schema %s", slug)
			if in.Settings != nil {
				r.s.Settings = *in.Settings
			}
			return r.s, nil
		}
	}
	return nil, entity.ErrSchemaNotFound
}
func (f *fake) SchemaOrigin(_ context.Context, slug string) (string, error) {
	if r, ok := f.schemas[slug]; ok {
		return r.origin, nil
	}
	return "", entity.ErrSchemaNotFound
}

// SchemaComments: the real seam validates, merges and writes through the stored settings.

func (f *fake) SchemaComments(_ context.Context, slug string) (SchemaCommentState, error) {
	r, ok := f.schemas[slug]
	if !ok {
		return SchemaCommentState{}, entity.ErrSchemaNotFound
	}
	var st struct {
		Comments struct {
			Order  string         `json:"order"`
			Policy jsontext.Value `json:"policy"`
		} `json:"comments"`
	}
	if len(r.s.Settings) > 0 {
		if err := jsonx.Unmarshal(r.s.Settings, &st, jsonx.StoredLoose); err != nil {
			return SchemaCommentState{}, err
		}
	}
	return SchemaCommentState{
		ID: r.s.ID.String(), Builtin: f.builtin[slug], Order: st.Comments.Order,
		Policy: comment.DecodePolicy(st.Comments.Policy), HasPolicy: len(st.Comments.Policy) > 0,
	}, nil
}

func (f *fake) SetSchemaComments(_ context.Context, slug, order string, p comment.Policy) error {
	r, ok := f.schemas[slug]
	if !ok {
		return entity.ErrSchemaNotFound
	}
	if f.builtin[slug] {
		return errors.New("built-in content type")
	}
	if err := p.Validate(); err != nil {
		return err
	}
	if !comment.ValidOrder(order) {
		return errors.New("bad order")
	}
	if p.Enabled && slug == f.failPolicy {
		return errors.New("policy write failed")
	}
	f.write("comments %s", slug)
	merged, err := comment.MergeSchemaComments(r.s.Settings, &order, &p)
	if err != nil {
		return err
	}
	r.s.Settings = merged
	return nil
}

// Pages

// pageKey keys a page by content type, parent and slug; a root page keeps the
// plain "schema/slug" key.
func pageKey(schema string, parent *uuid.UUID, slug string) string {
	if parent == nil {
		return schema + "/" + slug
	}
	return schema + "/" + parent.String() + "/" + slug
}

func (f *fake) GetPage(_ context.Context, parent *uuid.UUID, schema, slug string) (*entity.Entity, error) {
	e := f.pages[pageKey(schema, parent, slug)]
	if e != nil && f.versionBump {
		// An edit lands right after this read: the caller holds the old version.
		read := *e
		e.Version++
		return &read, nil
	}
	return e, nil
}
func (f *fake) CreatePublished(_ context.Context, in *entity.CreateEntityInput, _ *uuid.UUID) (*entity.Entity, error) {
	if in.Slug == f.failPage {
		f.failPage = ""
		return nil, errors.New("page store down")
	}
	f.write("create page %s", in.Slug)
	e := &entity.Entity{ID: uuid.New(), SchemaID: in.SchemaID, Name: in.Name, Slug: in.Slug, ParentID: in.ParentID, Attributes: in.Attributes, Status: entity.StatusPublished}
	for slug, r := range f.schemas {
		if r.s.ID == in.SchemaID {
			f.pages[pageKey(slug, in.ParentID, in.Slug)] = e
		}
	}
	return e, nil
}

// ReplacePage mutates the stored entity in place, so f.home (the same pointer) follows.
func (f *fake) ReplacePage(_ context.Context, id uuid.UUID, version int, name string, attrs jsontext.Value, _ *uuid.UUID) (*entity.Entity, error) {
	for _, e := range f.pages {
		if e.ID == id {
			if version != e.Version {
				return nil, &entity.VersionConflictError{Current: e.Version}
			}
			f.write("replace page %s", e.Slug)
			e.Name, e.Attributes = name, attrs
			return e, nil
		}
	}
	return nil, entity.ErrEntityNotFound
}

// Menus

func (f *fake) GetMenuByLocation(_ context.Context, loc string) (*menu.Menu, error) {
	if m, ok := f.menus[loc]; ok {
		return m, nil
	}
	return nil, menu.ErrMenuNotFound
}
func (f *fake) EnsureMenuAtLocation(_ context.Context, in menu.EnsureInput) (*menu.Menu, bool, error) {
	if m, ok := f.menus[in.Location]; ok {
		return m, false, nil
	}
	f.write("create menu %s", in.Location)
	m := &menu.Menu{ID: uuid.New(), Name: in.Name}
	f.menus[in.Location] = m
	return m, true, nil
}
func (f *fake) GetMenuWithItems(_ context.Context, id uuid.UUID) (*menu.Menu, error) {
	for _, m := range f.menus {
		if m.ID == id {
			return m, nil
		}
	}
	return nil, menu.ErrMenuNotFound
}
func (f *fake) ReplaceMenu(_ context.Context, id uuid.UUID, fields *menu.UpdateMenuInput, items []menu.ReplaceItem) (*menu.Menu, error) {
	for _, m := range f.menus {
		if m.ID == id {
			f.write("replace menu %s", m.Slug)
			if fields != nil && fields.Name != nil {
				m.Name = *fields.Name
			}
			m.Items = nil
			for _, it := range items {
				m.Items = append(m.Items, &menu.MenuItem{Label: it.Label, LinkType: it.LinkType})
			}
			return m, nil
		}
	}
	return nil, menu.ErrMenuNotFound
}

// Site

// Homepage looks the page up by the stored homepage id, so a test sees which
// page the site really serves, not just which pointer f.home holds.
func (f *fake) Homepage(context.Context) (*entity.Entity, error) {
	for _, e := range f.pages {
		if e.ID == f.homeID {
			return e, nil
		}
	}
	if f.home != nil && f.home.ID == f.homeID {
		return f.home, nil
	}
	return nil, nil
}
func (f *fake) SetHomepage(_ context.Context, id uuid.UUID) error {
	f.write("set homepage")
	f.homeID = id
	return nil
}
func (f *fake) Address(context.Context) string { return f.address }
func (f *fake) AgeConfirmOn(context.Context) (bool, error) {
	return f.ageOn, f.ageErr
}

// Comments

func (f *fake) Enabled(context.Context) (bool, error) { return f.comOn, nil }

// AppliedLog

func (f *fake) Get(_ context.Context, name string) (*Applied, error) {
	if a, ok := f.applied[name]; ok {
		return &a, nil
	}
	return nil, ErrNotApplied
}
func (f *fake) Record(_ context.Context, a Applied) error {
	f.write("record %s", a.Name)
	f.applied[a.Name] = a
	return nil
}

// seedAttrs is the stored attributes of the first-boot home page for name.
func seedAttrs(t testing.TB, name string) jsontext.Value {
	t.Helper()
	doc, err := jsonx.Marshal(firstboot.HomeDoc(name))
	if err != nil {
		t.Fatal(err)
	}
	b, err := jsonx.Marshal(map[string]jsontext.Value{"page_doc": doc})
	if err != nil {
		t.Fatal(err)
	}
	return b
}
