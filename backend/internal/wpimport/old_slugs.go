package wpimport

import (
	"sort"
	"strings"

	"github.com/google/uuid"
)

type oldSlugPath struct {
	old  string
	info *entInfo
}

// oldSlugPaths is the addresses the published items had before they were renamed
// in WordPress, which forwards them. A path that a page answers here is left out.
func (r *Runner) oldSlugPaths(site string, live map[string]uuid.UUID) []oldSlugPath {
	var out []oldSlugPath
	for _, info := range r.infos {
		it := info.item
		if len(it.OldSlugs) == 0 || info.ent == nil || info.ent.Locale != site || it.Status != wpPublish || info.newPath == "" {
			continue
		}
		for _, p := range oldSlugLinks(it) {
			if _, ok := live[p]; !ok {
				out = append(out, oldSlugPath{p, info})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].old != out[j].old {
			return out[i].old < out[j].old
		}
		return out[i].info.item.ID < out[j].info.item.ID
	})
	return out
}

// oldSlugLinks is the item's address with each of its earlier slugs. An address
// without the slug (/archives/12, ?p=12) did not change with it.
func oldSlugLinks(it *Item) []string {
	dir, ok := strings.CutSuffix(normPath(pathOf(it.Link)), "/"+it.Slug)
	if !ok || it.Slug == "" {
		return nil
	}
	var out []string
	for _, s := range it.OldSlugs {
		if s = strings.TrimSpace(s); s != "" && s != it.Slug && !strings.ContainsAny(s, "/?#") {
			out = append(out, normPath(dir+"/"+s))
		}
	}
	return out
}
