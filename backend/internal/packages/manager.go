package packages

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hatamoto.dev/core/internal/builder"
	"hatamoto.dev/core/internal/comment"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/idle"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/permtext"
	"hatamoto.dev/core/internal/pluginhost"
	"hatamoto.dev/core/internal/render"
	"hatamoto.dev/core/internal/standing"
	"hatamoto.dev/core/internal/themestrings"
	"hatamoto.dev/sdk"
)

// DefaultTheme names the built-in theme that ships inside the binary. It is
// always available and is what runs when no theme package is active.
const DefaultTheme = "default"

// Errors the admin and the CLI report to the owner.
var (
	ErrUnsignedNotAllowed   = errors.New("this package is not signed; installing unsigned packages is switched off (an owner can allow it in Admin > Plugins)")
	ErrDevDisabled          = errors.New("development packages are disabled in production")
	ErrThemeActive          = errors.New("this theme is active; activate another theme first")
	errEntityFilterSnapshot = errors.New("packages: the record of installed plugins could not be written; try again")
	ErrReservedName         = errors.New("that name is reserved (the built-in theme, a plugin whose feature moved into core, or a name the admin uses)")
	ErrPermission           = errors.New("permission not requested by the plugin")
	ErrUnknownSource        = errors.New("unknown package source")
	ErrUninstalling         = errors.New("this package is being uninstalled; finish the uninstall first")
	ErrKitNotInstallable    = errors.New("a kit is applied with `hatamoto kit apply` or Settings > Kits, not installed")
	ErrNotAKit              = errors.New("not a kit package")
	// ErrLanguagePackNotInstallable refuses a language pack at every install
	// site that did not opt in (InstallRequest.AllowLanguagePack).
	ErrLanguagePackNotInstallable = errors.New("language packs are installed with the hatamoto package install command")
	ErrSignerNotAllowed           = errors.New("only first-party packages can be installed here (public demo)")
)

// ReservedPluginName is the name of the former first-party webhooks plugin.
// Webhooks are core now and the boot step retires a plugin by this name, so no
// new plugin may take it.
const ReservedPluginName = "webhooks"

// reservedPluginNames are former first-party plugins whose feature is core now
// (webhooks; the gtm and google-analytics tracking tags, Settings > Tracking). No
// plugin may be installed or updated under them; one still installed uninstalls.
var reservedPluginNames = []string{ReservedPluginName, "gtm", "google-analytics"}

// ReservedPluginNames lists the plugin names Install always refuses.
func ReservedPluginNames() []string { return slices.Clone(reservedPluginNames) }

// IsReservedPluginName says whether Install refuses a plugin of this name.
func IsReservedPluginName(name string) bool { return slices.Contains(reservedPluginNames, name) }

// reservedPluginPaths are plugin names the admin uses as /plugins/<name>
// pages, so a new plugin of that name would be shadowed. One already installed
// still updates and uninstalls: those routes are POST /plugins/<name>/<action>.
var reservedPluginPaths = []string{"browse", "security"}

// ConfirmationRequired is returned by Install when replacing the installed
// package needs the owner's explicit say-so: an older (or same) version, a
// different signer, or an update of the active theme that loses section types
// the content uses. Install again with InstallRequest.Confirm to go ahead.
type ConfirmationRequired struct {
	Kind                   Kind
	Name                   string
	OldVersion, NewVersion string
	// OldSigner and NewSigner are key ids ("" for unsigned).
	OldSigner, NewSigner string
	Downgrade            bool // the new version is not newer than the installed one
	SignerChange         bool // another signer than the installed package's
	// WidenedAccess is set when a plugin update reaches further than the
	// installed one: it lists web addresses the installed version did not
	// (NewHosts) or newly asks for http.fetch.any (NewFetchAny).
	WidenedAccess bool
	NewHosts      []string
	NewFetchAny   bool
	// NewIsland: the update newly asks for builder.island (JavaScript on the
	// site's pages); it counts as widened access too.
	NewIsland bool
	// NewScripts: the update newly asks for site.scripts.
	NewScripts bool
	// NewEntitiesFilter: the update newly asks for entities.filter (it sees
	// and may change every save); it counts as widened access too.
	NewEntitiesFilter bool
	// NewClientKey, NewEntityWrite, NewCommentsModerate and NewCommentsIdentity:
	// the update newly asks for client.key, entities.write.own, comments.moderate
	// or comments.identity; each counts as widened access too.
	NewClientKey, NewEntityWrite, NewCommentsModerate, NewCommentsIdentity bool
	// NewFormsFilesLink: the update newly asks for forms.files.link (links to
	// files uploaded with forms); it counts as widened access too.
	NewFormsFilesLink bool
	// NewMediaPrivate: the update newly asks for media.private (links to files
	// of private media folders); it counts as widened access too.
	NewMediaPrivate bool
	// NewEventsPersonal: the update newly asks for events.personal (personal
	// data in other plugins' events); it counts as widened access too.
	NewEventsPersonal bool
	// NewAccessIdentity: the update newly asks for access.identity (the
	// signed-in visitor's id and verified email through access.visitor); it
	// counts as widened access too.
	NewAccessIdentity bool
	// NewSharesIdentity: an access provider's update newly sets shares_identity,
	// so plugins already granted access.identity start receiving visitor ids
	// and emails; it counts as widened access too.
	NewSharesIdentity bool
	// EntitySchemaChanged: the update writes (and moderates) another content
	// type than the installed version (OldEntitySchema -> NewEntitySchema, both
	// set); NewEntityFields are entity_fields keys the update adds on the same
	// type. Both count as widened access too.
	EntitySchemaChanged              bool
	OldEntitySchema, NewEntitySchema string
	NewEntityFields                  []string
	// NewCSPHosts are page-security (csp) hosts the update adds; it counts as
	// widened access too.
	NewCSPHosts []string
	// NewRequestHeaders are request headers the update asks to receive that
	// the installed version did not; they count as widened access too.
	NewRequestHeaders []string
	// NewRedirectPaths are paths the update asks to redirect visitors from
	// (request.redirect) that the installed version did not; they count as
	// widened access too.
	NewRedirectPaths []string
	// NewRedirectHosts are https hosts the update lets its public routes send
	// visitors to (redirect_hosts) that the installed version did not; they
	// count as widened access too.
	NewRedirectHosts []string
	// NewTagHosts are page-policy origins a tag pack update adds;
	// TagCategoryChanged is set when one of its tags moved to another consent
	// category. Both count as widened access too.
	NewTagHosts        []string
	TagCategoryChanged bool
	// TagCompareFailed is set when the installed package could not be read to
	// compare its tags; the update is confirmed rather than assumed safe.
	TagCompareFailed bool
	Missing          []MissingSection
}

func (e *ConfirmationRequired) Error() string {
	var why []string
	if e.Downgrade {
		why = append(why, fmt.Sprintf("v%s is not newer than the installed v%s", e.NewVersion, e.OldVersion))
	}
	if e.SignerChange {
		why = append(why, fmt.Sprintf("it is signed by %s, not %s", orUnsigned(e.NewSigner), orUnsigned(e.OldSigner)))
	}
	if e.WidenedAccess {
		why = append(why, "it can reach further than the installed version (new web addresses, http.fetch.any or JavaScript on your pages, site.scripts, reviewing every save with entities.filter, pseudonymous visitor keys (client.key), writing its own content type (entities.write.own), moderating comments (comments.moderate), signing visitors in as commenters (comments.identity), sending links to files uploaded with forms (forms.files.link), sending links to private media files (media.private), receiving personal data from other plugins' events (events.personal), learning who the signed-in visitor is (access.identity), an access provider sharing who the visitor is (shares_identity), redirecting visitors from new pages, sending visitors to other sites, or a tag loading from new hosts)")
	}
	if len(e.Missing) > 0 {
		why = append(why, fmt.Sprintf("the active theme would lose %d section type(s) the content uses", len(e.Missing)))
	}
	return fmt.Sprintf("replacing %s %q needs confirmation: %s", e.Kind, e.Name, strings.Join(why, "; "))
}

func orUnsigned(key string) string {
	if key == "" {
		return "no signature"
	}
	return "key " + key
}

// PluginRuntime is the part of *pluginhost.Runtime the manager drives.
type PluginRuntime interface {
	LoadWith(ctx context.Context, m sdk.Manifest, wasm []byte, a pluginhost.Assets) pluginhost.Status
	Unload(ctx context.Context, name string)
	Statuses() []pluginhost.Status
}

// ThemeEngine is the part of *render.Engine the manager drives.
type ThemeEngine interface {
	SetTheme(layers ...fs.FS) error
	SetThemeName(name string)
	CheckTheme(layers ...fs.FS) error
	SetSettings(map[string]any)
	SectionTypes(layers ...fs.FS) ([]string, error)
}

// DataDropper removes a plugin's own schema, role and stored data.
type DataDropper interface {
	Drop(ctx context.Context, plugin string) error
}

// MenuSeeder creates menus for declared theme locations that hold none yet and
// returns the locations it created.
type MenuSeeder interface {
	SeedDecl(ctx context.Context, locs []menu.DeclLocation) ([]string, error)
}

// Options wires a Manager. Plugins, Engine and Dropper are nil in the CLI,
// which only writes the database; a running server applies it within a few
// seconds (see Run).
type Options struct {
	Pool  *pgxpool.Pool
	Trust TrustSet
	// PluginKey is the only key a plugin with license "commercial" may be signed
	// with (an edition registers it). Never part of Trust. Nil: every commercial
	// plugin is refused.
	PluginKey ed25519.PublicKey
	// Entitled says whether a commercial plugin may be used. Nil means no.
	Entitled func(ctx context.Context, plugin string) bool
	Registry *Registry
	// DeveloperRegistry reads the developer index. Its Trust holds the listing
	// key only; nil (or an "off" URL) disables developer packages.
	DeveloperRegistry *Registry
	Plugins           PluginRuntime
	Grants            pluginhost.Grants
	Dropper           DataDropper
	// Snapshots copies and restores a plugin's schema for updates and
	// rollbacks. nil (the CLI): kv rows, settings and grants are kept, the
	// schema is not.
	Snapshots DataSnapshotter
	// Schemas creates and removes the entity types a plugin package ships. nil
	// (the CLI) installs none.
	Schemas SchemaStore
	Engine  ThemeEngine
	// NewPreview builds a second engine for previewing an installed theme.
	NewPreview func(layers []fs.FS, settings map[string]any) (*render.Engine, error)
	// History reads past states (theme_active, theme_settings) for as-of
	// rendering. nil: as-of requests render with today's theme. *history.Store
	// satisfies it.
	History ThemeHistory
	// Idle stretches Run's polling to the shared idle beat while the install is
	// idle. nil: a plain timer.
	Idle *idle.Gate
	// AllowDev lets packages from `hatamoto theme dev` be installed and loaded.
	// It is the server's decision (never in production); dev rows are ignored
	// at load time when it is off, whatever was written to the database.
	AllowDev bool
	// OnlySigners, when not empty, limits installs to packages signed by one of
	// these key ids (the public demo allows first-party packages only). It
	// applies to every source and refuses unsigned packages whatever the
	// owner's opt-in says.
	OnlySigners []string
	// MenuSeeder creates the default menus a theme declares (theme.json
	// "menus") when the theme is activated or updated. nil seeds nothing.
	// *menu.Service satisfies it.
	MenuSeeder MenuSeeder
	// OnChange runs after what the site shows changed (theme, settings,
	// plugins): the server clears its page cache.
	OnChange func(ctx context.Context)
	// OnLanguagePacks runs after the set of installed language packs changed
	// (install, update, removal, here or in another process): the server
	// reloads its packs. nil does nothing.
	OnLanguagePacks func(ctx context.Context)
	// DropTagSettings removes the owner's saved state for the plugin's tag pack
	// tags and returns the keys removed, so a reinstall starts off. Uninstall
	// stops, unfinished, when it fails. nil clears nothing.
	DropTagSettings func(ctx context.Context, plugin string) ([]string, error)
	Logger          *slog.Logger
}

// Manager installs, activates and removes packages while the server runs. The
// database is the source of truth; Reconcile makes the process match it.
type Manager struct {
	Options
	store *Store
	now   func() time.Time // time.Now when nil; tests

	devMu sync.Mutex // guards dev
	dev   developerState

	mu sync.Mutex // serialises changes and reconciliation
	// filterKeep tracks the one-time keep of entity filters (see grandfather.go).
	filterKeep entityFilterKeep
	loaded     map[string]loadedPlugin
	// watch holds the plugins updated recently, for automatic rollback.
	watch updateWatch
	// autoRolled is the outcome of the automatic rollbacks Install may report; guarded by mu.
	autoRolled map[string]*AutoRollback
	// fireHookRollback replaces hookFailureRollback in tests.
	fireHookRollback func(plugin string, e watchEntry)
	theme            appliedTheme
	preview          map[string]previewEntry
	asOf             asOfCache // as-of engines (asof_cache.go)
	// blocked maps kind/name to why an installed package is not loaded (dev
	// package in production, signer no longer trusted); rebuilt on reconcile.
	blocked map[string]string
	// langPackPrint fingerprints the language-pack rows the last reconcile saw.
	langPackPrint string
	// themeNote is why the active theme is not the one selected ("" when fine).
	themeNote string
	// origins maps plugin name to whose code it is; rebuilt on reconcile.
	origins atomic.Pointer[map[string]Origin]
	// widgets is what reconcile registered from plugin packages' widgets/.
	widgets widgetState
	// widgetCounts is plugin name -> widgets the last reconcile found, for
	// readers that do not hold mu (the admin plugin list).
	widgetCounts atomic.Pointer[map[string]int]
	// tagPacks is what reconcile published to the tag registry.
	tagPacks tagState
}

type loadedPlugin struct {
	sha    string
	pkg    *Package
	pinned bool // from HATAMOTO_PLUGIN_DIR: reconcile leaves it alone
	// err is why the package was refused at load ("" when it was not): the
	// admin shows it, since the log line is not where an owner looks.
	err string
}

type appliedTheme struct {
	name, sha string
	stamp     string // when the theme's settings last changed
	err       error
	failedSHA string // a (name, sha) that failed to apply: not retried until it changes
}

type previewEntry struct {
	sha string
	eng *render.Engine
}

// NewManager returns a Manager. Call Reconcile once at boot, then Run.
func NewManager(o Options) *Manager {
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	if o.Trust == nil {
		o.Trust = TrustSet{}
	}
	if o.Registry != nil && o.Registry.Limits == (Limits{}) {
		o.Registry.Limits = DefaultLimits
	}
	if o.DeveloperRegistry != nil && o.DeveloperRegistry.Limits == (Limits{}) {
		o.DeveloperRegistry.Limits = DefaultLimits
	}
	st := NewStore(o.Pool)
	if o.Pool != nil { // NewStore(nil) is non-nil: a store without a pool must not be wired
		for _, r := range []*Registry{o.Registry, o.DeveloperRegistry} {
			if r != nil && r.Seen == nil {
				r.Seen = st
			}
		}
	}
	return &Manager{Options: o, store: st, loaded: map[string]loadedPlugin{}, preview: map[string]previewEntry{}, blocked: map[string]string{}}
}

// Store gives access to the underlying rows.
func (m *Manager) Store() *Store { return m.store }

// --- install -----------------------------------------------------------------

// InstallRequest says how to install a package.
type InstallRequest struct {
	Source Source
	// Grant lists the permissions the owner approved at the permission prompt
	// (plugins). nil keeps the earlier grant on an update and grants nothing on
	// a new install.
	Grant []string
	// Confirm is the owner's answer to a ConfirmationRequired: replace the
	// installed package anyway.
	Confirm bool
	// AllowLanguagePack lets Install store a language pack. Without it a
	// language pack is refused (ErrLanguagePackNotInstallable) before any
	// policy or store access, so paths built for plugins and themes stay closed.
	AllowLanguagePack bool
}

// Installed is the outcome of an install.
type Installed struct {
	Kind    Kind
	Name    string
	Version string
	Updated bool               // an older version was replaced
	Status  *pluginhost.Status // plugins, when a runtime is attached
	// RolledBack is set when the update did not come up (or failed its
	// migration) and was rolled back on its own: Version is not live.
	RolledBack *AutoRollback
}

// Install parses, verifies and stores a package and, with a runtime or engine
// attached, applies it at once. Signed packages must be signed by a trusted
// key; unsigned ones are installed only when the owner allowed it (or for a
// dev push outside production).
func (m *Manager) Install(ctx context.Context, raw []byte, req InstallRequest) (*Installed, error) {
	switch req.Source {
	case SourceRegistry, SourceUpload, SourceURL:
	case SourceDev:
		if !m.AllowDev {
			return nil, ErrDevDisabled
		}
	default:
		return nil, fmt.Errorf("%w %q", ErrUnknownSource, req.Source)
	}
	p, err := ParseNew(raw, DefaultLimits)
	if err != nil {
		return nil, err
	}
	if p.Kind == KindKit {
		return nil, ErrKitNotInstallable
	}
	if p.Kind == KindLanguagePack && !req.AllowLanguagePack {
		return nil, ErrLanguagePackNotInstallable
	}
	grant, err := m.checkPolicy(ctx, p, req.Source)
	if err != nil {
		return nil, err
	}
	origin := Classify(p.Name, signerOf(p))
	developerKey := ""
	if grant != nil {
		origin, developerKey = OriginDeveloper, developerKeyString(grant.Key)
	}
	var perms []sdk.Permission
	switch p.Kind {
	case KindTheme:
		if p.Name == DefaultTheme {
			return nil, ErrReservedName
		}
		if m.Engine != nil {
			if err := m.Engine.CheckTheme(p.FS()); err != nil {
				return nil, &ParseError{Msg: "the theme does not render: " + err.Error()}
			}
		}
	case KindPlugin:
		if IsReservedPluginName(p.Name) {
			return nil, ErrReservedName
		}
		man, _ := p.PluginManifest()
		if err := pluginhost.SDKRefusal(man); err != nil {
			return nil, &ParseError{Msg: err.Error()}
		}
		if err := pluginhost.RedirectPathsRefusal(man); err != nil {
			return nil, &ParseError{Msg: err.Error()}
		}
		if err := pluginhost.PagePathsRefusal(man); err != nil {
			return nil, &ParseError{Msg: err.Error()}
		}
		if err := pluginhost.PagePathPrefixesRefusal(man); err != nil {
			return nil, &ParseError{Msg: err.Error()}
		}
		if err := pluginhost.PageSectionsRefusal(man, func(t string) bool { return p.Has("sections/" + t + ".html") }); err != nil {
			return nil, &ParseError{Msg: err.Error()}
		}
		if err := pluginhost.EntitySchemaRefusal(man); err != nil {
			return nil, &ParseError{Msg: err.Error()}
		}
		if err := checkEntitySchemaShipped(p, man); err != nil {
			return nil, err
		}
		if err := checkStandingLinkFields(p, man); err != nil {
			return nil, err
		}
		if err := checkCommunityCSP(origin, man); err != nil {
			return nil, err
		}
		if err := validateWidgets(p); err != nil {
			return nil, err
		}
		if err := validateTagPack(p); err != nil {
			return nil, &ParseError{Msg: err.Error()}
		}
		if err := checkCommunityTags(origin, p); err != nil {
			return nil, err
		}
		if _, err := p.EntitySchemas(); err != nil {
			return nil, err
		}
		for _, g := range req.Grant {
			if !slices.Contains(man.Asked(), g) {
				return nil, fmt.Errorf("%w: %q", ErrPermission, g)
			}
			perms = append(perms, g)
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	// The snapshot of already installed plugins is taken before this install
	// can be part of it.
	if p.Kind == KindPlugin && !m.claimEntityFilterSnapshot(ctx) {
		return nil, errEntityFilterSnapshot
	}
	prev, err := m.store.Get(ctx, p.Kind, p.Name)
	updating := err == nil
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	if updating && prev.State == StateUninstalling {
		return nil, ErrUninstalling
	}
	// A plugin installed before these names were reserved keeps updating; only
	// a new install is refused.
	if !updating && p.Kind == KindPlugin && slices.Contains(reservedPluginPaths, p.Name) {
		return nil, ErrReservedName
	}
	if p.Kind == KindPlugin {
		if err := m.pluginRefusals(ctx, p, updating, updating && prev.Enabled); err != nil {
			return nil, err
		}
	}
	// An update of a developer package must come from the same developer key.
	// This is not a confirmation: Confirm cannot bypass it.
	if updating {
		if err := CheckDeveloperPin(prev, p, developerKey); err != nil {
			return nil, err
		}
	}
	var need *ConfirmationRequired
	if updating {
		if need, err = m.needsConfirmation(ctx, p, prev, req.Source); err != nil {
			return nil, err
		}
		if need != nil && !req.Confirm {
			return nil, need
		}
	}
	// Another signer's package must not inherit what the owner granted to the
	// previous one: grants reset until they are given again.
	// An update that widens what the plugin may call is reviewed the same way.
	signerChanged := need != nil && (need.SignerChange || need.WidenedAccess)
	var grants []string // nil: keep what is stored
	if p.Kind == KindPlugin {
		switch {
		case req.Grant != nil:
			grants = normalizePerms(perms)
			if err := checkScriptsGrant(origin, grants); err != nil {
				return nil, err
			}
		case signerChanged:
			grants = []string{}
		}
	}
	// An update that replaces a plugin version keeps that version's data first,
	// before the new package row or its migrations can change anything. A
	// snapshot problem never blocks the update.
	snapshot := ""
	newSum := p.SHA256()
	newSHA := hex.EncodeToString(newSum[:])
	if updating && p.Kind == KindPlugin && prev.SHA256 != newSHA {
		if id, note := m.snapshotPlugin(ctx, p.Name, prev.SHA256, newSHA, SnapshotUpdate, ""); id == 0 {
			snapshot = "none: " + note
		} else if note != "" {
			snapshot = fmt.Sprintf("%d (data only: %s)", id, note)
		} else {
			snapshot = fmt.Sprint(id)
		}
	}
	// The package row and its grants are one transaction: a failed grant write
	// must not leave the new package enabled.
	var voided int64
	if err := pgx.BeginFunc(ctx, m.Pool, func(tx pgx.Tx) error {
		if err := m.store.put(ctx, tx, p, req.Source, true, developerKey); err != nil {
			return err
		}
		// An approval belongs to one exact release: any change to the
		// version, the archive or the canonical manifest ends it, in the
		// same transaction as the install.
		if updating && p.Kind == KindPlugin && changedRelease(prev, p) {
			n, err := standing.VoidTx(ctx, tx, p.Name, "plugin updated")
			if err != nil {
				return fmt.Errorf("failed to void standing approvals: %w", err)
			}
			voided = n
		}
		if p.Kind == KindPlugin {
			if err := forgetEntityFilterSnapshot(ctx, tx, p.Name); err != nil {
				return err
			}
		}
		if grants != nil {
			if _, err := tx.Exec(ctx, `
				INSERT INTO hatamoto_plugin_grants (plugin, permissions, updated_at) VALUES ($1, $2, now())
				ON CONFLICT (plugin) DO UPDATE SET permissions = EXCLUDED.permissions, updated_at = now()`, p.Name, grants); err != nil {
				return fmt.Errorf("packages: save grants for %q: %w", p.Name, err)
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	delete(m.autoRolled, p.Name)
	if updating && p.Kind == KindPlugin && prev.SHA256 != newSHA {
		m.arm(p.Name, newSHA, prev.SHA256, m.clock())
	}
	if grants != nil && m.Grants != nil {
		if err := m.Grants.Set(ctx, p.Name, grants); err != nil { // refreshes the in-memory copy
			m.Logger.Error("packages: grants saved but not applied; they apply at the next restart", "plugin", p.Name, "error", err)
		}
	}
	if p.Kind == KindPlugin && (!updating || prev.Enabled) {
		if err := m.installSchemas(ctx, p, updating); err != nil {
			m.Logger.Error("packages: content types not installed; they install when the plugin is enabled again", "plugin", p.Name, "error", err)
		}
	}
	m.reconcile(ctx)
	if updating && p.Kind == KindPlugin {
		m.prunePluginVersions(ctx, p.Name)
	}
	var seeded []string
	if updating && p.Kind == KindTheme {
		if cfg, err := m.store.Config(ctx); err == nil && cfg.ActiveTheme == p.Name {
			seeded = m.seedMenus(ctx, p.Name, newDeclLocations(m.declLocations(p.Name, prev.Manifest), m.declLocations(p.Name, p.Manifest)))
		}
	}
	out := &Installed{Kind: p.Kind, Name: p.Name, Version: p.Version, Updated: updating}
	if p.Kind == KindPlugin {
		out.RolledBack = m.autoRolled[p.Name]
		delete(m.autoRolled, p.Name)
	}
	if p.Kind == KindPlugin && m.Plugins != nil {
		for _, st := range m.Plugins.Statuses() {
			if st.Name == p.Name {
				out.Status = &st
			}
		}
	}
	sum := p.SHA256()
	detail := map[string]any{"version": p.Version, "sha256": hex.EncodeToString(sum[:]), "signer": signerOf(p), "source": string(req.Source)}
	if p.Kind == KindLanguagePack {
		addLanguagePackDetail(detail, p.Manifest)
	}
	action := "package.install"
	if updating {
		action = "package.update"
		detail["from_version"] = prev.Version
		detail["from_signer"] = prev.SignerKeyID
		if snapshot != "" {
			detail["snapshot"] = snapshot
		}
		if voided > 0 {
			detail["voided_approvals"] = voided
		}
	}
	if need != nil {
		detail["confirmed_downgrade"], detail["confirmed_signer_change"], detail["confirmed_missing_sections"] = need.Downgrade, need.SignerChange, len(need.Missing)
	}
	if grants != nil {
		detail["grants"] = grants
	}
	if p.Kind == KindPlugin {
		man, _ := p.PluginManifest()
		detail["allowed_hosts"] = man.AllowedHosts
		detail["http_fetch_any"] = slices.Contains(man.Permissions, sdk.PermHTTPFetchAny)
		if ws, err := p.Widgets(); err == nil {
			detail["widgets"] = len(ws.Items)
		}
		addTagDetail(detail, p)
		if need != nil && need.WidenedAccess {
			detail["confirmed_widened_access"] = true
		}
	}
	if len(seeded) > 0 {
		detail["seeded_menus"] = strings.Join(seeded, ", ")
	}
	m.Audit(ctx, action, string(p.Kind)+":"+p.Name, detail)
	return out, nil
}

// pluginRefusals runs the plugin checks Install makes under the lock: the
// content types, then a path, access provider, page fallback or section that
// another plugin owns. updating says an installed row is being replaced and
// enabled whether that row is enabled; a disabled plugin is not checked
// against content types and shipped sections, as it does not run. Install and
// plugin rollback both call it.
func (m *Manager) pluginRefusals(ctx context.Context, p *Package, updating, enabled bool) error {
	runs := !updating || enabled
	if runs {
		if err := m.checkSchemas(ctx, p); err != nil {
			return err
		}
	}
	// A path is declared by one plugin only, whether or not it is enabled.
	rows, err := m.store.List(ctx)
	if err != nil {
		return err
	}
	if err := redirectPathConflict(rows, p); err != nil {
		return err
	}
	if err := accessProviderConflict(rows, p); err != nil {
		return err
	}
	if err := pageFallbackConflict(rows, p); err != nil {
		return err
	}
	if man, _ := p.PluginManifest(); len(man.PageSections()) > 0 {
		others := m.otherSections(ctx, rows, p.Name)
		if err := pluginhost.PageSectionsOwnRefusal(man, others); err != nil {
			return &ParseError{Msg: err.Error()}
		}
	}
	if runs {
		if err := m.shippedSectionRefusal(ctx, rows, p); err != nil {
			return &ParseError{Msg: err.Error()}
		}
	}
	return nil
}

// changedRelease reports whether the new package differs from the stored one
// in version, archive bytes or canonical manifest. A manifest that cannot be
// hashed counts as changed (fail closed).
func changedRelease(prev Row, p *Package) bool {
	sum := p.SHA256()
	if prev.Version != p.Version || prev.SHA256 != hex.EncodeToString(sum[:]) {
		return true
	}
	a, errA := standing.ManifestHash(prev.Manifest)
	b, errB := standing.ManifestHash(p.Manifest)
	return errA != nil || errB != nil || a != b
}

// addLanguagePackDetail records the tag and catalog format of a language pack
// manifest in an audit detail; an unreadable manifest adds nothing.
func addLanguagePackDetail(detail map[string]any, manifest []byte) {
	var meta LanguagePackMeta
	if jsonx.Unmarshal(manifest, &meta, jsonx.StoredLoose) == nil {
		detail["tag"], detail["format"] = meta.Tag, meta.Format
	}
}

func signerOf(p *Package) string {
	if p.Signature == nil {
		return ""
	}
	return p.Signature.Signer
}

func normalizePerms(perms []string) []string {
	out := slices.Clone(perms)
	if out == nil {
		out = []string{}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// NeedsConfirmation reports, without installing, whether replacing the
// installed package of the same name with p needs the owner's confirmation
// (nil when p is new or the replacement is a plain upgrade by the same signer).
func (m *Manager) NeedsConfirmation(ctx context.Context, p *Package, src Source) (*ConfirmationRequired, error) {
	prev, err := m.store.Get(ctx, p.Kind, p.Name)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return m.needsConfirmation(ctx, p, prev, src)
}

func (m *Manager) needsConfirmation(ctx context.Context, p *Package, prev Row, src Source) (*ConfirmationRequired, error) {
	c := &ConfirmationRequired{Kind: p.Kind, Name: p.Name, OldVersion: prev.Version, NewVersion: p.Version, OldSigner: prev.SignerKeyID, NewSigner: signerOf(p)}
	// `theme dev` pushes the same version again and again.
	devLoop := src == SourceDev && prev.Source == SourceDev
	if !devLoop {
		c.Downgrade = !Newer(p.Version, prev.Version)
		c.SignerChange = prev.SignerKeyID != "" && prev.SignerKeyID != c.NewSigner
	}
	if p.Kind == KindTheme && m.Engine != nil {
		if cfg, err := m.store.Config(ctx); err == nil && cfg.ActiveTheme == p.Name {
			missing, err := m.missingFor(ctx, []fs.FS{p.FS()})
			if err != nil {
				return nil, err
			}
			c.Missing = missing
		}
	}
	if p.Kind == KindPlugin && !devLoop {
		c.NewHosts, c.NewFetchAny, c.NewIsland, c.NewScripts = widenedAccess(prev.Manifest, p)
		// A plugin that already holds the grant (kept from before it was a
		// permission) is not asked again when it starts to list it.
		c.NewEntitiesFilter = newEntitiesFilter(prev.Manifest, p) && !m.holdsGrant(ctx, p.Name, sdk.PermEntitiesFilter)
		c.NewClientKey = newlyAsks(prev.Manifest, p, sdk.PermClientKey)
		c.NewEntityWrite = newlyAsks(prev.Manifest, p, sdk.PermEntitiesWriteOwn)
		c.NewCommentsModerate = newlyAsks(prev.Manifest, p, sdk.PermCommentsModerate)
		c.NewCommentsIdentity = newlyAsks(prev.Manifest, p, sdk.PermCommentsIdentity)
		c.NewFormsFilesLink = newlyAsks(prev.Manifest, p, sdk.PermFormsFilesLink)
		c.NewMediaPrivate = newlyAsks(prev.Manifest, p, sdk.PermMediaPrivate)
		c.NewEventsPersonal = newlyAsks(prev.Manifest, p, sdk.PermEventsPersonal)
		c.NewAccessIdentity = newlyAsks(prev.Manifest, p, sdk.PermAccessIdentity)
		c.NewSharesIdentity = newlySharesIdentity(prev.Manifest, p)
		c.OldEntitySchema, c.NewEntitySchema, c.EntitySchemaChanged, c.NewEntityFields = entityWriteChange(prev.Manifest, p)
		c.NewCSPHosts = newCSPHosts(prev.Manifest, p)
		c.NewRequestHeaders = newRequestHeaders(prev.Manifest, p)
		c.NewRedirectPaths = newRedirectPaths(prev.Manifest, p)
		c.NewRedirectHosts = newRedirectHosts(prev.Manifest, p)
		// Fail closed: if the installed package cannot be read, its tags cannot
		// be compared, so the owner is asked.
		prevPkg, _, loadErr := m.store.Load(ctx, KindPlugin, p.Name)
		if loadErr == nil {
			c.NewTagHosts, c.TagCategoryChanged = newTagAccess(prevPkg, p)
		}
		c.TagCompareFailed = loadErr != nil
		c.WidenedAccess = len(c.NewHosts) > 0 || c.NewFetchAny || c.NewIsland || c.NewScripts || c.NewEntitiesFilter || c.NewClientKey || c.NewEntityWrite || c.NewCommentsModerate || c.NewCommentsIdentity || c.EntitySchemaChanged || len(c.NewEntityFields) > 0 || len(c.NewCSPHosts) > 0 || len(c.NewRequestHeaders) > 0 || len(c.NewRedirectPaths) > 0 || len(c.NewTagHosts) > 0 || c.TagCategoryChanged || c.TagCompareFailed
		c.WidenedAccess = c.WidenedAccess || c.NewFormsFilesLink
		c.WidenedAccess = c.WidenedAccess || c.NewMediaPrivate
		c.WidenedAccess = c.WidenedAccess || c.NewEventsPersonal
		c.WidenedAccess = c.WidenedAccess || len(c.NewRedirectHosts) > 0
		c.WidenedAccess = c.WidenedAccess || c.NewAccessIdentity
		c.WidenedAccess = c.WidenedAccess || c.NewSharesIdentity
	}
	if !c.Downgrade && !c.SignerChange && !c.WidenedAccess && len(c.Missing) == 0 {
		return nil, nil
	}
	return c, nil
}

// widenedAccess compares the installed plugin manifest with the update's: the
// allowed_hosts entries the update adds and whether it newly asks for
// http.fetch.any, builder.island or site.scripts. An unreadable installed manifest counts as having nothing.
func widenedAccess(installed jsontext.Value, p *Package) (hosts []string, fetchAny, island, scripts bool) {
	var old sdk.Manifest
	_ = decodeManifest(installed, &old)
	next, err := p.PluginManifest()
	if err != nil {
		return nil, false, false, false
	}
	for _, h := range next.AllowedHosts {
		if !slices.Contains(old.AllowedHosts, h) {
			hosts = append(hosts, h)
		}
	}
	newly := func(perm sdk.Permission) bool {
		return slices.Contains(next.Permissions, perm) && !slices.Contains(old.Permissions, perm)
	}
	return hosts, newly(sdk.PermHTTPFetchAny), newly(sdk.PermBuilderIsland), newly(sdk.PermSiteScripts)
}

// holdsGrant reports whether the stored grants of plugin include perm. A read
// error counts as not holding it, so the owner is asked.
func (m *Manager) holdsGrant(ctx context.Context, plugin string, perm sdk.Permission) bool {
	var held bool
	err := m.Pool.QueryRow(ctx, `SELECT COALESCE($2 = ANY(permissions), false) FROM hatamoto_plugin_grants WHERE plugin = $1`, plugin, string(perm)).Scan(&held)
	return err == nil && held
}

// newEntitiesFilter reports whether the update newly asks for entities.filter.
func newEntitiesFilter(installed jsontext.Value, p *Package) bool {
	var old sdk.Manifest
	_ = decodeManifest(installed, &old)
	next, err := p.PluginManifest()
	return err == nil && slices.Contains(next.Permissions, sdk.PermEntitiesFilter) && !slices.Contains(old.Permissions, sdk.PermEntitiesFilter)
}

// newlyAsks reports whether the update lists perm and the installed manifest did not.
func newlyAsks(installed jsontext.Value, p *Package, perm sdk.Permission) bool {
	var old sdk.Manifest
	_ = decodeManifest(installed, &old)
	next, err := p.PluginManifest()
	return err == nil && slices.Contains(next.Permissions, perm) && !slices.Contains(old.Permissions, perm)
}

// newlySharesIdentity reports whether the update is an access provider that
// sets shares_identity where the installed manifest did not.
func newlySharesIdentity(installed jsontext.Value, p *Package) bool {
	var old sdk.Manifest
	_ = decodeManifest(installed, &old)
	next, err := p.PluginManifest()
	return err == nil && next.AccessProvider && next.SharesIdentity && !old.SharesIdentity
}

// entityWriteChange compares entity_schema and entity_fields of the installed
// manifest with the update's. "" -> X is NewEntityWrite's case; X -> "" and
// dropped keys narrow access, so none of them is reported. An installed
// manifest that cannot be decoded counts as a change when the update writes.
func entityWriteChange(installed jsontext.Value, p *Package) (oldSchema, newSchema string, changed bool, newFields []string) {
	var old sdk.Manifest
	oldErr := decodeManifest(installed, &old)
	next, err := p.PluginManifest()
	if err != nil {
		return old.EntitySchema, "", false, nil
	}
	oldSchema, newSchema = old.EntitySchema, next.EntitySchema
	if oldErr != nil && newSchema != "" {
		// The installed manifest cannot be read, so what the plugin may write
		// today is unknown: fail toward asking.
		return "", newSchema, true, nil
	}
	if oldSchema == "" || newSchema == "" {
		return oldSchema, newSchema, false, nil
	}
	if oldSchema != newSchema {
		return oldSchema, newSchema, true, nil
	}
	for _, f := range next.EntityFields {
		if !slices.Contains(old.EntityFields, f) {
			newFields = append(newFields, f)
		}
	}
	return oldSchema, newSchema, false, newFields
}

// newRedirectPaths lists the redirect_paths the update declares that the
// installed manifest did not.
func newRedirectPaths(installed jsontext.Value, p *Package) []string {
	var old sdk.Manifest
	_ = decodeManifest(installed, &old)
	next, err := p.PluginManifest()
	if err != nil {
		return nil
	}
	var out []string
	for _, path := range next.RedirectPaths {
		if !slices.Contains(old.RedirectPaths, path) {
			out = append(out, path)
		}
	}
	return out
}

// newRedirectHosts lists the redirect_hosts the update declares that the
// installed manifest did not. An undecodable installed manifest counts as
// declaring none, so every host is new (fail closed).
func newRedirectHosts(installed jsontext.Value, p *Package) []string {
	var old sdk.Manifest
	_ = decodeManifest(installed, &old)
	next, err := p.PluginManifest()
	if err != nil {
		return nil
	}
	var out []string
	for _, h := range next.RedirectHosts {
		if !slices.Contains(old.RedirectHosts, h) {
			out = append(out, h)
		}
	}
	return out
}

// newRequestHeaders lists the request_headers (lower case) the update declares
// that the installed manifest did not.
func newRequestHeaders(installed jsontext.Value, p *Package) []string {
	var old sdk.Manifest
	_ = decodeManifest(installed, &old)
	next, err := p.PluginManifest()
	if err != nil {
		return nil
	}
	has := map[string]bool{}
	for _, h := range old.RequestHeaders {
		has[strings.ToLower(h)] = true
	}
	var out []string
	for _, h := range next.RequestHeaders {
		if h = strings.ToLower(h); !has[h] {
			out = append(out, h)
		}
	}
	return out
}

// newCSPHosts lists the csp hosts (per directive, "directive host") the update
// asks for that the installed manifest did not.
func newCSPHosts(installed jsontext.Value, p *Package) []string {
	var old sdk.Manifest
	_ = decodeManifest(installed, &old)
	next, err := p.PluginManifest()
	if err != nil || next.CSP.Empty() {
		return nil
	}
	has := map[string]bool{}
	for _, l := range permtext.CSPLines(old.CSP) {
		for _, h := range l.Hosts {
			has[l.Name+" "+h] = true
		}
	}
	var out []string
	for _, l := range permtext.CSPLines(next.CSP) {
		for _, h := range l.Hosts {
			if !has[l.Name+" "+h] {
				out = append(out, h)
			}
		}
	}
	return out
}

// CheckPolicy says whether p may be installed from src: signed by a trusted
// key, or unsigned and allowed (the owner's opt-in, or a dev push outside
// production). A package signed by a developer's key is accepted when the
// developer index lists that key for it and the owner allows developer
// packages. The error is one of the Err* values.
func (m *Manager) CheckPolicy(ctx context.Context, p *Package, src Source) error {
	_, err := m.checkPolicy(ctx, p, src)
	return err
}

// VerifyKit parses raw as a kit and runs the trust policy Install runs, without
// storing anything: a kit is applied and recorded, never installed.
func (m *Manager) VerifyKit(ctx context.Context, raw []byte, src Source) (*Package, Origin, error) {
	if src == SourceDev && !m.AllowDev {
		return nil, 0, ErrDevDisabled
	}
	p, err := ParseNew(raw, DefaultLimits)
	if err != nil {
		return nil, 0, err
	}
	if p.Kind != KindKit {
		return nil, 0, fmt.Errorf("%w: %s is a %s", ErrNotAKit, p.Name, p.Kind)
	}
	grant, err := m.checkPolicy(ctx, p, src)
	if err != nil {
		return nil, 0, err
	}
	if grant != nil {
		return p, OriginDeveloper, nil
	}
	return p, Classify(p.Name, signerOf(p)), nil
}

// PolicyOrigin is CheckPolicy that also returns the origin the package would be
// installed with (the signer's, when the policy refuses it), so a prompt can
// apply the same community policy as Install: OriginDeveloper for a developer
// package the owner allows. For that one it also returns the developer key
// (as CheckDeveloperPin takes it); otherwise the key is "".
func (m *Manager) PolicyOrigin(ctx context.Context, p *Package, src Source) (Origin, string, error) {
	grant, err := m.checkPolicy(ctx, p, src)
	if grant != nil {
		return OriginDeveloper, developerKeyString(grant.Key), err
	}
	return Classify(p.Name, signerOf(p)), "", err
}

// CheckDeveloperPin refuses an update of the installed developer package prev
// unless it is a developer package verified by the very key stored on prev
// (developerKey is the one PolicyOrigin gave p, "" for none). Confirm never
// bypasses it.
func CheckDeveloperPin(prev Row, p *Package, developerKey string) error {
	if prev.Developer && (developerKey == "" || developerKey != prev.DeveloperKey) {
		return &DeveloperError{Name: p.Name, Version: p.Version, KeyID: signerOf(p), WantKeyID: prev.SignerKeyID, Err: ErrDeveloperSignerChanged}
	}
	return nil
}

// ErrNotListed is a package neither the main registry nor the developer index
// lists.
var ErrNotListed = errors.New("package not listed")

// RegistryConfigured reports whether a main registry is set up.
func (m *Manager) RegistryConfigured() bool { return m.Registry != nil }

// FetchFromRegistry downloads kind/name from the registry, checked against the
// hash the signed index lists and against the name it was listed under (a
// registry that serves another package under a listed name is lying).
func (m *Manager) FetchFromRegistry(ctx context.Context, kind Kind, name string) ([]byte, error) {
	return m.FetchVersionFromRegistry(ctx, kind, name, "")
}

// FetchVersionFromRegistry is FetchFromRegistry for one listed version: ""
// is the newest, anything else must be in the entry's versions list.
func (m *Manager) FetchVersionFromRegistry(ctx context.Context, kind Kind, name, version string) ([]byte, error) {
	reg := m.Registry
	idx, err := m.Registry.Fetch(ctx)
	if err != nil && !errors.Is(err, ErrRegistryOff) {
		return nil, err
	}
	var e Entry
	ok := false
	if err == nil {
		e, ok = idx.Find(kind, name)
	}
	if !ok {
		// Not in the main registry: the developer index lists it, if it is on.
		didx, derr := m.DeveloperIndex(ctx, false)
		if derr == nil {
			e, ok = didx.Find(kind, name)
			reg = m.DeveloperRegistry
		}
		switch {
		case ok:
		case derr != nil && !errors.Is(derr, ErrRegistryOff):
			return nil, derr
		case err != nil && derr != nil:
			return nil, ErrRegistryOff // neither registry is configured
		default:
			return nil, fmt.Errorf("%w: the registry has no %s %q", ErrNotListed, kind, name)
		}
	}
	if version != "" && version != e.Version {
		at, listed := e.At(version)
		if !listed {
			return nil, fmt.Errorf("%w: the registry lists no %s %q version %s", ErrNotListed, kind, name, version)
		}
		e = at
	}
	// With the install limited to some signers (the public demo), only the
	// registry's first-party tier can qualify: say no before downloading
	// anything else, so visitors cannot make the server fetch community archives.
	if len(m.OnlySigners) > 0 && e.Tier != TierFirstParty {
		return nil, ErrSignerNotAllowed
	}
	data, err := reg.Download(ctx, e)
	if err != nil {
		return nil, err
	}
	p, err := ParseNew(data, DefaultLimits)
	if err != nil {
		return nil, err
	}
	if p.Kind != kind || p.Name != name {
		return nil, fmt.Errorf("the registry served %s %q for %s %q", p.Kind, p.Name, kind, name)
	}
	return data, nil
}

// InstallFromRegistry downloads kind/name from the registry and installs it.
func (m *Manager) InstallFromRegistry(ctx context.Context, kind Kind, name string, req InstallRequest) (*Installed, error) {
	data, err := m.FetchFromRegistry(ctx, kind, name)
	if err != nil {
		return nil, err
	}
	req.Source = SourceRegistry
	return m.Install(ctx, data, req)
}

// --- remove, enable, activate ------------------------------------------------

// UninstallOpts chooses what a plugin uninstall removes besides the plugin.
type UninstallOpts struct {
	// DropData removes the plugin's own schema, role, stored values and settings.
	DropData bool
	// DropContentTypes removes the entity types the plugin installed and every
	// entity of those types.
	DropContentTypes bool
}

// Uninstall removes a package. A theme is deleted at once. A plugin goes in a
// recoverable order: its row is marked uninstalling (so it is unloaded and
// cannot be installed over), its permissions are revoked, with dropData its
// schema, role, stored values and settings are dropped, and only then is the row
// deleted. With DropContentTypes the entity types the plugin installed and
// their content go too (types the owner made are never touched); without it the
// entries the plugin wrote become the owner's. A failure
// leaves the row uninstalling; call Uninstall again. Core content is never
// touched.
func (m *Manager) Uninstall(ctx context.Context, kind Kind, name string, opts UninstallOpts) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	row, err := m.store.Get(ctx, kind, name)
	if err != nil {
		return err
	}
	if kind == KindTheme {
		if cfg, err := m.store.Config(ctx); err == nil && cfg.ActiveTheme == name {
			return ErrThemeActive
		}
		if err := m.store.Delete(ctx, kind, name); err != nil {
			return err
		}
		delete(m.preview, name)
		m.reconcile(ctx)
		m.Audit(ctx, "package.uninstall", "theme:"+name, map[string]any{"version": row.Version, "signer": row.SignerKeyID})
		return nil
	}
	if kind == KindLanguagePack {
		if err := m.store.Delete(ctx, kind, name); err != nil {
			return err
		}
		m.reconcile(ctx)
		detail := map[string]any{"version": row.Version, "signer": row.SignerKeyID}
		addLanguagePackDetail(detail, row.Manifest)
		m.Audit(ctx, "package.uninstall", string(KindLanguagePack)+":"+name, detail)
		return nil
	}
	m.disarm(name)
	nwidgets, ntags := m.widgetCount(name), tagPackCount(name)
	if err := m.store.SetState(ctx, kind, name, StateUninstalling); err != nil {
		return err
	}
	if err := pgx.BeginFunc(ctx, m.Pool, func(tx pgx.Tx) error {
		_, err := standing.VoidTx(ctx, tx, name, "plugin uninstalled")
		return err
	}); err != nil {
		return fmt.Errorf("failed to void standing approvals: %w", err)
	}
	m.reconcile(ctx) // unloads it
	if m.Grants != nil {
		if err := m.Grants.Set(ctx, name, []sdk.Permission{}); err != nil {
			return err
		}
	}
	if _, err := m.Pool.Exec(ctx, `DELETE FROM hatamoto_plugin_grants WHERE plugin = $1`, name); err != nil {
		return err
	}
	if err := pgx.BeginFunc(ctx, m.Pool, func(tx pgx.Tx) error { return forgetEntityFilterSnapshot(ctx, tx, name) }); err != nil {
		return err
	}
	var droppedTypes []string
	if opts.DropContentTypes && m.Schemas != nil {
		if droppedTypes, err = m.Schemas.RemovePluginSchemas(ctx, name); err != nil {
			return fmt.Errorf("removing the content types of %q (uninstall is unfinished; try again): %w", name, err)
		}
	} else if m.Schemas != nil {
		// The owner keeps the content, so the entries in the plugin's own content
		// types are the owner's now: a later package that reuses this name must
		// not inherit write access to them. Entries a changeset put into other
		// types stay as they are, and updated_at is left alone (the entities
		// trigger honours hatamoto.import).
		err := pgx.BeginFunc(ctx, m.Pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SELECT set_config('hatamoto.import', 'on', true)`); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `UPDATE hatamoto_entities e SET origin = 'owner'
				FROM hatamoto_entity_schemas s
				WHERE s.id = e.schema_id AND s.origin_plugin = $1 AND e.origin = $2`, name, entity.PluginOrigin(name))
			return err
		})
		if err != nil {
			return fmt.Errorf("handing the entries of %q to the owner (uninstall is unfinished; try again): %w", name, err)
		}
	}
	// Commenters the plugin vouched for: a later package with this name must not
	// inherit their accounts or sessions.
	if err := comment.ForgetPlugin(ctx, m.Pool, name); err != nil {
		return fmt.Errorf("detaching the commenters of %q (uninstall is unfinished; try again): %w", name, err)
	}
	if opts.DropData {
		// The snapshots hold the plugin's data, so they go with it (Drop removes their schemas).
		if _, err := m.Pool.Exec(ctx, `DELETE FROM hatamoto_plugin_snapshots WHERE plugin = $1`, name); err != nil {
			return err
		}
		if m.Dropper != nil {
			if err := m.Dropper.Drop(ctx, name); err != nil {
				return fmt.Errorf("dropping the data of %q (uninstall is unfinished; try again): %w", name, err)
			}
		}
		if _, err := m.Pool.Exec(ctx, `DELETE FROM hatamoto_plugin_settings WHERE plugin = $1`, name); err != nil {
			return err
		}
	}
	if m.DropTagSettings != nil {
		dropped, err := m.DropTagSettings(ctx, name)
		if err != nil {
			return fmt.Errorf("clearing the tag settings of %q (uninstall is unfinished; try again): %w", name, err)
		}
		if len(dropped) > 0 {
			m.Audit(ctx, "tracking.pack_clear", "plugin:"+name, map[string]any{"tags": dropped})
		}
	}
	if err := m.store.Delete(ctx, kind, name); err != nil {
		return err
	}
	detail := map[string]any{"version": row.Version, "signer": row.SignerKeyID, "data_dropped": opts.DropData, "widgets": nwidgets, "tags": ntags, "content_types_dropped": len(droppedTypes) > 0}
	if len(droppedTypes) > 0 {
		detail["content_types"] = droppedTypes
	}
	m.Audit(ctx, "package.uninstall", "plugin:"+name, detail)
	for _, slug := range droppedTypes {
		m.Audit(ctx, "package.content_type.remove", "plugin:"+name, map[string]any{"content_type": slug})
	}
	return nil
}

// ContentTypeUses lists the content types the plugin installed and how many
// entries each holds, for the uninstall screen.
func (m *Manager) ContentTypeUses(ctx context.Context, name string) ([]entity.PluginSchemaUse, error) {
	if m.Schemas == nil {
		return nil, nil
	}
	return m.Schemas.PluginSchemaUses(ctx, name)
}

// SetEnabled turns an installed plugin on or off without uninstalling it.
func (m *Manager) SetEnabled(ctx context.Context, name string, on bool) error {
	if on {
		if err := m.checkNotRevoked(ctx, KindPlugin, name); err != nil {
			return err
		}
		row, err := m.store.Get(ctx, KindPlugin, name)
		if err != nil {
			return err
		}
		if commercial, err := m.commercialUsable(ctx, row); commercial && err != nil {
			return err
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	nwidgets, ntags := m.widgetCount(name), tagPackCount(name)
	if on {
		p, _, err := m.store.Load(ctx, KindPlugin, name)
		if err != nil {
			return err
		}
		rows, err := m.store.List(ctx)
		if err != nil {
			return err
		}
		if err := redirectPathConflict(rows, p); err != nil {
			return err
		}
		if err := accessProviderConflict(rows, p); err != nil {
			return err
		}
		if err := pageFallbackConflict(rows, p); err != nil {
			return err
		}
		if err := m.shippedSectionRefusal(ctx, rows, p); err != nil {
			return &ParseError{Msg: err.Error()}
		}
		// A plugin installed before content types existed may ship a schema the
		// rules refuse, or one whose name the owner has since taken. That must
		// not keep a working plugin switched off.
		if err := m.installSchemas(ctx, p, true); err != nil {
			m.Logger.Error("packages: content types not installed; the plugin is enabled without them", "plugin", name, "error", err)
		}
	}
	if err := m.store.SetEnabled(ctx, KindPlugin, name, on); err != nil {
		return err
	}
	m.reconcile(ctx)
	if on {
		nwidgets, ntags = m.widgetCount(name), tagPackCount(name)
	}
	m.Audit(ctx, map[bool]string{true: "package.enable", false: "package.disable"}[on], "plugin:"+name, map[string]any{"widgets": nwidgets, "tags": ntags})
	return nil
}

// MissingSection is a section type content uses that a theme does not render.
type MissingSection struct {
	Type string
	// Uses is how many sections of that type the content holds.
	Uses int
}

// MissingSectionsError is returned by Activate when content uses section
// types the theme lacks and the activation was not forced.
type MissingSectionsError struct{ Missing []MissingSection }

func (e *MissingSectionsError) Error() string {
	return fmt.Sprintf("the theme does not render %d section type(s) the content uses", len(e.Missing))
}

// MissingSections lists the section types used by content that theme (an
// installed theme, or "" / DefaultTheme) cannot render.
func (m *Manager) MissingSections(ctx context.Context, theme string) ([]MissingSection, error) {
	layers, _, err := m.themeLayers(ctx, theme)
	if err != nil {
		return nil, err
	}
	return m.missingFor(ctx, layers)
}

// missingFor lists the section types used by content that the theme layers lack.
func (m *Manager) missingFor(ctx context.Context, layers []fs.FS) ([]MissingSection, error) {
	if m.Engine == nil {
		return nil, errors.New("packages: no render engine attached")
	}
	have, err := m.Engine.SectionTypes(layers...)
	if err != nil {
		return nil, err
	}
	uses, err := m.sectionUses(ctx)
	if err != nil {
		return nil, err
	}
	var out []MissingSection
	for _, ms := range uses {
		if !slices.Contains(have, ms.Type) {
			out = append(out, ms)
		}
	}
	return out, nil
}

// sectionUses counts the section types content uses, sorted by type: from the
// component nodes of page_doc for pages that have one, from page_sections for
// pages that do not (the frozen mirror of a doc page is not read).
func (m *Manager) sectionUses(ctx context.Context) ([]MissingSection, error) {
	counts := map[string]int{}
	rows, err := m.Pool.Query(ctx, `
		SELECT s->>'type', count(*)
		FROM hatamoto_entities e
		CROSS JOIN LATERAL jsonb_array_elements(
		    CASE WHEN jsonb_typeof(e.attributes->'page_sections') = 'array' THEN e.attributes->'page_sections' ELSE '[]'::jsonb END) s
		WHERE NOT (e.attributes ? 'page_doc')
		  AND jsonb_typeof(s) = 'object' AND COALESCE(s->>'type', '') <> ''
		GROUP BY 1`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var t string
		var n int
		if err := rows.Scan(&t, &n); err != nil {
			rows.Close()
			return nil, err
		}
		counts[t] += n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	docs, err := m.Pool.Query(ctx, `
		SELECT attributes->'page_doc' FROM hatamoto_entities
		WHERE jsonb_typeof(attributes->'page_doc') = 'object'`)
	if err != nil {
		return nil, err
	}
	defer docs.Close()
	for docs.Next() {
		var raw []byte
		if err := docs.Scan(&raw); err != nil {
			return nil, err
		}
		doc, err := builder.Parse(raw)
		if err != nil {
			continue
		}
		for _, c := range builder.Components(doc) {
			if t, _ := c.P["type"].(string); t != "" {
				counts[t]++
			}
		}
	}
	if err := docs.Err(); err != nil {
		return nil, err
	}
	out := make([]MissingSection, 0, len(counts))
	for t, n := range counts {
		out = append(out, MissingSection{Type: t, Uses: n})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Type < out[j].Type })
	return out, nil
}

// Activate makes an installed theme (or the built-in default, for "" or
// DefaultTheme) the site's theme. It first reports section types the theme
// lacks (MissingSectionsError) unless force is set, and refuses a theme that
// does not render.
func (m *Manager) Activate(ctx context.Context, name string, force bool) error {
	if name == DefaultTheme {
		name = ""
	}
	if name != "" {
		if err := m.checkNotRevoked(ctx, KindTheme, name); err != nil {
			return err
		}
	}
	layers, _, err := m.themeLayers(ctx, name)
	if err != nil {
		return err
	}
	if m.Engine != nil {
		if !force {
			missing, err := m.MissingSections(ctx, name)
			if err != nil {
				return err
			}
			if len(missing) > 0 {
				return &MissingSectionsError{Missing: missing}
			}
		}
		if err := m.Engine.CheckTheme(layers...); err != nil {
			return &ParseError{Msg: "the theme does not render: " + err.Error()}
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.store.SetActiveTheme(ctx, name); err != nil {
		return err
	}
	m.reconcile(ctx)
	detail := map[string]any{"forced": force}
	// A theme the engine could not load is not active: seed nothing for it.
	if len(layers) > 0 && m.theme.err == nil {
		if raw, err := fs.ReadFile(layers[0], ThemeManifest); err == nil {
			if seeded := m.seedMenus(ctx, name, m.declLocations(name, raw)); len(seeded) > 0 {
				detail["seeded_menus"] = strings.Join(seeded, ", ")
			}
		}
	}
	m.Audit(ctx, "package.activate", "theme:"+orDefault(name), detail)
	return m.theme.err
}

// declLocations reads the menu locations a theme.json declares; an invalid
// block is logged and ignored, it never fails an install or activation.
func (m *Manager) declLocations(theme string, manifest jsontext.Value) []menu.DeclLocation {
	var meta struct {
		Menus jsontext.Value `json:"menus"`
	}
	if err := jsonx.Unmarshal(manifest, &meta, jsonx.StoredLoose); err != nil {
		return nil
	}
	locs, err := menu.ParseDecl(meta.Menus)
	if err != nil {
		m.Logger.Warn("packages: theme menus ignored", "theme", theme, "error", err)
		return nil
	}
	return locs
}

// newDeclLocations is the locations of next that an update seeds: those prev
// did not declare, and those prev declared without default items that next now
// ships defaults for. A location prev already gave defaults is left out, so a
// menu the owner deleted is not brought back by an update. Seeding never
// touches a location a menu already holds.
func newDeclLocations(prev, next []menu.DeclLocation) []menu.DeclLocation {
	var out []menu.DeclLocation
	for _, l := range next {
		i := slices.IndexFunc(prev, func(p menu.DeclLocation) bool { return p.Name == l.Name })
		if i < 0 || (len(prev[i].Default) == 0 && len(l.Default) > 0) {
			out = append(out, l)
		}
	}
	return out
}

// seedMenus creates the default menus of locs and returns the locations
// created. A failure is logged: seeding never fails the theme change.
func (m *Manager) seedMenus(ctx context.Context, theme string, locs []menu.DeclLocation) []string {
	if m.MenuSeeder == nil || len(locs) == 0 {
		return nil
	}
	created, err := m.MenuSeeder.SeedDecl(ctx, locs)
	if err != nil {
		m.Logger.Warn("packages: seeding theme menus failed", "theme", theme, "error", err)
	}
	if len(created) > 0 && m.OnChange != nil {
		m.OnChange(ctx)
	}
	return created
}

// themeLayers is the file systems of an installed theme ("" or DefaultTheme: none).
func (m *Manager) themeLayers(ctx context.Context, name string) ([]fs.FS, Row, error) {
	if name == "" || name == DefaultTheme {
		return nil, Row{}, nil
	}
	p, row, err := m.loadUsable(ctx, KindTheme, name)
	if err != nil {
		return nil, row, err
	}
	return []fs.FS{p.FS()}, row, nil
}

// usable says why an installed package must not run (nil when it may): a dev
// package when this process does not allow them (production), or one signed by
// a key that is no longer trusted. A package marked unsigned stays usable: the
// owner allowed that when installing it.
func (m *Manager) usable(ctx context.Context, r Row) error {
	if ok, err := m.commercialUsable(ctx, r); ok {
		return err
	}
	if r.Source == SourceDev && !m.AllowDev {
		return ErrDevDisabled
	}
	if r.DisabledReason != "" {
		return errors.New(r.DisabledReason)
	}
	if r.Developer {
		_, err := developerRowTrust(r)
		return err
	}
	if r.SignerKeyID != "" {
		if _, ok := m.Trust[r.SignerKeyID]; !ok {
			return fmt.Errorf("%w: it is signed by key %s, which is no longer in HATAMOTO_TRUSTED_KEYS", ErrUntrustedKey, r.SignerKeyID)
		}
	}
	return nil
}

// Usable is usable's exported form: nil when the stored row
// would be loaded by this instance's trust policy, the reason otherwise.
func (m *Manager) Usable(r Row) error { return m.usable(context.Background(), r) }

// loadUsable loads a package whose row is usable and whose signature still
// verifies against the trusted keys.
func (m *Manager) loadUsable(ctx context.Context, kind Kind, name string) (*Package, Row, error) {
	row, err := m.store.Get(ctx, kind, name)
	if err != nil {
		return nil, row, err
	}
	if err := m.usable(ctx, row); err != nil {
		return nil, row, err
	}
	p, row, err := m.store.Load(ctx, kind, name)
	if err != nil {
		return nil, row, err
	}
	trust := m.Trust
	if commercial, _ := m.commercialUsable(ctx, row); commercial {
		trust = TrustSet{KeyID(m.PluginKey): m.PluginKey}
	} else if row.Developer {
		if trust, err = developerRowTrust(row); err != nil {
			return nil, row, err
		}
	}
	if row.SignerKeyID != "" {
		if err := trust.Verify(p); err != nil {
			return nil, row, err
		}
	}
	return p, row, nil
}

// Blocked says why an installed package is not loaded because of policy ("" when
// it is not blocked): shown in the admin so a package is not silently dead.
func (m *Manager) Blocked(kind Kind, name string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.blocked[string(kind)+"/"+name]
}

// LoadError says why an installed plugin package was refused at load, for
// instance because it still asks for a removed permission ("" when it was not).
func (m *Manager) LoadError(name string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.loaded[name].err
}

// ScriptsBlocked reports whether an installed plugin ships assets/plugin.js that
// pages do not link because the owner has not granted it site.scripts. A
// package without plugin.wasm never has its plugin.js linked (only a loaded
// plugin does), so it is not flagged.
func (m *Manager) ScriptsBlocked(name string) bool {
	m.mu.Lock()
	l, ok := m.loaded[name]
	m.mu.Unlock()
	return ok && l.pkg != nil && l.pkg.Has(PluginAssetJS) && l.pkg.Has(PluginWasm) && (m.Grants == nil || !m.Grants.Has(name, sdk.PermSiteScripts))
}

// MarkupStopped lists the plugin's sections and partials that are not
// registered because they carry script constructs and it lacks site.scripts.
func (m *Manager) MarkupStopped(name string) []string { return render.PluginMarkupStopped(name) }

// TemplatesRefused lists the plugin's sections and partials that are not
// registered (refused at registration or by the last template compile), with
// the reason.
func (m *Manager) TemplatesRefused(name string) []string { return render.PluginTemplatesRefused(name) }

// TemplatesPaused lists the plugin's templates the range breaker paused, with
// the time each is tried again. Nil when none.
func (m *Manager) TemplatesPaused(name string) []render.PausedTemplate {
	return render.PluginTemplatesPaused(name)
}

// SetAllowUnsigned stores the owner's opt-in for unsigned packages. until ends
// a timed opt-in (nil: until turned off); duration is its label for the audit
// row ("1h", "24h", "forever"; empty when turning it off).
func (m *Manager) SetAllowUnsigned(ctx context.Context, on bool, until *time.Time, duration string) error {
	if err := m.store.SetAllowUnsignedUntil(ctx, on, until); err != nil {
		return err
	}
	detail := map[string]any{"allow": on}
	if on {
		detail["until"] = "never"
		if until != nil {
			detail["until"] = until.UTC().Format(time.RFC3339)
		}
		detail["duration"] = duration
	}
	m.Audit(ctx, "package.allow_unsigned", "package_config", detail)
	return nil
}

// --- theme settings -----------------------------------------------------------

// ThemeSettingsSchema is the settings_schema of an installed theme (nil: none).
func (m *Manager) ThemeSettingsSchema(ctx context.Context, name string) (jsontext.Value, error) {
	if name == "" || name == DefaultTheme {
		return nil, nil
	}
	row, err := m.store.Get(ctx, KindTheme, name)
	if err != nil {
		return nil, err
	}
	var meta ThemeMeta
	if err := jsonx.Unmarshal(row.Manifest, &meta, jsonx.StoredLoose); err != nil {
		return nil, err
	}
	if len(meta.SettingsSchema) == 0 || string(meta.SettingsSchema) == "null" {
		return nil, nil
	}
	return meta.SettingsSchema, nil
}

// ThemeStrings is the UI strings the theme declares: what its own theme.json
// declares laid over the built-in theme's, the way the renderer layers them.
// ok is false when the theme is not installed.
func (m *Manager) ThemeStrings(ctx context.Context, name string) (themestrings.Decl, bool) {
	base := defaultThemeStrings()
	if name == "" || name == DefaultTheme {
		return base, true
	}
	row, err := m.store.Get(ctx, KindTheme, name)
	if err != nil {
		return nil, false
	}
	var meta ThemeMeta
	if jsonx.Unmarshal(row.Manifest, &meta, jsonx.StoredLoose) != nil {
		return base, true
	}
	out := maps.Clone(base)
	if out == nil {
		out = themestrings.Decl{}
	}
	maps.Copy(out, themestrings.Lenient(meta.Strings))
	return out, true
}

// defaultThemeStrings reads the embedded theme's declarations once.
var defaultThemeStrings = sync.OnceValue(func() themestrings.Decl {
	t, err := render.LoadTheme(render.Chain{render.DefaultFS()})
	if err != nil {
		return nil
	}
	return t.Strings
})

// ThemeSettings returns a theme's settings with the schema's defaults merged.
func (m *Manager) ThemeSettings(ctx context.Context, name string) (map[string]any, error) {
	schema, err := m.ThemeSettingsSchema(ctx, name)
	if err != nil {
		return nil, err
	}
	stored, err := m.store.ThemeSettings(ctx, name)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	_ = jsonx.Unmarshal(pluginhost.MergeDefaults(schema, stored), &out, jsonx.StoredLoose)
	return out, nil
}

// SaveThemeSettings validates values against the theme's settings_schema and
// stores them. Problems come back as field errors, not as an error. A change to
// the active theme's settings is live at once.
func (m *Manager) SaveThemeSettings(ctx context.Context, name string, values map[string]any) ([]pluginhost.FieldError, error) {
	body, err := jsonx.Marshal(values)
	if err != nil {
		return nil, err
	}
	if fields, err := m.ValidateThemeSettings(ctx, name, body); err != nil || len(fields) > 0 {
		return fields, err
	}
	if err := m.store.PutThemeSettings(ctx, name, body); err != nil {
		return nil, err
	}
	m.ReloadThemeSettings(ctx, name)
	return nil, nil
}

// ValidateThemeSettings checks a full settings object against the theme's
// settings_schema without storing it. Problems come back as field errors.
func (m *Manager) ValidateThemeSettings(ctx context.Context, name string, body jsontext.Value) ([]pluginhost.FieldError, error) {
	schema, err := m.ThemeSettingsSchema(ctx, name)
	if err != nil || len(schema) == 0 {
		return nil, errors.Join(err, errors.New("the theme has no settings"))
	}
	compiled, err := pluginhost.CompileSchema(schema)
	if err != nil {
		return nil, err
	}
	// A stored object holds only the keys somebody saved; the live form validates it with the defaults filled in.
	return pluginhost.Validate(compiled, pluginhost.MergeDefaults(schema, body)), nil
}

// ReloadThemeSettings refreshes the active engine's settings and stamp after
// they were written, here or by a changeset publish. A theme that is not the
// active one needs no refresh.
func (m *Manager) ReloadThemeSettings(ctx context.Context, name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.theme.name == name && m.Engine != nil {
		if s, err := m.ThemeSettings(ctx, name); err == nil {
			m.Engine.SetSettings(s)
		}
		if stamp, err := m.store.ThemeSettingsStamp(ctx, name); err == nil {
			m.theme.stamp = stamp.Format(time.RFC3339Nano)
		}
		m.changed(ctx)
	}
}

// --- preview ------------------------------------------------------------------

// PreviewEngine returns an engine that renders with any installed theme (or
// the built-in default), whatever is active, cached until the package changes.
func (m *Manager) PreviewEngine(ctx context.Context, name string) (*render.Engine, error) {
	if m.NewPreview == nil {
		return nil, errors.New("packages: preview is not available")
	}
	if name == "" {
		name = DefaultTheme
	}
	layers, row, err := m.themeLayers(ctx, name)
	if err != nil {
		return nil, err
	}
	settings, err := m.ThemeSettings(ctx, name)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if e, ok := m.preview[name]; ok && e.sha == row.SHA256 {
		e.eng.SetSettings(settings)
		return e.eng, nil
	}
	eng, err := m.NewPreview(layers, settings)
	if err != nil {
		return nil, err
	}
	m.preview[name] = previewEntry{sha: row.SHA256, eng: eng}
	return eng, nil
}

// ActiveThemeInputs returns what an engine needs to render the active theme: its layers,
// settings and a key that changes with the package or its settings.
func (m *Manager) ActiveThemeInputs(ctx context.Context) (layers []fs.FS, settings map[string]any, key string, err error) {
	name := m.ActiveTheme()
	layers, row, err := m.themeLayers(ctx, name)
	if err != nil {
		return nil, nil, "", err
	}
	settings, err = m.ThemeSettings(ctx, name)
	if err != nil {
		return nil, nil, "", err
	}
	m.mu.Lock()
	stamp := m.theme.stamp
	m.mu.Unlock()
	return layers, settings, name + "|" + row.SHA256 + "|" + stamp, nil
}

// --- reconcile ----------------------------------------------------------------

// Reconcile makes the running process match the database: plugins that are
// installed and enabled are loaded (or reloaded when their package changed),
// removed or disabled ones are unloaded, and the active theme is applied.
func (m *Manager) Reconcile(ctx context.Context) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reconcile(ctx)
}

// Run reconciles every interval until ctx ends, so a package installed by the
// CLI (or another replica) goes live without a restart. Once the install is
// idle (Options.Idle) it reconciles on the shared idle beat instead, and the
// first request after that reconciles at once. Changes made in this process
// (installs, activation, theme settings) apply directly and never wait for it.
//
// While a developer package is installed it also reads the developer index
// shortly after start and then every DeveloperEvery, which applies its
// revocations. A site without one makes no such request.
func (m *Manager) Run(ctx context.Context, every time.Duration) {
	m.run(ctx, every, m.Reconcile, m.refreshDeveloper)
}

func (m *Manager) run(ctx context.Context, every time.Duration, reconcile, refreshDeveloper func(context.Context)) {
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		m.developerLoop(ctx, DeveloperFirstRead+rand.N(DeveloperFirstRead), refreshDeveloper)
	}()
	for m.Idle.Wait(ctx, every, nil) {
		reconcile(ctx)
	}
	wg.Wait()
}

// developerLoop calls refresh after the first delay and then once per
// DeveloperEvery. While idle the gate wakes it on every beat, which is far
// more often than that, so a wake before the period is up does nothing.
func (m *Manager) developerLoop(ctx context.Context, first time.Duration, refresh func(context.Context)) {
	now := m.now
	if now == nil {
		now = time.Now
	}
	t := time.NewTimer(first)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return
	case <-t.C:
	}
	refresh(ctx)
	last := now()
	for m.Idle.Wait(ctx, DeveloperEvery, nil) {
		if now().Sub(last) >= DeveloperEvery {
			refresh(ctx)
			last = now()
		}
	}
}

// refreshDeveloper reads the developer index, but only when a developer
// package is installed: nothing else needs its revocations.
func (m *Manager) refreshDeveloper(ctx context.Context) {
	if m.DeveloperRegistry == nil {
		return
	}
	if has, err := m.store.HasDeveloper(ctx); err != nil || !has {
		return
	}
	if _, err := m.DeveloperIndex(ctx, true); err != nil && !errors.Is(err, ErrRegistryOff) {
		m.Logger.Debug("packages: developer index refresh", "error", err)
	}
}

func (m *Manager) changed(ctx context.Context) {
	if m.OnChange != nil {
		m.OnChange(ctx)
	}
}

func (m *Manager) reconcile(ctx context.Context) {
	rows, err := m.store.List(ctx)
	if err != nil {
		m.Logger.Error("packages: list", "error", err)
		return
	}
	m.markBlocked(ctx, rows)
	m.refreshOrigins(rows)
	changed := false
	var newly []string
	if m.Plugins != nil {
		before := make(map[string]string, len(m.loaded))
		for name, l := range m.loaded {
			before[name] = l.sha
		}
		changed = m.reconcilePlugins(ctx, rows)
		for name, l := range m.loaded {
			if sha, ok := before[name]; (!ok || sha != l.sha) && !l.pinned {
				newly = append(newly, name)
			}
		}
	}
	changed = m.reconcileWidgets(ctx, rows) || changed
	changed = m.reconcileTagPacks(ctx, rows) || changed
	if m.Engine != nil {
		changed = m.reconcileTheme(ctx, rows) || changed
	}
	if m.reconcileLanguagePacks(rows) {
		if m.OnLanguagePacks != nil {
			m.OnLanguagePacks(ctx)
		}
		changed = true
	}
	if changed {
		m.refreshTemplates()
		m.changed(ctx)
	}
	// Last, because a rollback reconciles again.
	if len(newly) > 0 {
		slices.Sort(newly)
		m.armPending(ctx, newly)
		m.checkLoadFailures(ctx, newly)
	}
}

// refreshTemplates compiles plugin templates now, so the refused-template list
// (admin page, GET /api/v1/plugins) is current right after an install, upgrade
// or enable rather than after the first page render. Refusals never block the
// install. Engines without Refresh (test fakes) are skipped; in the CLI it compiles the
// process-local set, which is harmless.
func (m *Manager) refreshTemplates() {
	if r, ok := m.Engine.(interface{ Refresh() }); ok {
		r.Refresh()
	}
}

// markBlocked records which installed packages policy keeps from running, and
// logs each one once when it becomes blocked.
func (m *Manager) markBlocked(ctx context.Context, rows []Row) {
	now := map[string]string{}
	for _, r := range rows {
		if err := m.usable(ctx, r); err != nil {
			key := string(r.Kind) + "/" + r.Name
			now[key] = err.Error()
			if m.blocked[key] != now[key] {
				m.Logger.Warn("packages: installed package not loaded", "kind", r.Kind, "name", r.Name, "reason", now[key])
			}
		}
	}
	m.blocked = now
}

// scriptGate says whether plugin's script is linked on pages: policy allows it
// and the owner granted site.scripts.
func (m *Manager) scriptGate(plugin string) bool {
	if m.scriptsPolicyRefuses(plugin) {
		return false
	}
	if m.Grants == nil || !m.Grants.Has(plugin, sdk.PermSiteScripts) {
		return false
	}
	for _, st := range m.Plugins.Statuses() {
		if st.Name == plugin {
			return st.Loaded && slices.Contains(st.Manifest.Permissions, sdk.PermSiteScripts)
		}
	}
	return false
}

func (m *Manager) reconcilePlugins(ctx context.Context, rows []Row) bool {
	// A plugin's script is linked on pages only while the owner grants site.scripts.
	// A grant row outlives an update that stops asking: it counts only while
	// the loaded manifest still requests site.scripts.
	render.SetPluginScriptGate(m.scriptGate)
	want := map[string]Row{}
	for _, r := range rows {
		if r.Kind != KindPlugin || !r.Enabled || r.State != StateInstalled {
			continue
		}
		if _, blocked := m.blocked["plugin/"+r.Name]; blocked {
			continue
		}
		want[r.Name] = r
	}
	changed := false
	for name, l := range m.loaded {
		if _, ok := want[name]; !ok && !l.pinned {
			m.Plugins.Unload(ctx, name)
			delete(m.loaded, name)
			changed = true
		}
	}
	grantsLoaded := false
	for name, row := range want {
		if l, ok := m.loaded[name]; ok && (l.pinned || l.sha == row.SHA256) {
			continue
		}
		if !grantsLoaded {
			// A plugin installed by another process (the CLI, a replica) comes with
			// grants only that process's memory holds: read them before loading, so
			// permission-gated hooks (builder.data) register at once.
			grantsLoaded = true
			if g, ok := m.Grants.(interface{ Load(context.Context) error }); ok {
				if err := g.Load(ctx); err != nil {
					m.Logger.Error("packages: grants not reloaded", "error", err)
				}
			}
		}
		p, _, err := m.loadUsable(ctx, KindPlugin, name)
		if err != nil {
			m.Logger.Error("packages: load plugin package", "plugin", name, "error", err)
			m.loaded[name] = loadedPlugin{sha: row.SHA256, err: err.Error()} // do not retry until it changes
			continue
		}
		if p.Has(PluginWasm) { // a widget-only package has no code to load
			m.loadPlugin(ctx, p)
		}
		m.loaded[name] = loadedPlugin{sha: row.SHA256, pkg: p}
		changed = true
	}
	m.grandfatherEntityFilter(ctx)
	return changed
}

// otherSections maps each section type shipped (sections/<type>.html) by an
// enabled, installed plugin other than self to that plugin, whether or not it
// is loaded yet.
func (m *Manager) otherSections(ctx context.Context, rows []Row, self string) map[string]string {
	out := map[string]string{}
	for _, r := range rows {
		if r.Kind != KindPlugin || r.Name == self || !r.Enabled || r.State != StateInstalled {
			continue
		}
		p, _, err := m.store.Load(ctx, KindPlugin, r.Name)
		if err != nil {
			continue
		}
		files, _ := fs.Glob(p.FS(), "sections/*.html")
		for _, f := range files {
			out[strings.TrimSuffix(f[len("sections/"):], ".html")] = r.Name
		}
	}
	return out
}

// shippedSectionRefusal is the reverse of PageSectionsOwnRefusal: it refuses p
// when it ships sections/<t>.html for a type another enabled, installed plugin
// declares in render_page.sections. Otherwise p's markup would take the type
// over on the next load, when the declarer is refused.
func (m *Manager) shippedSectionRefusal(ctx context.Context, rows []Row, p *Package) error {
	files, _ := fs.Glob(p.FS(), "sections/*.html")
	if len(files) == 0 {
		return nil
	}
	for _, r := range rows {
		if r.Kind != KindPlugin || r.Name == p.Name || !r.Enabled || r.State != StateInstalled {
			continue
		}
		var man sdk.Manifest
		if decodeManifest(r.Manifest, &man) != nil {
			continue
		}
		for _, t := range man.PageSections() {
			if slices.Contains(files, "sections/"+t+".html") {
				return fmt.Errorf("plugin %q cannot ship section type %q: plugin %q declares it in render_page.sections", p.Name, t, r.Name)
			}
		}
	}
	return nil
}

// loadPlugin loads a package's plugin into the runtime and publishes its
// public assets.
func (m *Manager) loadPlugin(ctx context.Context, p *Package) pluginhost.Status {
	man, _ := p.PluginManifest()
	wasm, err := p.Wasm()
	var assets pluginhost.Assets
	if err == nil {
		assets, err = pluginhost.AssetsFromFS(p.FS())
	}
	if err != nil {
		m.Logger.Error("packages: plugin files", "plugin", p.Name, "error", err)
		return pluginhost.Status{Name: p.Name, Manifest: man, Error: err.Error()}
	}
	if err == nil && len(man.PageSections()) > 0 {
		if rows, lerr := m.store.List(ctx); lerr == nil {
			assets.OtherSections = m.otherSections(ctx, rows, p.Name)
		}
	}
	if man.PagePathFallback {
		if rows, lerr := m.store.List(ctx); lerr == nil {
			assets.OtherFallbackPrefixes = otherFallbackPrefixes(rows, p.Name)
		}
	}
	st := m.Plugins.LoadWith(ctx, man, wasm, assets)
	if st.Loaded {
		var css, js string
		if p.Has(PluginAssetCSS) {
			css = "/p/" + p.Name + "/assets/plugin.css"
		}
		if p.Has(PluginAssetJS) {
			js = "/p/" + p.Name + "/assets/plugin.js"
		}
		render.SetPluginAssets(p.Name, css, js)
	}
	return st
}

// Public asset files a plugin may ship; pages link them when present.
const (
	PluginAssetCSS = "assets/plugin.css"
	PluginAssetJS  = "assets/plugin.js"
)

func (m *Manager) reconcileTheme(ctx context.Context, rows []Row) bool {
	cfg, err := m.store.Config(ctx)
	if err != nil {
		m.Logger.Error("packages: config", "error", err)
		return false
	}
	name, sha := cfg.ActiveTheme, ""
	for _, r := range rows {
		if r.Kind == KindTheme && r.Name == name {
			sha = r.SHA256
		}
	}
	m.themeNote = ""
	if reason, blocked := m.blocked["theme/"+name]; blocked && name != "" {
		m.themeNote = fmt.Sprintf("theme %q is not applied (%s); the built-in theme is serving", name, reason)
		sha = ""
	}
	if name != "" && sha == "" { // the row is gone or blocked: fall back to the built-in theme
		name = ""
	}
	stamp := ""
	if name != "" {
		if t, err := m.store.ThemeSettingsStamp(ctx, name); err == nil && !t.IsZero() {
			stamp = t.Format(time.RFC3339Nano)
		}
	}
	if name == m.theme.name && sha == m.theme.sha {
		if stamp == m.theme.stamp {
			return false
		}
		// Only the theme's settings changed (here or on another replica).
		settings, _ := m.ThemeSettings(ctx, name)
		m.Engine.SetSettings(settings)
		m.theme.stamp = stamp
		return true
	}
	key := name + "@" + sha
	if key == m.theme.failedSHA {
		return false
	}
	m.theme.failedSHA = ""
	layers, _, err := m.themeLayers(ctx, name)
	if err == nil {
		m.Engine.SetThemeName(name)
		err = m.Engine.SetTheme(layers...)
	}
	if err != nil {
		m.theme.err, m.theme.failedSHA = err, name+"@"+sha
		m.Logger.Error("packages: theme not applied; the previous theme keeps serving", "theme", name, "error", err)
		// A release that no longer parses the active theme (a template func
		// it calls is gone) leaves the site on the built-in theme with nothing
		// failing at request time; the supervisor's gate has to see it.
		render.NoteBootFault("theme-not-applied:" + name)
		return false
	}
	settings, _ := m.ThemeSettings(ctx, name)
	m.Engine.SetSettings(settings)
	m.theme = appliedTheme{name: name, sha: sha, stamp: stamp}
	m.Logger.Info("packages: theme applied", "theme", orDefault(name))
	return true
}

func orDefault(name string) string {
	if name == "" {
		return DefaultTheme
	}
	return name
}

// ThemeError is why the active theme could not be applied ("" when it was).
func (m *Manager) ThemeError() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.themeNote != "" {
		return m.themeNote
	}
	if m.theme.err != nil && m.theme.failedSHA != "" {
		return m.theme.err.Error()
	}
	return ""
}

// ActiveTheme is the theme the process is serving with (DefaultTheme for the built-in).
func (m *Manager) ActiveTheme() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return orDefault(m.theme.name)
}

// LoadDevDir loads plugins from a directory (HATAMOTO_PLUGIN_DIR, development
// only) as unsigned in-memory packages. They replace an installed package of
// the same name and are not stored.
func (m *Manager) LoadDevDir(ctx context.Context, dir string) {
	if m.Plugins == nil || dir == "" {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			m.Logger.Error("packages: read plugin dir", "dir", dir, "error", err)
		}
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, e := range entries {
		pdir := filepath.Join(dir, e.Name())
		if fi, err := os.Stat(filepath.Join(pdir, PluginManifest)); err != nil || fi.IsDir() {
			continue
		}
		raw, err := PackDir(pdir, nil)
		var p *Package
		if err == nil {
			p, err = Parse(raw, DefaultLimits)
		}
		if err != nil {
			m.Logger.Error("packages: plugin dir", "plugin", e.Name(), "error", err)
			continue
		}
		if isCommercial(p) {
			m.Logger.Error("packages: plugin dir: commercial plugins are not loaded from the plugin dir", "plugin", p.Name)
			continue
		}
		m.loadPlugin(ctx, p)
		m.loaded[p.Name] = loadedPlugin{sha: "dir", pkg: p, pinned: true}
	}
	m.refreshTemplates()
}

// PluginPackage returns the parsed package of a loaded plugin (its public
// assets and ui/ files), nil when it is not loaded.
func (m *Manager) PluginPackage(name string) *Package {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.loaded[name].pkg
}

// Rows lists the installed packages, plugins first.
func (m *Manager) Rows(ctx context.Context) ([]Row, error) {
	rows, err := m.store.List(ctx)
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Kind > rows[j].Kind })
	return rows, err
}
