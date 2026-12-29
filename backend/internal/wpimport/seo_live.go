package wpimport

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/seo"
)

// seoLive is what the site's public pages reveal about its SEO setup.
type seoLive struct {
	Plugin                string
	SiteName, TwitterSite string
	Verification          map[string]string // google|bing|yandex|baidu|pinterest|facebook
	OrgName, OrgLogo      string
	SameAs                []string
	Separator             string
	HomeTitle, PostTitle  string
	SiteTitle             string
	RobotsExtra           []string
	// HomeRobots is the home page's robots meta ("index, follow, max-image-preview:large").
	HomeRobots  string
	Noindex     map[string]bool
	Discouraged bool // the source asks search engines to stay away (staging or "discourage" setting)
	// Analytics are the GTM and GA4 ids the home page and the sample post load.
	Analytics []AnalyticsTag
	HomeRead  bool // the home page was fetched
	Warnings  []string
}

// headSettings is the SEO-relevant content of one page's <head>.
type headSettings struct {
	Plugin, Title, SiteName, TwitterSite string
	Verification                         map[string]string
	OrgName, OrgLogo                     string
	SameAs                               []string
	Noindex                              bool
	Robots                               string // the robots meta content
}

var (
	htmlCommentRe = regexp.MustCompile(`(?s)<!--(.*?)-->`)
	ldJSONRe      = regexp.MustCompile(`(?is)<script[^>]*type=["']application/ld\+json["'][^>]*>(.*?)</script>`)
	pluginNames   = []string{"The SEO Framework", "Yoast SEO", "Rank Math", "All in One SEO", "SEOPress"}
	verifyMetas   = map[string]string{
		"google-site-verification":     "google",
		"msvalidate.01":                "bing",
		"yandex-verification":          "yandex",
		"baidu-site-verification":      "baidu",
		"p:domain_verify":              "pinterest",
		"facebook-domain-verification": "facebook",
	}
)

// parseHeadSettings reads the head of page (up to </head>).
func parseHeadSettings(page []byte) headSettings {
	s := string(page)
	if i := strings.Index(strings.ToLower(s), "</head>"); i >= 0 {
		s = s[:i]
	}
	out := headSettings{Verification: map[string]string{}}
	if m := titleRe().FindStringSubmatch(s); m != nil {
		out.Title = strings.TrimSpace(html.UnescapeString(m[1]))
	}
	for _, m := range htmlCommentRe.FindAllStringSubmatch(s, -1) {
		for _, n := range pluginNames {
			if out.Plugin == "" && strings.Contains(strings.ToLower(m[1]), strings.ToLower(n)) {
				out.Plugin = n
			}
		}
	}
	for _, tag := range metaTagRe().FindAllString(s, -1) {
		a := attrsOf(tag)
		name, content := strings.ToLower(a["name"]), strings.TrimSpace(a["content"])
		switch {
		case strings.EqualFold(a["property"], "og:site_name"):
			out.SiteName = content
		case name == "twitter:site":
			out.TwitterSite = content
		case name == "robots":
			out.Noindex = out.Noindex || strings.Contains(strings.ToLower(content), "noindex")
			if out.Robots != "" {
				content = out.Robots + ", " + content
			}
			out.Robots = content
		case verifyMetas[name] != "" && content != "":
			out.Verification[verifyMetas[name]] = content
		case a["property"] != "" && verifyMetas[strings.ToLower(a["property"])] != "" && content != "":
			out.Verification[verifyMetas[strings.ToLower(a["property"])]] = content
		}
	}
	for _, m := range ldJSONRe.FindAllStringSubmatch(s, -1) {
		var v any
		if jsonx.Unmarshal([]byte(strings.TrimSpace(m[1])), &v, remoteOpts) != nil {
			continue
		}
		findOrganization(v, &out)
	}
	return out
}

func findOrganization(v any, out *headSettings) {
	switch t := v.(type) {
	case []any:
		for _, e := range t {
			findOrganization(e, out)
		}
	case map[string]any:
		if g, ok := t["@graph"]; ok {
			findOrganization(g, out)
		}
		if out.OrgName != "" || !hasType(t["@type"], "Organization") {
			return
		}
		out.OrgName, _ = t["name"].(string)
		switch l := t["logo"].(type) {
		case string:
			out.OrgLogo = l
		case map[string]any:
			out.OrgLogo, _ = l["url"].(string)
		}
		switch sa := t["sameAs"].(type) {
		case string:
			out.SameAs = []string{sa}
		case []any:
			for _, e := range sa {
				if str, ok := e.(string); ok && str != "" {
					out.SameAs = append(out.SameAs, str)
				}
			}
		}
	}
}

func hasType(t any, want string) bool {
	switch v := t.(type) {
	case string:
		return v == want
	case []any:
		for _, e := range v {
			if s, ok := e.(string); ok && s == want {
				return true
			}
		}
	}
	return false
}

// readSEOLive fetches the home page, one post, one archive and robots.txt from the site's own host. Failures become Warnings.
func readSEOLive(ctx context.Context, c *Client, home string, postURL, archiveURL string) *seoLive {
	live := &seoLive{Verification: map[string]string{}, Noindex: map[string]bool{}}
	fetch := func(u string) ([]byte, bool) {
		pu, err := url.Parse(u)
		if err != nil || u == "" || !sameOrigin(pu, c.Base) {
			return nil, false
		}
		body, _, final, err := c.doFinal(ctx, u, 2<<20)
		var he *HTTPError
		if err != nil && strings.HasSuffix(pu.Path, "/robots.txt") && errors.As(err, &he) && (he.Status == http.StatusNotFound || he.Status == http.StatusGone) {
			return nil, false // no robots.txt: nothing to carry over, and nothing to warn about
		}
		if err != nil {
			live.Warnings = append(live.Warnings, fmt.Sprintf("SEO live read: %v", err))
			return nil, false
		}
		if !sameOrigin(final, c.Base) {
			live.Warnings = append(live.Warnings, fmt.Sprintf("SEO live read: %s redirected to another site and was skipped", u))
			return nil, false
		}
		return body, true
	}
	if body, ok := fetch(home); ok {
		live.HomeRead = true
		live.Analytics = scanAnalytics(body)
		h := parseHeadSettings(body)
		live.Plugin, live.SiteName, live.TwitterSite, live.HomeTitle = h.Plugin, h.SiteName, h.TwitterSite, h.Title
		live.OrgName, live.OrgLogo, live.SameAs = h.OrgName, h.OrgLogo, h.SameAs
		live.Discouraged = h.Noindex
		live.HomeRobots = h.Robots
		for k, v := range h.Verification {
			live.Verification[k] = v
		}
	}
	if body, ok := fetch(postURL); ok {
		live.Analytics = mergeAnalytics(live.Analytics, scanAnalytics(body))
		h := parseHeadSettings(body)
		live.PostTitle = h.Title
		if live.Plugin == "" {
			live.Plugin = h.Plugin
		}
	}
	if body, ok := fetch(archiveURL); ok && parseHeadSettings(body).Noindex {
		live.Noindex["archive"] = true
	}
	live.SiteTitle = live.SiteName
	if live.SiteTitle == "" {
		live.SiteTitle = live.HomeTitle
	}
	live.Separator = inferSeparator(live.PostTitle, live.SiteTitle)

	if body, ok := fetch(c.Base.Scheme + "://" + c.Base.Host + "/robots.txt"); ok {
		live.RobotsExtra = robotsExtra(string(body))
		live.Discouraged = live.Discouraged || robotsDisallowsAll(string(body))
	}
	if live.Discouraged {
		live.Warnings = append(live.Warnings, "SEO live read: the source site discourages search engines; its robots.txt lines and archive noindex were not imported")
	}
	return live
}

// robotsDisallowsAll reports a bare "Disallow: /" in a group addressed to "*",
// which is what WordPress serves while "Discourage search engines" is on.
// Consecutive User-agent lines form one group; a block aimed at one named
// crawler (GPTBot and the like) does not discourage indexing.
func robotsDisallowsAll(body string) bool {
	star, prevAgent := false, false
	for _, raw := range strings.Split(body, "\n") {
		line := strings.TrimSpace(raw)
		k, v, ok := strings.Cut(line, ":")
		if !ok || strings.HasPrefix(line, "#") {
			continue
		}
		v, _, _ = strings.Cut(v, "#")
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		if k == "user-agent" {
			if !prevAgent {
				star = false
			}
			star = star || v == "*"
			prevAgent = true
			continue
		}
		prevAgent = false
		if star && k == "disallow" && v == "/" {
			return true
		}
	}
	return false
}

func inferSeparator(postTitle, siteTitle string) string {
	if postTitle == "" || siteTitle == "" || !strings.HasSuffix(postTitle, siteTitle) {
		return ""
	}
	head := strings.TrimSuffix(postTitle, siteTitle)
	if !strings.HasSuffix(head, " ") {
		return ""
	}
	fields := strings.Fields(head)
	if len(fields) == 0 {
		return ""
	}
	sep := fields[len(fields)-1]
	for _, s := range seo.Separators {
		if s == sep {
			return s
		}
	}
	return ""
}

// sameOrigin reports whether u is on the same site and port as base. A host and
// its www. variant are the same site, and two URLs without an explicit port
// match, so an http to https upgrade is accepted.
func sameOrigin(u, base *url.URL) bool {
	return u != nil && bareHost(u.Hostname()) == bareHost(base.Hostname()) && u.Port() == base.Port()
}

func bareHost(h string) string { return strings.TrimPrefix(strings.ToLower(h), "www.") }

// seoBlockMarker matches the comments an SEO plugin wraps its robots.txt block
// in ("# START <PLUGIN> BLOCK" ... "# END <PLUGIN> BLOCK").
var seoBlockMarker = regexp.MustCompile(`(?i)^#\s*(start|begin|end)\b.*\bblock\b`)

// dropAllowAllGroups drops a group whose agents are all "*" and whose only
// rules are empty Disallow lines: it allows everything, as the built-in group
// does. A named agent's allow-all group and a mixed group are kept.
func dropAllowAllGroups(lines []string) []string {
	var keep []string
	for _, g := range robotsGroups(lines) {
		allowAll, rules := true, 0
		for _, l := range g {
			if strings.HasPrefix(l, "#") {
				continue
			}
			k, v, _ := strings.Cut(l, ":")
			k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
			switch {
			case k == "user-agent":
				allowAll = allowAll && v == "*"
			case k == "disallow" && v == "":
				rules++
			default:
				allowAll = false
			}
		}
		if !(allowAll && rules > 0) {
			keep = append(keep, g...)
		}
	}
	return keep
}

// robotsExtra returns the non-default robots.txt lines, or nil when anything
// other than plain crawl directives is present.
func robotsExtra(body string) []string {
	var out []string
	inBlock := false
	for _, raw := range strings.Split(body, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			if m := seoBlockMarker.FindStringSubmatch(line); m != nil {
				inBlock = !strings.EqualFold(m[1], "end")
				continue
			}
			if !inBlock {
				out = append(out, line)
			}
			continue
		}
		k, _, ok := strings.Cut(line, ":")
		if !ok {
			return nil
		}
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "sitemap":
			continue
		case "user-agent", "allow", "disallow", "crawl-delay":
		default:
			return nil
		}
		out = append(out, line)
	}
	kept, _ := dropRobotsRules(out, func(l string) bool {
		return strings.Contains(l, "/wp-admin/") || strings.Contains(l, "admin-ajax")
	})
	kept = dropAllowAllGroups(kept)
	for _, l := range kept {
		if !strings.HasPrefix(l, "#") && !strings.HasPrefix(strings.ToLower(l), "user-agent") {
			return kept
		}
	}
	return nil
}
