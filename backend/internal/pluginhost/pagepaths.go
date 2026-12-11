package pluginhost

import (
	"maps"
	"slices"
	"strings"

	"hatamoto.dev/core/internal/render"
	"hatamoto.dev/sdk"
)

// pageScope is where a render.page plugin runs: exact paths and path
// prefixes (a prefix "/item/" matches "/item/<x>", never "/item"). Empty means
// everywhere. The hook (one plugin) and the index (union of all) share it.
type pageScope struct {
	paths    map[string]int // path -> number of plugins declaring it
	prefixes []string
}

// newPageScope builds a scope; duplicate prefixes are dropped, duplicate
// paths are counted.
func newPageScope(paths, prefixes []string) pageScope {
	s := pageScope{paths: make(map[string]int, len(paths))}
	for _, p := range paths {
		s.paths[p]++
	}
	s.prefixes = slices.Clone(prefixes)
	slices.Sort(s.prefixes)
	s.prefixes = slices.Compact(s.prefixes)
	return s
}

func (s pageScope) everywhere() bool { return len(s.paths) == 0 && len(s.prefixes) == 0 }

// matches is lock-free and allocation-free.
func (s pageScope) matches(path string) bool {
	if s.paths[path] > 0 {
		return true
	}
	for _, p := range s.prefixes {
		if len(path) > len(p) && strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}

// pageEntry is one render.page plugin's declarations.
type pageEntry struct {
	paths, prefixes, query, sections []string
	fallback                         bool // page_path_fallback over prefixes
}

// pageIndex is the render.page snapshot: every loaded plugin that registered
// the filter, by name. A plugin with none of page_paths, page_path_prefixes
// or render_page.sections is site-wide. Several plugins may declare the same path.
type pageIndex struct {
	byPlugin map[string]pageEntry
	siteWide int       // plugins with no page_paths, page_path_prefixes or render_page.sections
	union    pageScope // every declared path (counted) and prefix

	queryKeys []string // sorted, deduped union of every entry.query

	sections map[string][]string // section type -> plugins declaring it; nil when none

	fallback map[string]string // declared page_path_fallback prefix -> owner plugin; nil when none
}

func newPageIndex(by map[string]pageEntry) *pageIndex {
	idx := &pageIndex{byPlugin: by}
	var paths, prefixes []string
	seen := map[string]bool{}
	for name, e := range by {
		if len(e.paths) == 0 && len(e.prefixes) == 0 && len(e.sections) == 0 {
			idx.siteWide++
		}
		for _, t := range e.sections {
			if idx.sections == nil {
				idx.sections = map[string][]string{}
			}
			idx.sections[t] = append(idx.sections[t], name)
		}
		paths = append(paths, e.paths...)
		prefixes = append(prefixes, e.prefixes...)
		for _, k := range e.query {
			if !seen[k] {
				seen[k] = true
				idx.queryKeys = append(idx.queryKeys, k)
			}
		}
	}
	slices.Sort(idx.queryKeys)
	// Load refuses both owners of a prefix two plugins declare, so this index
	// normally holds one owner per prefix. Sorted so the result is
	// deterministic (lowest name) if two ever reach it.
	for _, name := range slices.Sorted(maps.Keys(by)) {
		e := by[name]
		if !e.fallback {
			continue
		}
		for _, p := range e.prefixes {
			if idx.fallback == nil {
				idx.fallback = map[string]string{}
			}
			if _, taken := idx.fallback[p]; !taken {
				idx.fallback[p] = name
			}
		}
	}
	idx.union = newPageScope(paths, prefixes)
	return idx
}

// pagePlugins returns a copy of the current per-plugin map. Callers hold pageMu.
func (r *Runtime) pagePlugins() map[string]pageEntry {
	if idx := r.pageIdx.Load(); idx != nil {
		return maps.Clone(idx.byPlugin)
	}
	return map[string]pageEntry{}
}

// claimPagePaths records m after a load (only if it registered render.page);
// a re-load replaces its entry.
func (r *Runtime) claimPagePaths(m sdk.Manifest, hooksGot []string) {
	r.pageMu.Lock()
	defer r.pageMu.Unlock()
	by := r.pagePlugins()
	delete(by, m.Name)
	if slices.Contains(hooksGot, sdk.RenderPage.Name) {
		by[m.Name] = pageEntry{
			paths:    slices.Clone(m.PagePaths),
			prefixes: slices.Clone(m.PagePathPrefixes),
			query:    slices.Clone(m.PageQuery),
			sections: slices.Clone(m.PageSections()),
			fallback: m.PagePathFallback && len(m.PagePathPrefixes) > 0,
		}
	}
	r.pageIdx.Store(newPageIndex(by))
}

// releasePagePaths drops an unloaded plugin.
func (r *Runtime) releasePagePaths(name string) {
	r.pageMu.Lock()
	defer r.pageMu.Unlock()
	by := r.pagePlugins()
	delete(by, name)
	r.pageIdx.Store(newPageIndex(by))
}

// fallbackFor returns the longest declared fallback prefix covering path (path
// strictly longer than the prefix) and its owner.
func (idx *pageIndex) fallbackFor(path string) (prefix, owner string, ok bool) {
	if idx == nil {
		return "", "", false
	}
	for p, name := range idx.fallback {
		if len(path) > len(p) && strings.HasPrefix(path, p) && len(p) > len(prefix) {
			prefix, owner, ok = p, name, true
		}
	}
	return prefix, owner, ok
}

// fallbackOwner returns the owner of a declared fallback prefix ("" if none).
func (r *Runtime) fallbackOwner(prefix string) string {
	if idx := r.pageIdx.Load(); idx != nil {
		return idx.fallback[prefix]
	}
	return ""
}

// pageFiltered reports whether render.page must run for path, given n filters
// registered on the engine. A filter the runtime has no manifest for (n larger
// than what it registered) makes every page filtered, as before.
// The comparison counts filters, not names: it assumes every engine render.page
// filter except an unknown one has an index entry. That holds because the only
// removers (Load, Unload, Reregister, grant changes) release or re-add the
// entry at once; a new remover must keep it, or a removed filter would cancel
// out an unknown one.
// Lock-free: one atomic load, a map lookup and a short prefix loop per request.
func (r *Runtime) pageFiltered(path string, n int) bool {
	if n == 0 {
		return false
	}
	idx := r.pageIdx.Load()
	if idx == nil {
		return true
	}
	return n > len(idx.byPlugin) || idx.siteWide > 0 || idx.union.matches(path)
}

// sectionWanted reports whether a loaded render.page plugin declared typ in
// render_page.sections and still owns that section type (a theme that now
// defines it, or another plugin, voids the claim). One atomic load and a map
// lookup; the owner lookup only runs for a declared type.
func (r *Runtime) sectionWanted(typ string) bool {
	idx := r.pageIdx.Load()
	if idx == nil {
		return false
	}
	for _, name := range idx.sections[typ] {
		if owner, ok := render.PluginSectionOwner(typ); ok && owner == name {
			return true
		}
	}
	return false
}

// sectionTriggers reports whether any loaded plugin declared a section type.
func (r *Runtime) sectionTriggers() bool {
	idx := r.pageIdx.Load()
	return idx != nil && len(idx.sections) > 0
}
