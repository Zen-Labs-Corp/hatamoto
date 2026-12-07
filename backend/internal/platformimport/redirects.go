package platformimport

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/person"
	"hatamoto.dev/core/internal/redirect"
	"hatamoto.dev/core/internal/taxonomy"
	"hatamoto.dev/core/internal/wpimport"
)

// redirectPatternChars make a source path a pattern, not a literal address.
// Only literal old addresses are ever stored as redirects.
const redirectPatternChars = `^$*+?()[]{}|\`

// errOwnerRedirect marks a source path that a redirect of the owner (not of an
// import) already handles.
var errOwnerRedirect = errors.New("a redirect that is not from an import already handles this path")

// upsertRedirect makes old answer 301 to target, once. A redirect is only ever
// overwritten when this source's id map owns it.
func (r *Runner) upsertRedirect(ctx context.Context, from, to string) error {
	if id, ok, err := r.st.Lookup(ctx, wpimport.KindRedirect, from); err != nil {
		return err
	} else if ok {
		status := 301
		if _, err := r.d.Redirects.UpdateRedirect(ctx, id, &redirect.UpdateRedirectInput{TargetURL: &to, StatusCode: &status}); err == nil {
			return nil
		}
		// The owner deleted it meanwhile: create it again below.
	}
	rd, err := r.d.Redirects.CreateRedirect(ctx, &redirect.CreateRedirectInput{SourcePath: from, TargetURL: to, StatusCode: 301})
	if errors.Is(err, redirect.ErrDuplicateSourcePath) {
		return errOwnerRedirect
	}
	if err != nil {
		return err
	}
	r.res.Redirects++
	return r.st.Put(ctx, r.run.ID, wpimport.KindRedirect, from, rd.ID, "")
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

// importRedirects writes a 301 for every old address whose new address
// differs, unless a live page answers at the old address (live pages always
// win: the clash is reported instead). Redirects of an earlier run that are no
// longer wanted are removed.
func (r *Runner) importRedirects(ctx context.Context) error {
	live, err := r.livePaths(ctx)
	if err != nil {
		return err
	}
	snap, err := r.d.Entities.URLRegistry().Snapshot(ctx)
	if err != nil {
		return err
	}
	want := map[string]bool{}
	redirectTo := func(old, to, title string, self uuid.UUID) {
		if strings.ContainsAny(old, redirectPatternChars) {
			// A wildcard source would redirect a whole prefix: list it, store
			// nothing, and leave it out of the audit.
			r.auditPaths = slices.DeleteFunc(r.auditPaths, func(p string) bool { return p == old })
			what := fmt.Sprintf("the old address %q holds pattern characters, so no redirect was made for it", old)
			if title != "" {
				what = title + ": " + what
			}
			r.res.Warnings = append(r.res.Warnings, what)
			return
		}
		if owner, ok := live[old]; ok && owner != self {
			r.res.URLConflicts = append(r.res.URLConflicts, wpimport.URLConflict{URL: old, Target: to, Reason: "an existing page answers at this address, so no redirect was made; the imported content lives at " + to})
			return
		}
		want[old] = true
		switch err := r.upsertRedirect(ctx, old, to); {
		case errors.Is(err, errOwnerRedirect):
			r.res.URLConflicts = append(r.res.URLConflicts, wpimport.URLConflict{URL: old, Target: to, Reason: "a redirect of your own already handles this address; the imported content lives at " + to})
		case err != nil:
			r.res.Errors = append(r.res.Errors, wpimport.ItemError{Kind: "redirect", ID: old, Title: title, Err: err.Error()})
		}
	}

	r.auditPaths = nil
	newOf := map[string]string{} // old path of a published post -> its new path
	for i := range r.exp.Posts {
		p := &r.exp.Posts[i]
		ent := r.ents[postKey(p)]
		if ent == nil || ent.Status != entity.StatusPublished {
			continue
		}
		to := snap.EntityPath(ent, nil)
		for _, old := range p.OldPaths {
			old = normPath(old)
			r.auditPaths = append(r.auditPaths, old)
			if old == "/" || old == normPath(to) {
				continue
			}
			newOf[old] = to
			redirectTo(old, to, p.Title, ent.ID)
		}
	}
	for _, t := range r.exp.Tags {
		old := normPath(t.OldPath)
		id, ok := r.termIDs[t.ID]
		if old == "" || !ok {
			continue
		}
		r.auditPaths = append(r.auditPaths, old)
		term, err := r.d.Taxonomy.GetTerm(ctx, id)
		if err == nil {
			err = taxonomy.FillPaths(ctx, r.d.TermRepo, term)
		}
		if err != nil {
			r.res.Errors = append(r.res.Errors, wpimport.ItemError{Kind: "redirect", ID: old, Title: t.Name, Err: err.Error()})
			continue
		}
		if to := taxonomy.ArchivePrefix(term.Kind) + term.Path; old != normPath(to) {
			redirectTo(old, to, t.Name, uuid.Nil)
		}
	}
	// People answer 404 until the owner makes them public: their old author
	// addresses are redirected but not audited.
	for _, a := range r.exp.Authors {
		old := normPath(a.OldPath)
		id, ok := r.authorIDs[a.ID]
		if old == "" || !ok {
			continue
		}
		ent, err := r.d.Entities.GetEntity(ctx, id)
		if err != nil {
			continue
		}
		if sc, err := r.schema(ctx, person.SchemaSlug); err == nil {
			ent.Schema = sc
		}
		if to := snap.EntityPath(ent, nil); old != normPath(to) {
			redirectTo(old, to, a.Name, uuid.Nil)
		}
	}
	// Entries of the source's own redirects file. A target that is an old
	// address of an imported post goes straight to that post's new address.
	for _, rd := range r.exp.Redirects {
		from, to := normPath(rd.From), normPath(rd.To)
		r.auditPaths = append(r.auditPaths, from)
		if n, ok := newOf[to]; ok {
			to = n
		}
		if from == "/" || from == to {
			continue
		}
		redirectTo(from, to, "", uuid.Nil)
	}
	return r.removeStaleRedirects(ctx, want)
}

func (r *Runner) removeStaleRedirects(ctx context.Context, want map[string]bool) error {
	owned, err := r.st.All(ctx, wpimport.KindRedirect)
	if err != nil {
		return err
	}
	for from, id := range owned {
		if want[from] {
			continue
		}
		if err := r.d.Redirects.DeleteRedirect(ctx, id); err != nil && !errors.Is(err, redirect.ErrRedirectNotFound) {
			r.res.Errors = append(r.res.Errors, wpimport.ItemError{Kind: "redirect", ID: from, Err: "stale redirect not removed: " + err.Error()})
			continue
		}
		if err := r.st.Delete(ctx, wpimport.KindRedirect, from); err != nil {
			return err
		}
		r.res.RedirectsRemoved++
	}
	return nil
}

// runAudit checks that every old address answers 200, or one permanent
// redirect to a page that answers 200. The addresses are relative: the prober
// knows the new site.
func (r *Runner) runAudit(ctx context.Context) {
	r.res.Audit = wpimport.Audit(ctx, "", r.auditPaths, r.opts.Audit)
	for _, c := range r.res.URLConflicts {
		r.res.Audit.Unresolved = append(r.res.Audit.Unresolved, wpimport.AuditFailure{URL: c.URL, Status: 200, Reason: c.Reason})
	}
	r.say("audit", "%d addresses checked: %d ok, %d redirected, %d failed",
		r.res.Audit.Checked, r.res.Audit.OK, r.res.Audit.Redirected, len(r.res.Audit.Failures))
}
