package server

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/render"
)

var _ render.RefResolver = (*renderData)(nil)

// Refs resolves reference values (an entry id, else a slug) to published cards
// in the order given: one id lookup, one slug lookup only when a value is not
// an id, and one batched listingItems. A failed lookup gives nil and keeps the
// page out of the cache.
func (d *renderData) Refs(values []string) []render.RelatedItem {
	ids, slugs := splitRefValues(values)
	ctx, cancel := d.ctx()
	defer cancel()
	repo := entity.NewPostgresPublicRepository(d.s.db)
	var (
		byID, bySlug []*entity.Entity
		err          error
	)
	if len(ids) > 0 {
		byID, err = listAllPages(ctx, repo, entity.ListFilter{IDs: ids})
	}
	if err == nil && len(slugs) > 0 {
		bySlug, err = listAllPages(ctx, repo, entity.ListFilter{Slugs: slugs})
	}
	if err != nil {
		d.fail()
		d.s.logger.Warn("render: refs", "error", err)
		return nil
	}
	rows := orderRefRows(values, byID, bySlug)
	if len(rows) == 0 {
		return nil
	}
	items, err := d.s.listingItems(ctx, repo, rows)
	if err != nil {
		d.fail()
		d.s.logger.Warn("render: refs urls", "error", err)
		return nil
	}
	return items
}

const (
	refPageSize = 100
	refMaxPages = 5
)

var errRefPages = errors.New("too many rows match the reference values")

// lister is the page read of the public repository.
type lister interface {
	ListPublishedFiltered(ctx context.Context, f entity.ListFilter, page, perPage int) ([]*entity.Entity, int, error)
}

// listAllPages reads every row matching f, newest first, so a slug shared by
// many entries cannot push another slug's rows out of the first page. It fails
// when the matches need more than refMaxPages pages.
func listAllPages(ctx context.Context, repo lister, f entity.ListFilter) ([]*entity.Entity, error) {
	var rows []*entity.Entity
	for page := 1; page <= refMaxPages; page++ {
		got, total, err := repo.ListPublishedFiltered(ctx, f, page, refPageSize)
		if err != nil {
			return nil, err
		}
		rows = append(rows, got...)
		if len(rows) >= total || len(got) == 0 {
			return rows, nil
		}
	}
	return nil, errRefPages
}

// splitRefValues separates the values that parse as a UUID (looked up by id)
// from the others (looked up by slug).
func splitRefValues(values []string) (ids []uuid.UUID, slugs []string) {
	for _, v := range values {
		if id, err := uuid.Parse(v); err == nil {
			ids = append(ids, id)
		} else {
			slugs = append(slugs, v)
		}
	}
	return ids, slugs
}

// orderRefRows walks values in order: a UUID value picks its row from byID
// (and is never retried as a slug), any other value picks the first bySlug
// row with that slug (the newest published, the listing's default order).
// Each entity appears once.
func orderRefRows(values []string, byID, bySlug []*entity.Entity) []*entity.Entity {
	ids := make(map[uuid.UUID]*entity.Entity, len(byID))
	for _, e := range byID {
		ids[e.ID] = e
	}
	slugs := make(map[string]*entity.Entity, len(bySlug))
	for _, e := range bySlug {
		if _, seen := slugs[e.Slug]; !seen {
			slugs[e.Slug] = e
		}
	}
	var out []*entity.Entity
	seen := make(map[uuid.UUID]bool, len(values))
	for _, v := range values {
		var e *entity.Entity
		if id, err := uuid.Parse(v); err == nil {
			e = ids[id]
		} else {
			e = slugs[v]
		}
		if e == nil || seen[e.ID] {
			continue
		}
		seen[e.ID] = true
		out = append(out, e)
	}
	return out
}
