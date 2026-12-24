package admin

import (
	"regexp"
	"strings"
	"testing"
)

// The WordPress structure is preselected also when the post addresses cannot be
// a pattern (/archives/12): the pages and the blog page still keep theirs.
func TestImportOptionsPreselectTheWordPressStructure(t *testing.T) {
	g, f, ids := importRig(t)
	checked := regexp.MustCompile(`<input[^>]*name="patterns"[^>]*value="wordpress"[^>]*checked`)
	for _, permalink := range []string{"/%year%/%monthnum%/%postname%/", "/archives/%post_id%"} {
		rep := *f.runs[ids["scanned"]].Report
		if rep.Permalink = permalink; permalink == "/archives/%post_id%" {
			rep.PermalinkPattern, rep.PermalinkKept = "", false
		}
		f.runs[ids["scanned"]].Report = &rep
		body := g.do("GET", "/admin/settings/import/wordpress/"+ids["scanned"].String()+"/options", "owner-token", nil, nil).Body.String()
		if !checked.MatchString(body) {
			t.Errorf("%s: the WordPress structure is not preselected", permalink)
		}
		if posts := strings.Contains(body, "Posts move, and their old addresses redirect."); posts != (rep.PermalinkPattern == "") {
			t.Errorf("%s: says that posts move: %v", permalink, posts)
		}
	}
}
