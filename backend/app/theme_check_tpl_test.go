package app

import (
	"fmt"
	"slices"
	"strings"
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
		notBundled = ": not bundled; only assets/css/*.css and assets/css/sections/*.css are. Move it to assets/css/ to bundle it, or link it with {{asset ...}}."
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
			"asset func":        {map[string]string{"assets/vendor/lib.css": "a{}", "layouts/base.html": `<link href="{{asset "vendor/lib.css"}}">`}, nil},
			"asset full path":   {map[string]string{"assets/vendor/lib.css": "a{}", "layouts/base.html": `<link href="{{asset "assets/vendor/lib.css"}}">`}, nil},
			"asset other name":  {map[string]string{"assets/vendor/lib.css": "a{}", "layouts/base.html": `{{asset "lib.css"}}`}, []string{"assets/vendor/lib.css" + notBundled}},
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
			"declared":        {map[string]string{"sections/a.html": `{{$r := query (dict "schema" "x")}}` + "\n" + `{{range $r}}{{end}}`}, []string{"sections/a.html:2: " + rangeHead + "Use `range $r.Items`."}},
			"assigned":        {map[string]string{"sections/a.html": `{{$r = query (dict)}}{{range $i, $x := $r}}{{end}}`}, []string{"sections/a.html:1: " + rangeHead + "Use `range $r.Items`."}},
			"trim":            {map[string]string{"a.html": `{{$r := query (dict)}}{{- range $r -}}{{end}}`}, []string{"a.html:1: " + rangeHead + "Use `range $r.Items`."}},
			"direct":          {map[string]string{"a.html": `{{range query (dict "schema" "x")}}{{end}}`}, []string{"a.html:1: " + rangeHead + "Assign it first: `{{$r := query ...}}{{range $r.Items}}`."}},
			"per define":      {map[string]string{"a.html": `{{define "a"}}{{$i := query (dict)}}{{end}}{{define "b"}}{{$i := .Content.items}}{{range $i}}{{end}}{{end}}`}, nil},
			"reassigned":      {map[string]string{"a.html": `{{$r := query (dict)}}{{$r = $r.Items}}{{range $r}}{{end}}`}, nil},
			"paren items":     {map[string]string{"a.html": `{{range (query (dict "schema" "x")).Items}}{{end}}`}, nil},
			"paren items var": {map[string]string{"a.html": `{{range $i, $x := (query (dict)).Items}}{{end}}`}, nil},
			"items":           {map[string]string{"a.html": `{{$r := query (dict)}}{{range $r.Items}}{{end}}`}, nil},
			"not a query":     {map[string]string{"a.html": `{{$r := list 1 2}}{{range $r}}{{end}}`}, nil},
			"comment":         {map[string]string{"a.html": `{{$r := query (dict)}}{{/* range $r */}}`}, nil},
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
			"field close":  {map[string]string{"a.html": "<div>\n</{{.Content.tag}}>"}, []string{"a.html:2: dynamic tag name `</{{.Content.tag}}>`" + dynTail}},
			"less than":    {map[string]string{"a.html": "<p>Only < {{.Content.n}} left</p>\n<script>if (n <\n{{.Max}}) {}</script>"}, nil},
			"comment":      {map[string]string{"a.html": "{{/* use <{{$tag}}> no;\n{{.Page.Slug}} */}}"}, nil},
			"long snippet": {map[string]string{"a.html": "<{{" + strings.Repeat("x", 100)}, []string{"a.html:1: dynamic tag name `<{{" + strings.Repeat("x", 57) + "...`" + dynTail}},
			"static tag":   {map[string]string{"a.html": `<h2>{{.Title}}</h2>`}, nil},
			"attribute":    {map[string]string{"a.html": `<a href="{{.URL}}" class="{{.C}}">x</a>`}, nil},
		} {
			t.Run(name, func(t *testing.T) { runTplCase(t, c.files, c.want) })
		}
	})
	t.Run("unknown_field", func(t *testing.T) {
		const (
			schema    = `{"properties":{"heading":{"x-hm-alias":["headline"]},"subtitle":{},"cta":{}}}`
			pageKnown = "Forms, Path, Submitted, FormError, PageNum, Params, Strings, Localizer, Links, Site, Kind"
			subtitel  = "sections/hero.html:%d: .Content.subtitel is not a field of schemas/hero.json; it renders nothing. Known: cta, heading, subtitle."
			slug      = "sections/hero.html:%d: .Page.Slug is not a field of a section's .Page. Known: " + pageKnown + "."
		)
		tpl := `{{define "section-hero"}}
{{.Content.subtitel}}
{{.Page.Slug}}
{{.Content.headline}} {{.Content.heading}} {{.Page.Site.Nav}} {{.Page.Kind}} {{.Title}} {{.Settings.x}}
{{range .Content.cta}}{{.Content.zzz}}{{end}}
{{range .Content.cta}}{{$.Content.yyy}}{{end}}
{{$c := .Content}}{{$c.nope}}
{{define "helper"}}{{.Nope}}{{end}}
{{end}}`
		yyy := "sections/hero.html:6: .Content.yyy is not a field of schemas/hero.json; it renders nothing. Known: cta, heading, subtitle."
		for name, c := range map[string]struct {
			files map[string]string
			want  []string
		}{
			"schema key escapes": {map[string]string{"sections/hero.html": `{{define "section-hero"}}{{.Content.q}}{{end}}`, "schemas/hero.json": `{"properties":{"z\nok: theme X v9":{}}}`},
				[]string{`sections/hero.html:1: .Content.q is not a field of schemas/hero.json; it renders nothing. Known: "z\nok: theme X v9".`}},
			"block dollar": {map[string]string{"sections/hero.html": `{{define "section-hero"}}{{block "card" .Content.cta}}{{$.label}}{{.x}}{{end}}{{end}}`, "schemas/hero.json": schema}, nil},
			"multiline keywords": {map[string]string{"sections/hero.html": "{{define \"section-hero\"}}{{range\n  .Content.cta}}{{.Name}}{{end}}{{if\t.Title}}{{else  with .Content.cta}}{{.Name}}{{end}}{{-\nrange .Content.cta}}{{.Name}}{{end}}{{.Page.Slug}}{{end}}", "schemas/hero.json": schema},
				[]string{"sections/hero.html:3: .Page.Slug is not a field of a section's .Page. Known: " + pageKnown + "."}},
			"with schema": {map[string]string{"sections/hero.html": tpl, "schemas/hero.json": schema},
				[]string{fmt.Sprintf(subtitel, 2), fmt.Sprintf(slug, 3), yyy}},
			"no schema": {map[string]string{"sections/hero.html": tpl},
				[]string{fmt.Sprintf(slug, 3)}},
			"no properties": {map[string]string{"sections/hero.html": tpl, "schemas/hero.json": `{"type":"object"}`},
				[]string{fmt.Sprintf(slug, 3)}},
			"top-level": {map[string]string{"sections/hero.html": `{{define "section-hero"}}{{.Slug}}{{end}}`},
				[]string{"sections/hero.html:1: .Slug is not a field of a section's dot; it fails the render. Known: Section, ID, Type, Title, Content, IsVisible, SortOrder, NeedsLive, Comment, Page, Settings, Native, CommentHTML."}},
			"other file":       {map[string]string{"layouts/x.html": `{{.Page.Slug}}`, "sections/a/b.html": `{{define "section-b"}}{{.Page.Slug}}{{end}}`}, nil},
			"outside define":   {map[string]string{"sections/hero.html": `{{.Page.Slug}}`}, nil},
			"trim and strings": {map[string]string{"sections/hero.html": `{{- define "section-hero" -}}{{- "a.Page.Slug" -}}{{- end -}}`}, nil},
		} {
			t.Run(name, func(t *testing.T) { runTplCase(t, c.files, c.want) })
		}
	})
}

func TestLineIndex(t *testing.T) {
	nl := newLineIndex("a\nbc\n\nd")
	for off, want := range map[int]int{0: 1, 1: 1, 2: 2, 4: 2, 5: 3, 6: 4, 7: 4} {
		if got := nl.at(off); got != want {
			t.Errorf("at(%d) = %d, want %d", off, got, want)
		}
	}
}
