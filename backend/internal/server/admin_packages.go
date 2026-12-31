package server

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/jsontext"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin"
	"hatamoto.dev/core/internal/admin/schemaform"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/permtext"
	"hatamoto.dev/core/internal/pluginhost"
	"hatamoto.dev/core/internal/plugmanifest"
	"hatamoto.dev/core/internal/render"
	"hatamoto.dev/core/internal/themestrings"
	"hatamoto.dev/sdk"
)

// packageAdmin adapts the package manager to the Plugins and Themes pages.
type packageAdmin struct {
	s *Server

	mu       sync.Mutex
	cached   *packages.Index
	cacheErr error
	cachedAt time.Time
	// fetchedAt is when cached was last read from the registry successfully
	// (not when it was last served, and not moved by a failed fetch): what the pages show as "refreshed N ago".
	fetchedAt time.Time
}

const registryCacheTTL = 30 * time.Second

func (p *packageAdmin) mgr() *packages.Manager { return p.s.packages }

// actorCtx tags ctx with the signed-in admin user, so the audit log says who
// made a package change.
func actorCtx(ctx context.Context) context.Context {
	u, ok := admin.UserFromContext(ctx)
	if !ok {
		return ctx
	}
	id, _ := uuid.Parse(u.ID)
	return packages.WithActor(ctx, packages.Actor{ID: id, Email: u.Email, Name: u.Name})
}

// index is the verified registry index, cached briefly so one page view reads
// the registry once however many lists it builds.
func (p *packageAdmin) index(ctx context.Context) (*packages.Index, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if time.Since(p.cachedAt) < registryCacheTTL {
		return p.cached, p.cacheErr
	}
	if p.mgr().Registry == nil {
		return nil, packages.ErrRegistryOff
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	p.cached, p.cacheErr = p.mgr().Registry.Fetch(ctx)
	p.cachedAt = time.Now()
	if p.cacheErr == nil {
		p.fetchedAt = p.cachedAt
	}
	return p.cached, p.cacheErr
}

// refresh drops the cache (errors included) so the next read asks the registry.
func (p *packageAdmin) refresh() {
	p.mu.Lock()
	p.cachedAt = time.Time{}
	p.mu.Unlock()
}

func (p *packageAdmin) fetchedTime() time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.fetchedAt
}

// registryHost is the configured registry's host name ("" when off or unset).
func (p *packageAdmin) registryHost() string {
	if p.s == nil || p.s.cfg.Packages.RegistryOff() {
		return ""
	}
	if u, err := url.Parse(p.s.cfg.Packages.RegistryURL); err == nil {
		return u.Host
	}
	return ""
}

// registryURL is the configured registry's URL ("" when off or unset).
func (p *packageAdmin) registryURL() string {
	if p.s == nil || p.s.cfg.Packages.RegistryOff() {
		return ""
	}
	return p.s.cfg.Packages.RegistryURL
}

// developerRegistryURL is the developer index's URL ("" when there is none).
func (p *packageAdmin) developerRegistryURL() string {
	if p.s == nil || p.s.packages == nil || p.s.packages.DeveloperRegistry == nil {
		return ""
	}
	return p.s.packages.DeveloperRegistry.URL
}

func (p *packageAdmin) installedVersions(ctx context.Context) map[string]string {
	out := map[string]string{}
	rows, _ := p.mgr().Rows(ctx)
	for _, r := range rows {
		out[string(r.Kind)+"/"+r.Name] = r.Version
	}
	return out
}

// updateFor is the registry's version when it is newer than the installed one.
func (p *packageAdmin) updateFor(ctx context.Context, kind packages.Kind, name, installed string) string {
	idx, err := p.index(ctx)
	if err != nil || idx == nil {
		return ""
	}
	if e, ok := idx.Find(kind, name); ok && packages.Newer(e.Version, installed) {
		return e.Version
	}
	return ""
}

// previewTypeChanges is what the prompt says an update will add to content
// types. A disabled plugin is not extended by an update (it is when it is
// enabled again), so there is nothing to review for it.
func previewTypeChanges(enabled bool, in []packages.TypeChange) []admin.TypeChange {
	if !enabled {
		return nil
	}
	return adminTypeChanges(in)
}

// adminTypeChanges turns the install preview into the prompt's list. Fields
// the plugin dropped (Missing) are not shown.
func adminTypeChanges(in []packages.TypeChange) []admin.TypeChange {
	var out []admin.TypeChange
	for _, tc := range in {
		out = append(out, admin.TypeChange{Name: tc.Name, Added: tc.Labels, Kept: tc.Retyped})
	}
	return out
}

// newPermissions are the registry entry's permissions that the installed
// manifest does not list: what an update would ask for on top of today.
func newPermissions(offered, installed []string) []string {
	var out []string
	for _, perm := range offered {
		if !slices.Contains(installed, perm) && !slices.Contains(out, perm) {
			out = append(out, perm)
		}
	}
	return out
}

// updateNewFor lists the permissions the registry's newer version of a plugin
// asks for beyond the installed manifest's. It reads the cached index only.
func (p *packageAdmin) updateNewFor(ctx context.Context, name, installed string, have []string) []string {
	idx, err := p.index(ctx)
	if err != nil || idx == nil {
		return nil
	}
	if e, ok := idx.Find(packages.KindPlugin, name); ok && packages.Newer(e.Version, installed) {
		return newPermissions(e.Permissions, have)
	}
	return nil
}

// unreviewedProblem says why a plugin package must not be installed when it
// asks for permissions beyond what the registry entry of that name lists as
// reviewed. It applies only to a package the registry itself signs (the
// signer is the registry's key; a self-built upload of the same name is the
// owner's own) and to an entry that lists permissions at all; "" otherwise,
// and when the registry has no entry or cannot be read, as before.
func (p *packageAdmin) unreviewedProblem(ctx context.Context, name, signer string, requested []string) string {
	if !packages.IsFirstPartyKey(signer) {
		return ""
	}
	idx, err := p.index(ctx)
	if err != nil || idx == nil {
		return ""
	}
	e, ok := idx.Find(packages.KindPlugin, name)
	if !ok || e.Permissions == nil {
		return ""
	}
	extra := newPermissions(requested, e.Permissions)
	if len(extra) == 0 {
		return ""
	}
	return "Can't install " + name + ": it asks for permissions the registry did not review (" + strings.Join(extra, ", ") + ")."
}

func (p *packageAdmin) Registry(ctx context.Context) admin.RegistryView {
	idx, err := p.index(ctx)
	switch {
	case errors.Is(err, packages.ErrRegistryOff):
		return admin.RegistryView{Off: true}
	case err != nil:
		return admin.RegistryView{Err: err.Error(), Host: p.registryHost(), FetchedAt: p.fetchedTime()}
	}
	have := p.installedVersions(ctx)
	v := admin.RegistryView{Host: p.registryHost(), FetchedAt: p.fetchedTime()}
	for _, e := range idx.Packages {
		v.Entries = append(v.Entries, p.registryEntry(e, have))
	}
	p.addDeveloperEntries(ctx, &v, have)
	sortRegistryEntries(v.Entries)
	return v
}

// addDeveloperEntries appends the developer index's entries to v. The developer
// index has its own cache and error: when it is off or cannot be read, v keeps
// the main list and no error.
func (p *packageAdmin) addDeveloperEntries(ctx context.Context, v *admin.RegistryView, have map[string]string) {
	dev, err := p.mgr().DeveloperIndex(ctx, false)
	switch {
	case errors.Is(err, packages.ErrRegistryOff):
		return
	case err != nil:
		p.s.logger.Debug("packages: developer index", "error", err)
		return
	}
	p.appendDeveloper(v, dev, have)
}

// appendDeveloper adds the entries of dev that it does not revoke: a revoked
// package must not be offered, as the public directory does not.
func (p *packageAdmin) appendDeveloper(v *admin.RegistryView, dev *packages.Index, have map[string]string) {
	v.DeveloperAvail = true
	for _, e := range dev.Packages {
		if !packages.Revoked(dev, e) {
			v.Entries = append(v.Entries, p.registryEntry(e, have))
		}
	}
}

// registryEntry is the admin's view of one index entry; have maps kind/name to
// the installed version.
func (p *packageAdmin) registryEntry(e packages.Entry, have map[string]string) admin.RegistryEntry {
	cur, installed := have[string(e.Kind)+"/"+e.Name]
	out := admin.RegistryEntry{
		Kind: string(e.Kind), Name: e.Name, Version: e.Version, Description: e.Description, Homepage: e.Homepage,
		Permissions: e.Permissions, Installed: installed, InstalledVersion: cur, Update: installed && packages.Newer(e.Version, cur),
		Title: e.Title, Author: e.Author, Tier: e.Tier, Category: e.Category, About: e.About, Source: e.Source, Commit: e.Commit,
		Features: e.Features, Size: e.Size, Featured: e.Featured, Tags: registryTags(e.Tags),
		Screenshot: packages.ScreenshotURL(screenshotBase(e.Tier, p.registryURL(), p.developerRegistryURL()), e.Screenshot), SiteType: e.SiteType, Flags: slices.Clone(e.Flags),
	}
	if e.Tier == packages.TierDeveloper {
		// Only the main registry features packages.
		out.Featured = false
		out.Developer = true
		if pub, err := packages.ParsePublicKey(e.SignerKey); err == nil {
			out.SignerKeyID = packages.KeyID(pub)
		}
	}
	return out
}

// sortRegistryEntries puts first-party entries first, then orders by name
// (stable), so every caller lists the same way.
func sortRegistryEntries(entries []admin.RegistryEntry) {
	slices.SortStableFunc(entries, func(a, b admin.RegistryEntry) int {
		if c := firstPartyRank(a) - firstPartyRank(b); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
}

func firstPartyRank(e admin.RegistryEntry) int {
	if e.Tier == packages.TierFirstParty {
		return 0
	}
	return 1
}

func (p *packageAdmin) RefreshRegistry(ctx context.Context) admin.RegistryView {
	p.refresh()
	// The developer index has its own cache and error: when it cannot be read
	// the main registry still works. Reading it also applies its revocations.
	if _, err := p.mgr().DeveloperIndex(ctx, true); err != nil && !errors.Is(err, packages.ErrRegistryOff) {
		p.s.logger.Debug("packages: developer index refresh", "error", err)
	}
	return p.Registry(ctx)
}

func (p *packageAdmin) Fetch(ctx context.Context, kind, name string) ([]byte, error) {
	if p.mgr().Registry == nil {
		return nil, &admin.Refusal{Msg: "No registry is set up."}
	}
	data, err := p.mgr().FetchFromRegistry(ctx, packages.Kind(kind), name)
	return data, refusal(err)
}

// refusal turns what the owner should read into an admin.Refusal; anything
// else (database, internal) passes through to be logged.
func refusal(err error) error {
	var pe *packages.ParseError
	var need *packages.ConfirmationRequired
	var rr *packages.RollbackRefusedError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &need):
		return &admin.Refusal{Msg: need.Error() + ". Start the install again and confirm it."}
	case errors.As(err, &pe), errors.Is(err, packages.ErrUninstalling), errors.Is(err, packages.ErrLanguagePackNotInstallable), errors.Is(err, packages.ErrIndexExpired), errors.Is(err, packages.ErrIndexNotFresh), errors.Is(err, packages.ErrInsecureURL),
		errors.Is(err, packages.ErrUnsigned), errors.Is(err, packages.ErrUntrustedKey), errors.Is(err, packages.ErrBadSignature),
		errors.Is(err, packages.ErrUnsignedNotAllowed), errors.Is(err, packages.ErrSignerNotAllowed), errors.Is(err, packages.ErrDevDisabled),
		errors.Is(err, packages.ErrReservedName), errors.Is(err, packages.ErrPermission), errors.Is(err, packages.ErrRegistryOff), errors.Is(err, packages.ErrCommunityScripts), errors.Is(err, packages.ErrCommunityTags), errors.Is(err, packages.ErrCommunityCSP),
		errors.Is(err, packages.ErrDeveloperOff), errors.Is(err, packages.ErrDeveloperKeyMismatch), errors.Is(err, packages.ErrDeveloperSignerChanged), errors.Is(err, packages.ErrRevoked), errors.Is(err, packages.ErrRedirectPathTaken), errors.Is(err, packages.ErrAccessProviderTaken), errors.Is(err, packages.ErrPageFallbackTaken),
		errors.Is(err, packages.ErrCommercialNotEntitled), errors.Is(err, packages.ErrCommercialSigner),
		errors.As(err, &rr), errors.Is(err, packages.ErrVersionCurrent), errors.Is(err, packages.ErrNoSettingsRecord), errors.Is(err, packages.ErrNoSnapshot):
		return &admin.Refusal{Msg: strings.TrimPrefix(err.Error(), "package: ")}
	}
	if strings.Contains(err.Error(), "registry") || strings.Contains(err.Error(), "download") {
		return &admin.Refusal{Msg: err.Error()}
	}
	return err
}

func (p *packageAdmin) Inspect(ctx context.Context, data []byte) (admin.PackageSummary, error) {
	pkg, err := packages.ParseNew(data, packages.DefaultLimits)
	if err != nil {
		return admin.PackageSummary{}, refusal(err)
	}
	sum := admin.PackageSummary{Kind: string(pkg.Kind), Name: pkg.Name, Version: pkg.Version}
	origin, developerKey, policyErr := p.mgr().PolicyOrigin(ctx, pkg, packages.SourceUpload)
	switch pkg.Kind {
	case packages.KindPlugin:
		m, _ := pkg.PluginManifest()
		sum.Description, sum.Permissions, sum.AllowedHosts = m.Description, m.Asked(), m.AllowedHosts
		sum.Refused = packages.RefusedPermissions(origin, pkg)
		sum.RequestHeaders, sum.CSP = m.RequestHeaders, permtext.CSPLines(m.CSP)
		sum.RedirectHosts = m.RedirectHosts
		sum.ContentTypes = packages.ContentTypeNames(pkg)
		sum.EntitySchema = m.EntitySchema
		if m.EntitySchema != "" {
			if cts, err := pkg.EntitySchemas(); err == nil {
				for _, ct := range cts {
					if ct.Slug == m.EntitySchema {
						sum.EntitySchemaName = ct.Name
					}
				}
			}
			if sum.EntitySchemaName == "" {
				sum.EntitySchemaName = m.EntitySchema
			}
		}
		sum.Tags = tagInfos(pkg)
		sum.DeclaresRuns = len(m.Runs) > 0
		for _, r := range m.Runs {
			sum.Proposes = sum.Proposes || len(r.Proposes) > 0
		}
	case packages.KindTheme:
		m, _ := pkg.ThemeMeta()
		sum.Description = m.Description
	case packages.KindKit:
		k, _ := pkg.Kit()
		sum.Description = k.Description
		sum.Problem = "A kit is applied from Settings > Kits, not installed here."
	case packages.KindLanguagePack:
		if lp, err := pkg.LanguagePack(); err == nil {
			sum.Description = "Language pack " + lp.Tag
		}
		sum.Problem = "A language pack is installed from Settings > Locales or with hatamoto package install, not here."
	}
	if pkg.Signature != nil {
		sum.Signed, sum.Signer = true, pkg.Signature.Signer
	}
	if policyErr != nil {
		sum.Problem = policyErr.Error()
	}
	// A language pack is never installed from this prompt: no community, review or store checks.
	if pkg.Kind == packages.KindLanguagePack {
		return sum, nil
	}
	if sum.Problem == "" && pkg.Kind == packages.KindPlugin {
		if err := packages.CheckCommunityCSP(origin, pkg); err != nil {
			sum.Problem = err.Error()
		}
	}
	if sum.Problem == "" && pkg.Kind == packages.KindPlugin {
		if err := packages.CheckCommunityTags(origin, pkg); err != nil {
			sum.Problem = err.Error()
		}
	}
	if sum.Problem == "" && pkg.Kind == packages.KindPlugin {
		sum.Problem = p.unreviewedProblem(ctx, pkg.Name, sum.Signer, slices.DeleteFunc(slices.Clone(sum.Permissions), func(perm string) bool { return perm == sdk.PermUICamera }))
	}
	if row, err := p.mgr().Store().Get(ctx, pkg.Kind, pkg.Name); err == nil {
		sum.Updating, sum.InstalledVersion = true, row.Version
		if p.s.plugins != nil {
			sum.Granted = p.s.plugins.Grants().Granted(pkg.Name)
		}
		if row.State == packages.StateUninstalling {
			sum.Problem = packages.ErrUninstalling.Error()
		}
		// Install refuses this whatever Confirm says, so do not offer it.
		if err := packages.CheckDeveloperPin(row, pkg, developerKey); err != nil && sum.Problem == "" {
			sum.Problem = err.Error()
		}
		if pkg.Kind == packages.KindPlugin {
			// What the install would do to content types: create the missing
			// ones, extend the ones this plugin owns (only while it is enabled).
			// A failed read keeps the plain list.
			if create, extend, err := p.mgr().SchemaPreview(ctx, pkg); err == nil {
				sum.ContentTypes, sum.TypeChanges = create, previewTypeChanges(row.Enabled, extend)
			}
		}
	}
	// First-party is a claim about whose plugin this is, so it needs a
	// verified signature and a name on the first-party list.
	sum.FirstParty = sum.Problem == "" && packages.Classify(pkg.Name, sum.Signer) == packages.OriginFirstParty
	if need, err := p.mgr().NeedsConfirmation(ctx, pkg, packages.SourceUpload); err == nil && need != nil {
		c := &admin.ConfirmInfo{Name: need.Name, Downgrade: need.Downgrade, SignerChange: need.SignerChange,
			WidenedAccess: need.WidenedAccess, NewHosts: need.NewHosts, NewFetchAny: need.NewFetchAny, NewIsland: need.NewIsland, NewScripts: need.NewScripts, NewEntitiesFilter: need.NewEntitiesFilter, NewClientKey: need.NewClientKey, NewCommentsModerate: need.NewCommentsModerate, NewCommentsIdentity: need.NewCommentsIdentity, NewFormsFilesLink: need.NewFormsFilesLink, NewMediaPrivate: need.NewMediaPrivate, NewEventsPersonal: need.NewEventsPersonal, NewAccessIdentity: need.NewAccessIdentity, NewSharesIdentity: need.NewSharesIdentity, NewEntityWrite: need.NewEntityWrite, EntitySchemaChanged: need.EntitySchemaChanged, OldEntitySchema: need.OldEntitySchema, NewEntitySchema: need.NewEntitySchema, NewEntityFields: need.NewEntityFields, NewCSPHosts: need.NewCSPHosts, NewRequestHeaders: need.NewRequestHeaders, NewRedirectPaths: need.NewRedirectPaths, NewRedirectHosts: need.NewRedirectHosts, NewTagHosts: need.NewTagHosts, TagCategoryChanged: need.TagCategoryChanged,
			OldVersion: need.OldVersion, NewVersion: need.NewVersion, OldSigner: need.OldSigner, NewSigner: need.NewSigner}
		for _, m := range need.Missing {
			c.Missing = append(c.Missing, admin.MissingSection{Type: m.Type, Uses: m.Uses})
		}
		sum.Confirm = c
	}
	return sum, nil
}

func (p *packageAdmin) Install(ctx context.Context, data []byte, source string, grant []string, confirm bool) error {
	// The prompt hides its Install button for a package the registry did not
	// review; a posted form must not get past that.
	if pkg, err := packages.Parse(data, packages.DefaultLimits); err == nil && pkg.Kind == packages.KindPlugin {
		m, _ := pkg.PluginManifest()
		signer := ""
		if pkg.Signature != nil {
			signer = pkg.Signature.Signer
		}
		if msg := p.unreviewedProblem(ctx, pkg.Name, signer, m.Permissions); msg != "" {
			return &admin.Refusal{Msg: msg}
		}
	}
	out, err := p.mgr().Install(actorCtx(ctx), data, packages.InstallRequest{Source: packages.Source(source), Grant: grant, Confirm: confirm})
	if err == nil && out != nil && out.RolledBack != nil {
		return &admin.Refusal{Msg: admin.AutoRollbackText(adminRollbackNotice(*out.RolledBack, time.Time{})), RolledBack: true}
	}
	return refusal(err)
}

func (p *packageAdmin) SetEnabled(ctx context.Context, name string, on bool) error {
	return enableRefusal(p.mgr().SetEnabled(actorCtx(ctx), name, on))
}

// enableRefusal turns the refusals enabling a plugin can produce (revoked, a
// redirect path another plugin holds) into readable ones; anything else is
// left as it is.
func enableRefusal(err error) error {
	if errors.Is(err, packages.ErrRevoked) || errors.Is(err, packages.ErrRedirectPathTaken) || errors.Is(err, packages.ErrAccessProviderTaken) || errors.Is(err, packages.ErrPageFallbackTaken) ||
		errors.Is(err, packages.ErrCommercialNotEntitled) || errors.Is(err, packages.ErrCommercialSigner) {
		return refusal(err)
	}
	return err
}

func (p *packageAdmin) Uninstall(ctx context.Context, kind, name string, dropData, dropContentTypes bool) error {
	err := p.mgr().Uninstall(actorCtx(ctx), packages.Kind(kind), name, packages.UninstallOpts{DropData: dropData, DropContentTypes: dropContentTypes})
	if errors.Is(err, packages.ErrThemeActive) {
		return admin.ErrThemeActive
	}
	if err == nil && kind == string(packages.KindPlugin) {
		p.s.resetMailQuota(name)
	}
	return err
}

// resetMailQuota returns an uninstalled plugin to the default quota: the
// uninstall deleted its stored value, so a reinstall starts from the default.
func (s *Server) resetMailQuota(name string) {
	if s.mailQuotas != nil {
		s.mailQuotas.Forget(name)
	}
	if s.plugins != nil {
		s.plugins.SetMailQuota(name, pluginhost.DefaultMailPerHour)
	}
}

func (p *packageAdmin) ContentTypes(ctx context.Context, name string) []admin.ContentTypeUse {
	uses, err := p.mgr().ContentTypeUses(ctx, name)
	if err != nil {
		return nil
	}
	out := make([]admin.ContentTypeUse, len(uses))
	for i, u := range uses {
		out[i] = admin.ContentTypeUse{Slug: u.Slug, Name: u.Name, Entries: u.Entries}
	}
	return out
}

func (p *packageAdmin) IsTagPack(ctx context.Context, name string) bool {
	return p.mgr().IsTagPack(ctx, name)
}

func (p *packageAdmin) AllowUnsigned(ctx context.Context) bool {
	cfg, err := p.mgr().Store().Config(ctx)
	return err == nil && cfg.AllowUnsigned
}

func (p *packageAdmin) AllowDeveloper(ctx context.Context) bool {
	cfg, err := p.mgr().Store().Config(ctx)
	return err == nil && cfg.AllowDeveloper
}

func (p *packageAdmin) SetAllowDeveloper(ctx context.Context, on bool) error {
	return p.mgr().SetAllowDeveloper(actorCtx(ctx), on)
}

func (p *packageAdmin) UnsignedState(ctx context.Context) admin.UnsignedState {
	cfg, err := p.mgr().Store().Config(ctx)
	if err != nil {
		return admin.UnsignedState{}
	}
	return admin.UnsignedState{On: cfg.AllowUnsigned, Until: cfg.AllowUnsignedUntil}
}

func (p *packageAdmin) SetAllowUnsigned(ctx context.Context, on bool, until *time.Time, duration string) error {
	return p.mgr().SetAllowUnsigned(actorCtx(ctx), on, until, duration)
}

// Signers lists the trusted keys with derived names: the built-in first-party
// key, or "Custom signer <key id>" for a key from the environment.
func (p *packageAdmin) Signers(context.Context) []admin.SignerInfo {
	builtIn := ""
	if pub, err := packages.ParsePublicKey(config.FirstPartyKey); err == nil {
		builtIn = packages.KeyID(pub)
	}
	var out []admin.SignerInfo
	for id, pub := range p.mgr().Trust {
		sum := sha256.Sum256(pub)
		s := admin.SignerInfo{
			Name: "Custom signer " + id, Source: "Environment", Algorithm: packages.Algorithm,
			Fingerprint: "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:]),
		}
		if id == builtIn {
			s.Name, s.Source = "First-party key", "Built in"
		}
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b admin.SignerInfo) int {
		if (a.Source == "Built in") != (b.Source == "Built in") {
			if a.Source == "Built in" {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out
}

func (p *packageAdmin) Themes(ctx context.Context) ([]admin.ThemeInfo, error) {
	rows, err := p.mgr().Rows(ctx)
	if err != nil {
		return nil, err
	}
	active := p.mgr().ActiveTheme()
	out := []admin.ThemeInfo{{Name: packages.DefaultTheme, Builtin: true, Active: active == packages.DefaultTheme}}
	for _, r := range rows {
		if r.Kind != packages.KindTheme {
			continue
		}
		var meta packages.ThemeMeta
		_ = jsonx.Unmarshal(r.Manifest, &meta, jsonx.StoredLoose)
		out = append(out, admin.ThemeInfo{
			Name: r.Name, Version: r.Version, Description: meta.Description, Active: r.Name == active,
			Signed: r.Signed(), Signer: r.SignerKeyID, Source: string(r.Source),
			HasSettings: themeHasSettings(r.Manifest),
			Update:      p.updateFor(ctx, packages.KindTheme, r.Name, r.Version),
			Blocked:     p.mgr().Blocked(packages.KindTheme, r.Name),
			Revoked:     r.DisabledReason,
		})
	}
	return out, nil
}

func (p *packageAdmin) MissingSections(ctx context.Context, theme string) ([]admin.MissingSection, error) {
	ms, err := p.mgr().MissingSections(ctx, theme)
	out := make([]admin.MissingSection, 0, len(ms))
	for _, m := range ms {
		out = append(out, admin.MissingSection{Type: m.Type, Uses: m.Uses})
	}
	return out, err
}

// Activate switches the theme. The admin showed the owner the missing section
// types on the confirmation page, so the check is not repeated.
func (p *packageAdmin) Activate(ctx context.Context, theme string) error {
	return refusal(p.mgr().Activate(actorCtx(ctx), theme, true))
}

// adminThemeVersion converts a kept version for the admin.
func adminThemeVersion(v packages.ThemeVersion) admin.ThemeVersion {
	return admin.ThemeVersion{Version: v.Version, SHA256: v.SHA256, Signer: v.SignerKeyID,
		KeptAt: v.KeptAt, Current: v.Current, Refused: v.Refused}
}

func (p *packageAdmin) ThemeVersions(ctx context.Context, theme string) ([]admin.ThemeVersion, error) {
	vs, err := p.mgr().ThemeVersions(ctx, theme)
	if errors.Is(err, packages.ErrNotFound) {
		return nil, admin.ErrVersionNotKept
	}
	out := make([]admin.ThemeVersion, 0, len(vs))
	for _, v := range vs {
		out = append(out, adminThemeVersion(v))
	}
	return out, err
}

func (p *packageAdmin) ThemeRollbackCheck(ctx context.Context, theme, sha string) (admin.ThemeRollbackCheck, error) {
	c, err := p.mgr().CheckRollback(ctx, theme, sha)
	if errors.Is(err, packages.ErrNotFound) {
		return admin.ThemeRollbackCheck{}, admin.ErrVersionNotKept
	}
	if err != nil {
		return admin.ThemeRollbackCheck{}, refusal(err)
	}
	out := admin.ThemeRollbackCheck{ThemeVersion: adminThemeVersion(c.ThemeVersion), SettingsAt: c.SettingsAt}
	for _, m := range c.Missing {
		out.Missing = append(out.Missing, admin.MissingSection{Type: m.Type, Uses: m.Uses})
	}
	return out, nil
}

// RollbackTheme activates a kept version. The admin showed the owner the
// missing section types on the confirmation page, so Force skips that check.
func (p *packageAdmin) RollbackTheme(ctx context.Context, theme, sha string, restoreSettings bool) error {
	err := p.mgr().Rollback(actorCtx(ctx), theme, sha, packages.RollbackOptions{RestoreSettings: restoreSettings, Force: true})
	if errors.Is(err, packages.ErrNotFound) {
		return admin.ErrVersionNotKept
	}
	return refusal(err)
}

// adminRollbackNotice converts an automatic rollback outcome for the admin.
func adminRollbackNotice(a packages.AutoRollback, at time.Time) admin.PluginRollbackNotice {
	return admin.PluginRollbackNotice{Name: a.Name, From: a.FromVersion, To: a.ToVersion,
		Reason: a.Reason, Refused: a.Refused, At: at}
}

// adminPluginVersion converts a kept plugin version for the admin.
func adminPluginVersion(v packages.PluginVersion) admin.PluginVersion {
	return admin.PluginVersion{Version: v.Version, SHA256: v.SHA256, Signer: v.SignerKeyID,
		KeptAt: v.KeptAt, SnapshotAt: v.SnapshotAt, Current: v.Current, Refused: v.Refused}
}

func (p *packageAdmin) PluginVersions(ctx context.Context, name string) ([]admin.PluginVersion, error) {
	vs, err := p.mgr().PluginVersions(ctx, name)
	if errors.Is(err, packages.ErrNotFound) {
		return nil, admin.ErrVersionNotKept
	}
	if err != nil {
		return nil, err
	}
	out := make([]admin.PluginVersion, 0, len(vs))
	for _, v := range vs {
		out = append(out, adminPluginVersion(v))
	}
	return out, nil
}

func (p *packageAdmin) PluginRollbackCheck(ctx context.Context, name, sha string) (admin.PluginRollbackCheck, error) {
	c, err := p.mgr().CheckPluginRollback(ctx, name, sha)
	if errors.Is(err, packages.ErrNotFound) {
		return admin.PluginRollbackCheck{}, admin.ErrVersionNotKept
	}
	if err != nil {
		return admin.PluginRollbackCheck{}, refusal(err)
	}
	out := admin.PluginRollbackCheck{PluginVersion: adminPluginVersion(c.PluginVersion), HasSnapshot: c.HasSnapshot, SchemaNote: c.SchemaNote}
	if c.GrantsThen != nil && !slices.Equal(sortedCopy(c.GrantsNow), sortedCopy(c.GrantsThen)) {
		out.GrantsChange = c.GrantsThen
	}
	return out, nil
}

// sortedCopy returns a sorted copy of s.
func sortedCopy(s []string) []string {
	c := slices.Clone(s)
	slices.Sort(c)
	return c
}

// RollbackPlugin puts a kept version back. The confirm page showed the owner
// what changes, so the gates that need the page are not asked again.
func (p *packageAdmin) RollbackPlugin(ctx context.Context, name, sha string, allowNoSnapshot bool) error {
	err := p.mgr().RollbackPlugin(actorCtx(ctx), name, sha, packages.PluginRollbackOptions{AllowNoSnapshot: allowNoSnapshot})
	if errors.Is(err, packages.ErrNotFound) {
		return admin.ErrVersionNotKept
	}
	return refusal(err)
}

// rollbackNoticeWindow is how long an automatic rollback stays on the Plugins page.
const rollbackNoticeWindow = 7 * 24 * time.Hour

func (p *packageAdmin) PluginRollbackNotices(ctx context.Context) map[string]admin.PluginRollbackNotice {
	rows, err := p.mgr().Store().AutoRollbackNotices(ctx, time.Now().Add(-rollbackNoticeWindow))
	if err != nil {
		p.s.logger.Error("plugin rollback notices", "error", err)
		return nil
	}
	out := make(map[string]admin.PluginRollbackNotice, len(rows))
	for _, r := range rows {
		vs, err := p.mgr().Store().Versions(ctx, packages.KindPlugin, r.Plugin)
		if err != nil {
			continue
		}
		n := admin.PluginRollbackNotice{Name: r.Plugin, Reason: r.Failure, At: r.CreatedAt}
		for _, v := range vs {
			switch v.SHA256 {
			case r.SHA256:
				n.From = v.Version
			case r.NextSHA256:
				n.To = v.Version
			}
		}
		out[r.Plugin] = n
	}
	for name, f := range p.mgr().FailingPlugins() {
		if n, ok := p.failingNotice(ctx, name, f); ok {
			out[name] = n
		}
	}
	return out
}

// failingNotice is the notice for a plugin whose live version failed calls
// in a row, when that version is still live and the one it replaced is kept.
func (p *packageAdmin) failingNotice(ctx context.Context, name string, f packages.FailingPlugin) (admin.PluginRollbackNotice, bool) {
	st := p.mgr().Store()
	live, err := st.Get(ctx, packages.KindPlugin, name)
	if err != nil || live.SHA256 != f.SHA {
		return admin.PluginRollbackNotice{}, false
	}
	vs, err := st.Versions(ctx, packages.KindPlugin, name)
	if err != nil {
		return admin.PluginRollbackNotice{}, false
	}
	n := admin.PluginRollbackNotice{Name: name, From: live.Version, ToSHA: f.PrevSHA, Failing: true}
	for _, v := range vs {
		if v.SHA256 == f.PrevSHA {
			n.To = v.Version
			return n, true
		}
	}
	return admin.PluginRollbackNotice{}, false
}

func (p *packageAdmin) ThemeSettingsSchema(ctx context.Context, theme string) []byte {
	b, _ := p.mgr().ThemeSettingsSchema(ctx, theme)
	return b
}

func (p *packageAdmin) ThemeStrings(ctx context.Context, theme string) (themestrings.Decl, bool) {
	return p.mgr().ThemeStrings(ctx, theme)
}

func (p *packageAdmin) ThemeSettings(ctx context.Context, theme string) (map[string]any, error) {
	return p.mgr().ThemeSettings(ctx, theme)
}

func (p *packageAdmin) SaveThemeSettings(ctx context.Context, theme string, values map[string]any) (schemaform.Errors, error) {
	fields, err := p.mgr().SaveThemeSettings(ctx, theme, values)
	if err != nil || len(fields) == 0 {
		return nil, err
	}
	return themeFieldErrors(fields), nil
}

// themeHasSettings reports whether a theme manifest declares a settings_schema.
func themeHasSettings(manifest jsontext.Value) bool {
	var meta packages.ThemeMeta
	_ = jsonx.Unmarshal(manifest, &meta, jsonx.StoredLoose)
	return len(meta.SettingsSchema) > 0 && string(meta.SettingsSchema) != "null"
}

// themeFieldErrors maps schema problems to dotted field paths.
func themeFieldErrors(fields []pluginhost.FieldError) schemaform.Errors {
	errs := schemaform.Errors{}
	for _, f := range fields {
		path := strings.ReplaceAll(strings.Trim(f.Path, "/"), "/", ".")
		errs[path] = append(errs[path], f.Message)
	}
	return errs
}

func (p *packageAdmin) PreviewURL(theme string) string {
	if p.s.preview == nil {
		return "/"
	}
	return "/?" + previewParam + "=" + url.QueryEscape(p.s.preview.Token(theme, time.Now()))
}

func (p *packageAdmin) UIFile(w http.ResponseWriter, r *http.Request, plugin, file, csp, cache string) bool {
	pkg := p.mgr().PluginPackage(plugin)
	if pkg == nil || !pkg.Has(file) {
		return false
	}
	packages.ServeFile(w, r, pkg, file, cache, csp)
	return true
}

// bufferedResponse captures a plugin route's response.
type bufferedResponse struct {
	h      http.Header
	status int
	body   []byte
}

func (b *bufferedResponse) Header() http.Header { return b.h }
func (b *bufferedResponse) WriteHeader(code int) {
	if b.status == 0 {
		b.status = code
	}
}
func (b *bufferedResponse) Write(p []byte) (int, error) {
	b.WriteHeader(http.StatusOK)
	b.body = append(b.body, p...)
	return len(p), nil
}

func (p *packageAdmin) CallRoute(ctx context.Context, plugin, method, path string, query url.Values, body []byte, user admin.CurrentUser) admin.RouteResult {
	if p.s.plugins == nil {
		return admin.RouteResult{Status: http.StatusNotFound, ContentType: "application/json", Body: []byte(`{"error":"not found"}`)}
	}
	u := url.URL{Path: "/api/v1/p/" + plugin + "/" + path, RawQuery: query.Encode()}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), strings.NewReader(string(body)))
	if err != nil {
		return admin.RouteResult{Status: http.StatusBadRequest, ContentType: "application/json", Body: []byte(`{"error":"bad request"}`)}
	}
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := &bufferedResponse{h: http.Header{}}
	p.s.plugins.AdminRoutes().Serve(rec, req, plugin, path, &sdk.HTTPUser{ID: user.ID, Role: user.Role})
	if rec.status == 0 {
		rec.status = http.StatusOK
	}
	// pluginhost forwards Content-Disposition (routes.go responseHeaders) after
	// dropping values with control bytes; op download validates it again.
	return admin.RouteResult{Status: rec.status, ContentType: rec.h.Get("Content-Type"),
		Disposition: rec.h.Get("Content-Disposition"), Body: rec.body}
}

func (p *packageAdmin) CallHost(ctx context.Context, plugin, fn string, args jsontext.Value) jsontext.Value {
	if p.s.plugins == nil {
		return jsontext.Value(`{"ok":false,"error":{"code":"unavailable","message":"plugins are not available"}}`)
	}
	return p.s.plugins.CallHost(ctx, plugin, sdk.CallRequest{Fn: fn, Args: args})
}

// decoratePlugins adds what packages know to the plugin list: the package
// metadata, the admin page of a plugin that ships one, and installed plugins
// that are switched off (the runtime has no status for those).
func (p *packageAdmin) decoratePlugins(infos []admin.PluginInfo) []admin.PluginInfo {
	ctx := context.Background()
	rows, err := p.mgr().Rows(ctx)
	if err != nil {
		return infos
	}
	uis := map[string]*sdk.AdminUI{}
	for _, st := range p.s.pluginStatuses() {
		if st.Manifest.UI != nil {
			uis[st.Name] = st.Manifest.UI
		}
	}
	byName := map[string]packages.Row{}
	for _, r := range rows {
		if r.Kind == packages.KindPlugin {
			byName[r.Name] = r
		}
	}
	seen := map[string]bool{}
	for i := range infos {
		seen[infos[i].Name] = true
		if r, ok := byName[infos[i].Name]; ok {
			infos[i].Package = p.meta(ctx, r)
		}
		if ui := uis[infos[i].Name]; ui != nil {
			infos[i].UI = p.uiInfo(ui, infos[i].Granted)
		}
	}
	for _, r := range rows {
		if r.Kind != packages.KindPlugin || seen[r.Name] {
			continue
		}
		var m sdk.Manifest
		_ = plugmanifest.Decode(r.Manifest, &m)
		meta := p.meta(ctx, r)
		meta.WidgetOnly = p.mgr().WidgetCount(r.Name) > 0 // no runtime status: a pack without wasm
		meta.TagPack = p.mgr().TagCount(r.Name) > 0
		infos = append(infos, admin.PluginInfo{
			Name: r.Name, Version: m.Version, SDK: m.SDK, Description: m.Description, Permissions: m.Asked(),
			Granted: p.grantedOf(r.Name), AllowedHosts: m.AllowedHosts, Package: meta,
			Refused: p.s.refusedPermissions(r.Name, m.Permissions), Runs: runDecls(m.Runs),
		})
	}
	return infos
}

func (p *packageAdmin) grantedOf(name string) []string {
	if p.s.plugins == nil {
		return nil
	}
	return p.s.plugins.Grants().Granted(name)
}

// firstPartyRow reports whether an installed row is a first-party plugin: the
// registry key alone also signs community plugins, so the name must be listed.
func firstPartyRow(r packages.Row) bool {
	return r.Signed() && packages.ClassifyRow(r) == packages.OriginFirstParty
}

func (p *packageAdmin) meta(ctx context.Context, r packages.Row) *admin.PackageMeta {
	var man sdk.Manifest
	_ = plugmanifest.Decode(r.Manifest, &man)
	scripts := p.mgr().ScriptsBlocked(r.Name)
	if !scripts && p.s.plugins != nil && p.s.plugins.ScriptsDropped(r.Name) {
		scripts = !p.s.plugins.Grants().Has(r.Name, sdk.PermSiteScripts)
	}
	m := &admin.PackageMeta{Enabled: r.Enabled, Signed: r.Signed(), Signer: r.SignerKeyID, FirstParty: firstPartyRow(r), Source: string(r.Source),
		Update: p.updateFor(ctx, packages.KindPlugin, r.Name, r.Version), UpdateNew: p.updateNewFor(ctx, r.Name, r.Version, man.Asked()),
		Blocked: p.mgr().Blocked(packages.KindPlugin, r.Name), Revoked: r.DisabledReason, LoadError: p.mgr().LoadError(r.Name), ScriptsBlocked: scripts, MarkupStopped: p.mgr().MarkupStopped(r.Name), TemplatesRefused: p.mgr().TemplatesRefused(r.Name), TemplatesPaused: pausedMeta(p.mgr().TemplatesPaused(r.Name)), AsksScripts: slices.Contains(man.Permissions, sdk.PermSiteScripts), Uninstalling: r.State == packages.StateUninstalling}
	if r.Name == legacyWebhooksPlugin {
		m.LegacyFirstParty = firstPartySigned(r)
		m.WebhooksImported = p.s.webhooksImportRecorded(ctx)
	}
	return m
}

func (p *packageAdmin) uiInfo(ui *sdk.AdminUI, granted []string) *admin.PluginUIInfo {
	entry := ui.Entry
	if entry == "" {
		entry = sdk.DefaultUIEntry
	}
	return &admin.PluginUIInfo{Title: ui.Title, Entry: entry, Roles: ui.Roles, Functions: pluginhost.HostFunctionsFor(slices.Clone(granted)),
		Camera: slices.Contains(ui.Allow, sdk.UIAllowCamera) && slices.Contains(granted, sdk.PermUICamera)}
}

// tagInfos lists the tags of a tag pack for the install prompt; a package that
// holds none (or whose tags do not validate, which Install refuses) lists none.
func tagInfos(pkg *packages.Package) []admin.TagInfo {
	vs, err := pkg.TagVendors()
	if err != nil {
		return nil
	}
	var out []admin.TagInfo
	for _, v := range vs {
		t := admin.TagInfo{Name: v.Label, IDLabel: v.IDLabel, Category: v.Category}
		for _, h := range v.Script {
			t.Hosts = append(t.Hosts, strings.TrimPrefix(h, "https://"))
		}
		for _, h := range v.Connect {
			t.Websockets = t.Websockets || strings.HasPrefix(h, "wss://")
		}
		out = append(out, t)
	}
	return out
}

// registryTags maps the tag summaries of an index entry. The index does not
// carry the id label or the live-connection flag: the prompt shows both after
// the package is downloaded.
func registryTags(in []packages.TagSummary) []admin.TagInfo {
	var out []admin.TagInfo
	for _, t := range in {
		out = append(out, admin.TagInfo{Name: t.Name, Category: t.Category, Hosts: slices.Clone(t.Hosts)})
	}
	return out
}

// pausedMeta maps the render snapshot to the admin view (nil stays nil).
func pausedMeta(in []render.PausedTemplate) []admin.PausedTemplate {
	if len(in) == 0 {
		return nil
	}
	out := make([]admin.PausedTemplate, len(in))
	for i, t := range in {
		out[i] = admin.PausedTemplate{Kind: t.Kind, Name: t.Name, Until: t.Until}
	}
	return out
}

// screenshotBase is the registry URL a relative screenshot path of an entry of
// tier resolves against: developer entries live on the developer index's host.
func screenshotBase(tier, registryURL, developerURL string) string {
	if tier == packages.TierDeveloper {
		return developerURL
	}
	return registryURL
}
