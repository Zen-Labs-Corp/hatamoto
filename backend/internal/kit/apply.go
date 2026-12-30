package kit

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/builder"
	"hatamoto.dev/core/internal/comment"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/pluginhost"
)

// ErrNoAddress is returned when the owner accepted turning comments on but the
// site has no address yet. Nothing is written.
var ErrNoAddress = errors.New("kit: the site has no address, set one before turning comments on")

// RefusedError is returned when the plan holds refusals. Nothing is written.
type RefusedError struct{ Refusals []string }

func (e *RefusedError) Error() string { return "kit refused: " + strings.Join(e.Refusals, "; ") }

// Accepts are the owner's ticks: what the kit may switch on beyond adding content.
type Accepts struct {
	Comments, Policy, ActivateTheme, Homepage bool
	// AgeConfirm is the owner's tick to turn the age gate on; a fresh site
	// does not imply it.
	AgeConfirm bool
	// Extra are the permissions ticked beyond what the kit grants itself,
	// each scoped to one plugin as ExtraKey(plugin, perm).
	Extra []string
	// Forms are the slugs of the kit forms the owner ticked; a form that is
	// not listed is not created.
	Forms []string
}

// ExtraKey is the scoped form of one permission tick: "<plugin>:<permission>".
// A plugin name never holds a colon, so the first one splits it.
func ExtraKey(plugin, perm string) string { return plugin + ":" + perm }

// ApplyOptions say who applies the kit and how comments are turned on.
type ApplyOptions struct {
	// Actor is recorded as applied_by; ActorID is the author of created pages.
	Actor   string
	ActorID *uuid.UUID
	// EnableComments turns comments on (the caller's audited path). It is
	// called only with Accepts.Comments.
	EnableComments func(context.Context) error
	// EnableAgeConfirm turns the age gate on (the caller's audited path). It
	// is called only with Accepts.AgeConfirm.
	EnableAgeConfirm func(context.Context) error
	// PolicyOn is called right after the community policy is turned on for
	// one content type, so the caller audits it even when a later step fails.
	// It may be nil.
	PolicyOn func(context.Context, PolicyChange)
	// Progress, when set, is told each step as it starts and ends. It must be
	// quick and safe to call from the applying goroutine.
	Progress func(ApplyStep)
}

// ApplyStep is one step of an apply, for a progress display. Phase is one of
// the Phase* names; Name is the package within PhasePlugins/PhaseThemes ("" for
// the phase itself). Done is false when the step starts and true when it ended
// well; a step that fails reports its start only.
type ApplyStep struct {
	Phase, Name string
	Done        bool
}

// The phases of an apply, in the order Apply runs them.
const (
	PhasePlugins        = "plugins"
	PhasePluginSettings = "plugin-settings"
	PhaseSchemas        = "schemas"
	PhaseForms          = "forms"
	PhaseMenus          = "menus"
	PhaseThemes         = "themes"
	PhaseThemeSettings  = "theme-settings"
	PhasePages          = "pages"
	PhaseSwitches       = "switches"
)

func (o ApplyOptions) step(s ApplyStep) {
	if o.Progress != nil {
		o.Progress(s)
	}
}

// phase runs one phase of an apply, reporting its start and, when it ends
// well, its end.
func (o ApplyOptions) phase(name string, run func() error) error {
	o.step(ApplyStep{Phase: name})
	if err := run(); err != nil {
		return err
	}
	o.step(ApplyStep{Phase: name, Done: true})
	return nil
}

// PolicyChange is one content type whose community policy an apply turned on.
type PolicyChange struct{ Slug, SchemaID string }

// Result is what one Apply did.
type Result struct {
	// Created counts what was added: plugins, themes, schemas, forms, pages, menus.
	Created map[string]int
	// Filled counts content types that only had missing settings added.
	Filled int
	// Kept is what was already on the site; Skipped what does not apply here.
	Kept, Skipped []string
	// Messages are notes for the owner (what was left off and why).
	Messages []string
	// Checked is the number of items looked at.
	Checked int
	// Recorded is true when the applied row was written.
	Recorded bool
	// PolicyOn lists the types whose community policy this apply turned on
	// (callers audit comments.policy).
	PolicyOn []PolicyChange

	changed bool
	// settings are the value hashes to record, per settingsKey.
	settings appliedSettings
}

func (r *Result) created(what string) {
	r.Created[what]++
	r.changed = true
}

// Total is everything created.
func (r *Result) Total() int {
	n := 0
	for _, c := range r.Created {
		n += c
	}
	return n
}

// Apply applies a plan: ensure-by-key in the order of docs/KITS.md. It never
// overwrites what the site has. It is not one transaction; every step can be
// run again, and the applied row is written last, so a run that stopped
// half-way is finished by planning and applying again. Cache invalidation and
// the audit entry are the caller's.
func Apply(ctx context.Context, d Deps, pl *Plan, a Accepts, o ApplyOptions) (*Result, error) {
	if len(pl.Refusals) > 0 {
		return nil, &RefusedError{Refusals: pl.Refusals}
	}
	turnOn := a.Comments && pl.Comments.Requested && !pl.Comments.AlreadyOn
	if turnOn {
		if d.Site.Address(ctx) == "" {
			return nil, ErrNoAddress
		}
		if o.EnableComments == nil {
			return nil, errors.New("kit: no way to turn comments on was given")
		}
	}
	k := pl.Kit
	res := &Result{Created: map[string]int{}, settings: priorSettings(pl.Applied)}
	res.Checked = len(pl.Plugins) + len(pl.Themes) + len(pl.Schemas) + len(pl.Pages) + len(pl.Menus) + len(pl.Forms)

	phases := []struct {
		name string
		run  func() error
	}{
		{PhasePlugins, func() error { return applyPackages(ctx, d, PhasePlugins, pl.Plugins, a, o, res) }},
		// Plugin settings after the plugins: they are installed, so the values are
		// validated against what the site runs.
		{PhasePluginSettings, func() error { return applyPluginSettings(ctx, d, pl, res) }},
		{PhaseSchemas, func() error { return applySchemas(ctx, d, pl, a, res) }},
		// Forms before pages: a page that names a kit form shows it on first view.
		{PhaseForms, func() error { return applyForms(ctx, d, pl, a, res) }},
		// Menus before the theme: activating a theme seeds its default menus only
		// at locations no menu holds, so the kit's menus must hold theirs first.
		{PhaseMenus, func() error { return applyMenus(ctx, d, pl, res) }},
		{PhaseThemes, func() error { return applyThemes(ctx, d, pl, a, o, res) }},
		// Theme settings after the theme: it is installed (and active when ticked),
		// so the values are validated against what the site runs.
		{PhaseThemeSettings, func() error { return applyThemeSettings(ctx, d, pl, res) }},
		{PhasePages, func() error { return applyPages(ctx, d, pl, o, res) }},
		{PhaseSwitches, func() error { return applySwitches(ctx, d, pl, a, o, turnOn, res) }},
	}
	for _, p := range phases {
		if err := o.phase(p.name, p.run); err != nil {
			return res, err
		}
	}

	res.Messages = append(res.Messages, pl.Messages...)
	settingsChanged := !res.settings.equal(priorSettings(pl.Applied))
	if res.changed || pl.Applied == nil || pl.Applied.Version != k.Version || settingsChanged {
		summary := map[string]any{"created": res.Created, "filled": res.Filled, "kept": len(res.Kept), "skipped": len(res.Skipped)}
		if rec := res.settings.nonEmpty(); len(rec) > 0 {
			summary["settings"] = rec
		}
		sum, err := jsonx.Marshal(summary)
		if err != nil {
			return res, err
		}
		if err := d.Applied.Record(ctx, Applied{Name: k.Name, Version: k.Version, AppliedBy: o.Actor, Summary: sum}); err != nil {
			return res, fmt.Errorf("recording the kit: %w", err)
		}
		res.Recorded = true
	}
	return res, nil
}

// applyPackages installs the plugins (and, for themes, see applyThemes) that
// are not installed yet.
func applyPackages(ctx context.Context, d Deps, phase string, steps []PackageStep, a Accepts, o ApplyOptions, res *Result) error {
	for _, st := range steps {
		if st.Action != ActionInstall {
			continue
		}
		grant := slices.Clone(st.Grant)
		for _, p := range st.Extra {
			if slices.Contains(a.Extra, ExtraKey(st.Name, p)) {
				grant = append(grant, p)
			}
		}
		o.step(ApplyStep{Phase: phase, Name: st.Name})
		if err := d.Packages.Install(ctx, st.Raw, grant); err != nil {
			return fmt.Errorf("installing %s %s: %w", st.Kind, st.Name, err)
		}
		o.step(ApplyStep{Phase: phase, Name: st.Name, Done: true})
		res.created(string(st.Kind) + "s")
	}
	return nil
}

func applyThemes(ctx context.Context, d Deps, pl *Plan, a Accepts, o ApplyOptions, res *Result) error {
	if err := applyPackages(ctx, d, PhaseThemes, pl.Themes, a, o, res); err != nil {
		return err
	}
	if !a.ActivateTheme {
		return nil
	}
	for _, st := range pl.Themes {
		if !st.Activate {
			continue
		}
		if active, err := d.Packages.ActiveTheme(ctx); err != nil {
			return err
		} else if active != st.Name {
			if err := d.Packages.Activate(ctx, st.Name); err != nil {
				return fmt.Errorf("activating theme %s: %w", st.Name, err)
			}
			res.Messages = append(res.Messages, fmt.Sprintf("Theme %s is now the active theme.", st.Name))
			res.changed = true
		}
		return nil
	}
	return nil
}

// settingsSeam is how applySettings reads and writes one kind of package settings.
type settingsSeam struct {
	label  string // "Plugin" or "Theme"
	kind   packages.Kind
	stored func(ctx context.Context, name string) (map[string]any, error)
	save   func(ctx context.Context, name string, values map[string]any) ([]pluginhost.FieldError, error)
}

// applyThemeSettings stores the kit's theme settings by the rule of docs/KITS.md.
func applyThemeSettings(ctx context.Context, d Deps, pl *Plan, res *Result) error {
	if d.ThemeSettings == nil {
		return nil
	}
	seam := settingsSeam{"Theme", packages.KindTheme, d.ThemeSettings.StoredThemeSettings, d.ThemeSettings.SaveThemeSettings}
	for _, st := range pl.Themes {
		if err := applySettings(ctx, seam, st, res); err != nil {
			return err
		}
	}
	return nil
}

// applyPluginSettings stores the kit's plugin settings by the rule of docs/KITS.md.
func applyPluginSettings(ctx context.Context, d Deps, pl *Plan, res *Result) error {
	if d.PluginSettings == nil {
		return nil
	}
	seam := settingsSeam{"Plugin", packages.KindPlugin, d.PluginSettings.StoredPluginSettings, d.PluginSettings.SavePluginSettings}
	for _, st := range pl.Plugins {
		if err := applySettings(ctx, seam, st, res); err != nil {
			return err
		}
	}
	return nil
}

// applySettings applies one package's kit values key by key (decideSetting)
// and records the hashes of what the kit wrote or found in place. Field errors
// and unreadable stored values are notes, never errors; no value is logged or
// recorded.
func applySettings(ctx context.Context, s settingsSeam, st PackageStep, res *Result) error {
	if len(st.Settings) == 0 {
		return nil
	}
	pkey := settingsKey(s.kind, st.Name)
	prior := res.settings[pkey]
	stored, err := s.stored(ctx, st.Name)
	if errors.Is(err, ErrSettingsUnreadable) {
		res.Messages = append(res.Messages, fmt.Sprintf("%s %s: the kit's settings were left off (stored secret values cannot be read).", s.label, st.Name))
		return nil
	}
	if err != nil {
		return fmt.Errorf("reading %s settings of %s: %w", strings.ToLower(s.label), st.Name, err)
	}
	if stored == nil {
		stored = map[string]any{}
	}
	var written, kept []string
	rec := map[string]string{}
	for _, key := range slices.Sorted(maps.Keys(st.Settings)) {
		var v any
		if err := jsonx.Unmarshal(st.Settings[key], &v, jsonx.ExactNumbers); err != nil {
			return fmt.Errorf("%s_settings.%s.%s: %w", strings.ToLower(s.label), st.Name, key, err)
		}
		want, err := settingHash(v)
		if err != nil {
			return err
		}
		cur, present := stored[key]
		out, err := decideSetting(cur, present, want, prior[key], slices.Contains(st.Force, key))
		if err != nil {
			return err
		}
		switch out {
		case outcomeWrite:
			stored[key] = v
			written = append(written, key)
			rec[key] = want
		case outcomeUnchanged:
			rec[key] = want
		case outcomeKept:
			kept = append(kept, key)
			if h := prior[key]; h != "" {
				rec[key] = h
			}
		}
	}
	if len(written) > 0 {
		fields, err := s.save(ctx, st.Name, stored)
		if err != nil {
			return fmt.Errorf("storing %s settings of %s: %w", strings.ToLower(s.label), st.Name, err)
		}
		if len(fields) > 0 {
			res.Messages = append(res.Messages, fmt.Sprintf("%s %s: the kit's settings were left off (%s: %s).", s.label, st.Name, fields[0].Path, fields[0].Message))
			return nil
		}
		unit := "values"
		if len(written) == 1 {
			unit = "value"
		}
		res.Messages = append(res.Messages, fmt.Sprintf("%s settings applied: %s (%d %s).", s.label, st.Name, len(written), unit))
		res.changed = true
	} else {
		res.Messages = append(res.Messages, fmt.Sprintf("%s settings unchanged: %s.", s.label, st.Name))
		res.Kept = append(res.Kept, strings.ToLower(s.label)+" settings "+st.Name)
	}
	if len(kept) > 0 {
		res.Messages = append(res.Messages, fmt.Sprintf("%s %s: kept the site's value of %s (changed on the site; force_settings would replace it).", s.label, st.Name, strings.Join(kept, ", ")))
	}
	if res.settings == nil {
		res.settings = appliedSettings{}
	}
	res.settings[pkey] = rec
	return nil
}

// applyForms creates the ticked forms through the form service. A form whose
// slug is taken is kept as it is, never updated.
func applyForms(ctx context.Context, d Deps, pl *Plan, a Accepts, res *Result) error {
	for i, step := range pl.Forms {
		kf := pl.Kit.Forms[i]
		label := fmt.Sprintf("form '%s'", step.Key)
		if step.Action != ActionCreate {
			res.Kept = append(res.Kept, label)
			continue
		}
		if !slices.Contains(a.Forms, kf.Slug) {
			res.Skipped = append(res.Skipped, label+" (not ticked)")
			continue
		}
		if _, err := d.Forms.GetFormBySlug(ctx, kf.Slug); err == nil {
			res.Kept = append(res.Kept, label)
			continue
		} else if !errors.Is(err, form.ErrFormNotFound) {
			return err
		}
		// CreateForm fills in ids and positions, so it gets a copy of the fields.
		_, err := d.Forms.CreateForm(ctx, &form.CreateFormInput{Name: kf.Name, Slug: kf.Slug, Fields: slices.Clone(kf.Fields), Settings: kf.Settings})
		if errors.Is(err, form.ErrSlugAlreadyExists) {
			res.Kept = append(res.Kept, label)
			continue
		}
		if err != nil {
			return fmt.Errorf("creating form %s: %w", kf.Slug, err)
		}
		res.created("forms")
	}
	return nil
}

func applySchemas(ctx context.Context, d Deps, pl *Plan, a Accepts, res *Result) error {
	for _, step := range pl.Schemas {
		ks := pl.Kit.Schemas[slices.IndexFunc(pl.Kit.Schemas, func(s packages.KitSchema) bool { return s.Slug == step.Key })]
		switch step.Action {
		case ActionSkip:
			res.Skipped = append(res.Skipped, fmt.Sprintf("content type '%s'", ks.Slug))
		case ActionKeep:
			res.Kept = append(res.Kept, fmt.Sprintf("content type '%s'", ks.Slug))
		case ActionCreate:
			if err := createSchema(ctx, d, ks, res); err != nil {
				return err
			}
		case ActionFill:
			if err := fillSchema(ctx, d, step, ks, res); err != nil {
				return err
			}
		}
	}
	return nil
}

// createSchema creates the kit's content type: its settings as written, then
// its comment order and policy (policy off) through the comment settings seam.
func createSchema(ctx context.Context, d Deps, ks packages.KitSchema, res *Result) error {
	rest, c, err := splitComments(ks.Settings)
	if err != nil {
		return fmt.Errorf("content type %s comments: %w", ks.Slug, err)
	}
	_, err = d.Schemas.CreateSchema(ctx, &entity.CreateSchemaInput{Name: ks.Name, Slug: ks.Slug, Schema: ks.Schema, Settings: rest})
	switch {
	case errors.Is(err, entity.ErrSlugAlreadyExists):
		res.Kept = append(res.Kept, fmt.Sprintf("content type '%s'", ks.Slug))
		return nil
	case err != nil:
		return fmt.Errorf("creating content type %s: %w", ks.Slug, err)
	}
	res.created("schemas")
	if !c.HasOrder && !c.HasPolicy {
		return nil
	}
	if d.SchemaComments == nil {
		res.Messages = append(res.Messages, fmt.Sprintf("Comment order and policy of '%s' left unset: this site cannot write them.", ks.Slug))
		return nil
	}
	if err := d.SchemaComments.SetSchemaComments(ctx, ks.Slug, c.Order, c.policy()); err != nil {
		return fmt.Errorf("content type %s comments: %w", ks.Slug, err)
	}
	return nil
}

// fillSchema adds the kit's settings a plugin-created content type lacks: the
// plain keys it has none of, and the comment order and policy it has not stored.
func fillSchema(ctx context.Context, d Deps, step ItemStep, ks packages.KitSchema, res *Result) error {
	cur, err := d.Schemas.GetSchemaBySlug(ctx, ks.Slug)
	if errors.Is(err, entity.ErrSchemaNotFound) {
		return fmt.Errorf("plugin %s did not create content type %s", step.Owner, ks.Slug)
	}
	if err != nil {
		return err
	}
	rest, c, err := splitComments(ks.Settings)
	if err != nil {
		return fmt.Errorf("content type %s comments: %w", ks.Slug, err)
	}
	filled, err := fillSettings(ctx, d, cur, rest, ks.Slug)
	if err != nil {
		return err
	}
	if c.HasOrder || c.HasPolicy {
		if d.SchemaComments == nil {
			res.Messages = append(res.Messages, fmt.Sprintf("Comment order and policy of '%s' left unset: this site cannot write them.", ks.Slug))
		} else if seamed, err := fillComments(ctx, d, ks.Slug, c); err != nil {
			return err
		} else if seamed {
			filled = true
		}
	}
	if !filled {
		res.Kept = append(res.Kept, fmt.Sprintf("content type '%s'", ks.Slug))
		return nil
	}
	res.Filled++
	res.changed = true
	return nil
}

// fillSettings adds the keys of want the content type has none of.
func fillSettings(ctx context.Context, d Deps, cur *entity.EntitySchema, want jsontext.Value, slug string) (bool, error) {
	if len(want) == 0 {
		return false, nil
	}
	var have, add map[string]any
	if len(cur.Settings) > 0 {
		if err := jsonx.Unmarshal(cur.Settings, &have); err != nil {
			return false, err
		}
	}
	if have == nil {
		have = map[string]any{}
	}
	if err := jsonx.Unmarshal(want, &add); err != nil {
		return false, err
	}
	if !fillMissing(have, add) {
		return false, nil
	}
	b, err := jsonx.Marshal(have)
	if err != nil {
		return false, err
	}
	v := jsontext.Value(b)
	if _, err := d.Schemas.UpdateSchema(ctx, cur.ID, &entity.UpdateSchemaInput{Settings: &v}); err != nil {
		return false, fmt.Errorf("updating content type %s: %w", slug, err)
	}
	return true, nil
}

// fillComments stores the kit's comment order and policy where the type has
// none, in one seam write. It reports whether it wrote.
func fillComments(ctx context.Context, d Deps, slug string, c kitComments) (bool, error) {
	st, err := d.SchemaComments.SchemaComments(ctx, slug)
	if err != nil {
		return false, fmt.Errorf("content type %s comments: %w", slug, err)
	}
	order, p := st.Order, st.Policy
	fillOrder := c.HasOrder && st.Order == ""
	fillPolicy := c.HasPolicy && !st.HasPolicy
	if !fillOrder && !fillPolicy {
		return false, nil
	}
	if fillOrder {
		order = c.Order
	}
	if fillPolicy {
		p = c.Policy
	}
	if err := d.SchemaComments.SetSchemaComments(ctx, slug, order, p); err != nil {
		return false, fmt.Errorf("content type %s comments: %w", slug, err)
	}
	return true, nil
}

// fillMissing copies the keys of add that have none in have, recursing into
// objects present on both sides. It reports whether have changed.
func fillMissing(have, add map[string]any) bool {
	changed := false
	for k, v := range add {
		cur, ok := have[k]
		if !ok {
			have[k], changed = v, true
			continue
		}
		hm, ok1 := cur.(map[string]any)
		am, ok2 := v.(map[string]any)
		if ok1 && ok2 && fillMissing(hm, am) {
			changed = true
		}
	}
	return changed
}

func applyPages(ctx context.Context, d Deps, pl *Plan, o ApplyOptions, res *Result) error {
	ids := map[string]*uuid.UUID{} // kit slug -> id of the page on the site
	for i, step := range pl.Pages {
		kp := pl.Kit.Pages[i]
		schema := pageSchema(kp)
		var parent *uuid.UUID
		if kp.Parent != "" {
			if parent = ids[kp.Parent]; parent == nil {
				return fmt.Errorf("page %s: parent %s was not created", kp.Slug, kp.Parent)
			}
		}
		existing, err := d.Pages.GetPage(ctx, parent, schema, kp.Slug)
		if err != nil {
			return err
		}
		if existing != nil {
			ids[kp.Slug] = &existing.ID
			// The plan offered to replace the untouched first-boot home; checked
			// again here, the owner may have edited it since.
			if step.Action == ActionCreate && untouchedStarter(existing) {
				attrs, err := pageAttrs(kp)
				if err != nil {
					return err
				}
				_, err = d.Pages.ReplacePage(ctx, existing.ID, existing.Version, kp.Name, attrs, o.ActorID)
				if errors.Is(err, entity.ErrVersionConflict) {
					// Edited since it was read: the owner's page wins.
					res.Kept = append(res.Kept, fmt.Sprintf("page '%s'", step.Key))
					continue
				}
				if err != nil {
					return fmt.Errorf("replacing page %s: %w", kp.Slug, err)
				}
				res.created("pages")
				continue
			}
			res.Kept = append(res.Kept, fmt.Sprintf("page '%s'", step.Key))
			continue
		}
		sc, err := d.Schemas.GetSchemaBySlug(ctx, schema)
		if err != nil {
			return fmt.Errorf("page %s: content type %s: %w", kp.Slug, schema, err)
		}
		attrs, err := pageAttrs(kp)
		if err != nil {
			return err
		}
		created, err := d.Pages.CreatePublished(ctx, &entity.CreateEntityInput{SchemaID: sc.ID, Name: kp.Name, Slug: kp.Slug, ParentID: parent, Attributes: attrs}, o.ActorID)
		if err != nil {
			return fmt.Errorf("creating page %s: %w", kp.Slug, err)
		}
		ids[kp.Slug] = &created.ID
		res.created("pages")
	}
	return nil
}

// pageAttrs builds the page_doc attributes of a kit page (create and replace):
// the kit's page_doc as written, else its blocks as a component doc.
func pageAttrs(kp packages.KitPage) (jsontext.Value, error) {
	if len(kp.PageDoc) != 0 {
		b, err := jsonx.Marshal(map[string]jsontext.Value{"page_doc": kp.PageDoc})
		return jsontext.Value(b), err
	}
	secs := make([]builder.Section, len(kp.Blocks))
	for j, b := range kp.Blocks {
		secs[j] = builder.Section{ID: fmt.Sprintf("%s-%d", b.Type, j+1), Type: b.Type, SortOrder: j + 1, Content: b.Props}
	}
	b, err := jsonx.Marshal(map[string]any{"page_doc": builder.FromSections(secs)})
	return jsontext.Value(b), err
}

func pageSchema(kp packages.KitPage) string {
	if kp.Schema == "" {
		return "page"
	}
	return kp.Schema
}

func applyMenus(ctx context.Context, d Deps, pl *Plan, res *Result) error {
	for i, step := range pl.Menus {
		km := pl.Kit.Menus[i]
		if step.Action == ActionSkip {
			res.Skipped = append(res.Skipped, fmt.Sprintf("menu '%s'", km.Name))
			continue
		}
		items := make([]menu.ReplaceItem, len(km.Items))
		for j, it := range km.Items {
			url := it.URL
			items[j] = menu.ReplaceItem{Label: it.Label, LinkType: menu.LinkTypeCustom, URL: &url, Parent: -1}
		}
		_, created, err := d.Menus.EnsureMenuAtLocation(ctx, menu.EnsureInput{Name: km.Name, Location: km.Location, Items: items})
		if err != nil {
			return fmt.Errorf("creating menu %s: %w", km.Location, err)
		}
		if !created && step.Action == ActionCreate {
			// The location holds the new-site seed (checked again here: the owner may
			// have edited it since the plan): the kit's menu replaces it.
			seeded, err := seededMenu(ctx, d, km.Location)
			if err != nil {
				return fmt.Errorf("reading menu %s: %w", km.Location, err)
			}
			if seeded != nil {
				name := km.Name
				if _, err := d.Menus.ReplaceMenu(ctx, seeded.ID, &menu.UpdateMenuInput{Name: &name}, items); err != nil {
					return fmt.Errorf("replacing menu %s: %w", km.Location, err)
				}
				created = true
			}
		}
		if created {
			res.created("menus")
		} else {
			res.Kept = append(res.Kept, fmt.Sprintf("menu '%s'", km.Name))
		}
	}
	return nil
}

func applySwitches(ctx context.Context, d Deps, pl *Plan, a Accepts, o ApplyOptions, turnOn bool, res *Result) error {
	if a.Homepage && pl.Homepage.Page != "" {
		if err := setHomepage(ctx, d, pl, res); err != nil {
			return err
		}
	}
	if pl.Comments.Requested && !pl.Comments.AlreadyOn {
		if turnOn {
			if err := o.EnableComments(ctx); err != nil {
				return fmt.Errorf("turning comments on: %w", err)
			}
			res.Messages = append(res.Messages, "Comments are on.")
			res.changed = true
		} else {
			res.Messages = append(res.Messages, "Comments left off: you did not accept the comment warnings.")
		}
	}
	if pl.AgeConfirm.Requested && !pl.AgeConfirm.AlreadyOn {
		if a.AgeConfirm && o.EnableAgeConfirm != nil {
			if err := o.EnableAgeConfirm(ctx); err != nil {
				return fmt.Errorf("turning age confirmation on: %w", err)
			}
			res.Messages = append(res.Messages, "Age confirmation is on.")
			res.changed = true
		} else {
			res.Messages = append(res.Messages, "Age confirmation left off: you did not tick it.")
		}
	}
	if pl.Policy.Available {
		if !a.Policy {
			res.Messages = append(res.Messages, "Community policy left off: you did not accept its warning.")
		} else if err := turnPolicyOn(ctx, d, pl, o, res); err != nil {
			return err
		}
	}
	return nil
}

// turnPolicyOn switches the community policy on for each requested type that
// does not have it yet, keeping the order and the numbers the type stores.
func turnPolicyOn(ctx context.Context, d Deps, pl *Plan, o ApplyOptions, res *Result) error {
	var slugs []string
	for _, slug := range pl.Policy.Requested {
		st, err := d.SchemaComments.SchemaComments(ctx, slug)
		if err != nil {
			return fmt.Errorf("community policy for %s: %w", slug, err)
		}
		if st.Policy.Enabled {
			continue
		}
		p := st.Policy
		if !st.HasPolicy {
			p = comment.DefaultPolicy()
		}
		p.Enabled = true
		if err := d.SchemaComments.SetSchemaComments(ctx, slug, st.Order, p); err != nil {
			return fmt.Errorf("community policy for %s: %w", slug, err)
		}
		ch := PolicyChange{Slug: slug, SchemaID: st.ID}
		res.PolicyOn = append(res.PolicyOn, ch)
		if o.PolicyOn != nil {
			o.PolicyOn(ctx, ch)
		}
		slugs = append(slugs, slug)
	}
	if len(slugs) > 0 {
		res.Messages = append(res.Messages, "Community policy is on for "+strings.Join(slugs, ", ")+".")
		res.changed = true
	}
	return nil
}

func setHomepage(ctx context.Context, d Deps, pl *Plan, res *Result) error {
	i := slices.IndexFunc(pl.Kit.Pages, func(p packages.KitPage) bool { return p.Slug == pl.Homepage.Page })
	if i < 0 {
		return nil
	}
	page, err := d.Pages.GetPage(ctx, nil, pageSchema(pl.Kit.Pages[i]), pl.Homepage.Page)
	if err != nil || page == nil {
		return fmt.Errorf("homepage page %s: %w", pl.Homepage.Page, errors.Join(err, entity.ErrEntityNotFound))
	}
	if cur, err := d.Site.Homepage(ctx); err != nil {
		return err
	} else if cur != nil && cur.ID == page.ID {
		return nil
	}
	if err := d.Site.SetHomepage(ctx, page.ID); err != nil {
		return fmt.Errorf("setting the homepage: %w", err)
	}
	res.Messages = append(res.Messages, fmt.Sprintf("Page '%s' is now the homepage.", pl.Homepage.Page))
	res.changed = true
	return nil
}
