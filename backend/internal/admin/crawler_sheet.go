package admin

import (
	"io"
	"net/http"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/entity"
)

// handleCrawlerSheet answers the crawler version of a post for the editor's
// preview. It is the Markdown sheet sent as text/plain, because some browsers
// download text/markdown instead of showing it; the public response keeps
// text/markdown. 404 unless the entry is a post the user may read and its
// crawler version is on.
func (a *Admin) handleCrawlerSheet(w http.ResponseWriter, r *http.Request) {
	e, sc, ok := a.loadEntity(w, r)
	if !ok {
		return
	}
	if !blogEditorFor(sc) || !a.canEntity(r.Context(), authz.ActionEntityRead, e) ||
		!entity.CrawlerVersionOn(e.Attributes) || a.deps.CrawlerSheet == nil {
		a.notFound(w, r, "Entity", a.adminPath+"/entities", "Back to entities")
		return
	}
	e.Schema = sc
	md, err := a.deps.CrawlerSheet(r, e)
	if err != nil {
		a.serverError(w, r, "The crawler version could not be built", err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	_, _ = io.WriteString(w, md)
}
