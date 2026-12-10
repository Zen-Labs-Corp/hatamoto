package wpimport

import "testing"

func TestSEOFromMetaTitleExact(t *testing.T) {
	t.Parallel()
	site := Site{Title: "Old Site"}
	it := Item{Title: "Team"}
	for _, tt := range []struct {
		name string
		meta map[string]string
		want bool
	}{
		{"yoast plain", map[string]string{"_yoast_wpseo_title": "About Our Team"}, true},
		{"yoast sitename", map[string]string{"_yoast_wpseo_title": "%%title%% %%sep%% %%sitename%%"}, false},
		{"yoast title only", map[string]string{"_yoast_wpseo_title": "%%title%%"}, true},
		{"yoast description only", map[string]string{"_yoast_wpseo_metadesc": "d"}, false},
		{"rankmath sitename", map[string]string{"rank_math_title": "%title% %sep% %sitename%"}, false},
		{"rankmath plain", map[string]string{"rank_math_title": "Hello %title%"}, true},
		{"seopress sitetitle", map[string]string{"_seopress_titles_title": "X %%sitetitle%%"}, false},
		{"aioseo site_title", map[string]string{"_aioseo_title": "#post_title #separator_sa #site_title"}, false},
		{"aioseo unexpanded tag", map[string]string{"_aioseo_title": "#post_title"}, false},
		{"aioseo tag without underscore", map[string]string{"_aioseo_title": "Read #categories"}, false},
		{"aioseo permalink", map[string]string{"_aioseo_title": "#permalink"}, false},
		{"yoast hash word", map[string]string{"_yoast_wpseo_title": "Using #pragma_once"}, true},
		{"rankmath hash word", map[string]string{"rank_math_title": "Why #metoo matters"}, true},
		{"aioseo hex entity", map[string]string{"_aioseo_title": "A &#x2013; B"}, true},
		{"aioseo hex lower", map[string]string{"_aioseo_title": "Caf&#xe9; Menu"}, true},
		{"aioseo entity and tag", map[string]string{"_aioseo_title": "&#x2013; #post_title"}, false},
		{"aioseo tag at start", map[string]string{"_aioseo_title": "#post_title"}, false},
		{"aioseo plain", map[string]string{"_aioseo_title": "Just this"}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := seoFromMeta(tt.meta, site, it).TitleExact; got != tt.want {
				t.Fatalf("TitleExact = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestMarkRenderedTitles(t *testing.T) {
	t.Parallel()
	items := func() []Item {
		return []Item{{SEO: SEO{Title: "About Our Team"}}, {SEO: SEO{Title: "Team | old site"}}, {}}
	}
	d := &Dump{Site: Site{Title: "Old Site"}, Items: items()}
	markRenderedTitles(d)
	if !d.Items[0].SEO.TitleExact || d.Items[1].SEO.TitleExact || d.Items[2].SEO.TitleExact {
		t.Fatalf("flags: %v %v %v", d.Items[0].SEO.TitleExact, d.Items[1].SEO.TitleExact, d.Items[2].SEO.TitleExact)
	}
	d = &Dump{Site: Site{Title: "Old Site"}, Items: []Item{{SEO: SEO{Title: "Old Site | Team"}}, {SEO: SEO{Title: "team | OLD SITE"}}}}
	markRenderedTitles(d)
	if d.Items[0].SEO.TitleExact || d.Items[1].SEO.TitleExact {
		t.Fatal("prefixed or differently cased site name is not exact")
	}
	d = &Dump{Items: items()}
	markRenderedTitles(d)
	if d.Items[0].SEO.TitleExact {
		t.Fatal("no known site title: nothing is flagged")
	}
}

func TestMarkRenderedTitlesCommonSiteName(t *testing.T) {
	t.Parallel()
	d := &Dump{Site: Site{Title: "News"}, Items: []Item{
		{SEO: SEO{Title: "Latest News"}}, {SEO: SEO{Title: "Latest | News"}}, {SEO: SEO{Title: "News - Latest"}}, {SEO: SEO{Title: "News"}},
	}}
	markRenderedTitles(d)
	for i, want := range []bool{true, false, false, false} {
		if got := d.Items[i].SEO.TitleExact; got != want {
			t.Errorf("item %d (%q): exact = %v, want %v", i, d.Items[i].SEO.Title, got, want)
		}
	}
}

func TestPutSEOTitle(t *testing.T) {
	t.Parallel()
	a := map[string]any{}
	putSEOTitle(a, SEO{})
	putSEOTitle(a, SEO{TitleExact: true})
	if len(a) != 0 {
		t.Fatalf("empty title wrote %v", a)
	}
	putSEOTitle(a, SEO{Title: "T"})
	if a["meta_title"] != "T" || a["meta_title_exact"] != nil {
		t.Fatalf("plain: %v", a)
	}
	putSEOTitle(a, SEO{Title: "T", TitleExact: true})
	if a["meta_title_exact"] != true {
		t.Fatalf("exact: %v", a)
	}
}
