package wpimport

import (
	"regexp"
	"sort"
	"strings"
	"sync"

	"hatamoto.dev/core/internal/tags"
)

// AnalyticsTag is a tracking ID found on the old site: Kind is the
// Settings > Tracking vendor ("gtm", "ga4").
type AnalyticsTag struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// AnalyticsResult is what the import says about the old site's tracking. A nil
// result means the site was read and nothing was found.
type AnalyticsResult struct {
	Tags      []AnalyticsTag `json:"tags,omitempty"`
	Unchecked bool           `json:"unchecked,omitzero"` // the old site's pages were not read
}

// Loader URLs count only as the value of a src (or data-*src) attribute inside a real tag and
// snippet calls only inside <script> bodies, so a tag shown as text (a code
// block in a tutorial, escaped or not) and a bare "G-SHOCK" never match.
var (
	gtmLoaderRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`(?i)<[a-z][^<>]*?\s(?:src|data-[a-z-]*src)\s*=\s*["']?(?:https?:)?//[a-z0-9.-]*googletagmanager\.com/(?:gtm\.js|ns\.html)\?id=(GTM-[A-Z0-9]{4,12})\b`)
	})
	gtmSnippetRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`(?i)['"]dataLayer['"]\s*,\s*['"](GTM-[A-Z0-9]{4,12})['"]`)
	})
	gtagLoaderRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`(?i)<[a-z][^<>]*?\s(?:src|data-[a-z-]*src)\s*=\s*["']?(?:https?:)?//[a-z0-9.-]*googletagmanager\.com/gtag/js\?id=((?:G|GT)-[A-Z0-9]{4,16})\b`)
	})
	gtagConfigRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`(?i)gtag\(\s*['"]config['"]\s*,\s*['"]((?:G|GT)-[A-Z0-9]{4,16})['"]`)
	})
)

// scriptRe finds <script> elements; group 1 is the body.
var scriptRe = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`(?is)<script\b[^>]*>(.*?)</script\s*>`)
})

const maxAnalyticsTags = 10

// isPlaceholder reports an ID whose part after the prefix is only X, like the
// G-XXXXXXXXXX of a tutorial.
func isPlaceholder(id string) bool {
	_, rest, _ := strings.Cut(id, "-")
	return rest != "" && strings.Trim(rest, "Xx") == ""
}

// scanAnalytics returns the GTM containers and GA4 tags a page loads, first
// seen first, each once, validated against the Settings > Tracking vendor.
func scanAnalytics(body []byte) []AnalyticsTag {
	type hit struct {
		pos int
		tag AnalyticsTag
	}
	var hits []hit
	for _, p := range []struct {
		kind     string
		re       *regexp.Regexp
		inScript bool
	}{
		{"gtm", gtmLoaderRe(), false}, {"gtm", gtmSnippetRe(), true},
		{"ga4", gtagLoaderRe(), false}, {"ga4", gtagConfigRe(), true},
	} {
		v, ok := tags.ByID(p.kind)
		if !ok {
			continue
		}
		add := func(text []byte, base int) {
			for _, m := range p.re.FindAllSubmatchIndex(text, -1) {
				id := v.NormalizeID(string(text[m[2]:m[3]]))
				if v.ValidID(id) && !isPlaceholder(id) {
					hits = append(hits, hit{base + m[0], AnalyticsTag{Kind: p.kind, ID: id}})
				}
			}
		}
		if !p.inScript {
			add(body, 0)
			continue
		}
		for _, s := range scriptRe().FindAllSubmatchIndex(body, -1) {
			add(body[s[2]:s[3]], s[2])
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].pos < hits[j].pos })
	var out []AnalyticsTag
	for _, h := range hits {
		out = mergeAnalytics(out, []AnalyticsTag{h.tag})
	}
	return out
}

// mergeAnalytics appends the tags of b that a does not hold yet, up to the cap.
func mergeAnalytics(a, b []AnalyticsTag) []AnalyticsTag {
	for _, t := range b {
		if len(a) >= maxAnalyticsTags {
			break
		}
		dup := false
		for _, x := range a {
			if x == t {
				dup = true
				break
			}
		}
		if !dup {
			a = append(a, t)
		}
	}
	return a
}

// AnalyticsLabel is the vendor's name in Settings > Tracking; kind when unknown.
func AnalyticsLabel(kind string) string {
	if v, ok := tags.ByID(kind); ok && v.Label != "" {
		return v.Label
	}
	return kind
}
