package wpimport

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/author"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/person"
	"hatamoto.dev/core/internal/redirect"
	"hatamoto.dev/core/internal/render"
	"hatamoto.dev/core/internal/siteconfig"
	"hatamoto.dev/core/internal/taxonomy"
)

// importSettings copies the title, tagline, language and time zone.
func (r *Runner) importSettings(ctx context.Context) error {
	s := r.dump.Site
	if r.state.Mode == ModeExisting {
		return r.reportSettingDiffs(ctx)
	}
	// A database that never booted has no site row to update.
	if _, err := r.d.DB.Pool().Exec(ctx, `INSERT INTO hatamoto_site_config (company_name) VALUES ($1) ON CONFLICT (id) DO NOTHING`, firstNonEmpty(s.Title, "Site")); err != nil {
		return fmt.Errorf("site config row: %w", err)
	}
	r.d.Site.Invalidate()
	cur, err := r.d.Site.Get(ctx)
	if err != nil {
		// A site setting must not stop the content import.
		r.res.Warnings = append(r.res.Warnings, "site settings not fully imported: "+err.Error())
		return nil
	}
	lang, langErr := entity.NormalizeLocale(s.Language)
	if langErr != nil {
		lang = ""
	}
	// A setting changed here since the import last wrote it is left alone
	// (settingOpen); the others take the WordPress value, or keep theirs
	// when WordPress has none.
	fields := []struct {
		key, name, want string
		have            func(*siteconfig.Config) string
		set             func(*siteconfig.UpdateInput, *string)
	}{
		{"site.name", "Site name (Settings > General)", s.Title, func(c *siteconfig.Config) string { return c.CompanyName },
			func(in *siteconfig.UpdateInput, v *string) { in.CompanyName = v }},
		{"site.tagline", "Tagline (Settings > General)", s.Tagline, func(c *siteconfig.Config) string { return c.Tagline },
			func(in *siteconfig.UpdateInput, v *string) { in.Tagline = v }},
		{"site.timezone", "Time zone (Settings > General)", s.Timezone, func(c *siteconfig.Config) string { return c.Timezone },
			func(in *siteconfig.UpdateInput, v *string) { in.Timezone = v }},
		{"site.language", "Language (Settings > General)", lang, func(c *siteconfig.Config) string { return c.Language },
			func(in *siteconfig.UpdateInput, v *string) { in.Language = v }},
	}
	in := siteconfig.UpdateInput{}
	var open []int
	for i, f := range fields {
		if f.want != "" && !r.settingOpen(f.key, f.name, f.have(cur), f.want) {
			continue
		}
		if f.want != "" {
			f.set(&in, &fields[i].want)
		}
		open = append(open, i)
	}
	turnOn, legacyLine := legacyWPDecision(r.state.Mode, r.res.RunNumber <= 1, cur.LegacyWPRedirects)
	if turnOn {
		in.LegacyWPRedirects = &turnOn
	}
	if after, err := r.d.Site.Update(ctx, in); err != nil {
		r.res.Warnings = append(r.res.Warnings, "site settings not fully imported: "+err.Error())
	} else {
		for _, i := range open {
			r.settingSet(ctx, fields[i].key, fields[i].have(after))
		}
		if legacyLine != "" {
			r.res.Warnings = append(r.res.Warnings, legacyLine)
		}
	}
	r.importStyles(ctx)
	return nil
}

// reportSettingDiffs leaves the settings of a site that has content alone and
// lists where WordPress differs.
func (r *Runner) reportSettingDiffs(ctx context.Context) error {
	// Read the stored settings, not the cache: the entity services also read
	// them through this store, and the report must compare against what is saved.
	r.d.Site.Invalidate()
	cur, err := r.d.Site.Get(ctx)
	if err != nil {
		return nil // no site row yet: nothing to differ from
	}
	s := r.dump.Site
	if css := r.dump.CustomCSS; strings.TrimSpace(css) != "" {
		note := "not imported: this site has content, so its settings are kept"
		if render.AdditionalCSS(cur.ThemeExtra) != "" {
			note = "not imported: existing Additional CSS kept"
		}
		r.setCustomCSSStatus(note)
		r.res.Warnings = append(r.res.Warnings, fmt.Sprintf("site settings kept: WordPress has custom CSS (%s), %s", cssSize(css), note))
	}
	r.reportPaletteKept(render.AdditionalCSS(cur.ThemeExtra))
	for _, d := range []struct{ name, wp, have string }{
		{"site title", s.Title, cur.CompanyName}, {"tagline", s.Tagline, cur.Tagline},
		{"time zone", s.Timezone, cur.Timezone}, {"language", s.Language, cur.Language},
	} {
		if d.wp != "" && d.wp != d.have {
			r.res.Warnings = append(r.res.Warnings, fmt.Sprintf("site settings kept: %s is %q here, %q in WordPress", d.name, d.have, d.wp))
		}
	}
	if _, line := legacyWPDecision(ModeExisting, r.res.RunNumber <= 1, cur.LegacyWPRedirects); line != "" {
		r.res.Warnings = append(r.res.Warnings, line)
	}
	return nil
}

// settingsPatch merges keys into a schema's settings object.
func settingsPatch(cur jsontext.Value, set map[string]any) (jsontext.Value, error) {
	m := map[string]any{}
	if len(cur) > 0 {
		if err := jsonx.Unmarshal(cur, &m, jsonx.StoredLoose); err != nil {
			return nil, err
		}
	}
	for k, v := range set {
		m[k] = v
	}
	return jsonx.Marshal(m)
}

// prepareSchemas sets the URL patterns of the post and page schemas to the
// WordPress permalink structure (an empty target only), and creates a schema
// for each custom post type. A target with content of its own keeps every
// existing pattern: imported items take them, and the redirect phase maps the
// old WordPress URLs.
func (r *Runner) prepareSchemas(ctx context.Context) error {
	patch := func(slug string, set map[string]any) error {
		sc, err := r.schema(ctx, slug)
		if err != nil {
			return fmt.Errorf("schema %q: %w", slug, err)
		}
		// Each key is checked on its own with the rule of the schema service:
		// the values come from the remote site, and one bad value must not
		// take the others (or, at load time, the whole schema) down with it.
		// A key changed here since the import last wrote it is left alone.
		good := map[string]any{}
		for _, k := range sortedKeys(set) {
			if !r.settingOpen(schemaSettingKey(slug, k), schemaSettingName(sc.Name, k), schemaSetting(sc.Settings, k), fmt.Sprint(set[k])) {
				continue
			}
			cand := map[string]any{k: set[k]}
			for gk, gv := range good {
				cand[gk] = gv
			}
			raw, err := settingsPatch(sc.Settings, cand)
			if err == nil {
				err = entity.ValidateSchemaSettingsForWrite(raw)
			}
			if err != nil {
				r.res.Warnings = append(r.res.Warnings, fmt.Sprintf("schema %q: setting %s=%v from WordPress not applied: %v", slug, k, set[k], err))
				continue
			}
			good = cand
		}
		if len(good) == 0 {
			return nil
		}
		raw, err := settingsPatch(sc.Settings, good)
		if err != nil {
			return err
		}
		// Built-in schemas cannot be edited through entity.Service (it refuses
		// them); their URL settings are exactly what a migration sets, so the
		// repository is written after the same validation the service applies.
		if _, err := r.d.SchemaRepo.Update(ctx, sc.ID, &entity.UpdateSchemaInput{Settings: &raw}); err != nil {
			return err
		}
		delete(r.schemas, slug)
		for k, v := range good {
			r.settingSet(ctx, schemaSettingKey(slug, k), fmt.Sprint(v))
		}
		return nil
	}
	r.schemaOf["post"], r.schemaOf["page"] = "post", "page"
	r.applyTrailingSlash(ctx)
	switch {
	case r.opts.NoPermalinks:
	case r.state.Mode == ModeExisting:
		r.res.Warnings = append(r.res.Warnings, "the target site has content: its URL patterns were not changed; imported posts and pages take the existing patterns and old WordPress URLs are redirected")
	default:
		set := map[string]any{}
		if p, ok := PatternFromPermalink(r.dump.Site.Permalink); ok {
			set["url_pattern"] = p
		}
		if pp := r.postsPage(); pp != nil {
			if p := underHome(normPath(pathOf(pp.Link)), r.dump.Site.HomePath); p != "/" {
				set["archive_path"] = p
				if pp.Title != "" {
					set["archive_title"] = truncateRunes(pp.Title, entity.MaxArchiveTitleLen)
				}
			}
		}
		if len(set) > 0 {
			if err := patch("post", set); err != nil {
				return err
			}
		}
		if err := patch("page", map[string]any{"url_pattern": "/{path}"}); err != nil {
			return err
		}
	}
	for _, ct := range r.dump.Detect.CustomTypes {
		slug, err := r.customSchema(ctx, ct)
		if err != nil {
			r.res.Warnings = append(r.res.Warnings, fmt.Sprintf("custom post type %q not imported: %v", ct.Slug, err))
			continue
		}
		r.schemaOf[ct.Slug] = slug
	}
	r.d.Entities.URLRegistry().Invalidate()
	return nil
}

// applyTrailingSlash turns the trailing slash setting on when the WordPress
// permalinks end in "/" (an empty site only), unless it was turned off here
// after an earlier run turned it on, and reports the outcome.
func (r *Runner) applyTrailingSlash(ctx context.Context) {
	turnOn, line := trailingSlashDecision(r.state.Mode, r.opts.NoPermalinks, r.dump.Site.Permalink)
	if turnOn && r.d.Site != nil {
		have := false
		if cfg, err := r.d.Site.Get(ctx); err == nil {
			have = cfg.TrailingSlash()
		}
		switch {
		case !r.settingOpen(settingSlash, "Trailing slash (Settings > General > URLs)", onOff(have), onOff(true)):
			line = "" // listed with the settings kept
		default:
			if err := r.d.Site.SetTrailingSlash(ctx, true); err != nil {
				line = "trailing slash not set: " + err.Error()
				break
			}
			r.settingSet(ctx, settingSlash, onOff(true))
		}
	}
	if line != "" && (!turnOn || r.d.Site != nil) {
		r.res.Warnings = append(r.res.Warnings, line)
	}
}

func truncateRunes(s string, n int) string {
	if r := []rune(strings.TrimSpace(s)); len(r) > n {
		return string(r[:n])
	}
	return strings.TrimSpace(s)
}

// postArchivePath is where this site lists its posts.
func (r *Runner) postArchivePath(ctx context.Context) string {
	if r.d != nil && r.d.Entities != nil {
		if snap, err := r.d.Entities.URLRegistry().Snapshot(ctx); err == nil {
			return snap.PostArchivePath()
		}
	}
	return "/blog"
}

func (r *Runner) postsPage() *Item {
	if r.dump == nil || r.dump.Site.PostsPageID == 0 {
		return nil
	}
	id := fmt.Sprint(r.dump.Site.PostsPageID)
	for i := range r.dump.Items {
		if r.dump.Items[i].ID == id {
			return &r.dump.Items[i]
		}
	}
	return nil
}

var cptSlugRe = regexp.MustCompile(`[^a-z0-9]+`)

var archiveSlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9/_-]*$`)

// itemsShare reports whether every published top-level item of the type has an
// address of the form prefix/<slug>.
func itemsShare(items []Item, typ, prefix, homePath string) bool {
	for _, it := range items {
		if it.Type != typ || it.Status != wpPublish || it.Link == "" || it.ParentID != "" {
			continue
		}
		if p, ok := strings.CutSuffix(underHome(normPath(pathOf(it.Link)), homePath), "/"+it.Slug); !ok || it.Slug == "" || p != prefix {
			return false
		}
	}
	return true
}

// customTypeSettings is the URL settings of a custom type's schema. guessed is
// the archive path set from an export file's item links ("" otherwise).
func customTypeSettings(ct CustomType, slug string, items []Item, homePath string) (settings map[string]any, guessed string) {
	settings = map[string]any{}
	var sample *Item
	for i := range items {
		if it := &items[i]; it.Type == ct.Slug && it.Status == wpPublish && it.Link != "" {
			sample = it
			break
		}
	}
	if sample != nil {
		old := underHome(normPath(pathOf(sample.Link)), homePath)
		if prefix, ok := strings.CutSuffix(old, "/"+sample.Slug); ok && sample.Slug != "" && sample.ParentID == "" {
			if ct.Hierarchical {
				settings["url_pattern"] = prefix + "/{path}"
			} else {
				settings["url_pattern"] = prefix + "/{slug}"
			}
			switch {
			case prefix != "" && ct.HasArchive:
				settings["archive_path"] = prefix
			case prefix != "" && ct.ArchiveGuess && itemsShare(items, ct.Slug, prefix, homePath) && !pageAt(items, prefix, homePath):
				settings["archive_path"] = prefix
				guessed = prefix
			}
		} else if ct.Hierarchical {
			settings["url_pattern"] = "/" + slug + "/{path}"
		}
	}
	if _, ok := settings["url_pattern"]; !ok {
		settings["url_pattern"] = "/" + slug + "/{slug}"
		if ct.HasArchive {
			settings["archive_path"] = "/" + slug
		}
	}
	if ct.HasArchive && ct.ArchiveSlug != "" && archiveSlugRe.MatchString(ct.ArchiveSlug) {
		settings["archive_path"] = "/" + ct.ArchiveSlug
	}
	return settings, guessed
}

// pageAt reports a published page whose old path is p.
func pageAt(items []Item, p, homePath string) bool {
	for _, it := range items {
		if it.Type == "page" && it.Status == wpPublish && it.Link != "" && underHome(normPath(pathOf(it.Link)), homePath) == p {
			return true
		}
	}
	return false
}

// customSchema creates (or finds) the schema of a custom post type and aims
// its URL pattern at the type's WordPress URLs.
func (r *Runner) customSchema(ctx context.Context, ct CustomType) (string, error) {
	slug := strings.Trim(cptSlugRe.ReplaceAllString(strings.ToLower(ct.Slug), "-"), "-")
	if slug == "" {
		return "", errors.New("no usable slug")
	}
	if slug == "post" || slug == "page" {
		slug += "-type"
	}
	settings, guessed := customTypeSettings(ct, slug, r.dump.Items, r.dump.Site.HomePath)
	noteGuess := func() {
		if guessed != "" {
			r.res.Warnings = append(r.res.Warnings, fmt.Sprintf("custom post type %q: archive kept at %s (guessed from its item addresses; an export file does not say whether WordPress had one)", ct.Slug, guessed))
		}
	}
	rawSettings, _ := jsonx.Marshal(settings)
	if existing, err := r.d.Entities.GetSchemaBySlug(ctx, slug); err == nil {
		if existing.IsBuiltin || r.state.Mode == ModeExisting {
			return slug, nil // never change the patterns of a schema that exists on a site with content
		}
		for _, k := range sortedKeys(settings) {
			if !r.settingOpen(schemaSettingKey(slug, k), schemaSettingName(existing.Name, k), schemaSetting(existing.Settings, k), fmt.Sprint(settings[k])) {
				delete(settings, k)
			}
		}
		if len(settings) == 0 {
			return slug, nil
		}
		merged, err := settingsPatch(existing.Settings, settings)
		if err != nil {
			return "", err
		}
		if _, err := r.d.Entities.UpdateSchema(ctx, existing.ID, &entity.UpdateSchemaInput{Settings: &merged}); err != nil {
			return "", err
		}
		for k, v := range settings {
			r.settingSet(ctx, schemaSettingKey(slug, k), fmt.Sprint(v))
		}
		noteGuess()
		return slug, nil
	} else if !isBuiltinGone(err) {
		return "", err
	}
	name := ct.Name
	if name == "" {
		name = slug
	}
	body := `{"type":"object","properties":{
		"content":{"type":"string","title":"Content"},
		"excerpt":{"type":"string","title":"Excerpt"},
		"featured_image":{"type":"string","title":"Featured Image"},
		"meta_title":{"type":"string","title":"SEO title"},
		"meta_description":{"type":"string","title":"SEO description"},
		"og_image":{"type":"string","title":"Social image"},
		"no_index":{"type":"boolean","title":"Hide from search engines"}}}`
	desc := "Imported from WordPress"
	if _, err := r.d.Entities.CreateSchema(ctx, &entity.CreateSchemaInput{Name: name, Slug: slug, Description: &desc, Schema: jsontext.Value(body), Settings: rawSettings}); err != nil {
		return "", err
	}
	for k, v := range settings {
		r.settingSet(ctx, schemaSettingKey(slug, k), fmt.Sprint(v))
	}
	noteGuess()
	return slug, nil
}

// importAuthors creates a person for every WordPress author, keeping the WP
// login as the slug. A person that already has the slug (an earlier run, or
// one the owner made) is used as is, never overwritten. New people are not
// public: the owner opts them in. Their old author URL is only redirected
// once the person has a page.
func (r *Runner) importAuthors(ctx context.Context) error {
	for _, a := range r.dump.Authors {
		slug := strings.ToLower(a.Slug)
		if !author.ValidSlug(slug) {
			slug = author.Slugify(a.Name)
		}
		p, err := r.d.People.GetBySlug(ctx, slug)
		switch {
		case err == nil:
		case errors.Is(err, person.ErrNotFound):
			p, err = r.createPerson(ctx, a, slug)
		}
		if err != nil {
			r.res.Errors = append(r.res.Errors, ItemError{Kind: "author", ID: a.Key, Title: a.Name, Err: err.Error()})
			continue
		}
		r.authorIDs[a.Key] = p.ID
		r.res.Authors++
		if a.Link != "" && p.Public {
			if ent, err := r.d.Entities.GetEntity(ctx, p.ID); err == nil {
				if snap, err := r.d.Entities.URLRegistry().Snapshot(ctx); err == nil {
					r.mapOldArchive(a.Link, snap.EntityPath(ent, nil))
				}
			}
		} else if a.Link != "" {
			// Kept 404 on purpose until the owner makes the person public.
			r.hiddenAuthors[normPath(pathOf(a.Link))] = p.Name
		}
	}
	return nil
}

// createPerson imports one author as a non-public person keyed by the WP
// login, so a re-run updates the same entity.
func (r *Runner) createPerson(ctx context.Context, a Author, slug string) (*person.Person, error) {
	attrs := map[string]any{"public": false}
	if bio := strings.TrimSpace(a.Bio); bio != "" {
		attrs["bio"] = "<p>" + html.EscapeString(bio) + "</p>"
	}
	if a.AvatarURL != "" {
		if m := r.mediaFor(ctx, a.AvatarURL); m != nil && m.PublicURL != nil {
			attrs["photo"] = *m.PublicURL
		}
	}
	raw, err := jsonx.Marshal(attrs)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(a.Name)
	if name == "" {
		name = slug
	}
	for try := 1; ; try++ {
		s := slug
		if try > 1 {
			s = fmt.Sprintf("%s-%d", slug, try)
		}
		res, err := r.d.Entities.Import(ctx, r.opts.Actor, entity.ImportBatch{Source: SourceName, Items: []entity.ImportItem{{
			Key: r.key("author:" + a.Key), SchemaSlug: person.SchemaSlug, Name: name, Slug: s,
			Status: entity.StatusDraft, Attributes: raw,
		}}})
		if err != nil {
			return nil, err
		}
		ir := res.Items[0]
		if errors.Is(ir.Err, entity.ErrSlugAlreadyExists) && try < maxSlugTries {
			continue
		}
		if ir.Err != nil {
			return nil, ir.Err
		}
		return r.d.People.Get(ctx, ir.ID)
	}
}

// mediaFor returns the imported media for an old-site URL.
func (r *Runner) mediaFor(ctx context.Context, raw string) *media.Media {
	u, err := url.Parse(raw)
	if err != nil {
		return nil
	}
	if _, ok := r.resolveMedia(ctx)(u); !ok {
		return nil
	}
	if m, ok := r.media.get(mediaKey(u)); ok {
		return m
	}
	return nil
}

func termKind(tax string) string {
	switch tax {
	case "post_tag":
		return "tag"
	}
	return strings.ToLower(tax)
}

var nonSlug = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

func termSlug(t Term) string {
	slug := t.Slug
	if un, err := url.PathUnescape(slug); err == nil {
		slug = un
	}
	slug = strings.ToLower(slug)
	if nonSlug.MatchString(slug) {
		return slug
	}
	if s := taxonomy.Slugify(t.Name); s != "" {
		return s
	}
	// The name has no ASCII letter or digit: author.Slugify strips accents where it
	// can, and otherwise gives "author-" and a hash of the name. A tag is not an
	// author, so the hash form takes the term kind instead ("tag-fede1630").
	s := author.Slugify(t.Name)
	if hash, ok := strings.CutPrefix(s, "author-"); ok {
		if kind := strings.Trim(cptSlugRe.ReplaceAllString(termKind(t.Taxonomy), "-"), "-"); kind != "" {
			return kind + "-" + hash
		}
	}
	return s
}

// importTerms creates categories, tags and custom terms, parents first.
func (r *Runner) importTerms(ctx context.Context) error {
	pending := append([]Term(nil), r.dump.Terms...)
	done := map[string]bool{}
	warned := map[string]bool{} // one warning per taxonomy, not per term
	key := func(t Term) string { return t.Taxonomy + ":" + t.Slug }
	for len(pending) > 0 {
		var next []Term
		progressed := false
		for _, t := range pending {
			if t.ParentSlug != "" && !done[t.Taxonomy+":"+t.ParentSlug] {
				next = append(next, t)
				continue
			}
			progressed = true
			done[key(t)] = true
			if !taxonomy.ValidKind(r.kindOf(t.Taxonomy)) {
				if !warned[t.Taxonomy] {
					warned[t.Taxonomy] = true
					r.res.Warnings = append(r.res.Warnings, fmt.Sprintf("taxonomy %q cannot be a Hatamoto term kind: its terms are not imported", t.Taxonomy))
				}
				continue
			}
			if err := r.importTerm(ctx, t, key(t)); err != nil {
				r.res.Errors = append(r.res.Errors, ItemError{Kind: "term", ID: key(t), Title: t.Name, Err: err.Error()})
			}
		}
		if !progressed { // a parent that does not exist: import the rest as roots
			for i := range next {
				next[i].ParentSlug = ""
			}
		}
		pending = next
	}
	return nil
}

func (r *Runner) importTerm(ctx context.Context, t Term, k string) error {
	kind := r.kindOf(t.Taxonomy)
	var parent *uuid.UUID
	if t.ParentSlug != "" {
		if id, ok := r.termIDs[t.Taxonomy+":"+t.ParentSlug]; ok {
			parent = &id
		}
	}
	slug := termSlug(t)
	id, hash, ok, err := r.st.LookupWithHash(ctx, KindTerm, k)
	if err != nil {
		return err
	}
	var term *taxonomy.Term
	kept, own := false, false
	action := "" // what this run did to the term, for the undo ledger
	if ok {
		label := fmt.Sprintf("%s %q", kind, t.Name)
		now, gerr := r.d.Taxonomy.GetTerm(ctx, id)
		switch {
		case gerr == nil && hash != "" && termHash(now) != hash && r.opts.KeepEdited:
			r.res.KeptEdits = append(r.res.KeptEdits, label)
			term, kept = now, true
		case gerr == nil && hash != "" && termHash(now) != hash:
			r.res.OverwrittenEdits = append(r.res.OverwrittenEdits, label)
		case errors.Is(gerr, taxonomy.ErrTermNotFound) && !r.opts.RestoreDeleted:
			r.res.KeptDeleted = append(r.res.KeptDeleted, label)
			return nil // the id map row stays: the next run still knows
		case errors.Is(gerr, taxonomy.ErrTermNotFound):
			ok = false // created again below; Put repoints the row
		}
	}
	if kept {
		// As the owner left it.
	} else if ok {
		desc := t.Description
		in := taxonomy.UpdateTermInput{ID: id, Name: t.Name, Slug: slug, Description: &desc, ParentID: parent, ClearParent: parent == nil}
		term, err = r.d.Taxonomy.UpdateTerm(ctx, in)
		action = ActionChanged
	} else {
		term, err = r.d.Taxonomy.CreateTerm(ctx, taxonomy.CreateTermInput{Kind: kind, Name: t.Name, Slug: slug, Description: t.Description, ParentID: parent})
		action = ActionCreated
		if errors.Is(err, taxonomy.ErrTermSlugConflict) {
			// A term of that name exists already (a re-run without the map): adopt it.
			if existing, gerr := r.d.Taxonomy.GetTermBySlug(ctx, kind, slug); gerr == nil {
				if r.state.Mode == ModeExisting {
					term, err, own = existing, nil, true // the site's own term: used as is
					action = ""
				} else {
					action = ActionChanged
					desc := t.Description
					term, err = r.d.Taxonomy.UpdateTerm(ctx, taxonomy.UpdateTermInput{ID: existing.ID, Name: t.Name, Slug: slug, Description: &desc, ParentID: parent, ClearParent: parent == nil})
				}
			}
		}
	}
	if err != nil {
		return err
	}
	if action != "" {
		r.ledger(ctx, LedgerEntry{Kind: LedgerTerm, Target: term.ID.String(), Action: action, Label: term.Name})
	}
	if !own && !kept {
		r.setTermSEO(ctx, t, term)
	}
	r.termIDs[k] = term.ID
	r.res.Terms++
	if !kept {
		hash = termHash(term)
	}
	if err := r.st.Put(ctx, r.run.ID, KindTerm, k, term.ID, hash); err != nil {
		return err
	}
	if t.ID != "" {
		if err := r.st.Put(ctx, r.run.ID, KindTermID, t.Taxonomy+":"+t.ID, term.ID, ""); err != nil {
			return err
		}
	}
	if t.Link != "" {
		if err := taxonomy.FillPaths(ctx, r.d.TermRepo, term); err == nil {
			r.mapOldArchive(t.Link, taxonomy.ArchivePrefix(term.Kind)+term.Path)
		}
	}
	return nil
}

// mapOldArchive records that the old term or author archive at link now lives
// at to, for the link rewrite, menus and redirects. On plain permalinks that
// link names the archive in its query (/?cat=3, /?author=1) and its path is
// "/", the home page: recording it sent every link to the home page to the
// last archive mapped. Those addresses are left as they are; the site
// forwards ?cat= and ?tag= by the WordPress id the import records.
func (r *Runner) mapOldArchive(link, to string) {
	if p := normPath(pathOf(link)); p != "/" && !wpQueryAddress(link) {
		r.termPaths[p] = to
	}
}

// termHash is the state of a term as an import left it. A term that has another
// one on the next run was edited here in between.
func termHash(t *taxonomy.Term) string {
	parent := ""
	if t.ParentID != nil {
		parent = t.ParentID.String()
	}
	sum := sha256.Sum256([]byte(strings.Join([]string{t.Name, t.Slug, t.Description, parent}, "\x00")))
	return hex.EncodeToString(sum[:8])
}

// importMenus replaces each menu's items with the WordPress menu. Locations
// are chosen once for all menus so a mobile menu never takes the header.
func (r *Runner) importMenus(ctx context.Context) error {
	places := menuLocations(r.dump.Menus)
	chosen := map[string]bool{}
	for _, p := range places {
		if p.Location != "" {
			chosen[p.Location] = true
		}
	}
	var rep MenuResult
	for i, m := range r.dump.Menus {
		removed, n, held, err := r.importMenu(ctx, m, places[i].Location)
		if err != nil {
			r.res.Errors = append(r.res.Errors, ItemError{Kind: "menu", ID: m.ID, Title: m.Name, Err: err.Error()})
			continue
		}
		r.res.Menus++
		p := MenuPlacement{Name: m.Name, Location: places[i].Location, From: places[i].From, Why: places[i].Why, LayoutRemoved: removed, Items: n,
			Block: m.Block, LeftOut: m.LeftOut}
		// A menu left unplaced this run can still hold a location from an
		// earlier import (the location is first-wins); say so, unless another
		// menu of this run took it.
		if p.Location == "" && held != "" && !chosen[held] {
			p.Location, p.Held, p.Why = held, true, ""
		}
		p.Mega, p.MegaUnread = menuMega(m.Items)
		rep.Menus = append(rep.Menus, p)
	}
	if r.menuDeleted > 0 {
		r.res.Warnings = append(r.res.Warnings, fmt.Sprintf("%d menu items were left out because you deleted their page here", r.menuDeleted))
	}
	r.res.MenuReport = nil
	if len(rep.Menus) > 0 {
		r.res.MenuReport = &rep
	}
	return nil
}

func (r *Runner) importMenu(ctx context.Context, m Menu, loc string) (removed []string, n int, held string, err error) {
	id, print, ok, err := r.st.LookupWithHash(ctx, KindMenu, m.ID)
	if err != nil {
		return nil, 0, "", err
	}
	if ok && print != "" {
		// A menu changed here since the import last wrote it is an edit like
		// any other: kept with KeepEdited, else overwritten and listed.
		cur, err := r.d.Menus.GetMenuWithItems(ctx, id)
		if err != nil && !errors.Is(err, menu.ErrMenuNotFound) {
			return nil, 0, "", err
		}
		if err == nil && menuPrint(cur) != print {
			label := fmt.Sprintf("menu %q", cur.Name)
			if r.opts.KeepEdited {
				r.res.KeptEdits = append(r.res.KeptEdits, label)
				r.res.Warnings = append(r.res.Warnings, label+" was changed here since the last import and was left as it is")
				if cur.Location != nil {
					held = *cur.Location
				}
				return nil, countMenuItems(cur.Items), held, nil
			}
			r.res.OverwrittenEdits = append(r.res.OverwrittenEdits, label)
			r.res.Warnings = append(r.res.Warnings, label+" was changed here since the last import and was overwritten with the WordPress version")
		}
	}
	taken, err := r.noteLocationHolder(ctx, loc, id)
	if err != nil {
		return nil, 0, "", err
	}
	if !ok {
		slug := strings.Trim(cptSlugRe.ReplaceAllString(strings.ToLower(m.Slug), "-"), "-")
		if slug == "" {
			slug = "menu-" + m.ID
		}
		var mm *menu.Menu
		for _, s := range []string{slug, "wp-" + slug} {
			if mm, err = r.d.Menus.CreateMenu(ctx, &menu.CreateMenuInput{Name: m.Name, Slug: s}); err == nil {
				break
			}
		}
		if err != nil {
			return nil, 0, "", err
		}
		id = mm.ID
		r.ledger(ctx, LedgerEntry{Kind: LedgerMenu, Target: id.String(), Action: ActionCreated, Label: mm.Name})
		if err := r.st.Put(ctx, r.run.ID, KindMenu, m.ID, id, ""); err != nil {
			return nil, 0, "", err
		}
	}
	items, removed, err := r.menuItems(ctx, m)
	if err != nil {
		return nil, 0, "", err
	}
	name := m.Name
	fields := &menu.UpdateMenuInput{Name: &name, TakeLocation: true}
	if loc != "" {
		fields.Location = &loc
	}
	// A location is taken from its previous holder (which keeps its items,
	// unassigned), so there is nothing to retry without it.
	mm, err := r.d.Menus.ReplaceMenu(ctx, id, fields, items)
	if err != nil {
		return nil, 0, "", err
	}
	if taken != nil {
		// Recorded again so the write time passes the moment the location moved.
		r.ledger(ctx, *taken)
	}
	// The items are written after a new menu is ledgered, so the row is recorded again to move
	// its write time past them: its own items are not an edit made since.
	action := ActionCreated
	if ok {
		action = ActionChanged
	}
	r.ledger(ctx, LedgerEntry{Kind: LedgerMenu, Target: id.String(), Action: action, Label: name})
	if loc == "" && mm != nil && mm.Location != nil {
		held = *mm.Location
	}
	written, err := r.d.Menus.GetMenuWithItems(ctx, id)
	if err != nil {
		return nil, 0, "", err
	}
	if err := r.st.Put(ctx, r.run.ID, KindMenu, m.ID, id, menuPrint(written)); err != nil {
		return nil, 0, "", err
	}
	return removed, len(items), held, nil
}

// noteLocationHolder ledgers the menu that holds loc before the import takes the location from it,
// so undo can give the location back. It returns the entry (nil when no other menu holds loc).
func (r *Runner) noteLocationHolder(ctx context.Context, loc string, id uuid.UUID) (*LedgerEntry, error) {
	if loc == "" {
		return nil, nil
	}
	prev, err := r.d.Menus.GetMenuByLocation(ctx, loc)
	if errors.Is(err, menu.ErrMenuNotFound) || (err == nil && prev.ID == id) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	before, err := jsonx.Marshal(map[string]string{"location": loc})
	if err != nil {
		return nil, err
	}
	e := LedgerEntry{Kind: LedgerMenu, Target: prev.ID.String(), Action: ActionChanged, Label: prev.Name, Before: before}
	r.ledger(ctx, e)
	return &e, nil
}

// menuItems converts the WordPress items, each parent before its children.
func (r *Runner) menuItems(ctx context.Context, m Menu) ([]menu.ReplaceItem, []string, error) {
	items, removed := flattenLayout(m.Items) // before menuItem's empty-URL -> "/" rule
	byID := map[string]MenuItem{}
	for _, it := range items {
		byID[it.ID] = it
	}
	index := map[string]int{}
	var out []menu.ReplaceItem
	dropped := map[string]bool{} // items left out for an unsafe URL (already reported)
	var add func(it MenuItem, depth int) bool
	add = func(it MenuItem, depth int) bool {
		if _, done := index[it.ID]; done {
			return true
		}
		if dropped[it.ID] {
			return false
		}
		parent := -1
		if it.ParentID != "" {
			p, ok := byID[it.ParentID]
			if !ok || depth > maxMenuDepth {
				return false
			}
			if !add(p, depth+1) {
				dropped[it.ID] = dropped[it.ID] || dropped[p.ID] // under a left-out item: already reported
				return false
			}
			parent = index[p.ID]
		}
		ri, ok := r.menuItem(ctx, it)
		if !ok {
			dropped[it.ID] = true
			return false
		}
		ri.Parent = parent
		index[it.ID] = len(out)
		out = append(out, ri)
		return true
	}
	for _, it := range items {
		if !add(it, 0) && !dropped[it.ID] {
			r.res.Warnings = append(r.res.Warnings, fmt.Sprintf("menu %q: item %q has a broken parent and was left out", m.Name, it.Title))
		}
	}
	return out, removed, nil
}

func (r *Runner) menuItem(ctx context.Context, it MenuItem) (menu.ReplaceItem, bool) {
	// A menu item WordPress shows with its target's title has an empty title of
	// its own (the usual case for pages and terms): the label is that title.
	ri := menu.ReplaceItem{Label: strings.TrimSpace(it.Title), OpenInNewTab: it.NewTab}
	if page, ok := leftOutShopPage(r.dump, it.ObjectID); ok && it.Type == "post_type" {
		r.res.Warnings = append(r.res.Warnings, fmt.Sprintf("menu item %q left out: it links a WooCommerce page that is not imported", firstNonEmpty(ri.Label, page.Title)))
		return menu.ReplaceItem{}, false
	}
	if info, ok := r.infos[it.ObjectID]; ok && it.Type == "post_type" && info.item != nil && info.item.ShopRole != "" {
		// A WooCommerce page is a draft here: the shop page links the
		// products instead, a menu item for the others would be a dead link.
		path, keep := shopMenuItem(info.item.ShopRole, productArchive(r.dump))
		if !keep {
			r.res.Warnings = append(r.res.Warnings, fmt.Sprintf("menu item %q left out: it links the WooCommerce %s, which is a draft here", firstNonEmpty(ri.Label, info.item.Title), shopRoleLabel[info.item.ShopRole]))
			return menu.ReplaceItem{}, false
		}
		if ri.Label == "" {
			ri.Label = info.item.Title
		}
		ri.URL, ri.LinkType = &path, menu.LinkTypeCustom
		return ri, true
	}
	if pp := r.postsPage(); pp != nil && it.Type == "post_type" && it.ObjectID == pp.ID {
		// The page that lists the posts is the post archive here, not a page.
		path := r.postArchivePath(ctx)
		ri.Label = firstNonEmpty(ri.Label, strings.TrimSpace(pp.Title), "Blog")
		ri.URL, ri.LinkType = &path, menu.LinkTypeCustom
		return ri, true
	}
	if it.Type == "post_type" {
		if r.deleted[it.ObjectID] {
			r.menuDeleted++
			return menu.ReplaceItem{}, false
		}
		if info, ok := r.infos[it.ObjectID]; ok && info.ent != nil {
			id := info.ent.ID
			ri.LinkType, ri.EntityID = menu.LinkTypeEntity, &id
			if ri.Label == "" {
				ri.Label = info.ent.Name
			}
			return ri, true
		}
	}
	target := it.URL
	if it.Type == "taxonomy" {
		if parts := strings.SplitN(it.ObjectID, ":", 2); len(parts) == 2 {
			if id, ok := r.termIDs[it.ObjectID]; ok {
				if t, err := r.d.Taxonomy.GetTerm(ctx, id); err == nil {
					if ri.Label == "" {
						ri.Label = t.Name
					}
					if taxonomy.FillPaths(ctx, r.d.TermRepo, t) == nil {
						target = taxonomy.ArchivePrefix(t.Kind) + t.Path
					}
				}
			}
		}
	}
	if u, err := url.Parse(target); err == nil && u.Host != "" && r.hosts[strings.ToLower(u.Hostname())] {
		p := u.Path
		if np, ok := r.termPaths[normPath(p)]; ok {
			p = np
		}
		if u.RawQuery != "" {
			p += "?" + u.RawQuery
		}
		target = p
	}
	if t := strings.TrimSpace(target); t == "" || t == "#" {
		// A heading that only opens a submenu ("About" over its pages): WordPress
		// gives it no link or "#". It stays plain text, never a link home.
		ri.LinkType = menu.LinkTypeNone
		return ri, true
	}
	if !safeMenuURL(target) {
		r.res.Warnings = append(r.res.Warnings, fmt.Sprintf("menu item %q: URL %.60q is not http, https, mailto, tel or relative: left out", it.Title, target))
		return menu.ReplaceItem{}, false
	}
	ri.URL = &target
	if strings.HasPrefix(target, "/") {
		ri.LinkType = menu.LinkTypeCustom
	} else {
		ri.LinkType = menu.LinkTypeExternal
	}
	return ri, true
}

// safeMenuURL is the allowlist of the theme's safeURL: http, https, mailto,
// tel, sms and relative references.
func safeMenuURL(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.HasPrefix(raw, "//") || strings.HasPrefix(raw, `/\`) {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "mailto", "tel", "sms":
		return true
	case "":
		return u.Host == ""
	}
	return false
}

// errOwnerRedirect marks a source path that a redirect of the owner (not of an
// import) already handles.
var errOwnerRedirect = errors.New("a redirect that is not from an import already handles this path")

// errKeptDeleted marks an imported redirect the owner deleted since: it stays
// deleted unless the run restores deleted items.
var errKeptDeleted = errors.New("you deleted this redirect after an earlier import")

// upsertRedirect makes old answer 301 to target, once. A redirect is only ever
// overwritten when this source's id map owns it.
func (r *Runner) upsertRedirect(ctx context.Context, from, to string) error {
	to = r.publicPath(to)
	if id, ok, err := r.st.Lookup(ctx, KindRedirect, from); err != nil {
		return err
	} else if ok {
		if kept, err := r.keepRedirect(ctx, id, from, to); kept || err != nil {
			return err
		}
		status := 301
		rd, err := r.d.Redirects.UpdateRedirect(ctx, id, &redirect.UpdateRedirectInput{TargetURL: &to, StatusCode: &status})
		switch {
		case err == nil:
			r.ledger(ctx, LedgerEntry{Kind: LedgerRedirect, Target: id.String(), Action: ActionChanged, Label: rd.SourcePath})
			return r.st.Put(ctx, r.run.ID, KindRedirect, from, id, ruleHash(rd.TargetURL, rd.StatusCode, rd.IsActive))
		case !errors.Is(err, redirect.ErrRedirectNotFound):
			return err
		case !r.opts.RestoreDeleted:
			return errKeptDeleted // the row stays, so later runs still know
		}
		// RestoreDeleted: create it again below; Put repoints the row.
	}
	rd, err := r.d.Redirects.CreateRedirect(ctx, &redirect.CreateRedirectInput{SourcePath: from, TargetURL: to, StatusCode: 301})
	if errors.Is(err, redirect.ErrDuplicateSourcePath) {
		return errOwnerRedirect
	}
	if err != nil {
		return err
	}
	r.res.Redirects++
	r.ledger(ctx, LedgerEntry{Kind: LedgerRedirect, Target: rd.ID.String(), Action: ActionCreated, Label: rd.SourcePath})
	return r.st.Put(ctx, r.run.ID, KindRedirect, from, rd.ID, ruleHash(rd.TargetURL, rd.StatusCode, rd.IsActive))
}

// livePaths maps the public path of every published entity to its id.
func (r *Runner) livePaths(ctx context.Context) (map[string]uuid.UUID, error) {
	snap, err := r.d.Entities.URLRegistry().Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	entries, err := entity.NewPostgresPublicRepository(r.d.DB).ListAllPublishedWithAttrs(ctx, snap.OverrideAttributes())
	if err != nil {
		return nil, err
	}
	live := make(map[string]uuid.UUID, len(entries))
	for _, e := range entries {
		if loc, found, err := snap.Locate(e.SchemaSlug, e.Attrs, snap.VarsForSitemap(e)); found && err == nil {
			live[normPath(loc.Path)] = e.ID
		}
	}
	return live, nil
}

// importRedirects writes a 301 for every old URL whose new URL differs, unless
// a live page answers at the old URL (live pages always win: the clash is
// reported instead). A redirect of an earlier run is removed when a live page
// now answers at its path.
func (r *Runner) importRedirects(ctx context.Context) error {
	r.loadSlash(ctx)
	live, err := r.livePaths(ctx)
	if err != nil {
		return err
	}
	answers, err := r.answeringPaths(ctx, live)
	if err != nil {
		return err
	}
	// The owner may have renamed an item that this run named back: the redirect
	// of that rename would send visitors away from the item.
	if err := r.d.Redirects.RetireEntityMoves(ctx, r.importedPaths(answers)); err != nil {
		return err
	}
	want := map[string]bool{}
	for old := range r.deletedPaths {
		want[old] = true // the owner's redirect for a deleted page stays as it is
	}
	r.wantChangedRedirects(want, live)
	redirectTo := func(old, to, title string, self uuid.UUID) {
		if r.heldPaths[old] != "" {
			return // a redirect rule answers here and wins; its stale row is pruned below
		}
		if c, ok := r.serverPathConflict(old, to); ok {
			r.res.URLConflicts = append(r.res.URLConflicts, c)
			return
		}
		if owner, ok := live[old]; ok && owner != self {
			r.res.URLConflicts = append(r.res.URLConflicts, URLConflict{URL: old, Target: to, Reason: "an existing page answers at this URL, so no redirect was made; the imported content lives at " + to})
			return
		}
		want[old] = true
		switch err := r.upsertRedirect(ctx, old, to); {
		case errors.Is(err, errOwnerRedirect):
			r.res.URLConflicts = append(r.res.URLConflicts, URLConflict{URL: old, Target: to, Reason: "a redirect of your own already handles this URL; the imported content lives at " + to})
		case errors.Is(err, errKeptDeleted):
			r.res.KeptDeleted = append(r.res.KeptDeleted, "redirect "+old)
		case err != nil:
			r.res.Errors = append(r.res.Errors, ItemError{Kind: "redirect", ID: old, Title: title, Err: err.Error()})
		}
	}
	site, err := r.siteLanguage(ctx)
	if err != nil {
		return err
	}
	frontID := fmt.Sprint(r.dump.Site.FrontPageID)
	otherLang := 0
	for id, info := range r.infos {
		it := info.item
		if info.ent != nil && info.ent.Locale != site {
			// Not public: its URL is the site language page's, so no redirect.
			if it.Status == wpPublish {
				otherLang++
			}
			continue
		}
		if info.ent == nil || it.Status != wpPublish || it.Link == "" || (r.dump.Site.ShowOnFront == "page" && id == frontID) {
			continue
		}
		old := normPath(pathOf(it.Link))
		if old == "/" || info.newPath == "" {
			continue
		}
		if old == normPath(info.newPath) {
			if c, ok := r.serverPathConflict(old, info.newPath); ok {
				r.res.URLConflicts = append(r.res.URLConflicts, c)
			}
			continue
		}
		redirectTo(old, info.newPath, it.Title, info.ent.ID)
	}
	if otherLang > 0 {
		r.res.Warnings = append(r.res.Warnings, fmt.Sprintf("%d items in other languages are stored but not public, so they got no redirects", otherLang))
	}
	for old, to := range r.termPaths {
		if old != normPath(to) && old != "/" {
			redirectTo(old, to, "", uuid.Nil)
		}
	}
	// The attachment pages the content linked to answer with their file, as
	// they do on WordPress 6.4 and later.
	for _, old := range sortedKeys(r.attachLinked) {
		redirectTo(old, r.attachLinked[old].file, r.attachLinked[old].title, uuid.Nil)
	}
	for _, o := range r.oldSlugPaths(site, live) {
		if !want[o.old] {
			redirectTo(o.old, o.info.newPath, o.info.item.Title, o.info.ent.ID)
		}
	}
	if home := r.dump.Site.HomePath; home != "" {
		// The old home page of a WordPress that lived in a directory (/wp/):
		// the site's home page is at / here.
		redirectTo(home, "/", r.dump.Site.Title, uuid.Nil)
		// Its posts page is not imported as a page: on an empty site its path,
		// without the directory, became the post archive (prepareSchemas).
		if pp := r.postsPage(); pp != nil && !r.opts.NoPermalinks && r.state != nil && r.state.Mode != ModeExisting {
			if old := normPath(pathOf(pp.Link)); old != "/" && underHome(old, home) != old {
				redirectTo(old, underHome(old, home), pp.Title, uuid.Nil)
			}
		}
	}
	if err := r.removeStaleRedirects(ctx, want, answers); err != nil {
		return err
	}
	if n := len(r.res.KeptDeleted); n > 0 {
		r.res.Warnings = append(r.res.Warnings, fmt.Sprintf("%d items you deleted in Hatamoto after an earlier import were not brought back", n))
	}
	return r.listReplacedRedirects(ctx)
}

// answeringPaths is every path the site answers itself: the published entities,
// the terms of this run and the archives.
func (r *Runner) answeringPaths(ctx context.Context, live map[string]uuid.UUID) (map[string]bool, error) {
	snap, err := r.d.Entities.URLRegistry().Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{"/": true, normPath(snap.PostArchivePath()): true}
	for p := range live {
		out[p] = true
	}
	for _, p := range r.termPaths {
		out[normPath(p)] = true
	}
	for _, c := range snap.Configs() {
		if c.ArchivePath != "" {
			out[normPath(c.ArchivePath)] = true
		}
	}
	return out, nil
}

// importedPaths is the public path of each item and term of this run that
// answers, without those a redirect rule takes.
func (r *Runner) importedPaths(answers map[string]bool) []string {
	var out []string
	add := func(p string) {
		if p = normPath(p); p != "/" && answers[p] && r.heldPaths[p] == "" {
			out = append(out, p)
		}
	}
	for _, info := range r.infos {
		if info.ent != nil && info.newPath != "" {
			add(info.newPath)
		}
	}
	for _, p := range r.termPaths {
		add(p)
	}
	return out
}

// removeStaleRedirects removes the redirects of earlier runs that this run does
// not want: those in front of a path the site answers, those a redirect rule
// replaced, and those to an item or term of this run, whose address on the old
// site changed. A redirect to anything else stays: this may be an import of the
// pages only, which says nothing about the posts.
func (r *Runner) removeStaleRedirects(ctx context.Context, want, answers map[string]bool) error {
	owned, err := r.st.All(ctx, KindRedirect)
	if err != nil {
		return err
	}
	mine := map[string]bool{}
	for _, p := range r.importedPaths(answers) {
		mine[p] = true
	}
	for from, id := range owned {
		if want[from] {
			continue
		}
		if !answers[from] && r.heldPaths[from] == "" {
			if rd, err := r.d.Redirects.GetRedirect(ctx, id); err == nil && !mine[normPath(pathOf(rd.TargetURL))] {
				continue
			}
		}
		if err := r.d.Redirects.DeleteRedirect(ctx, id); err != nil && !errors.Is(err, redirect.ErrRedirectNotFound) {
			r.res.Errors = append(r.res.Errors, ItemError{Kind: "redirect", ID: from, Err: "stale redirect not removed: " + err.Error()})
			continue
		}
		if err := r.st.Delete(ctx, KindRedirect, from); err != nil {
			return err
		}
		r.res.RedirectsRemoved++
	}
	return nil
}

// finish sets the home page, drops caches and checks the promise: no
// wp-content URL left in imported content.
func (r *Runner) finish(ctx context.Context) error {
	if r.state.Mode == ModeExisting {
		if r.dump.Site.ShowOnFront == "page" && r.dump.Site.FrontPageID != 0 {
			r.res.Warnings = append(r.res.Warnings, "home page kept: WordPress shows a static page on the front, the site keeps its own home page")
		}
	} else if r.dump.Site.ShowOnFront == "page" && r.dump.Site.FrontPageID != 0 {
		if info, ok := r.infos[fmt.Sprint(r.dump.Site.FrontPageID)]; ok && info.ent != nil && info.item != nil && info.item.ShopRole != "" {
			// A draft cannot be the home page: the site keeps its own.
			r.res.Warnings = append(r.res.Warnings, frontShopLine(info.item.ShopRole, productArchive(r.dump)))
		} else if ok && info.ent != nil {
			id := info.ent.ID
			have := uuid.Nil
			if cfg, err := r.d.Site.Get(ctx); err == nil {
				have = cfg.HomepageEntityID
			}
			if have == id || r.homepageOpen(ctx, have, id, info.ent.Name) {
				if _, err := r.d.Site.Update(ctx, siteconfig.UpdateInput{HomepageEntityID: &id}); err != nil {
					r.res.Warnings = append(r.res.Warnings, "home page not set: "+err.Error())
				} else {
					r.settingSet(ctx, settingHomepage, id.String())
				}
			}
		}
	}
	r.recordUntouchedSettings(ctx)
	if w := keptSettingsWarning(r.res.KeptSettings); w != "" {
		r.res.Warnings = append(r.res.Warnings, w)
	}
	r.d.Entities.URLRegistry().Invalidate()
	if r.opts.Purge != nil {
		r.opts.Purge(ctx)
	}
	left, at, err := r.wpContentLeft(ctx)
	if err != nil {
		return err
	}
	r.res.WPContentLeft, r.res.WPContentLeftIn = left, at
	return nil
}

// LeftURL is a wp-content address left in the text of one imported item.
type LeftURL struct {
	EntityID uuid.UUID `json:"entity_id"`
	Title    string    `json:"title"`
	URL      string    `json:"url"`
}

// wpContentLeft lists the wp-content addresses left in imported items, as
// "<entity id>: <address>" lines and with the item's title, each address once
// per item.
func (r *Runner) wpContentLeft(ctx context.Context) ([]string, []LeftURL, error) {
	rows, err := r.d.DB.Pool().Query(ctx, `SELECT id, name, attributes::text FROM hatamoto_entities WHERE metadata->>'import_key' LIKE $1 ORDER BY name, id`, r.keyPrefix()+"%")
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var out []string
	var at []LeftURL
	for rows.Next() {
		var id uuid.UUID
		var name, attrs string
		if err := rows.Scan(&id, &name, &attrs); err != nil {
			return nil, nil, err
		}
		seen := map[string]bool{} // the body and the excerpt may hold the same address
		for _, u := range WPContentURLs(attrs) {
			if seen[u] {
				continue
			}
			seen[u] = true
			out = append(out, id.String()+": "+u)
			at = append(at, LeftURL{EntityID: id, Title: name, URL: u})
		}
	}
	return out, at, rows.Err()
}
