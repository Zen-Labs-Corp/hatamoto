package permtext

import (
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func titles(s []Statement) []string {
	var out []string
	for _, x := range s {
		out = append(out, x.Title)
	}
	return out
}

func TestGroup(t *testing.T) {
	cases := []struct {
		name     string
		perms    []string
		runs     bool
		proposes bool
		want     []string
		kinds    []Kind
	}{
		{"none", nil, false, false, nil, nil},
		{"own notes collapse", []string{sdk.PermSettings, sdk.PermLog, sdk.PermKV, sdk.PermDB}, false, false,
			[]string{"Keep its own notes", "Write to the server log"}, []Kind{KindOK, KindOK}},
		{"network", []string{sdk.PermHTTPFetch}, false, false,
			[]string{"Call other web addresses it lists"}, []Kind{KindOK}},
		{"runs", []string{sdk.PermLog}, true, false,
			[]string{"Write to the server log", "Prepare pages, posts, images, menus and redirects for you to review"}, []Kind{KindOK, KindReview}},
		{"proposes", nil, true, true,
			[]string{"Prepare pages, posts, images, menus and redirects for you to review", "Suggest site-wide changes (site title, link structure, home page)"}, []Kind{KindReview, KindReview}},
		{"unknown stays raw", []string{"future.perm"}, false, false, []string{"future.perm"}, []Kind{KindOK}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g := Group(c.perms, c.runs, c.proposes)
			if got := titles(g.Can); !slices.Equal(got, c.want) {
				t.Fatalf("Can = %v, want %v", got, c.want)
			}
			for i, s := range g.Can {
				if s.Kind != c.kinds[i] {
					t.Errorf("Can[%d].Kind = %q, want %q", i, s.Kind, c.kinds[i])
				}
			}
			if len(g.Never) != 4 {
				t.Errorf("Never = %d items, want 4", len(g.Never))
			}
		})
	}
}

func TestGroupKeepsWarn(t *testing.T) {
	g := Group([]string{sdk.PermSiteScripts, sdk.PermDB}, false, false)
	if len(g.Can) != 2 || !g.Can[0].Warn || g.Can[1].Warn {
		t.Fatalf("warn flags wrong: %+v", g.Can)
	}
	if strings.HasPrefix(g.Can[0].Title, "WARNING") || strings.HasPrefix(g.Can[0].Sub, "WARNING") {
		t.Errorf("text keeps the prefix: %+v", g.Can[0])
	}
}

// A permission that reaches beyond the plugin's own data is never an "ok"
// sentence: the never list says plugins cannot run code on public pages, so a
// plugin that was granted that must show as something to review.
func TestGroupNeverShowsReachingPermissionsAsOK(t *testing.T) {
	for _, p := range []string{sdk.PermSiteScripts, sdk.PermHTTPFetchAny, sdk.PermBuilderIsland} {
		g := Group([]string{p}, false, false)
		if len(g.Can) != 1 || g.Can[0].Kind != KindReview || !g.Can[0].Warn || g.Can[0].Sub == "" {
			t.Errorf("%s: %+v, want one review statement with a warning and a detail line", p, g.Can)
		}
	}
	if g := Group([]string{sdk.PermSiteScripts}, false, false); !strings.Contains(g.Can[0].Title, "JavaScript on every public page") {
		t.Errorf("site.scripts title = %q", g.Can[0].Title)
	}
}

func TestNeverList(t *testing.T) {
	want := []string{
		"Change your live site directly",
		"Edit or delete pages you wrote",
		"Touch user accounts, passwords, email settings or your site address",
		"Run code on your public pages",
	}
	got := NeverList()
	if !slices.Equal(titles(got), want) {
		t.Fatalf("never = %v", titles(got))
	}
	for _, s := range got {
		if s.Kind != KindNo {
			t.Errorf("%q kind = %q", s.Title, s.Kind)
		}
	}
}

func TestNeverListDropsEditLineWhenFilterRequested(t *testing.T) {
	got := Group([]string{sdk.PermEntitiesFilter}, false, false)
	for _, s := range got.Never {
		if s.Title == "Edit or delete pages you wrote" {
			t.Errorf("never list contradicts the can list: %v", titles(got.Never))
		}
	}
	if len(got.Never) != 3 || got.Never[0].Title != "Change your live site directly" {
		t.Errorf("never = %v", titles(got.Never))
	}
	if len(got.Can) != 1 || got.Can[0].Kind != KindReview || got.Can[0].Title != "Review and change content as you save it" || !got.Can[0].Warn {
		t.Errorf("can = %+v", got.Can)
	}
}

func TestNeverListDropsLiveLineWhenWriteOrModerateRequested(t *testing.T) {
	for _, perm := range []string{sdk.PermEntitiesWriteOwn, sdk.PermCommentsModerate} {
		got := Group([]string{perm}, false, false).Never
		for _, s := range got {
			if s.Title == "Change your live site directly" {
				t.Errorf("%s: never list contradicts the can list: %v", perm, titles(got))
			}
		}
		if len(got) != 3 {
			t.Errorf("%s: never = %v", perm, titles(got))
		}
	}
	got := Group([]string{sdk.PermClientKey}, false, false).Never
	if len(got) != 4 || got[0].Title != "Change your live site directly" {
		t.Errorf("client.key: never = %v", titles(got))
	}
}

func TestGroupShowsContractPermissionsAsReview(t *testing.T) {
	for _, p := range []string{sdk.PermClientKey, sdk.PermEntitiesWriteOwn, sdk.PermCommentsModerate, sdk.PermCommentsIdentity, sdk.PermFormsFilesLink, sdk.PermMediaPrivate, sdk.PermAccessIdentity} {
		g := Group([]string{p}, false, false)
		if len(g.Can) != 1 || g.Can[0].Kind != KindReview || !g.Can[0].Warn {
			t.Errorf("%s: %+v, want one review statement with a warning", p, g.Can)
		}
	}
}

func TestNeverListDropsPublicCodeLineWhenCodeIsRequested(t *testing.T) {
	for _, perm := range []string{sdk.PermSiteScripts, sdk.PermBuilderIsland} {
		for _, s := range Group([]string{perm}, false, false).Never {
			if s.Title == "Run code on your public pages" {
				t.Errorf("%s: never list contradicts the can list", perm)
			}
		}
	}
	if got := Group([]string{sdk.PermKV}, false, false).Never; len(got) != 4 {
		t.Errorf("never = %v", titles(got))
	}
}
