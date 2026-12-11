package server

import (
	"net/http"
	"strings"

	"hatamoto.dev/core/internal/render"
)

// fallbackBase resolves the base page for a path under a plugin's
// page_path_fallback prefix: the prefix without its trailing slash (/item for
// /item/), through the normal resolver. Only a plain page counts; a redirect, a
// listing, an archive or nothing gives ok=false and the caller answers 404
// without calling the plugin. The prefix is matched against the request path,
// locale segment included, so /fr/item/x is not under /item/.
func (h *renderHandlers) fallbackBase(r *http.Request, path string) (rr *routeResult, outcome pageOutcome, prefix string, ok bool, err error) {
	prefix, ok = h.pageFilter.FallbackPrefix(path)
	base := strings.TrimSuffix(prefix, "/")
	if !ok || base == "" || base == path {
		return nil, pageOutcome{}, "", false, nil
	}
	rr, outcome, err = h.resolve(r.Context(), base, r)
	if err != nil {
		return nil, outcome, "", false, err
	}
	if rr == nil || rr.NotFound || outcome.NotFound || rr.Redirect != nil || rr.Page == nil || rr.Archive != nil || rr.Listing != nil {
		return nil, outcome, "", false, nil
	}
	return rr, outcome, prefix, true, nil
}

// fallbackView drops what describes the base page rather than the requested
// path: its canonical (loader or editor canonical_url, so the head falls back to
// the request URL), hreflang alternates, breadcrumb and its JSON-LD, comments.
func fallbackView(v *render.PageView) {
	v.PathFallback = true
	v.Page.CanonicalURL = ""
	v.Alternates, v.XDefaultHref = nil, ""
	v.Breadcrumb, v.NoBreadcrumbLD, v.JSONLD = nil, true, nil
	v.Comments, v.CommentForm, v.CommentCount, v.CommentsOpen = nil, nil, 0, false
}

// fallbackTitle applies the owner's title, already validated by the plugin
// host. An empty title keeps the base page's.
func fallbackTitle(v *render.PageView, t string) {
	if t == "" {
		return
	}
	v.Page.Title, v.Page.TitleSet, v.Page.TitleExact, v.Page.OGTitle = t, true, false, t
}
