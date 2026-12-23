package server

import (
	"context"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"hatamoto.dev/core/internal/render"
)

// hostsEngine is a page renderer whose theme lists font and style hosts.
type hostsEngine struct {
	pageRenderer
	strict      bool
	style, font []string
}

func (e hostsEngine) StrictScripts() bool { return e.strict }

func (e hostsEngine) ThemeCSPHosts() (style, font []string) { return e.style, e.font }

func TestThemeCSPHostsInPublicPolicy(t *testing.T) {
	t.Parallel()
	style := []string{"https://fonts.googleapis.com"}
	font := []string{"https://fonts.gstatic.com"}
	for name, strict := range map[string]bool{"plain": false, "strict": true} {
		base := renderCSP
		if strict {
			base = renderCSPStrict
		}
		got := (&renderHandlers{engine: hostsEngine{strict: strict, style: style, font: font}}).csp()
		if !strings.Contains(got, "font-src 'self' https://fonts.gstatic.com;") {
			t.Errorf("%s: font-src: %q", name, directive(got, "font-src"))
		}
		if !strings.Contains(got, "style-src 'self' 'unsafe-inline' https://fonts.googleapis.com;") {
			t.Errorf("%s: style-src: %q", name, directive(got, "style-src"))
		}
		for _, d := range []string{"script-src", "connect-src", "img-src", "frame-src", "form-action"} {
			if directive(got, d) != directive(base, d) {
				t.Errorf("%s: %s = %q, want %q", name, d, directive(got, d), directive(base, d))
			}
		}
	}
	got := (&renderHandlers{engine: hostsEngine{strict: true, font: font}}).csp()
	if !strings.Contains(got, "script-src 'self' 'inline-speculation-rules';") || !strings.Contains(got, "connect-src 'self';") {
		t.Errorf("strict + hosts policy: %q", got)
	}
}

// Themes without hosts keep the previous header byte for byte.
func TestThemeCSPHostsAbsentKeepsPolicy(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		engine pageRenderer
		want   string
	}{
		"no interface": {pageRenderer(nil), renderCSP},
		"strict only":  {strictEngine{}, renderCSPStrict},
		"nil lists":    {hostsEngine{}, renderCSP},
		"nil strict":   {hostsEngine{strict: true}, renderCSPStrict},
	} {
		if got := (&renderHandlers{engine: tc.engine}).csp(); got != tc.want {
			t.Errorf("%s: csp = %q, want %q", name, got, tc.want)
		}
	}
}

func TestThemeCSPHostsEndToEnd(t *testing.T) {
	f := newRenderFixture(t)
	f.next = okPage("About")
	manifest := `{"name":"fonts","csp":{"strictScripts":true,"fontHosts":["fonts.gstatic.com"],"styleHosts":["fonts.googleapis.com"]}}`
	engine, err := render.New(render.Options{Layers: []fs.FS{fstest.MapFS{"theme.json": {Data: []byte(manifest)}}}})
	if err != nil {
		t.Fatal(err)
	}
	f.h.engine = engine
	extras := cspExtras{Style: []string{"https://fonts.googleapis.com"}, Font: []string{"https://fonts.gstatic.com"}}
	want := cspWithExtras(renderCSPStrict, extras)
	if got := f.get("/about").Header().Get("Content-Security-Policy-Report-Only"); got != want {
		t.Errorf("CSP = %q\nwant %q", got, want)
	}

	f.h.cspExtras = func(context.Context) cspExtras { return cspExtras{Font: []string{"https://fonts.gstatic.com"}} }
	got := f.get("/about").Header().Get("Content-Security-Policy-Report-Only")
	if n := strings.Count(got, "https://fonts.gstatic.com"); n != 1 {
		t.Errorf("font host appears %d times: %q", n, got)
	}
}

func TestThemeCSPHostsStaticPageHeaders(t *testing.T) {
	t.Parallel()
	s := headerServer(true, false, false)
	s.renderHandlers = &renderHandlers{engine: hostsEngine{font: []string{"https://fonts.gstatic.com"}}}
	csp := headerValue(s.staticPageHeaders(context.Background(), ""), "Content-Security-Policy")
	if !strings.Contains(directive(csp, "font-src"), "https://fonts.gstatic.com") {
		t.Errorf("static font-src = %q", directive(csp, "font-src"))
	}
}
