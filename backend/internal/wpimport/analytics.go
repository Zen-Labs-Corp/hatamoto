package wpimport

import (
	"regexp"
	"sort"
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

// The patterns are anchored on the loader URL or the snippet call, so a bare
// "G-SHOCK" in body copy never matches.
var (
	gtmLoaderRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`(?i)googletagmanager\.com/(?:gtm\.js|ns\.html)\?id=(GTM-[A-Z0-9]{4,12})\b`)
	})
	gtmSnippetRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`(?i)['"]dataLayer['"]\s*,\s*['"](GTM-[A-Z0-9]{4,12})['"]`)
	})
	gtagLoaderRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`(?i)googletagmanager\.com/gtag/js\?id=((?:G|GT)-[A-Z0-9]{4,16})\b`)
	})
	gtagConfigRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`(?i)gtag\(\s*['"]config['"]\s*,\s*['"]((?:G|GT)-[A-Z0-9]{4,16})['"]`)
	})
)

const maxAnalyticsTags = 10

// scanAnalytics returns the GTM containers and GA4 tags a page loads, first
// seen first, each once, validated against the Settings > Tracking vendor.
func scanAnalytics(body []byte) []AnalyticsTag {
	type hit struct {
		pos int
		tag AnalyticsTag
	}
	var hits []hit
	for _, p := range []struct {
		kind string
		re   *regexp.Regexp
	}{
		{"gtm", gtmLoaderRe()}, {"gtm", gtmSnippetRe()},
		{"ga4", gtagLoaderRe()}, {"ga4", gtagConfigRe()},
	} {
		v, ok := tags.ByID(p.kind)
		if !ok {
			continue
		}
		for _, m := range p.re.FindAllSubmatchIndex(body, -1) {
			id := v.NormalizeID(string(body[m[2]:m[3]]))
			if v.ValidID(id) {
				hits = append(hits, hit{m[0], AnalyticsTag{Kind: p.kind, ID: id}})
			}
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
