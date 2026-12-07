package platformimport

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"hatamoto.dev/core/internal/author"
	"hatamoto.dev/core/internal/taxonomy"
	"hatamoto.dev/core/internal/wpimport"
)

const tagKind = "tag"

var nonSlug = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

func tagSlug(t Tag) string {
	if s := strings.ToLower(t.Slug); nonSlug.MatchString(s) {
		return s
	}
	if s := taxonomy.Slugify(t.Name); s != "" {
		return s
	}
	return author.Slugify(t.Name) // hash form for names without ASCII letters
}

// importTerms creates a term for every tag of the export.
func (r *Runner) importTerms(ctx context.Context) error {
	for _, t := range r.exp.Tags {
		if err := r.importTerm(ctx, t); err != nil {
			r.res.Errors = append(r.res.Errors, wpimport.ItemError{Kind: "tag", ID: t.ID, Title: t.Name, Err: err.Error()})
		}
	}
	return nil
}

func (r *Runner) importTerm(ctx context.Context, t Tag) error {
	slug := tagSlug(t)
	k := tagKind + ":" + t.ID
	id, ok, err := r.st.Lookup(ctx, wpimport.KindTerm, k)
	if err != nil {
		return err
	}
	var term *taxonomy.Term
	adopted := false
	if ok {
		desc := t.Description
		term, err = r.d.Taxonomy.UpdateTerm(ctx, taxonomy.UpdateTermInput{ID: id, Name: t.Name, Slug: slug, Description: &desc, ClearParent: true})
	} else {
		term, err = r.d.Taxonomy.CreateTerm(ctx, taxonomy.CreateTermInput{Kind: tagKind, Name: t.Name, Slug: slug, Description: t.Description})
		if errors.Is(err, taxonomy.ErrTermSlugConflict) {
			// A tag of that name exists already (the site's own, or a re-run
			// without the map): use it as is, and never map it, so a later
			// run does not rewrite it.
			if existing, gerr := r.d.Taxonomy.GetTermBySlug(ctx, tagKind, slug); gerr == nil {
				term, err, adopted = existing, nil, true
			}
		}
	}
	if err != nil {
		return err
	}
	r.termIDs[t.ID] = term.ID
	r.res.Terms++
	if adopted {
		return nil
	}
	return r.st.Put(ctx, r.run.ID, wpimport.KindTerm, k, term.ID, "")
}
