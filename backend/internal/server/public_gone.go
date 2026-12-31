package server

import (
	"context"
	"slices"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/urlpattern"
)

// goneRepo is the optional repository side that knows entries in Trash.
type goneRepo interface {
	// TrashedPublishedExists reports whether an entry in Trash that was published last lived at slug.
	TrashedPublishedExists(ctx context.Context, slug, parentSlug string, schemaSlugs []string) (bool, error)
}

// goneAt reports whether path was the public URL of an entry now in Trash. Candidates that
// name the same slug and parent are asked together, so a missing page costs one lookup per
// distinct address and not one per URL pattern.
func goneAt(ctx context.Context, repo goneRepo, snap *entity.URLSnapshot, path string) (bool, error) {
	type addr struct{ slug, parent string }
	var order []addr
	schemas := map[addr][]string{}
	for _, cand := range snap.Router().Resolve(path) {
		slug, parent := cand.Vars.Slug, cand.Vars.Parent
		if cand.Pattern.HasPath() {
			segs := urlpattern.SplitPath(cand.Vars.Path)
			if len(segs) == 0 {
				continue
			}
			slug = segs[len(segs)-1]
			if len(segs) > 1 {
				parent = segs[len(segs)-2]
			}
		}
		if slug == "" {
			continue
		}
		a := addr{slug, parent}
		if _, seen := schemas[a]; !seen {
			order = append(order, a)
		}
		for _, sc := range cand.SchemaSlugs {
			if !slices.Contains(schemas[a], sc) {
				schemas[a] = append(schemas[a], sc)
			}
		}
		if _, ok := schemas[a]; !ok {
			schemas[a] = []string{}
		}
	}
	for _, a := range order {
		ok, err := repo.TrashedPublishedExists(ctx, a.slug, a.parent, schemas[a])
		if err != nil {
			return false, err
		}
		if ok {
			return true, nil
		}
	}
	return false, nil
}
