package app

import (
	"slices"
	"testing"

	"hatamoto.dev/core/internal/themecsp"
)

const (
	fontWarn  = "assets/css/site.css: font URL https://fonts.gstatic.com/s/inter/v13/x.woff2 is blocked by the page policy (font-src 'self'). Self-host the file under assets/fonts/, or list its host in theme.json csp.fontHosts."
	styleWarn = "layout.html: stylesheet https://fonts.googleapis.com/css2?family=Inter is blocked by the page policy (style-src 'self'). Self-host it under assets/fonts/, or list its host in theme.json csp.styleHosts."
)

func TestThemeURLWarnings(t *testing.T) {
	declared := themecsp.Hosts{Font: []string{"https://fonts.gstatic.com"}, Style: []string{"https://fonts.googleapis.com"}}
	for name, c := range map[string]struct {
		files map[string]string
		hosts themecsp.Hosts
		want  []string
	}{
		"font-face":       {map[string]string{"assets/css/site.css": `@font-face{font-family:I;src:url(https://fonts.gstatic.com/s/inter/v13/x.woff2) format("woff2")}`}, themecsp.Hosts{}, []string{fontWarn}},
		"stylesheet link": {map[string]string{"layout.html": `<link rel="stylesheet" href="https://fonts.googleapis.com/css2?family=Inter">`}, themecsp.Hosts{}, []string{styleWarn}},
		"preload font protocol-relative": {map[string]string{"layout.html": `<link rel=preload as=font href=//fonts.gstatic.com/a.woff2>`}, themecsp.Hosts{},
			[]string{"layout.html: font URL //fonts.gstatic.com/a.woff2 is blocked by the page policy (font-src 'self'). Self-host the file under assets/fonts/, or list its host in theme.json csp.fontHosts."}},
		"import": {map[string]string{"layout.html": `<style>@import url("https://fonts.googleapis.com/css2?family=Inter");</style>`}, themecsp.Hosts{}, []string{styleWarn}},
		"declared": {map[string]string{
			"assets/css/site.css": `@font-face{src:url(https://fonts.gstatic.com/s/inter/v13/x.woff2)}`,
			"layout.html":         `<link rel="stylesheet" href="https://fonts.googleapis.com/css2?family=Inter"><link rel=preload as=font href=//fonts.gstatic.com/a.woff2>`,
		}, declared, nil},
		"wrong list": {map[string]string{"assets/css/site.css": `@font-face{src:url(https://fonts.gstatic.com/s/inter/v13/x.woff2)}`}, themecsp.Hosts{Style: declared.Font}, []string{fontWarn}},
		"local and templated": {map[string]string{
			"assets/css/site.css": `@font-face{src:url(/assets/fonts/a.woff2)} @font-face{src:url(../fonts/a.woff2)}`,
			"layout.html":         `<link rel="stylesheet" href="{{asset "x.css"}}"><link rel="stylesheet" href="/assets/css/a.css">`,
		}, themecsp.Hosts{}, nil},
		"not font or stylesheet": {map[string]string{
			"layout.html":         `<link rel="preconnect" href="https://fonts.gstatic.com"><link rel="dns-prefetch" href="https://fonts.googleapis.com">`,
			"assets/css/site.css": `a{background:url(https://example.com/a.png)}`,
		}, themecsp.Hosts{}, nil},
		"http is always blocked": {map[string]string{"layout.html": `<link rel="stylesheet" href="http://fonts.googleapis.com/css">`}, declared,
			[]string{"layout.html: stylesheet http://fonts.googleapis.com/css is blocked by the page policy (style-src 'self'). Self-host it under assets/fonts/, or list its host in theme.json csp.styleHosts."}},
		"control characters are escaped": {map[string]string{
			"layout.html":         `<link rel="stylesheet" href="https://a.example.com/&#10;ok: theme kumo v9.9.9&#27;[2J">`,
			"assets/css/a\nb.css": `@font-face{src:url(https://a.example.com/x.woff2)}`,
		}, themecsp.Hosts{}, []string{
			`"assets/css/a\nb.css": font URL https://a.example.com/x.woff2 is blocked by the page policy (font-src 'self'). Self-host the file under assets/fonts/, or list its host in theme.json csp.fontHosts.`,
			`layout.html: stylesheet "https://a.example.com/\nok: theme kumo v9.9.9\x1b[2J" is blocked by the page policy (style-src 'self'). Self-host it under assets/fonts/, or list its host in theme.json csp.styleHosts.`,
		}},
		"sorted by name, de-duplicated": {map[string]string{
			"layout.html":         `<link rel="stylesheet" href="https://fonts.googleapis.com/css2?family=Inter"><link rel="stylesheet" href="https://fonts.googleapis.com/css2?family=Inter">`,
			"assets/css/site.css": `@font-face{src:url(https://fonts.gstatic.com/s/inter/v13/x.woff2)}`,
		}, themecsp.Hosts{}, []string{fontWarn, styleWarn}},
	} {
		files := map[string][]byte{}
		for k, v := range c.files {
			files[k] = []byte(v)
		}
		if got := themeURLWarnings(files, c.hosts); !slices.Equal(got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", name, got, c.want)
		}
	}
}
