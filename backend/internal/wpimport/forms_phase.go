package wpimport

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/taxonomy"
)

// maxFormSlugTries is how many numbered slugs (slug-2, slug-3, ...) an
// imported form tries before it fails.
const maxFormSlugTries = 20

// contentStep imports the forms, so the bodies can link to
// them, and then the items and their comments.
func (r *Runner) contentStep(ctx context.Context) error {
	if err := r.importForms(ctx); err != nil {
		return err
	}
	return r.importContentAndComments(ctx)
}

// placedByBodies is how forms reach a page through a body: shortcodes, blocks
// and rendered wrappers that the conversion replaces. Elementor and Divi forms
// are placed by the builder layouts, so they are never called unplaced.
var placedByBodies = map[string]bool{PluginCF7: true, PluginGF: true, PluginWPForms: true, PluginNinja: true}

// reviewForms redoes the scan's notes on the pages to review with the forms
// this run imported. The scan runs before the export files of the Options step
// are read and before forms are rebuilt from pages, so it calls every such form
// removed and tells the owner to recreate it. Once the run has imported and
// placed them, the pages must say so; an imported form that no page holds gets
// a note on its own line and on the pages that lost a form of its plugin.
func (r *Runner) reviewForms() {
	rep, res := r.res.Report, r.res.Forms
	if rep == nil || res == nil || r.dump == nil {
		return
	}
	slugs := r.formSlugs
	if slugs == nil {
		slugs = map[string]string{}
	}
	placed := map[string]bool{}
	for _, it := range r.dump.Items {
		if it.Status == wpTrash || it.Status == "auto-draft" {
			continue
		}
		for _, ref := range scanFormRefs(it.Content) {
			slug, ok := slugs[ref.Key()]
			if !ok && ref.Plugin == PluginCF7 {
				slug, ok = slugs[ref.ID]
			}
			if ok {
				placed[slug] = true
			}
		}
	}
	unplaced := map[string][]FormResult{}
	for i := range res.Forms {
		f := &res.Forms[i]
		if f.Slug == "" || placed[f.Slug] || !placedByBodies[f.Plugin] {
			continue
		}
		f.Note = joinNote(f.Note, `not on any page: put [form slug="`+f.Slug+`"] on the page it belongs to`)
		unplaced[pluginName(f.Plugin)] = append(unplaced[pluginName(f.Plugin)], *f)
	}
	fresh := scan(r.dump, rep.Source, &runForms{slugs: slugs, unplaced: unplaced})
	rep.LowFidelity, rep.Fidelity = fresh.LowFidelity, fresh.Fidelity
	rep.Forms, rep.FormsImported, rep.Shortcodes = fresh.Forms, fresh.FormsImported, fresh.Shortcodes
}

// collectForms merges the form sources in order of preference: REST, export
// files, WordPress export (Contact Form 7 first, then the other plugins). The
// first source of a form key wins. Notes report export files that could not be
// read; the run goes on without them. Forms rebuilt from public pages come
// last, and only for references no other source supplies.
func (r *Runner) collectForms(ctx context.Context) (forms []SourceForm, notes []string) {
	seen := map[string]bool{}
	add := func(list ...SourceForm) {
		for _, sf := range list {
			if k := formKey(sf.Plugin, sf.ID); !seen[k] {
				seen[k] = true
				forms = append(forms, sf)
			}
		}
	}
	via := func(v string) []SourceForm {
		var out []SourceForm
		for _, sf := range r.dump.Forms {
			if sf.Via == v {
				out = append(out, sf)
			}
		}
		return out
	}
	add(via(ViaREST)...)
	for _, path := range r.opts.FormFiles {
		list, err := parseFormFile(path)
		if err != nil {
			notes = append(notes, fmt.Sprintf("Form export file %s was not imported: %v", filepath.Base(path), err))
			continue
		}
		add(list...)
	}
	for _, f := range r.dump.CF7 {
		add(cf7SourceForm(f, ViaWXR))
	}
	add(via(ViaWXR)...)
	add(r.diviForms()...)
	add(elementorForms(r.dump.Items)...)
	if n := r.bindNinjaIDs(forms); n != "" {
		notes = append(notes, n)
	}
	r.attachNinjaEntries(forms)
	have := map[string]bool{}
	for _, sf := range forms {
		have[formKey(sf.Plugin, sf.ID)] = true
		if sf.Hash != "" {
			have[formKey(sf.Plugin, sf.Hash)] = true
		}
	}
	pages, pageNotes := r.pageForms(ctx, have)
	add(pages...)
	return forms, append(notes, pageNotes...)
}

// bindNinjaIDs gives a Ninja Forms export that has no form id the id of the
// one [ninja_form id=N] reference no other form answers, so the shortcode is
// replaced. With several candidates on either side there is no way to tell
// which belongs to which (a Ninja export has no id and the page renders on
// the client), so nothing is guessed: r.ninjaUnbound counts the exports left
// and the report says so.
func (r *Runner) bindNinjaIDs(forms []SourceForm) (note string) {
	r.ninjaUnbound = 0
	var idless []int
	known := map[string]bool{}
	for i, sf := range forms {
		known[formKey(sf.Plugin, sf.ID)] = true
		if sf.Plugin == PluginNinja && sf.NoID {
			idless = append(idless, i)
		}
	}
	if len(idless) == 0 {
		return ""
	}
	var refs []string
	seen := map[string]bool{}
	if r.dump != nil {
		for _, it := range r.dump.Items {
			for _, ref := range scanFormRefs(it.Content) {
				if ref.Plugin == PluginNinja && !known[ref.Key()] && !seen[ref.ID] {
					seen[ref.ID] = true
					refs = append(refs, ref.ID)
				}
			}
		}
	}
	if len(idless) == 1 && len(refs) == 1 {
		forms[idless[0]].ID = refs[0]
		forms[idless[0]].NoID = false
		return "The uploaded Ninja Forms export has no form id; it was matched to [ninja_form id=" + refs[0] + "], the only Ninja Forms shortcode on the site. Check it is the right form"
	}
	r.ninjaUnbound = len(idless)
	if len(refs) == 0 {
		return ""
	}
	sort.Strings(refs)
	return "Ninja Forms shortcodes stay unresolved (id " + strings.Join(refs, ", ") + "): the uploaded export has no form id, so it cannot be matched to a form"
}

// parseFormFile reads one spooled export file.
func parseFormFile(path string) ([]SourceForm, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ParseFormExport(f)
}

// idMap reads the id map of a kind. Without a store (tests) it is the
// in-memory map of the runner.
func (r *Runner) idMap(ctx context.Context, kind string) (map[string]uuid.UUID, error) {
	if r.st == nil {
		return r.memMap(kind), nil
	}
	return r.st.All(ctx, kind)
}

// putID records an id-map entry, in memory without a store.
func (r *Runner) putID(ctx context.Context, kind, key string, id uuid.UUID, hash string) error {
	if r.st == nil {
		r.memMap(kind)[key] = id
		return nil
	}
	return r.st.Put(ctx, r.run.ID, kind, key, id, hash)
}

// memMap is the in-memory id map of a kind, used when there is no store.
func (r *Runner) memMap(kind string) map[string]uuid.UUID {
	if r.mem == nil {
		r.mem = map[string]map[string]uuid.UUID{}
	}
	if r.mem[kind] == nil {
		r.mem[kind] = map[string]uuid.UUID{}
	}
	return r.mem[kind]
}

// importForms creates a Hatamoto form for each form of the source. A form
// imported by an earlier run is kept as it is, never updated; one that was
// deleted since is created again. A form that cannot be created is reported
// and the step goes on; an unreadable id map stops it.
func (r *Runner) importForms(ctx context.Context) error {
	if r.opts.NoForms {
		return nil
	}
	forms, notes := r.collectForms(ctx)
	other := r.otherEntriesNote()
	if len(forms) == 0 && len(notes) == 0 && other == "" {
		return nil
	}
	res := &FormsResult{Found: len(forms), Notes: notes}
	r.res.Forms = res
	defer r.reviewForms()
	for _, n := range notes {
		r.res.Errors = append(r.res.Errors, ItemError{Kind: "form", Err: n})
	}
	if other != "" {
		res.Notes = append(res.Notes, other)
	}
	if len(forms) == 0 {
		return nil
	}
	if r.d.Forms == nil {
		r.res.Warnings = append(r.res.Warnings, "Forms not imported: no form service")
		return nil
	}
	done, err := r.idMap(ctx, KindForm)
	if err != nil {
		return fmt.Errorf("read the imported forms: %w", err)
	}
	var entryDone map[string]uuid.UUID
	if r.opts.FormEntries {
		if entryDone, err = r.idMap(ctx, KindFormEntry); err != nil {
			return fmt.Errorf("read the imported entries: %w", err)
		}
		r.entryNotes(forms)
	}
	slugs := map[string]string{}
	for _, sf := range forms {
		if sf.Via == ViaPage && len(sf.Mapped.Fields) == 0 {
			note := pageFormNote
			if sf.Plugin == PluginNinja && r.ninjaUnbound > 0 {
				note = ninjaUnboundNote
			}
			r.formFailed(sf, errors.New(note))
			continue
		}
		if id, ok := lookupDone(done, sf); ok {
			fm, err := r.d.Forms.GetForm(ctx, id)
			if err == nil {
				addSourceFormSlug(slugs, sf, fm.Slug)
				res.AlreadyImported++
				res.Forms = append(res.Forms, FormResult{
					Title: sf.Title, Slug: fm.Slug, Status: "already", Fields: len(fm.Fields), Plugin: sf.Plugin, Via: sf.Via,
				})
				if r.opts.FormEntries {
					if err := r.importEntries(ctx, fm, sf, entryDone, &res.Forms[len(res.Forms)-1]); err != nil {
						return err
					}
				}
				continue
			}
			if !errors.Is(err, form.ErrFormNotFound) {
				r.formFailed(sf, err)
				continue
			}
			// The owner deleted it: create it again.
		}
		r.localRedirect(&sf)
		fm, err := r.createForm(ctx, sf)
		if err != nil {
			r.formFailed(sf, err)
			continue
		}
		if err := r.putID(ctx, KindForm, formKey(sf.Plugin, sf.ID), fm.ID, sf.Hash); err != nil {
			r.res.Warnings = append(r.res.Warnings, "id map: "+err.Error())
		}
		addSourceFormSlug(slugs, sf, fm.Slug)
		res.Created++
		res.Forms = append(res.Forms, createdFormResult(sf, fm))
		if r.opts.FormEntries {
			if err := r.importEntries(ctx, fm, sf, entryDone, &res.Forms[len(res.Forms)-1]); err != nil {
				return err
			}
		}
	}
	if len(slugs) > 0 {
		r.formSlugs = slugs
	}
	return nil
}

// localRedirect keeps a form's redirect on this site. A redirect to an address
// of the old site keeps only its path, which the import serves or redirects,
// so visitors are not sent back to the WordPress site. A confirmation that
// showed a page gets the path of that page; a page that is not in the source
// is reported as not carried.
func (r *Runner) localRedirect(sf *SourceForm) {
	m := &sf.Mapped
	if p, ok := r.oldSitePath(m.Settings.SuccessRedirectURL); ok {
		m.Settings.SuccessRedirectURL = p
	}
	if m.RedirectPage == "" || m.Settings.SuccessRedirectURL != "" {
		return
	}
	if r.dump != nil {
		for _, it := range r.dump.Items {
			if it.ID != m.RedirectPage {
				continue
			}
			if p, ok := r.oldSitePath(it.Link); ok {
				m.Settings.SuccessRedirectURL = p
				return
			}
		}
	}
	m.Notes = append(m.Notes, "page confirmation not carried: the page is not in the source")
}

// oldSitePath is the path, query and fragment of an address on the old site,
// when it makes a valid redirect target here.
func (r *Runner) oldSitePath(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || !r.hosts[strings.ToLower(u.Hostname())] {
		return "", false
	}
	p := u.EscapedPath()
	if p == "" {
		p = "/"
	}
	if u.RawQuery != "" {
		p += "?" + u.RawQuery
	}
	if u.Fragment != "" {
		p += "#" + u.EscapedFragment()
	}
	return p, form.ValidRedirectTarget(p)
}

// createdFormResult is the report line of a form that was just created.
func createdFormResult(sf SourceForm, fm *form.Form) FormResult {
	m := sf.Mapped
	line := FormResult{
		Title: sf.Title, Slug: fm.Slug, Status: "imported", Fields: len(fm.Fields),
		Plugin: sf.Plugin, Via: sf.Via, Notify: "site admin", Rules: m.Rules,
	}
	// The address is the site owner's, but a report is stored and shared, so it only says one was set.
	if m.Settings.NotifyEmail != nil {
		line.Notify = NotifyRecipient
	}
	for _, d := range m.Dropped {
		line.Dropped = append(line.Dropped, d+" dropped")
	}
	if m.Conditional {
		line.Dropped = append(line.Dropped, "conditional rules not carried")
	}
	line.Note = strings.Join(m.Notes, "; ")
	if len(line.Dropped) > 0 || len(m.Notes) > 0 {
		line.Status = "partly"
	}
	return line
}

// lookupDone finds the id of a form an earlier run imported. Contact Form 7
// forms are also found under the bare id, the key older imports used.
func lookupDone(done map[string]uuid.UUID, sf SourceForm) (uuid.UUID, bool) {
	if id, ok := done[formKey(sf.Plugin, sf.ID)]; ok {
		return id, true
	}
	if sf.Plugin == PluginCF7 {
		id, ok := done[sf.ID]
		return id, ok
	}
	return uuid.Nil, false
}

// addSourceFormSlug records the slug of an imported form under its form key
// and hash key; Contact Form 7 forms also under the bare id and hash, which
// bodies converted before this version used.
func addSourceFormSlug(slugs map[string]string, sf SourceForm, slug string) {
	for _, k := range []string{sf.ID, sf.Hash} {
		if k == "" {
			continue
		}
		slugs[formKey(sf.Plugin, k)] = slug
		if sf.Plugin == PluginCF7 {
			slugs[k] = slug
		}
	}
}

// formFailed reports a form that could not be imported.
func (r *Runner) formFailed(sf SourceForm, err error) {
	r.res.Errors = append(r.res.Errors, ItemError{Kind: "form", ID: sf.ID, Title: sf.Title, Err: err.Error()})
	r.res.Forms.Forms = append(r.res.Forms.Forms, FormResult{
		Title: sf.Title, Status: "skipped", Note: "not imported: " + err.Error(), Plugin: sf.Plugin, Via: sf.Via,
	})
}

// createForm creates the form; a slug that is taken becomes slug-2, slug-3, ...
// The form is active so [form slug=...] renders.
func (r *Runner) createForm(ctx context.Context, sf SourceForm) (*form.Form, error) {
	base := sf.Slug
	if base == "" {
		base = taxonomy.Slugify(sf.Title)
	}
	if base == "" {
		base = "form-" + sf.ID
	}
	settings := sf.Mapped.Settings
	settings.SubmitButtonText = sf.Mapped.Submit
	var err error
	for try := 1; try <= maxFormSlugTries; try++ {
		slug := base
		if try > 1 {
			slug = fmt.Sprintf("%s-%d", base, try)
		}
		var fm *form.Form
		fm, err = r.d.Forms.CreateForm(ctx, &form.CreateFormInput{
			Name: firstNonEmpty(sf.Title, base), Slug: slug, Fields: sf.Mapped.Fields,
			Settings: settings, Status: form.StatusActive,
		})
		if !errors.Is(err, form.ErrSlugAlreadyExists) {
			return fm, err
		}
	}
	return nil, err
}

// countFormRefs adds the form shortcodes replaced in one body to the report
// and counts the body as a page with shortcodes.
func (r *Runner) countFormRefs(conv Converted) {
	if r.res == nil || r.res.Forms == nil || len(conv.FormRefs) == 0 {
		return
	}
	r.res.Forms.ShortcodesReplaced += len(conv.FormRefs)
	r.res.Forms.PagesWithShortcodes++
}
