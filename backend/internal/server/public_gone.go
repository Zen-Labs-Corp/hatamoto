package server

import (
	"context"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/urlpattern"
)

// goneRepo is the optional repository side that knows entries in Trash.
type goneRepo interface {
	// TrashedPublishedExists reports whether an entry in Trash that was published last lived at slug.
	TrashedPublishedExists(ctx context.Context, slug, parentSlug string, schemaSlugs []string) (bool, error)
}

// goneAt reports whether path was the public URL of an entry now in Trash.
func goneAt(ctx context.Context, repo goneRepo, snap *entity.URLSnapshot, path string) (bool, error) {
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
		ok, err := repo.TrashedPublishedExists(ctx, slug, parent, cand.SchemaSlugs)
		if err != nil {
			return false, err
		}
		if ok {
			return true, nil
		}
	}
	return false, nil
}
