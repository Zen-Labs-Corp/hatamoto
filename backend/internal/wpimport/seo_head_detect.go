package wpimport

import "context"

// headSEOPlugin names the SEO plugin from the comment it writes into the home
// page's <head> ("The SEO Framework by Sybre Waaijer", "This site is
// optimized with the Yoast SEO plugin"), as a plugin key, or "" when the page
// names none or cannot be read.
func (s *RESTSource) headSEOPlugin(ctx context.Context) string {
	body, _, err := s.c.Do(ctx, s.c.Base.String()+"/", 2<<20)
	if err != nil {
		return ""
	}
	if name := parseHeadSettings(body).Plugin; name != "" {
		return pluginKey(name)
	}
	return ""
}
