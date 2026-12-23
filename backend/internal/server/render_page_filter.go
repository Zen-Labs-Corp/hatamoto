package server

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/pluginkey"
	"hatamoto.dev/core/internal/render"
	"hatamoto.dev/sdk"
)

// sectionFiltered reports whether a loaded plugin declared one of the page's
// section types (render_page.sections). A site without such a plugin pays one
// atomic load. Builder-only pages are never filtered (render.page is sections).
func (h *renderHandlers) sectionFiltered(v *render.PageView) bool {
	if v.Doc != nil || !h.pageFilter.HasSectionTriggers() {
		return false
	}
	for i := range v.Sections {
		if h.pageFilter.WantsSection(v.Sections[i].Type) {
			return true
		}
	}
	return false
}

// pageFilterResult is what applyPageFilter returns. found and title are the
// fallback owner's answer (the host drops every other plugin's); both stay zero
// without a fallback.
type pageFilterResult struct {
	cookies []sdk.SetCookie
	found   bool
	title   string
}

// applyPageFilter runs the render.page plugin chain over the view's sections
// and returns the cookies the plugins asked to set. The chain is fail open:
// whatever it cannot apply leaves the page as it was. Builder-only pages (a
// page_doc v1 cannot express) skip it, so they never claim a fallback path.
// basePath is the page_path_fallback prefix on a fallback view and "" otherwise.
func (h *renderHandlers) applyPageFilter(r *http.Request, path, basePath string, v *render.PageView) pageFilterResult {
	if v.Doc != nil {
		return pageFilterResult{} // builder-only page: the render.page contract is sections
	}
	in := sdk.PageContext{Path: path, BasePath: basePath, Cookies: pluginCookies(r), Query: pageQuery(r, h.pageFilter.QueryKeys()), Blocks: make([]sdk.Block, 0, len(v.Sections))}
	if e := v.Entity; e != nil {
		in.Entity = &sdk.EntitySummary{ID: e.ID, SchemaSlug: e.Schema, Slug: e.Slug, Name: e.Title, Locale: firstNonEmpty(v.Locale, v.Site.Language)}
	}
	byID := map[string]render.Section{}
	for _, s := range v.Sections {
		in.Blocks = append(in.Blocks, sdk.Block{ID: s.ID, Type: s.Type, Title: s.Title, Content: s.Content, Hidden: s.IsVisible != nil && !*s.IsVisible})
		byID[s.ID] = s
	}
	ctx := withVisitorIP(r)
	if h.commentDevice != nil {
		ctx = pluginkey.WithCommenterResolver(ctx, func(context.Context) (uuid.UUID, bool) { return h.commentDevice(r) })
	}
	out := h.pageFilter.Apply(ctx, in)

	sections := make([]render.Section, 0, len(out.Blocks))
	for i, b := range out.Blocks {
		var sec render.Section
		if b.ID != "" {
			sec = byID[b.ID] // a replaced block keeps the original's other fields
		}
		sec.ID, sec.Type, sec.Title, sec.Content, sec.SortOrder = b.ID, b.Type, b.Title, b.Content, i
		// A section of a plugin's own type, from a plugin that shapes pages per
		// visitor (render.page), only works on a live site: a cart, a checkout,
		// a booking or an account panel, with or without a form.
		sec.NeedsLive = false
		if owner, ok := render.PluginSectionOwner(b.Type); ok && h.pageFilter.PagePlugin(owner) {
			sec.NeedsLive = true
		}
		sections = append(sections, sec)
	}
	v.Sections = sections
	return pageFilterResult{cookies: out.SetCookies, found: out.PathFound, title: out.Title}
}

// pageQuery returns the first value of each key some render.page plugin
// declared (page_query); the host gives each plugin only its own keys and
// drops long values. Runs only on filtered pages.
func pageQuery(r *http.Request, keys []string) map[string]string {
	if len(keys) == 0 || r.URL.RawQuery == "" {
		return nil
	}
	q := r.URL.Query()
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		if vs := q[k]; len(vs) > 0 {
			out[k] = vs[0]
		}
	}
	return out
}
