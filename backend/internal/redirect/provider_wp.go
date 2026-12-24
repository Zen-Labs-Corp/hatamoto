package redirect

import (
	"context"
	"regexp"
	"strconv"
	"strings"
)

var (
	reNumeric   = regexp.MustCompile(`^\d+$`)
	reYear      = regexp.MustCompile(`^\d{4}$`)
	reMonthDay  = regexp.MustCompile(`^\d{1,2}$`)
	wpStrayDirs = map[string]bool{
		"wp-json": true, "wp-admin": true, "wp-content": true, "wp-login.php": true,
	}
)

func segments(path string) []string {
	out := []string{}
	for s := range strings.SplitSeq(strings.TrimRight(path, "/"), "/") {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// WPPatternsProvider serves the generic WordPress URL families that are
// shapes rather than literal paths: dated permalinks, taxonomy archives,
// feeds and stray wp-* directories.
//
// The provider only answers while the site setting legacy_wp_redirects is on
// (see docs/REDIRECTS.md). Site-specific renames and retired sections are DB
// redirect rules, not code.
//
// Taxonomy archives (/author, /category, /tag) are native routes, so they are
// not handled here; their WordPress page numbers and feeds are (/category/news/
// page/2 and /category/news/feed go to /category/news). Targets point at the
// site's post archive and post URL (see WithTargets); without it they are /blog
// and /blog/{slug}.
type WPPatternsProvider struct {
	enabled func(ctx context.Context) bool
	targets func(ctx context.Context) PostTargets
}

// PostTargets are where legacy WordPress URLs land: the post archive path and
// a function giving a post's canonical path, "" when the slug alone does not
// say it (dated post URLs).
type PostTargets struct {
	Archive string
	Post    func(slug string) string
	// Public formats a target path for the Location header (the trailing
	// slash setting); nil leaves it as it is.
	Public func(path string) string
	// Taken reports whether a published page answers at a one-segment path
	// such as /2020. A year archive is only redirected when it is not: the
	// provider runs before pages are looked up. nil counts every such path as
	// taken.
	Taken func(ctx context.Context, path string) bool
}

// WithTargets sets the lookup of the site's post archive and post URLs.
func (p *WPPatternsProvider) WithTargets(t func(ctx context.Context) PostTargets) *WPPatternsProvider {
	p.targets = t
	return p
}

// NewWPPatternsProvider builds the provider. enabled reports the
// legacy_wp_redirects setting; nil means always on.
func NewWPPatternsProvider(enabled func(ctx context.Context) bool) *WPPatternsProvider {
	return &WPPatternsProvider{enabled: enabled}
}

func (p *WPPatternsProvider) Name() string  { return "WPPatterns" }
func (p *WPPatternsProvider) Priority() int { return PriorityWPPatterns }

func (p *WPPatternsProvider) Resolve(ctx context.Context, path string) (*Match, string) {
	if p.enabled != nil && !p.enabled(ctx) {
		return nil, ""
	}
	parts := segments(path)
	if len(parts) == 0 {
		return nil, ""
	}
	t := PostTargets{Archive: "/blog", Post: func(slug string) string { return "/blog/" + slug }}
	if p.targets != nil {
		if got := p.targets(ctx); got.Post != nil {
			t = got
		}
	}
	public := func(target string) string {
		if t.Public != nil {
			return t.Public(target)
		}
		return target
	}
	to := func(target, rule string) (*Match, string) {
		return &Match{Target: public(target), Status: 301, Rule: rule}, "exact"
	}
	blog := func(rule string) (*Match, string) {
		if t.Archive == "" { // no page lists the posts: a plain 404 beats a redirect to one
			return nil, ""
		}
		return to(t.Archive, rule)
	}

	// 1. WordPress root pagination /page/N
	if parts[0] == "page" && len(parts) > 1 && reNumeric.MatchString(parts[1]) {
		return blog("wp-root-pagination")
	}
	// 2. the site feed goes to the site's own feed, so readers and podcast apps
	// that subscribed to it keep getting posts; there is no comments feed
	if parts[0] == "feed" {
		target := "/feed.xml"
		if len(parts) > 1 && parts[1] == "atom" {
			target = "/atom.xml"
		}
		return &Match{Target: target, Status: 301, Rule: "wp-feed"}, "exact"
	}
	if parts[0] == "comments" && len(parts) > 1 && parts[1] == "feed" {
		return blog("wp-feed")
	}
	// 3. stray wp-* directories
	if wpStrayDirs[parts[0]] {
		return blog("wp-stray-dir")
	}
	// 4. date archives /YYYY/MM and /YYYY/MM/DD: Hatamoto has none, the post
	// archive lists the same posts by date. A lone /YYYY is a year archive only
	// when no page has that name.
	if dateArchive(parts) {
		return blog("wp-date-archive")
	}
	if len(parts) == 1 && reYear.MatchString(parts[0]) && t.Taken != nil && !t.Taken(ctx, "/"+parts[0]) {
		return blog("wp-date-archive")
	}
	// 5. the page numbers and feeds WordPress adds to any archive or post:
	// /category/news/page/2, /blog/page/3, /category/news/feed,
	// /some-post/feed. Hatamoto numbers its pages with ?page=, and the sizes
	// differ, so the visitor lands on the first page.
	if rest, ok := cutPagedOrFeed(parts); ok {
		base := "/" + strings.Join(rest, "/")
		if m, _ := p.Resolve(ctx, base); m != nil {
			return m, "exact" // the page numbers of a date archive or a feed of one: one hop
		}
		return to(base, "wp-archive-page")
	}
	// 6. dated permalinks /YYYY/MM/slug and /YYYY/MM/DD/slug
	if len(parts) >= 3 && reYear.MatchString(parts[0]) && reMonthDay.MatchString(parts[1]) {
		var slug string
		if len(parts) == 3 {
			slug = parts[2]
		} else if len(parts) >= 4 && reMonthDay.MatchString(parts[2]) {
			slug = parts[3]
		}
		// The site kept its dated permalinks: this is the post's own address.
		if slug != "" && t.Post(slug) == "" {
			slug = ""
		}
		if slug != "" {
			return &Match{Target: public(t.Post(slug)), Status: 301, Rule: "wp-dated-permalink"}, "exact"
		}
	}
	return nil, ""
}

// dateArchive reports whether parts are a WordPress month or day archive:
// /YYYY/MM or /YYYY/MM/DD, with a month and day that exist.
func dateArchive(parts []string) bool {
	if len(parts) < 2 || len(parts) > 3 || !reYear.MatchString(parts[0]) {
		return false
	}
	if !inRange(parts[1], 1, 12) {
		return false
	}
	return len(parts) == 2 || inRange(parts[2], 1, 31)
}

// inRange reports whether s is a one or two digit number in [lo, hi].
func inRange(s string, lo, hi int) bool {
	if !reMonthDay.MatchString(s) {
		return false
	}
	n, err := strconv.Atoi(s)
	return err == nil && n >= lo && n <= hi
}

// wpFeedKinds are the feed types WordPress serves after /feed.
var wpFeedKinds = map[string]bool{"rss": true, "rss2": true, "atom": true, "rdf": true}

// cutPagedOrFeed strips a trailing /page/N or /feed (/feed/rss2 and the like)
// from an address that has something before it, and returns what is left.
func cutPagedOrFeed(parts []string) ([]string, bool) {
	n := len(parts)
	switch {
	case n >= 3 && parts[n-2] == "page" && reNumeric.MatchString(parts[n-1]):
		return parts[:n-2], true
	case n >= 2 && parts[n-1] == "feed":
		return parts[:n-1], true
	case n >= 3 && parts[n-2] == "feed" && wpFeedKinds[parts[n-1]]:
		return parts[:n-2], true
	}
	return nil, false
}
