package platformimport

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strings"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/author"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/person"
	"hatamoto.dev/core/internal/wpimport"
)

// maxSlugTries is how many numbered slugs (slug-2, slug-3, ...) an imported
// item tries before it fails.
const maxSlugTries = 25

// importAuthors creates a person for every author of the export. A person
// that already has the slug (an earlier run, or one the owner made) is used as
// is. (A person whose slug the owner changed is not found by slug, so the key
// match writes it again from the export.) New people are not public: the owner opts them in.
func (r *Runner) importAuthors(ctx context.Context) error {
	for _, a := range r.exp.Authors {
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
			r.res.Errors = append(r.res.Errors, wpimport.ItemError{Kind: "author", ID: a.ID, Title: a.Name, Err: err.Error()})
			continue
		}
		r.authorIDs[a.ID] = p.ID
		r.res.Authors++
	}
	return nil
}

// createPerson imports one author as a non-public person keyed by the source
// id, so a re-run updates the same entity.
func (r *Runner) createPerson(ctx context.Context, a Author, slug string) (*person.Person, error) {
	attrs := map[string]any{"public": false}
	if bio := strings.TrimSpace(a.Bio); bio != "" {
		attrs["bio"] = "<p>" + html.EscapeString(bio) + "</p>"
	}
	if u, ok := r.mediaURL(a.Avatar); ok {
		attrs["photo"] = u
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
		res, err := r.d.Entities.Import(ctx, r.opts.Actor, entity.ImportBatch{Source: r.exp.Source, Items: []entity.ImportItem{{
			Key: keyOf(r.exp.Source, "author", a.ID), SchemaSlug: person.SchemaSlug, Name: name, Slug: s,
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

// byline is the person credited for a post: its first author the export knows,
// else the person picked for the run.
func (r *Runner) byline(p *Post) *uuid.UUID {
	for _, id := range p.AuthorIDs {
		if pid, ok := r.authorIDs[id]; ok {
			return &pid
		}
	}
	return r.opts.AuthorID
}
