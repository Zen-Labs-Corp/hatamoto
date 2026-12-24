package wpimport

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"hatamoto.dev/core/internal/seo"
)

const (
	seoPhaseTimeout = 60 * time.Second
	seoLiveTimeout  = 10 * time.Second
	// seoLiveWarnings caps how many failed live reads are listed one by one.
	seoLiveWarnings = 3
)

// importSEO maps the source site's global SEO settings onto Hatamoto's. On a
// site with content nothing is written: the rows go to SEOResult.Would. The
// phase never fails the import: every problem is a warning.
func (r *Runner) importSEO(ctx context.Context) error {
	// The items' own X (Twitter) values come with the items, whatever the
	// settings sources are.
	xNote := ""
	if r.dump != nil {
		xNote = xCardNote(r.dump.Items)
	}
	if r.opts.SEOFile == nil && r.opts.NoSEOLive {
		if xNote != "" {
			r.res.SEO = &SEOResult{NotMapped: []string{xNote}}
		}
		r.res.Analytics = analyticsResult(nil)
		return nil
	}
	res := &SEOResult{}
	r.res.SEO = res

	var live *seoLive
	if !r.opts.NoSEOLive {
		ctx, cancel := context.WithTimeout(ctx, seoPhaseTimeout)
		defer cancel()
		live = r.readSEOLive(ctx)
	}
	r.res.Analytics = analyticsResult(live)
	if live != nil {
		res.Sources = append(res.Sources, "live")
	}
	if f := r.opts.SEOFile; f != nil {
		res.Sources = append(res.Sources, "file:"+f.Plugin)
	}

	plan := buildSEOPlanKinds(r.opts.SEOFile, live, r.slugOf, r.kindOf, r.dump.Detect.SEOPlugin)
	// The wizard's live read covers the old sitemap too.
	if !r.opts.NoSEOLive && oldSitemapListsTerms(r.dump) {
		plan.Fields = append(plan.Fields, termSitemapField())
	}
	res.Plugin = plan.Plugin
	res.NotMapped = append(res.NotMapped, plan.NotMapped...)
	res.NotMapped = append(res.NotMapped, plan.Notes...)
	if xNote != "" {
		res.NotMapped = append(res.NotMapped, xNote)
	}
	plan.Fields = r.dropSourceUploads(plan.Fields, res)
	plan.Fields = r.dropAdminRobotsLines(plan.Fields, res)

	if len(plan.Fields) > 0 {
		r.applySEOPlan(ctx, res, plan)
	}
	r.seoExtras(ctx, r.opts.SEOFile, live, res)
	if len(res.Applied)+len(res.Would)+len(res.NotMapped)+len(r.seoImages) == 0 {
		r.res.SEO = nil
	}
	return nil
}

// analyticsResult is the report's analytics note: unchecked without a read of
// the home page, nil when the pages were read and carry no tags.
func analyticsResult(live *seoLive) *AnalyticsResult {
	switch {
	case live == nil || !live.HomeRead:
		return &AnalyticsResult{Unchecked: true}
	case len(live.Analytics) > 0:
		return &AnalyticsResult{Tags: live.Analytics}
	}
	return nil
}

// isSourceUpload reports a link into the source site's own media library: it
// would stop working once the old site is gone, so it is not copied.
func (r *Runner) isSourceUpload(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && r.hosts[strings.ToLower(u.Hostname())] && strings.Contains(u.Path, "/wp-content/uploads/")
}

// dropSourceUploads takes the default share image out of the plan when it is
// a source upload: the media step sets it once the file is imported.
func (r *Runner) dropSourceUploads(fields []seoField, res *SEOResult) []seoField {
	kept := fields[:0:0]
	for _, f := range fields {
		if f.Key == "social.image" {
			s := seo.Defaults()
			f.Apply(&s)
			if raw := f.Show(s); r.isSourceUpload(raw) {
				r.seoImages = append(r.seoImages, seoImage{Key: f.Key, Label: f.Label, Raw: raw})
				continue
			}
		}
		kept = append(kept, f)
	}
	return kept
}

// dropAdminRobotsLines keeps imported robots.txt lines that name the site's
// admin address out of the public file: the settings validator only checks
// that address on the Settings > SEO save path.
func (r *Runner) dropAdminRobotsLines(fields []seoField, res *SEOResult) []seoField {
	admin := strings.ToLower(strings.TrimSpace(r.opts.AdminPath))
	if admin == "" || admin == "/" {
		return fields
	}
	out := fields[:0:0]
	for _, f := range fields {
		if f.Key != "robots.extra" {
			out = append(out, f)
			continue
		}
		s := seo.Defaults()
		f.Apply(&s)
		keep := dropAdminGroups(s.Robots.ExtraLines, admin, res)
		if len(keep) == 0 {
			continue
		}
		f.Apply = func(s *seo.Settings) { s.Robots.ExtraLines = append([]string(nil), keep...) }
		out = append(out, f)
	}
	return out
}

// applySEOPlan validates the plan against the current settings and writes it
// (empty site) or lists it (existing site).
func (r *Runner) applySEOPlan(ctx context.Context, res *SEOResult, plan seoPlan) {
	cur, err := r.d.SEO.Get(ctx)
	if err != nil {
		r.warn("SEO settings not imported: " + err.Error())
		return
	}
	kept, dropped := pruneSEOPlan(cur, plan)
	res.NotMapped = append(res.NotMapped, dropped...)
	if r.state.Mode == ModeExisting {
		_, res.Would = seoRows(cur, kept)
		return
	}
	// A setting changed here since the import last wrote it is left alone.
	open := kept[:0:0]
	for _, f := range kept {
		next := cur.Clone()
		f.Apply(&next)
		if r.settingOpen(seoSettingKey(f.Key), f.Label+" (Settings > SEO)", f.Show(cur), f.Show(next)) {
			open = append(open, f)
		}
	}
	kept = open
	if len(kept) == 0 {
		return
	}
	if err := r.d.SEO.Merge(ctx, func(s *seo.Settings) {
		for _, f := range kept {
			f.Apply(s)
		}
	}); err != nil {
		r.warn("SEO settings not imported: " + err.Error())
		return
	}
	res.Applied, _ = seoRows(cur, kept)
	// Record what was stored, as the next run will read it.
	if stored, err := r.d.SEO.Get(ctx); err == nil {
		for _, f := range kept {
			r.settingSet(ctx, seoSettingKey(f.Key), f.Show(stored))
		}
	}
}

// seoSettingKey is the setting key of one SEO setting (see KindSetting).
func seoSettingKey(key string) string { return "seo." + key }

// seoRows describes what kept would do to cur: applied has every field, would
// only those whose value differs from the current one.
func seoRows(cur seo.Settings, kept []seoField) (applied, would []SEORow) {
	next := cur.Clone()
	for _, f := range kept {
		f.Apply(&next)
	}
	for _, f := range kept {
		was, now := f.Show(cur), f.Show(next)
		applied = append(applied, SEORow{Key: f.Key, Label: f.Label, Value: now})
		if was != now {
			would = append(would, SEORow{Key: f.Key, Label: f.Label, Current: was, Value: now})
		}
	}
	return applied, would
}

// slugOf resolves a WordPress post type to its Hatamoto schema slug.
func (r *Runner) slugOf(wpType string) (string, bool) {
	slug, ok := r.schemaOf[wpType]
	return slug, ok
}

func (r *Runner) warn(msg string) { r.res.Warnings = append(r.res.Warnings, msg) }

// readSEOLive reads the source site's public pages with a dedicated client.
// AllowPrivate comes from the run's options only; the URLs are the site's own.
func (r *Runner) readSEOLive(ctx context.Context) *seoLive {
	c, err := NewClient(ClientOptions{URL: r.client.Base.String(), AllowPrivate: r.opts.AllowPrivate,
		MaxRetries: 1, Timeout: seoLiveTimeout, MaxTotalBytes: 8 << 20})
	if err != nil {
		r.warn("SEO live read skipped: " + err.Error())
		return nil
	}
	postURL, archiveURL := r.sampleURLs()
	live := readSEOLive(ctx, c, c.Base.String()+"/", postURL, archiveURL)
	for i, w := range live.Warnings {
		if i == seoLiveWarnings {
			r.warn(fmt.Sprintf("SEO live read: %d more reads failed", len(live.Warnings)-i))
			break
		}
		r.warn(w)
	}
	return live
}

// sampleURLs picks one published post and the page that lists the posts. The
// "noindex archives" setting covers that page and the archives of the content
// types. A category's own noindex says nothing about it (see loadTermSEO).
func (r *Runner) sampleURLs() (post, archive string) {
	onSite := func(link string) bool {
		u, err := url.Parse(link)
		return err == nil && r.hosts[strings.ToLower(u.Hostname())]
	}
	for _, it := range r.dump.Items {
		if it.Type == "post" && it.Status == wpPublish && !it.Protected && onSite(it.Link) {
			post = it.Link
			break
		}
	}
	if pp := r.postsPage(); pp != nil && onSite(pp.Link) {
		archive = pp.Link
	}
	return post, archive
}

// robotsGroups splits robots.txt lines into groups: the User-agent lines
// before a rule head that rule's group.
func robotsGroups(lines []string) [][]string {
	var groups [][]string
	afterRule := true
	for _, l := range lines {
		isAgent := strings.HasPrefix(strings.ToLower(l), "user-agent")
		if (isAgent && afterRule) || len(groups) == 0 {
			groups = append(groups, nil)
		}
		groups[len(groups)-1] = append(groups[len(groups)-1], l)
		if isAgent {
			afterRule = false
		} else if !strings.HasPrefix(l, "#") {
			afterRule = true
		}
	}
	return groups
}

// dropRobotsRules removes the rule lines for which drop reports true and
// returns what is left plus the lines removed. Lines are grouped first (the
// User-agent lines before a rule head that rule's group), and a group left
// without any rule goes with its agents, so they never merge into the next
// group. A group that had no rules to begin with is kept.
func dropRobotsRules(lines []string, drop func(rule string) bool) (keep, dropped []string) {
	for _, g := range robotsGroups(lines) {
		var kept []string
		rules, removed := 0, 0
		for _, l := range g {
			if !strings.HasPrefix(l, "#") && !strings.HasPrefix(strings.ToLower(l), "user-agent") {
				if drop(l) {
					dropped = append(dropped, l)
					removed++
					continue
				}
				rules++
			}
			kept = append(kept, l)
		}
		if removed > 0 && rules == 0 {
			continue
		}
		keep = append(keep, kept...)
	}
	return keep, dropped
}

// dropAdminGroups removes the robots lines that name admin, with the groups
// they empty.
func dropAdminGroups(lines []string, admin string, res *SEOResult) []string {
	keep, dropped := dropRobotsRules(lines, func(l string) bool { return strings.Contains(strings.ToLower(l), admin) })
	for _, l := range dropped {
		res.NotMapped = append(res.NotMapped, "robots.txt line: "+l)
	}
	return keep
}
