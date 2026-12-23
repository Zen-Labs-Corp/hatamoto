package wpimport

import (
	"context"
	"strconv"
	"strings"

	"hatamoto.dev/core/internal/seo"
)

// titleDefaults returns the titles the new site prints for it when no SEO
// title is set, filled with the old site's name, the separator a rendered
// title may be cut at (see ownTitle), and renamed: the new site has another
// name than the old one (a site with content of its own, or one named after
// the organization in the SEO plugin), so a title that followed the site
// would end with another name than the one search engines know. A title the
// import read that equals one of the defaults is the plugin's default, not
// something the owner wrote. The settings are read once, after the SEO step
// has written the imported ones.
func (r *Runner) titleDefaults(ctx context.Context, it *Item) (defaults []string, sep string, renamed bool) {
	r.titleSetOnce.Do(func() {
		set, err := r.d.SEO.Get(ctx)
		if err != nil {
			set = seo.Defaults()
		}
		r.titleSet = set
		if cfg, err := r.d.Site.Get(ctx); err == nil {
			r.titleSiteName = strings.TrimSpace(cfg.CompanyName)
		}
	})
	set := r.titleSet
	sep = set.Separator
	if sep == "" {
		sep = seo.DefaultSeparator
	}
	renamed = !strings.EqualFold(r.titleSiteName, strings.TrimSpace(r.dump.Site.Title))
	vars := seo.Vars{Title: it.Title, SiteName: strings.TrimSpace(r.dump.Site.Title), Tagline: r.dump.Site.Tagline, Excerpt: it.Excerpt}
	kind := seo.KindSingle
	if it.Type == "page" {
		kind = seo.KindPage
	}
	out := []string{seo.Resolve(&set, seo.Input{Kind: kind, SchemaSlug: r.schemaOf[it.Type], Vars: vars}).Title}
	if r.dump.Site.ShowOnFront == "page" && r.dump.Site.FrontPageID > 0 && it.ID == strconv.Itoa(r.dump.Site.FrontPageID) {
		out = append(out, seo.Resolve(&set, seo.Input{Kind: seo.KindHome, Vars: vars}).Title)
	}
	return out, sep, renamed
}
