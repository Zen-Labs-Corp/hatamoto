package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"hatamoto.dev/core/internal/contentsource"
	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/redirect"
	"hatamoto.dev/core/internal/render"
	"hatamoto.dev/core/internal/staticexport"
)

// ErrAsOfOutsideRetention: the time is older than the history the owner keeps.
var ErrAsOfOutsideRetention = errors.New("as-of time is outside the kept history")

// AsOfRender is the public site as it was at a past time, for `hatamoto render`.
type AsOfRender struct {
	Requested, At time.Time // At is the effective time (clamped to where history starts)
	Location      *time.Location
	src           *asOfSource
	s             *Server
}

// AsOfRender prepares a render of the public site as of at. It reads where history
// starts and nothing else; no cache or request log is written.
func (s *Server) AsOfRender(ctx context.Context, at time.Time) (*AsOfRender, error) {
	if s.siteConfig != nil {
		years, err := s.siteConfig.HistoryRetentionYears(ctx)
		if err != nil {
			return nil, err
		}
		if beforeRetention(time.Now(), at, years) {
			return nil, ErrAsOfOutsideRetention
		}
	}
	th, err := s.defaultThemeAt(ctx, at)
	if err != nil {
		return nil, err
	}
	src, err := s.asOfSourceFor(ctx, at, th)
	if err != nil {
		return nil, err
	}
	return &AsOfRender{Requested: src.requested, At: src.at, Location: s.siteLocation(ctx), src: src, s: s}, nil
}

// beforeRetention reports whether at is older than the kept history.
func beforeRetention(now, at time.Time, years *int) bool {
	floor, capped := history.RetentionFloor(now, years)
	return capped && at.Before(floor)
}

// ThemeNote says why the theme differs from the one active then; "" normally. It is
// complete once the engine was built (ThemeName).
func (a *AsOfRender) ThemeNote() string { return a.src.themeNote }

// ThemeName builds the engine and returns the name of the theme the past pages use.
func (a *AsOfRender) ThemeName() (string, error) {
	eng, err := a.src.engineFor()
	if err != nil {
		return "", err
	}
	return eng.ThemeName(), nil
}

// Source is the static-export source that renders the past site.
func (a *AsOfRender) Source(ctx context.Context) staticexport.Source {
	a.s.refreshStaticHosting(ctx)
	return &asOfExportSource{staticSource: &staticSource{s: a.s}, src: a.src}
}

type exportAsOfKey struct{}

// exportAsOfFrom is the as-of source a CLI render put on the request context, or nil.
// forRequest turns it into the engine and content source of the request.
func exportAsOfFrom(ctx context.Context) *asOfSource {
	src, _ := ctx.Value(exportAsOfKey{}).(*asOfSource)
	return src
}

// asOfExportSource crawls the site through the router with the as-of source on every
// request, and lists only the pages that existed then.
type asOfExportSource struct {
	*staticSource
	src *asOfSource
}

func (e *asOfExportSource) Fetch(ctx context.Context, path string, body io.Writer) (staticexport.Response, error) {
	if isGeneratedSiteFile(path) {
		// Not a page: a link to it from a page is reported as broken and nothing is written.
		return staticexport.Response{Status: http.StatusNotFound, Header: http.Header{}}, nil
	}
	return e.staticSource.Fetch(context.WithValue(ctx, exportAsOfKey{}, e.src), path, body)
}

// isGeneratedSiteFile reports the files the site generates for crawlers and readers (robots,
// sitemaps, llms, feeds, ads): they describe today's site, so a past render has none.
func isGeneratedSiteFile(path string) bool {
	switch path {
	case "/robots.txt", "/sitemap.xml", "/sitemap.xsl", "/llms.txt", "/llms-full.txt",
		"/feed.xml", "/atom.xml", "/ads.txt", "/app-ads.txt":
		return true
	}
	return strings.HasPrefix(path, "/sitemap-") && strings.HasSuffix(path, ".xml")
}

// Seeds lists the pages of the sitemap set as of the time, the home page and the root
// icons. The generated files (robots, sitemaps, llms, feeds) are not part of a page render.
func (e *asOfExportSource) Seeds(ctx context.Context) ([]string, error) {
	if e.base == nil {
		return nil, errors.New("render: Site was not called")
	}
	s := e.s
	ctx = contentsource.With(ctx, e.src)
	base := e.base.String()
	in, err := s.loadSitemapInputFor(ctx, base)
	if err != nil {
		return nil, fmt.Errorf("load sitemap: %w", err)
	}
	plan := planSitemap(in)
	var locs []string
	for _, g := range plan.groups {
		for _, u := range s.sitemapFileURLs(ctx, plan, g.key) {
			locs = append(locs, u.Loc)
		}
	}
	return asOfSeedPaths(base, locs), nil
}

// asOfSeedPaths turns the sitemap locs into crawl paths: the pages, "/" and the root icons.
func asOfSeedPaths(base string, locs []string) []string {
	paths := preloadPathsFromLocs(base, locs)
	paths = append(paths, "/")
	for _, icon := range render.RootIcons {
		paths = append(paths, "/"+icon)
	}
	return paths
}

// Redirects returns the redirect rules active at the time.
func (e *asOfExportSource) Redirects(ctx context.Context) ([]*redirect.Redirect, error) {
	return redirect.NewRepository(e.s.db).GetActiveRedirects(contentsource.With(ctx, e.src))
}
