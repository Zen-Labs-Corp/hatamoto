package wpimport

import "testing"

// A title the old site printed (REST) is the plugin's default on most pages.
// Only what the owner wrote is kept, and the site name is left to the new
// site so later changes of the separator or the name reach every page. When
// the new site has another name, every title is kept whole and exact, so the
// move changes no title.
func TestOwnTitle(t *testing.T) {
	t.Parallel()
	const site = "Tallowbrook Garden Care"
	rendered := func(title string) SEO {
		d := &Dump{Site: Site{Title: site}, Items: []Item{{SEO: SEO{Title: title}}}}
		markRenderedTitles(d)
		return d.Items[0].SEO
	}
	postTpl := []string{"A simple guide to mulch • Garden Tips • Tallowbrook Garden Care"}
	for _, tt := range []struct {
		name, item, sep string
		renamed         bool
		seo             SEO
		defaults        []string
		want            string
		exact           bool
	}{
		{"rendered default", "About Us", "•", false, rendered("About Us • Tallowbrook Garden Care"), nil, "", false},
		{"rendered default, other case", "About Us", "•", false, rendered("About Us • TALLOWBROOK GARDEN CARE"), nil, "", false},
		{"rendered owner title with the site name", "Lawn Mowing", "•", false, rendered("Lawn Mowing Service • Tallowbrook Garden Care"), nil, "Lawn Mowing Service", false},
		{"rendered owner title without the site name", "Home", "•", false, rendered("Garden Care and Lawn Mowing on the North Side"), nil, "Garden Care and Lawn Mowing on the North Side", true},
		{"rendered type template", "A simple guide to mulch", "•", false, rendered(postTpl[0]), postTpl, "", false},
		{"rendered type template unknown", "A simple guide to mulch", "•", false, rendered(postTpl[0]), nil, "A simple guide to mulch • Garden Tips", false},
		{"rendered with another separator than the new site's", "About Us", "|", false, rendered("About Us • Tallowbrook Garden Care"), nil, "About Us • Tallowbrook Garden Care", false},
		{"rendered, the new site has another name", "Lawn Mowing", "•", true, rendered("Lawn Mowing Service • Tallowbrook Garden Care"), nil, "Lawn Mowing Service • Tallowbrook Garden Care", true},
		{"rendered default, the new site has another name", "About Us", "|", true, rendered("About Us | Tallowbrook Garden Care"), []string{"About Us | Tallowbrook Garden Care"}, "About Us | Tallowbrook Garden Care", true},
		{"rendered owner title, the new site has another name", "Home", "•", true, rendered("Garden Care and Lawn Mowing on the North Side"), nil, "Garden Care and Lawn Mowing on the North Side", true},
		{"typed template, the new site has another name", "Lawn Mowing", "•", true, SEO{Title: "Lawn Mowing Service - Tallowbrook Garden Care"}, nil, "Lawn Mowing Service - Tallowbrook Garden Care", true},
		{"typed title without the site name (TSF), the new site has another name", "Lawn Mowing", "•", true, SEO{Title: "Lawn Mowing Service"}, nil, "Lawn Mowing Service", false},
		{"rendered site name first", "Lawns", "•", false, rendered("Tallowbrook Garden Care • Lawns"), nil, "Tallowbrook Garden Care • Lawns", false},
		{"rendered home template", "Home", "•", false, rendered("Tallowbrook Garden Care • Lawns and hedges"), []string{"Tallowbrook Garden Care • Lawns and hedges"}, "", false},
		{"typed template expanded with a dash", "Lawn Mowing", "•", false, SEO{Title: "Lawn Mowing Service - Tallowbrook Garden Care"}, nil, "Lawn Mowing Service", false},
		{"typed default template", "Team", "•", false, SEO{Title: "Team - Tallowbrook Garden Care"}, nil, "", false},
		{"typed exact", "Team", "•", false, SEO{Title: "Meet the crew", TitleExact: true}, nil, "Meet the crew", true},
		{"typed title without a site token (TSF)", "Lawn Mowing", "•", false, SEO{Title: "Lawn Mowing Service"}, nil, "Lawn Mowing Service", false},
		{"typed title equal to the item title", "Lawn Mowing", "•", false, SEO{Title: "Lawn Mowing"}, nil, "", false},
		{"empty", "X", "•", false, SEO{}, nil, "", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, exact := ownTitle(tt.seo, tt.item, site, tt.sep, tt.renamed, tt.defaults)
			if got != tt.want || exact != tt.exact {
				t.Fatalf("ownTitle(%q) = %q, %v; want %q, %v", tt.seo.Title, got, exact, tt.want, tt.exact)
			}
		})
	}
}

// "•" and "»" are separators the SEO settings offer: a title that ends with
// one and the site name carries the site name.
func TestMarkRenderedTitlesBulletSeparator(t *testing.T) {
	t.Parallel()
	d := &Dump{Site: Site{Title: "Tallowbrook Garden Care"}, Items: []Item{
		{SEO: SEO{Title: "About Us • Tallowbrook Garden Care"}},
		{SEO: SEO{Title: "About Us » Tallowbrook Garden Care"}},
		{SEO: SEO{Title: "Tallowbrook Garden Care • Lawns"}},
	}}
	markRenderedTitles(d)
	for i, it := range d.Items {
		if it.SEO.TitleExact {
			t.Errorf("item %d %q marked exact although it carries the site name", i, it.SEO.Title)
		}
	}
}
