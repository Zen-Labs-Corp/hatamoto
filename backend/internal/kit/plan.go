package kit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/admin/starter"
	"hatamoto.dev/core/internal/comment"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/pluginhost"
	"hatamoto.dev/sdk"
)

// Action is what Apply will do with one item.
type Action string

// The actions of a plan step.
const (
	ActionCreate  Action = "create"  // not on the site yet
	ActionInstall Action = "install" // a package that is not installed yet
	ActionKeep    Action = "keep"    // already there, left alone
	ActionFill    Action = "fill"    // exists; only missing settings are added
	ActionSkip    Action = "skip"    // not applicable here, with a message
)

// Options say how the kit package was verified.
type Options struct {
	// Origin is what VerifyKit classified the kit's signer as.
	Origin packages.Origin
	// Tier is the registry's label for the kit when it is listed ("" = derive
	// it from Origin).
	Tier string
}

// PackageStep is a plugin or theme the kit needs.
type PackageStep struct {
	Kind    packages.Kind
	Name    string
	Version string // the registry's version, or the installed one for a keep
	Action  Action
	// Asked is every permission a plugin asks for; Grant is what the kit
	// grants on its own, Extra what is left for the owner's ticks.
	Asked, Grant, Extra []string
	// EntitySchema is the content type a plugin creates itself (manifest entity_schema).
	EntitySchema string
	// Activate is a theme's request to become the active theme (an owner tick).
	Activate bool
	// Settings are the kit's plugin_settings or theme_settings for this
	// package, checked against its settings_schema (nil: none).
	Settings map[string]jsontext.Value
	// Force are the Settings keys that replace a value changed on the site.
	Force []string
	// Raw is the package to install (nil for a keep).
	Raw []byte
}

// ItemStep is a content type, page or menu of the kit.
type ItemStep struct {
	Key    string // schema slug, page slug or menu location
	Name   string
	Action Action
	Note   string
	// Owner is the kit plugin whose entity_schema creates this content type.
	Owner string
}

// CommentsStep is the kit's request to turn comments on.
type CommentsStep struct {
	Requested, AlreadyOn bool
	// Warnings are the two texts the owner must accept first.
	Warnings [2]string
	// NoAddress means the site has no address, so comments cannot go on yet.
	NoAddress bool
}

// PolicyStep is the kit's request for the community policy on its content types.
type PolicyStep struct {
	Requested []string // types the owner's tick turns on (policy not on yet)
	AlreadyOn []string // requested types whose policy is already on: kept
	// Available is set when at least one type can be turned on; Warning and
	// Tick are the texts the owner must accept first (ADR 0005 9.5).
	Available bool
	Warning   string
	Tick      string
	Message   string
}

// HomepageStep is the kit's request to make one of its pages the homepage.
type HomepageStep struct{ Page string }

// AgeConfirmStep is the kit's request to turn the age confirmation gate on.
type AgeConfirmStep struct{ Requested, AlreadyOn bool }

// Plan is what applying a kit would do. Building it writes nothing.
type Plan struct {
	Kit *packages.Kit
	// Digest is the kit package's signed digest.
	Digest [32]byte
	Signer string // key id of the signature, "" when unsigned
	Tier   string // first-party, developer or community (or the registry's label)
	// Fresh is a site on the default theme with the first-boot home page.
	Fresh   bool
	Applied *Applied

	Plugins, Themes       []PackageStep
	Schemas, Pages, Menus []ItemStep
	// Forms is 1:1 with Kit.Forms, in kit order.
	Forms    []ItemStep
	Comments CommentsStep
	Policy   PolicyStep
	Homepage HomepageStep
	// AgeConfirm is never ticked for the owner, not even on a fresh site.
	AgeConfirm AgeConfirmStep

	// Kept lists what is already on the site and stays as it is.
	Kept []string
	// Messages are notes for the owner that do not stop the apply.
	Messages []string
	// Refusals stop the apply before any write.
	Refusals []string
}

// BuildPlan reads the site and the registry and returns what applying p would
// do (the type is Plan, so the constructor cannot share its name). p is a kit package that Manager.VerifyKit accepted.
func BuildPlan(ctx context.Context, d Deps, p *packages.Package, o Options) (*Plan, error) {
	k, err := p.Kit()
	if err != nil {
		return nil, err
	}
	pl := &Plan{Kit: k, Digest: p.Digest, Tier: tierOf(o)}
	if p.Signature != nil {
		pl.Signer = p.Signature.Signer
	}
	if a, err := d.Applied.Get(ctx, k.Name); err == nil {
		pl.Applied = a
	} else if !errors.Is(err, ErrNotApplied) {
		return nil, err
	}

	// Same rule as plugins: the current SDK or any minor it still serves.
	if ok, err := (sdk.Manifest{SDK: k.SDK}).Compatible(); err != nil || !ok {
		pl.refuse("this kit needs SDK %s, this site has %s", k.SDK, sdk.Version)
	}
	if missing := Missing(k.Requires); len(missing) > 0 {
		pl.refuse("this site does not have the features the kit requires: %s", strings.Join(missing, ", "))
	}
	// A kit this core cannot run is refused before anything is resolved: a
	// package fetched for it could fail for the same reason and hide the cause.
	if len(pl.Refusals) > 0 {
		return pl, nil
	}
	if err := pl.planFresh(ctx, d); err != nil {
		return nil, err
	}

	var activeLocs []string
	if len(k.Plugins)+len(k.Themes) > 0 {
		idx, err := d.Packages.Registry(ctx)
		if err != nil {
			return nil, err
		}
		if err := pl.planPlugins(ctx, d, idx); err != nil {
			return nil, err
		}
		if activeLocs, err = pl.planThemes(ctx, d, idx); err != nil {
			return nil, err
		}
	}
	if err := pl.planSchemas(ctx, d); err != nil {
		return nil, err
	}
	if err := pl.planForms(ctx, d); err != nil {
		return nil, err
	}
	if err := pl.planPages(ctx, d); err != nil {
		return nil, err
	}
	if err := pl.planMenus(ctx, d, activeLocs); err != nil {
		return nil, err
	}
	if err := pl.planSwitches(ctx, d); err != nil {
		return nil, err
	}
	return pl, nil
}

// planForms marks each kit form create, or keep when the slug is taken.
func (pl *Plan) planForms(ctx context.Context, d Deps) error {
	if len(pl.Kit.Forms) == 0 {
		return nil
	}
	if d.Forms == nil {
		pl.refuse("this site cannot create forms")
		return nil
	}
	for _, kf := range pl.Kit.Forms {
		st := ItemStep{Key: kf.Slug, Name: kf.Name, Action: ActionCreate}
		_, err := d.Forms.GetFormBySlug(ctx, kf.Slug)
		switch {
		case err == nil:
			st.Action, st.Note = ActionKeep, "you already have a form at this address"
		case !errors.Is(err, form.ErrFormNotFound):
			return fmt.Errorf("form %s: %w", kf.Slug, err)
		}
		pl.Forms = append(pl.Forms, st)
	}
	return nil
}

func (pl *Plan) refuse(format string, a ...any) {
	pl.Refusals = append(pl.Refusals, fmt.Sprintf(format, a...))
}
func (pl *Plan) note(format string, a ...any) {
	pl.Messages = append(pl.Messages, fmt.Sprintf(format, a...))
}

// tierOf is the signer label shown to the owner: the registry's tier when it
// lists one, else first-party, developer or community from the signer.
func tierOf(o Options) string {
	if o.Tier != "" {
		return o.Tier
	}
	switch o.Origin {
	case packages.OriginFirstParty:
		return "first-party"
	case packages.OriginDeveloper:
		return "developer"
	}
	return "community"
}

// planFresh sets Fresh: the default theme and the first-boot home page.
func (pl *Plan) planFresh(ctx context.Context, d Deps) error {
	theme, err := d.Packages.ActiveTheme(ctx)
	if err != nil {
		return err
	}
	home, err := d.Site.Homepage(ctx)
	if err != nil {
		return err
	}
	pl.Fresh = (theme == "" || theme == packages.DefaultTheme) && home != nil && starter.IsSeed(home)
	return nil
}

// resolve finds name in the registry, checks the range and downloads and
// parses the package. A nil package with refusals recorded means "refused".
func (pl *Plan) resolve(ctx context.Context, d Deps, idx *packages.Index, kind packages.Kind, name, rng string) (*packages.Package, packages.Entry, error) {
	e, ok := idx.Find(kind, name)
	if !ok {
		pl.refuse("%s %s is not listed in the registry", kind, name)
		return nil, e, nil
	}
	// The newest listed version in the range wins; an index without a
	// versions list offers only its single version.
	inRange := func(v string) bool { ok, err := sdk.Satisfies(v, rng); return err == nil && ok }
	want, ok := e.NewestMatching(inRange)
	if !ok {
		pl.refuse("%s %s %s is outside the range %s the kit asks for", kind, name, e.Version, rng)
		return nil, e, nil
	}
	e.Version = want
	raw, err := d.Packages.Fetch(ctx, kind, name, want)
	if err != nil {
		return nil, e, err
	}
	p, err := packages.ParseNew(raw, packages.DefaultLimits)
	if err != nil {
		pl.refuse("%s %s: %v", kind, name, err)
		return nil, e, nil
	}
	if p.Kind != kind || p.Name != name {
		pl.refuse("the registry served %s %s for %s %s", p.Kind, p.Name, kind, name)
		return nil, e, nil
	}
	return p, e, nil
}

// installState says whether the package is already installed: keep it (in
// range), refuse (out of range) or install it.
func (pl *Plan) installState(ctx context.Context, d Deps, kind packages.Kind, name, rng string) (Action, string, error) {
	v, ok, err := d.Packages.Installed(ctx, kind, name)
	if err != nil {
		return "", "", err
	}
	if !ok {
		return ActionInstall, "", nil
	}
	if in, err := sdk.Satisfies(v, rng); err != nil || !in {
		pl.refuse("%s %s %s is installed but the kit asks for %s: update %s first", kind, name, v, rng, name)
		return ActionSkip, v, nil
	}
	return ActionKeep, v, nil
}

func (pl *Plan) planPlugins(ctx context.Context, d Deps, idx *packages.Index) error {
	for _, kp := range pl.Kit.Plugins {
		p, e, err := pl.resolve(ctx, d, idx, packages.KindPlugin, kp.Name, kp.Range)
		if err != nil {
			return err
		}
		if p == nil {
			continue
		}
		man, err := p.PluginManifest()
		if err != nil {
			pl.refuse("plugin %s: %v", kp.Name, err)
			continue
		}
		act, ver, err := pl.installState(ctx, d, packages.KindPlugin, kp.Name, kp.Range)
		if err != nil {
			return err
		}
		if act == ActionSkip {
			continue
		}
		st := PackageStep{Kind: packages.KindPlugin, Name: kp.Name, Version: e.Version, Action: act, Asked: man.Asked(), EntitySchema: man.EntitySchema}
		if act == ActionKeep {
			st.Version = ver
		} else {
			st.Raw = p.Data()
		}
		var notAsked []string
		st.Grant, st.Extra, notAsked = GrantFor(st.Asked, kp.Grant)
		for _, n := range notAsked {
			pl.note("The kit lists permission %s for %s, which does not ask for it.", n, kp.Name)
		}
		if vals := pl.Kit.PluginSettings[kp.Name]; len(vals) > 0 {
			if d.PluginSettings == nil {
				pl.refuse("plugin_settings: this site cannot store plugin settings")
			} else if pl.checkSettings("plugin_settings", packages.KindPlugin, kp.Name, st.Version, man.SettingsSchema, vals) {
				st.Settings, st.Force = vals, kp.ForceSettings
				pl.settingsNote("Plugin", kp.Name, vals, kp.ForceSettings)
			}
		}
		pl.Plugins = append(pl.Plugins, st)
	}
	return nil
}

// planThemes plans the kit's themes and returns the menu locations the themes
// it would activate declare.
func (pl *Plan) planThemes(ctx context.Context, d Deps, idx *packages.Index) ([]string, error) {
	var locs []string
	for _, kt := range pl.Kit.Themes {
		p, e, err := pl.resolve(ctx, d, idx, packages.KindTheme, kt.Name, kt.Range)
		if err != nil {
			return nil, err
		}
		if p == nil {
			continue
		}
		act, ver, err := pl.installState(ctx, d, packages.KindTheme, kt.Name, kt.Range)
		if err != nil {
			return nil, err
		}
		if act == ActionSkip {
			continue
		}
		st := PackageStep{Kind: packages.KindTheme, Name: kt.Name, Version: e.Version, Action: act, Activate: kt.Activate}
		if act == ActionKeep {
			st.Version = ver
		} else {
			st.Raw = p.Data()
		}
		if kt.Activate {
			locs = append(locs, themeLocations(p)...)
		}
		if vals := pl.Kit.ThemeSettings[kt.Name]; len(vals) > 0 {
			if d.ThemeSettings == nil {
				pl.refuse("theme_settings: this site cannot store theme settings")
			} else if pl.checkSettings("theme_settings", packages.KindTheme, kt.Name, st.Version, themeSettingsSchema(p), vals) {
				st.Settings, st.Force = vals, kt.ForceSettings
				pl.settingsNote("Theme", kt.Name, vals, kt.ForceSettings)
			}
		}
		pl.Themes = append(pl.Themes, st)
	}
	return locs, nil
}

// settingsNote tells the owner which values a kit sets for a package and
// which of them replace a value changed on the site.
func (pl *Plan) settingsNote(label, name string, vals map[string]jsontext.Value, force []string) {
	pl.note("%s %s: the kit sets %s; a value changed on the site is kept.", label, name, strings.Join(slices.Sorted(maps.Keys(vals)), ", "))
	if len(force) > 0 {
		pl.note("%s %s: the kit replaces the site's value of %s (force_settings).", label, name, strings.Join(slices.Sorted(slices.Values(force)), ", "))
	}
}

// themeSettingsSchema is the settings_schema of a theme package's manifest.
func themeSettingsSchema(p *packages.Package) jsontext.Value {
	var meta struct {
		SettingsSchema jsontext.Value `json:"settings_schema"`
	}
	_ = jsonx.Unmarshal(p.Manifest, &meta, jsonx.StoredLoose)
	return meta.SettingsSchema
}

// checkSettings refuses kit values the package does not declare, secret
// (writeOnly) settings and values of the wrong type. field is the kit.json
// section; ok is false on a refusal.
func (pl *Plan) checkSettings(field string, kind packages.Kind, name, version string, schema jsontext.Value, vals map[string]jsontext.Value) bool {
	if len(schema) == 0 || string(schema) == "null" {
		pl.refuse("%s.%s: %s %s %s declares no settings", field, name, kind, name, version)
		return false
	}
	var props struct {
		Properties map[string]struct {
			WriteOnly bool `json:"writeOnly"`
		} `json:"properties"`
	}
	_ = jsonx.Unmarshal(schema, &props, jsonx.StoredLoose)
	ok := true
	for _, key := range slices.Sorted(maps.Keys(vals)) {
		pr, found := props.Properties[key]
		switch {
		case !found:
			pl.refuse("%s.%s.%s: %s %s %s has no such setting", field, name, key, kind, name, version)
			ok = false
		case pr.WriteOnly:
			pl.refuse("%s.%s.%s: a secret setting cannot come from a kit", field, name, key)
			ok = false
		}
	}
	if !ok {
		return false
	}
	compiled, err := pluginhost.CompileSchema(schema)
	if err != nil {
		pl.refuse("%s.%s: the %s's settings_schema: %v", field, name, kind, err)
		return false
	}
	body, err := jsonx.Marshal(vals)
	if err != nil {
		pl.refuse("%s.%s: %v", field, name, err)
		return false
	}
	for _, fe := range pluginhost.Validate(compiled, pluginhost.MergeDefaults(schema, body)) {
		if fe.Path == "/" {
			// a whole-object rule (required, minProperties, ...) judges the kit's
			// partial object, not the stored one; apply validates the merge
			continue
		}
		pl.refuse("%s.%s%s: %s", field, name, strings.ReplaceAll(fe.Path, "/", "."), fe.Message)
		ok = false
	}
	return ok
}

// themeLocations are the non-core menu locations a theme declares.
func themeLocations(p *packages.Package) []string {
	var meta struct {
		Menus jsontext.Value `json:"menus"`
	}
	if jsonx.Unmarshal(p.Manifest, &meta, jsonx.StoredLoose) != nil {
		return nil
	}
	decl, err := menu.ParseDecl(meta.Menus)
	if err != nil {
		return nil
	}
	var out []string
	for _, l := range decl {
		if !menu.IsCoreLocation(l.Name) {
			out = append(out, l.Name)
		}
	}
	return out
}

func (pl *Plan) planSchemas(ctx context.Context, d Deps) error {
	owned := map[string]string{} // slug -> kit plugin whose manifest declares it
	for _, st := range pl.Plugins {
		if st.EntitySchema != "" {
			owned[st.EntitySchema] = st.Name
		}
	}
	for _, ks := range pl.Kit.Schemas {
		step := ItemStep{Key: ks.Slug, Name: ks.Name}
		if _, c, err := splitComments(ks.Settings); err != nil {
			pl.refuse("content type '%s': comments %s", ks.Slug, err)
		} else if err := c.check(); err != nil {
			pl.refuse("content type '%s': comments %s", ks.Slug, err)
		}
		if plug, ok := owned[ks.Slug]; ok {
			step.Action, step.Owner, step.Note = ActionFill, plug, "created by plugin "+plug
			pl.Schemas = append(pl.Schemas, step)
			continue
		}
		_, err := d.Schemas.GetSchemaBySlug(ctx, ks.Slug)
		switch {
		case errors.Is(err, entity.ErrSchemaNotFound):
			step.Action = ActionCreate
			if err := validateKitSchema(ks); err != nil {
				pl.refuse("content type '%s': %v", ks.Slug, err)
			}
		case err != nil:
			return err
		default:
			origin, err := d.Schemas.SchemaOrigin(ctx, ks.Slug)
			if err != nil {
				return err
			}
			switch {
			case origin == "":
				step.Action = ActionKeep
				pl.Kept = append(pl.Kept, fmt.Sprintf("content type '%s'", ks.Slug))
			case pl.isKitPlugin(origin):
				step.Action, step.Owner, step.Note = ActionFill, origin, "created by plugin "+origin
			default:
				pl.refuse("the content type '%s' belongs to the plugin %s, which the kit does not install", ks.Slug, origin)
				step.Action = ActionSkip
			}
		}
		pl.Schemas = append(pl.Schemas, step)
	}
	return nil
}

// validateKitSchema runs the checks entity.Service.CreateSchema runs before it
// writes, so the plan refuses what apply would fail on half-way.
func validateKitSchema(ks packages.KitSchema) error {
	rest, _, err := splitComments(ks.Settings)
	if err != nil {
		return nil // refused as a comments error by the caller
	}
	if err := entity.NewValidator().ValidateSchema(ks.Schema); err != nil {
		return err
	}
	if err := entity.ValidateSchemaSettingsForWrite(rest); err != nil {
		return err
	}
	return entity.ValidateEditorSetting(ks.Slug, ks.Schema, rest)
}

func (pl *Plan) isKitPlugin(name string) bool {
	return slices.ContainsFunc(pl.Kit.Plugins, func(kp packages.KitPackage) bool { return kp.Name == name })
}

func (pl *Plan) planPages(ctx context.Context, d Deps) error {
	ids := map[string]*uuid.UUID{} // kit slug -> id of the page on the site (nil: to be created)
	home, err := d.Site.Homepage(ctx)
	if err != nil {
		return err
	}
	for _, kp := range pl.Kit.Pages {
		schema := kp.Schema
		if schema == "" {
			schema = "page"
		}
		step := ItemStep{Key: kp.Slug, Name: kp.Name, Action: ActionCreate}
		var parent *uuid.UUID
		if kp.Parent != "" {
			if err := pl.checkNestedSite(ctx, d, schema, kp.Slug); err != nil {
				return err
			}
			if parent = ids[kp.Parent]; parent == nil {
				// The parent is new, so the child is too.
				ids[kp.Slug] = nil
				pl.Pages = append(pl.Pages, step)
				continue
			}
		}
		e, err := d.Pages.GetPage(ctx, parent, schema, kp.Slug)
		if err != nil {
			return err
		}
		ids[kp.Slug] = nil
		if e != nil {
			id := e.ID
			ids[kp.Slug] = &id
			// Not gated on Fresh: a run stopped after the theme switched must still finish.
			if parent == nil && home != nil && home.ID == e.ID && kp.Slug == kitHomepage(pl.Kit) && untouchedStarter(e) {
				// Stays a create step: apply rewrites the untouched first-boot home in place.
				step.Note = "replaces the starter home"
			} else {
				step.Action = ActionKeep
				pl.Kept = append(pl.Kept, fmt.Sprintf("page '%s'", kp.Slug))
			}
		}
		pl.Pages = append(pl.Pages, step)
	}
	return nil
}

// checkNestedSite refuses a child page when the content type stays as the site
// has it (the kit's settings are not applied to it) and the site's url_pattern,
// or one of its overrides, has neither {path} nor {parent}: the child would be
// stored under its parent but served flat. Same rule as entity_schema_nested.
func (pl *Plan) checkNestedSite(ctx context.Context, d Deps, schema, page string) error {
	i := slices.IndexFunc(pl.Schemas, func(s ItemStep) bool { return s.Key == schema })
	if i < 0 || (pl.Schemas[i].Action != ActionKeep && pl.Schemas[i].Action != ActionFill) {
		return nil
	}
	cur, err := d.Schemas.GetSchemaBySlug(ctx, schema)
	if errors.Is(err, entity.ErrSchemaNotFound) {
		return nil // a plugin of the kit creates it
	}
	if err != nil {
		return err
	}
	st, err := cur.URLSettings()
	if err != nil {
		return err
	}
	nested := func(p string) bool { return strings.Contains(p, "{path}") || strings.Contains(p, "{parent}") }
	if pl.Schemas[i].Action == ActionFill && st.URLPattern == "" {
		return nil // the fill adds the kit's url_pattern, which validation checked
	}
	if nested(st.URLPattern) || slices.ContainsFunc(st.Overrides, func(o entity.SchemaURLOverride) bool { return nested(o.URLPattern) }) {
		return nil
	}
	pl.refuse("page '%s' is a child page, but this site's content type '%s' has a url_pattern without {path} or {parent}", page, schema)
	return nil
}

func (pl *Plan) planMenus(ctx context.Context, d Deps, kitThemeLocs []string) error {
	var offered []string
	for _, km := range pl.Kit.Menus {
		step := ItemStep{Key: km.Location, Name: km.Name}
		if offered == nil {
			locs, err := d.Packages.ActiveThemeLocations(ctx)
			if err != nil {
				return err
			}
			offered = append(append([]string{}, locs...), kitThemeLocs...)
		}
		if !menu.IsCoreLocation(km.Location) && !slices.Contains(offered, km.Location) {
			step.Action = ActionSkip
			step.Note = fmt.Sprintf("the active theme has no location '%s'", km.Location)
			pl.note("Menu '%s' skipped: the active theme has no location '%s'.", km.Name, km.Location)
			pl.Menus = append(pl.Menus, step)
			continue
		}
		seeded, err := seededMenu(ctx, d, km.Location)
		switch {
		case errors.Is(err, menu.ErrMenuNotFound):
			step.Action = ActionCreate
		case err != nil:
			return err
		case seeded != nil:
			step.Action = ActionCreate
			step.Note = "replaces the new-site menu"
		default:
			step.Action = ActionKeep
			pl.Kept = append(pl.Kept, fmt.Sprintf("menu '%s'", km.Name))
		}
		pl.Menus = append(pl.Menus, step)
	}
	return nil
}

// seededMenu returns the menu at location, with its items, when it is still the
// untouched new-site seed (menu.IsUntouchedCoreSeed), which a kit replaces; nil
// when the location holds a menu of the owner's. menu.ErrMenuNotFound when none.
func seededMenu(ctx context.Context, d Deps, location string) (*menu.Menu, error) {
	m, err := d.Menus.GetMenuByLocation(ctx, location)
	if err != nil {
		return nil, err
	}
	full, err := d.Menus.GetMenuWithItems(ctx, m.ID)
	if err != nil {
		return nil, err
	}
	if menu.IsUntouchedCoreSeed(full) {
		return full, nil
	}
	return nil, nil
}

func (pl *Plan) planSwitches(ctx context.Context, d Deps) error {
	sw := pl.Kit.Switches
	if sw.Comments {
		pl.Comments = CommentsStep{Requested: true, Warnings: [2]string{comment.EnableWarning, comment.EnableConfirmWarning}}
		on, err := d.Comments.Enabled(ctx)
		if err != nil {
			return err
		}
		pl.Comments.AlreadyOn = on
		pl.Comments.NoAddress = d.Site.Address(ctx) == ""
	}
	if len(sw.CommentPolicy) > 0 {
		if err := pl.planPolicy(ctx, d, sw.CommentPolicy); err != nil {
			return err
		}
	}
	if sw.AgeConfirm {
		on, err := d.Site.AgeConfirmOn(ctx)
		if err != nil {
			return err
		}
		pl.AgeConfirm = AgeConfirmStep{Requested: true, AlreadyOn: on}
	}
	pl.Homepage.Page = kitHomepage(pl.Kit)
	return nil
}

// kitHomepage is the slug of the kit page that becomes the homepage:
// switches.homepage, else the first page marked homepage.
func kitHomepage(k *packages.Kit) string {
	if k.Switches.Homepage != "" {
		return k.Switches.Homepage
	}
	for _, kp := range k.Pages {
		if kp.Homepage {
			return kp.Slug
		}
	}
	return ""
}

// planPolicy sorts the kit's policy types into those the owner's tick turns on
// and those already on.
func (pl *Plan) planPolicy(ctx context.Context, d Deps, slugs []string) error {
	switch {
	case !slices.Contains(pl.Kit.Requires, "comment.policy"):
		pl.Policy.Requested = slugs
		pl.Policy.Message = "Community policy skipped: the kit does not list comment.policy in requires."
	case d.SchemaComments == nil:
		pl.Policy.Requested = slugs
		pl.Policy.Message = "Community policy skipped: this site cannot turn it on yet."
	default:
		for _, slug := range slugs {
			st, err := d.SchemaComments.SchemaComments(ctx, slug)
			switch {
			case errors.Is(err, entity.ErrSchemaNotFound):
				pl.Policy.Requested = append(pl.Policy.Requested, slug) // the schemas step creates it
			case err != nil:
				return err
			case st.Builtin:
				pl.note("Community policy skipped for '%s': built-in content types cannot use it.", slug)
			case st.Policy.Enabled:
				pl.Policy.AlreadyOn = append(pl.Policy.AlreadyOn, slug)
				pl.Kept = append(pl.Kept, fmt.Sprintf("community policy on '%s'", slug))
			default:
				pl.Policy.Requested = append(pl.Policy.Requested, slug)
			}
		}
		if pl.Policy.Available = len(pl.Policy.Requested) > 0; pl.Policy.Available {
			pl.Policy.Warning, pl.Policy.Tick = comment.PolicyConfirmWarning, comment.PolicyTick
		}
	}
	if pl.Policy.Message != "" {
		pl.note("%s", pl.Policy.Message)
	}
	return nil
}

// Fingerprint identifies what a plan resolved: the kit's name, version and
// digest, and for every plugin and theme its version, the hash of the package
// to install and the permissions it asks for. The review carries it and Apply
// refuses when a new plan differs, so the owner applies what they reviewed.
func (pl *Plan) Fingerprint() string {
	h := sha256.New()
	fmt.Fprintf(h, "kit %s %s %x\n", pl.Kit.Name, pl.Kit.Version, pl.Digest)
	for _, st := range slices.Concat(pl.Plugins, pl.Themes) {
		fmt.Fprintf(h, "%s %s %s %x %q\n", st.Kind, st.Name, st.Version, sha256.Sum256(st.Raw), st.Asked)
	}
	return hex.EncodeToString(h.Sum(nil))
}
