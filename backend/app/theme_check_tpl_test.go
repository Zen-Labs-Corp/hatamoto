package app

import (
	"slices"
	"testing"
)

func runTplCase(t *testing.T, files map[string]string, want []string) {
	t.Helper()
	in := map[string][]byte{}
	for k, v := range files {
		in[k] = []byte(v)
	}
	if got := themeTemplateWarnings(in); !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestThemeTemplateWarnings(t *testing.T) {
	const (
		notBundled = ": not bundled; only assets/css/*.css and assets/css/sections/*.css are. Move it to assets/css/."
		rangeHead  = "range over a query result; a query returns {Items, Total, Page, Pages, Limit}. "
		dynTail    = " is escaped as text, not rendered as an element. Use `{{heading $level .Content.title}}`."
	)
	t.Run("stray_css", func(t *testing.T) {
		for name, c := range map[string]struct {
			files map[string]string
			want  []string
		}{
			"outside assets":    {map[string]string{"styles/site.css": "a{}"}, []string{"styles/site.css" + notBundled}},
			"assets root":       {map[string]string{"assets/site.css": "a{}"}, []string{"assets/site.css" + notBundled}},
			"deep subfolder":    {map[string]string{"assets/css/x/y.css": "a{}"}, []string{"assets/css/x/y.css" + notBundled}},
			"bundled":           {map[string]string{"assets/css/a.css": "a{}", "assets/css/base.css": "a{}", "assets/css/sections/b.css": "a{}"}, nil},
			"hand-linked":       {map[string]string{"assets/comments.css": "a{}", "partials/blog.html": `<link href="/theme/assets/comments.css">`}, nil},
			"outside, linked":   {map[string]string{"styles/site.css": "a{}", "layouts/base.html": `<link href="styles/site.css">`}, []string{"styles/site.css" + notBundled}},
			"linked other file": {map[string]string{"assets/site.css": "a{}", "layouts/base.html": `<link href="/theme/assets/other.css">`}, []string{"assets/site.css" + notBundled}},
		} {
			t.Run(name, func(t *testing.T) { runTplCase(t, c.files, c.want) })
		}
	})
	t.Run("range_query", func(t *testing.T) {
		for name, c := range map[string]struct {
			files map[string]string
			want  []string
		}{
			"declared":    {map[string]string{"sections/a.html": `{{$r := query (dict "schema" "x")}}` + "\n" + `{{range $r}}{{end}}`}, []string{"sections/a.html:2: " + rangeHead + "Use `range $r.Items`."}},
			"assigned":    {map[string]string{"sections/a.html": `{{$r = query (dict)}}{{range $i, $x := $r}}{{end}}`}, []string{"sections/a.html:1: " + rangeHead + "Use `range $r.Items`."}},
			"trim":        {map[string]string{"a.html": `{{$r := query (dict)}}{{- range $r -}}{{end}}`}, []string{"a.html:1: " + rangeHead + "Use `range $r.Items`."}},
			"direct":      {map[string]string{"a.html": `{{range query (dict "schema" "x")}}{{end}}`}, []string{"a.html:1: " + rangeHead + "Assign it first: `{{$r := query ...}}{{range $r.Items}}`."}},
			"items":       {map[string]string{"a.html": `{{$r := query (dict)}}{{range $r.Items}}{{end}}`}, nil},
			"not a query": {map[string]string{"a.html": `{{$r := list 1 2}}{{range $r}}{{end}}`}, nil},
			"comment":     {map[string]string{"a.html": `{{$r := query (dict)}}{{/* range $r */}}`}, nil},
		} {
			t.Run(name, func(t *testing.T) { runTplCase(t, c.files, c.want) })
		}
	})
	t.Run("dynamic_tag", func(t *testing.T) {
		for name, c := range map[string]struct {
			files map[string]string
			want  []string
		}{
			"open and close": {map[string]string{"sections/h.html": "<{{$tag}}>x</{{$tag}}>"}, []string{
				"sections/h.html:1: dynamic tag name `<{{$tag}}>`" + dynTail,
				"sections/h.html:1: dynamic tag name `</{{$tag}}>`" + dynTail}},
			"field close": {map[string]string{"a.html": "<div>\n</{{.Content.tag}}>"}, []string{"a.html:2: dynamic tag name `</{{.Content.tag}}>`" + dynTail}},
			"static tag":  {map[string]string{"a.html": `<h2>{{.Title}}</h2>`}, nil},
			"attribute":   {map[string]string{"a.html": `<a href="{{.URL}}" class="{{.C}}">x</a>`}, nil},
		} {
			t.Run(name, func(t *testing.T) { runTplCase(t, c.files, c.want) })
		}
	})
}
