package server

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/render"
)

// feedSuffix reports whether p ends in one of the feed file names; a cheap
// check made before the URL snapshot is read.
func feedSuffix(p string) bool {
	return strings.HasSuffix(p, "/feed.xml") || strings.HasSuffix(p, "/atom.xml")
}

// typeFeedConfig returns the type whose feed answers at p (the exact request
// path; a locale-prefixed path never matches: type feeds are root only), or nil.
func typeFeedConfig(snap *entity.URLSnapshot, p string) *entity.SchemaURLConfig {
	if snap == nil || !feedSuffix(p) {
		return nil
	}
	for _, c := range snap.Configs() {
		if !c.Feed || c.ArchivePath == "" {
			continue
		}
		for _, f := range entity.TypeFeedFiles {
			if entity.TypeFeedPath(c.ArchivePath, f) == p {
				return c
			}
		}
	}
	return nil
}

// isTypeFeedPath reports whether p is the feed path of a content type.
func isTypeFeedPath(snap *entity.URLSnapshot, p string) bool {
	return typeFeedConfig(snap, p) != nil
}

// typeFeedPaths lists every type feed path (static export seeds).
func typeFeedPaths(snap *entity.URLSnapshot) []string {
	if snap == nil {
		return nil
	}
	var out []string
	for _, c := range snap.Configs() {
		if !c.Feed || c.ArchivePath == "" {
			continue
		}
		for _, f := range entity.TypeFeedFiles {
			out = append(out, entity.TypeFeedPath(c.ArchivePath, f))
		}
	}
	return out
}

// typeFeedLinks returns a COPY of feeds plus the RSS and Atom links of cfg:
// the input may share its backing array with other pages.
func typeFeedLinks(feeds []render.FeedLink, siteName string, cfg *entity.SchemaURLConfig) []render.FeedLink {
	out := slices.Clone(feeds)
	title := siteName + ": " + pluralLabel(cfg.Name)
	return append(out,
		render.FeedLink{Title: title, Type: "application/rss+xml", Href: entity.TypeFeedPath(cfg.ArchivePath, "feed.xml")},
		render.FeedLink{Title: title + " (Atom)", Type: "application/atom+xml", Href: entity.TypeFeedPath(cfg.ArchivePath, "atom.xml")})
}

// serveTypeFeed serves a type feed and reports true, or false to let the page
// pipeline answer (no such feed, or an entry or page sits at the path).
func (s *Server) serveTypeFeed(w http.ResponseWriter, r *http.Request) bool {
	if !feedSuffix(r.URL.Path) {
		return false
	}
	cfg := typeFeedConfig(s.urlSnapshot(r.Context()), r.URL.Path)
	if cfg == nil {
		return false
	}
	return s.serveFeed(w, r, feedSource{
		schema: cfg.SchemaSlug,
		meta: func(site render.SiteView, base string, snap *entity.URLSnapshot) feedMeta {
			return feedMeta{
				Title: site.Name + ": " + pluralLabel(cfg.Name), Description: site.Tagline, Language: site.Language,
				Home:    base + snap.Public(strings.TrimRight(cfg.ArchivePath, "/")),
				RSSURL:  base + entity.TypeFeedPath(cfg.ArchivePath, "feed.xml"),
				AtomURL: base + entity.TypeFeedPath(cfg.ArchivePath, "atom.xml"),
				Updated: time.Now(),
			}
		},
		yield: func(ctx context.Context, snap *entity.URLSnapshot) bool {
			page, err := resolveEntity(ctx, entity.NewPostgresPublicRepository(s.db), snap, r.URL.Path)
			return err != nil || page != nil // an entry or page (or an error the page pipeline reports) wins
		},
	})
}
