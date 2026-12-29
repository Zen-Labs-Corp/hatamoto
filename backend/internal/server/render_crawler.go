package server

import (
	"context"
	"net/http"
	"strconv"
	"sync"

	"hatamoto.dev/core/internal/agents"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/seo"
	"hatamoto.dev/core/internal/statichost"
)

// crawlerServe answers AI crawlers with the crawler version (Markdown fact sheet)
// of a post whose Crawler version switch is on, while the site-wide setting is on.
// A nil *crawlerServe is off. Detection is the agents registry, never a UA list.
type crawlerServe struct {
	on    func(ctx context.Context) bool
	match func(ua string) *agents.Agent
	build func(r *http.Request, e *entity.Entity) (string, error)
	// noIndexType reports a content type saved as noindex; nil means none is.
	noIndexType func(ctx context.Context, schemaSlug string) bool

	mu       sync.RWMutex
	switched map[string]struct{} // paths whose last render was a switched post
}

// maxSwitchedPaths bounds the path set. At the cap new paths are not added, so
// the tracked ones stay coherent with the cache; an untracked switched page
// keeps no Vary: User-Agent and no sheet until its cache entry is purged or expires.
const maxSwitchedPaths = 10000

type crawlerReq struct {
	on bool // setting on, served mode: switched pages vary by User-Agent
	ai bool // on, GET or HEAD, and the UA is an AI-purpose agent
}

// classify reads the setting first; the UA is matched only when it is on.
func (c *crawlerServe) classify(r *http.Request, hosting *statichost.Holder) crawlerReq {
	if c == nil || c.on == nil || statichost.IsExport(r.Context()) ||
		statichost.HostingFrom(r.Context(), hosting.Load()).IslandsOn() || !c.on(r.Context()) {
		return crawlerReq{}
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return crawlerReq{on: true}
	}
	a := c.match(r.UserAgent())
	return crawlerReq{on: true, ai: a != nil && a.Purpose.IsAI()}
}

// switchedPost reports a post whose Crawler version switch is on.
func switchedPost(e *entity.Entity) bool {
	return e != nil && entity.IsPostEditorSchema(e.Schema) && entity.CrawlerVersionOn(e.Attributes)
}

// withheld reports a page whose robots say noindex or nosnippet: the head's
// decision plus the type-level switch (as llms-full.txt leaves such pages out).
func (c *crawlerServe) withheld(ctx context.Context, p *PublicPageResponse) bool {
	e := p.Entity
	if p.Meta.NoIndex || seo.EntryNoIndex(e.Metadata, e.Attributes) {
		return true
	}
	if c.noIndexType != nil && e.Schema != nil && c.noIndexType(ctx, e.Schema.Slug) {
		return true
	}
	var a struct {
		SEO struct {
			Robots string `json:"robots"`
		} `json:"seo"`
	}
	return len(e.Attributes) > 0 && jsonx.Unmarshal(e.Attributes, &a, jsonx.StoredLoose) == nil &&
		seo.ParseDirectives(a.SEO.Robots).NoSnippet
}

func (c *crawlerServe) isSwitched(path string) bool {
	if c == nil {
		return false
	}
	c.mu.RLock()
	_, ok := c.switched[path]
	c.mu.RUnlock()
	return ok
}

func (c *crawlerServe) remember(path string, sw bool) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !sw {
		delete(c.switched, path)
		return
	}
	if _, ok := c.switched[path]; !ok && len(c.switched) >= maxSwitchedPaths {
		return
	}
	if c.switched == nil {
		c.switched = make(map[string]struct{})
	}
	c.switched[path] = struct{}{}
}

type crawlerVaryKey struct{}

// withCrawlerVary marks a request whose response must carry Vary: User-Agent.
func withCrawlerVary(r *http.Request) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), crawlerVaryKey{}, true))
}

func crawlerVary(ctx context.Context) bool {
	v, _ := ctx.Value(crawlerVaryKey{}).(bool)
	return v
}

// writeCrawlerSheet writes the sheet: text/markdown, cacheGated (no shared cache
// keeps it), Vary: User-Agent, nosniff, Content-Length; no body on HEAD.
func writeCrawlerSheet(w http.ResponseWriter, r *http.Request, md string) {
	h := w.Header()
	h.Set("Content-Type", "text/markdown; charset=utf-8")
	h.Set("Cache-Control", cacheGated)
	h.Add("Vary", "User-Agent")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Length", strconv.Itoa(len(md)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write([]byte(md))
	}
}
