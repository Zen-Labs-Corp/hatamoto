package wpimport

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type designSite struct {
	blockTheme    bool
	noBlockField  bool   // WordPress < 6.3 leaves is_block_theme out
	supports      string // theme_supports body when the field is left out
	globalStyles  int    // status of the theme global styles route; 0 = serve the fixture
	routesHit     []string
	anonymousHits int
}

func (ds *designSite) handler(t *testing.T) http.Handler {
	theme := readDesignFixture(t, "block-theme/global-styles.json")
	user := readDesignFixture(t, "block-theme/user-styles.json")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		route := r.URL.Query().Get("rest_route")
		if route == "" {
			route = strings.TrimPrefix(r.URL.Path, "/wp-json")
		}
		ds.routesHit = append(ds.routesHit, route)
		if _, _, ok := r.BasicAuth(); !ok && strings.HasPrefix(route, "/wp/v2/") &&
			(strings.Contains(route, "settings") || strings.Contains(route, "themes") || strings.Contains(route, "global-styles")) {
			ds.anonymousHits++
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"code":"rest_forbidden"}`)
			return
		}
		switch {
		case route == "/" || route == "":
			fmt.Fprint(w, `{"name":"Site","url":"http://x","namespaces":["wp/v2"]}`)
		case route == "/wp/v2/types":
			fmt.Fprint(w, `{}`)
		case route == "/wp/v2/settings":
			fmt.Fprint(w, `{"title":"Site","language":"en_US","site_logo":"7","site_icon":8}`)
		case route == "/wp/v2/themes":
			if ds.noBlockField {
				fmt.Fprintf(w, `[{"stylesheet":"example-block","template":"example-block","name":{"raw":"Example Block","rendered":"Example Block"},"theme_supports":{%s}}]`, ds.supports)
				return
			}
			fmt.Fprintf(w, `[{"stylesheet":"example-block","template":"example-block","name":{"raw":"Example Block","rendered":"Example Block"},"is_block_theme":%v}]`, ds.blockTheme)
		case route == "/wp/v2/global-styles/themes/example-block":
			if ds.globalStyles != 0 {
				w.WriteHeader(ds.globalStyles)
				return
			}
			w.Write(append([]byte(nil), strings.Replace(string(theme), `"_links": {}`, `"_links": {"wp:user-global-styles":[{"href":"http://x/wp-json/wp/v2/global-styles/12"}]}`, 1)...))
		case route == "/wp/v2/global-styles/12":
			w.Write(user)
		case route == "/wp/v2/media/7":
			fmt.Fprint(w, `{"source_url":"http://x/uploads/logo.png","mime_type":"image/png"}`)
		case route == "/wp/v2/media/8":
			fmt.Fprint(w, `{"source_url":"http://x/uploads/icon.png","mime_type":"image/png"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
}

func loadDesignSite(t *testing.T, ds *designSite, authed bool) *Dump {
	t.Helper()
	srv := httptest.NewServer(ds.handler(t))
	t.Cleanup(srv.Close)
	opts := RESTOptions{ClientOptions: ClientOptions{URL: srv.URL, AllowPrivate: true, RatePerSec: 1000, Sleep: noSleep}}
	if authed {
		opts.User, opts.AppPassword = "admin", "abcd efgh"
	}
	src, err := NewRESTSource(opts)
	if err != nil {
		t.Fatal(err)
	}
	d, err := src.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func hasDesignWarning(d *Dump) bool {
	for _, w := range d.Warnings {
		if strings.HasPrefix(w, "design:") {
			return true
		}
	}
	return false
}

func TestRESTReadsTheDesign(t *testing.T) {
	d := loadDesignSite(t, &designSite{blockTheme: true}, true)
	in := d.Design
	if in == nil {
		t.Fatal("no design read with an application password")
	}
	if in.ThemeSlug != "example-block" || in.ThemeName != "Example Block" || !in.BlockTheme {
		t.Errorf("theme %+v", in)
	}
	if len(in.GlobalStyles) == 0 || len(in.UserStyles) == 0 {
		t.Errorf("global styles %d bytes, user styles %d bytes", len(in.GlobalStyles), len(in.UserStyles))
	}
	if in.LogoURL != "http://x/uploads/logo.png" || in.IconURL != "http://x/uploads/icon.png" || in.LogoMime != "image/png" {
		t.Errorf("logo %q icon %q", in.LogoURL, in.IconURL)
	}
	p, _, err := ProfileFromGlobalStyles(in.GlobalStyles, in.UserStyles)
	if err != nil || p.Colors.Primary != "#1e6fd9" {
		t.Errorf("the stored bodies must parse: %v %+v", err, p.Colors)
	}
	if hasDesignWarning(d) {
		t.Errorf("warnings: %v", d.Warnings)
	}
}

func TestRESTDesignNeedsTheApplicationPassword(t *testing.T) {
	ds := &designSite{blockTheme: true}
	d := loadDesignSite(t, ds, false)
	if d.Design != nil || hasDesignWarning(d) {
		t.Errorf("design %+v warnings %v", d.Design, d.Warnings)
	}
	for _, r := range ds.routesHit {
		if strings.Contains(r, "themes") || strings.Contains(r, "global-styles") {
			t.Errorf("anonymous call to %s", r)
		}
	}
}

func TestRESTClassicThemeWithoutGlobalStylesIsSilent(t *testing.T) {
	d := loadDesignSite(t, &designSite{blockTheme: false, globalStyles: http.StatusNotFound}, true)
	if d.Design == nil || len(d.Design.GlobalStyles) != 0 || d.Design.BlockTheme {
		t.Errorf("design %+v", d.Design)
	}
	if hasDesignWarning(d) {
		t.Errorf("a 404 on a classic theme is no warning: %v", d.Warnings)
	}
}

func TestRESTBlockThemeGlobalStylesFailureWarns(t *testing.T) {
	d := loadDesignSite(t, &designSite{blockTheme: true, globalStyles: http.StatusInternalServerError}, true)
	if !hasDesignWarning(d) {
		t.Errorf("a 500 on a block theme must warn: %v", d.Warnings)
	}
	if d.Design == nil || d.Design.LogoURL == "" {
		t.Errorf("the logo is still read: %+v", d.Design)
	}
}

// WordPress before 6.3 has no is_block_theme. A classic theme that ships a theme.json
// reports block-templates support too, so an absent field means classic and the
// global styles (which carry core's grey button) are not trusted.
func TestRESTThemeWithoutTheFieldIsClassic(t *testing.T) {
	for name, ds := range map[string]designSite{
		"nothing":             {noBlockField: true},
		"block-templates":     {noBlockField: true, supports: `"block-templates":true`},
		"editor palette":      {noBlockField: true, supports: `"editor-color-palette":[{"slug":"a"}]`},
		"block-templates 404": {noBlockField: true, supports: `"block-templates":true`, globalStyles: http.StatusNotFound},
	} {
		d := loadDesignSite(t, &ds, true)
		if d.Design == nil || d.Design.BlockTheme {
			t.Errorf("%s: design %+v, want a classic theme", name, d.Design)
		}
	}
}
