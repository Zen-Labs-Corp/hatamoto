package server

import (
	"bytes"
	"strings"
	"testing"
)

const noticeHead = `<html><head><title>t</title></head><body>`

func TestExportNotices(t *testing.T) {
	sec := `<section data-hm-section="s1" data-hm-type="x">`
	tests := []struct {
		name, path, in, want string
	}{
		{"section with form", "/about",
			noticeHead + `<main>` + sec + `<form action="/forms/c"></form></section></main></body></html>`,
			`<html><head><title>t</title>` + noticeStyle + `</head><body><main>` + liveNoticeHTML + sec + `<form action="/forms/c"></form></section></main></body></html>`},
		{"needs-live no form", "/shop",
			noticeHead + `<main>` + sec + `<div data-hm-needs-live>cart</div></section></main>`,
			`<html><head><title>t</title>` + noticeStyle + `</head><body><main>` + liveNoticeHTML + sec + `<div data-hm-needs-live>cart</div></section></main>`},
		{"needs-live section marker", "/shop",
			noticeHead + `<main><section data-hm-section="s1" data-hm-type="x" data-hm-needs-live><p>Your cart is empty.</p></section></main>`,
			`<html><head><title>t</title>` + noticeStyle + `</head><body><main>` + liveNoticeHTML + `<section data-hm-section="s1" data-hm-type="x" data-hm-needs-live><p>Your cart is empty.</p></section></main>`},
		{"bare form", "/x",
			noticeHead + `<main><p>a</p><form action="/f"></form></main>`,
			`<html><head><title>t</title>` + noticeStyle + `</head><body><main><p>a</p>` + liveNoticeHTML + `<form action="/f"></form></main>`},
		{"no head", "/x",
			`<main><form action="/f"></form></main>`,
			`<main>` + noticeStyle + liveNoticeHTML + `<form action="/f"></form></main>`},
		{"search page main", "/search?q=x",
			noticeHead + `<main class="x"><p>r</p></main>`,
			`<html><head><title>t</title>` + noticeStyle + `</head><body><main class="x">` + searchNoticeHTML + `<p>r</p></main>`},
		{"search page body fallback", "/search/",
			`<html><body><p>r</p></body></html>`,
			`<html><body>` + noticeStyle + searchNoticeHTML + `<p>r</p></body></html>`},
	}
	for _, tc := range tests {
		got := string(exportNotices(tc.path, []byte(tc.in)))
		want := tc.want
		if got != want {
			t.Errorf("%s:\n got %s\nwant %s", tc.name, got, want)
		}
	}
}

func TestExportNoticesOnePerSection(t *testing.T) {
	in := noticeHead + `<main><section data-hm-section="a"><div><section data-hm-section="b"><form action="/a"></form></section></div>` +
		`<form action="/b"></form><div data-hm-needs-live></div></section></main>`
	got := string(exportNotices("/p", []byte(in)))
	if n := strings.Count(got, `<p class="hm-export-notice"`); n != 1 {
		t.Fatalf("notices = %d, want 1\n%s", n, got)
	}
	if !strings.Contains(got, liveNoticeHTML+`<section data-hm-section="a">`) {
		t.Errorf("notice not before the outer section\n%s", got)
	}
}

func TestExportNoticesTwoSections(t *testing.T) {
	in := noticeHead + `<main><section data-hm-section="a"><form action="/a"></form></section><section data-hm-section="b"><form action="/b"></form></section></main>`
	got := string(exportNotices("/p", []byte(in)))
	if n := strings.Count(got, `<p class="hm-export-notice"`); n != 2 {
		t.Fatalf("notices = %d, want 2\n%s", n, got)
	}
	if n := strings.Count(got, "<style>"); n != 1 {
		t.Fatalf("style count = %d, want 1", n)
	}
}

func TestExportNoticesSkips(t *testing.T) {
	forms := map[string]string{
		"role search":    `<form role="search" action="/x"></form>`,
		"action search":  `<form action="/search"></form>`,
		"action search/": `<form action="/search/"></form>`,
		"absolute":       `<form action="https://live.example/search"></form>`,
		"cform":          `<form action="/-/comments/1" data-hm-cform></form>`,
		"live form":      `<form action="https://live.example/-/comments/1" data-hm-live-form="x"></form>`,
	}
	for name, f := range forms {
		for _, wrap := range []string{"<main>%</main>", "<main><section data-hm-section=\"s\">%</section></main>"} {
			in := noticeHead + strings.Replace(wrap, "%", f, 1)
			if got := exportNotices("/p", []byte(in)); !bytes.Equal(got, []byte(in)) {
				t.Errorf("%s: output changed: %s", name, got)
			}
		}
	}
	for _, in := range []string{
		noticeHead + `<header><form action="/news"></form></header><main><p>x</p></main><footer><form action="/n"></form></footer>`,
		noticeHead + `<main><script>var s = "<form action='/x'>";</script></main>`,
		noticeHead + `<main><p>nothing</p></main>`,
	} {
		got := exportNotices("/p", []byte(in))
		if string(got) != in {
			t.Errorf("output changed: %s", got)
		}
	}
}

func TestExportNoticesSameSliceWhenNothingApplies(t *testing.T) {
	in := []byte(noticeHead + `<main><p>x</p></main>`)
	got := exportNotices("/p", in)
	if &got[0] != &in[0] || len(got) != len(in) {
		t.Error("expected the input slice back")
	}
}

func TestExportNoticesCopy(t *testing.T) {
	for _, tc := range []struct{ html, text string }{
		{liveNoticeHTML, "This works on a real Hatamoto site. Install it to try it."},
		{searchNoticeHTML, "Search needs a live Hatamoto site. Install it to try it."},
	} {
		txt := tc.html[strings.Index(tc.html, ">")+1:]
		txt = strings.NewReplacer("</p>", "", "<a href=\""+kitInstallDocsURL+"\">", "", "</a>", "").Replace(txt)
		if txt != tc.text {
			t.Errorf("copy = %q, want %q", txt, tc.text)
		}
		if !strings.Contains(tc.html, `<a href="https://hatamoto.dev/docs/getting-started">Install it</a>`) {
			t.Error("link text or target changed")
		}
	}
}

func TestExportNoticesOneBareNoticePerPage(t *testing.T) {
	in := noticeHead + `<main><form action="/a"></form><p>x</p><form action="/b"></form><div data-hm-needs-live></div></main>`
	got := string(exportNotices("/p", []byte(in)))
	if n := strings.Count(got, `<p class="hm-export-notice"`); n != 1 {
		t.Fatalf("notices = %d, want 1\n%s", n, got)
	}
	if !strings.Contains(got, liveNoticeHTML+`<form action="/a">`) {
		t.Errorf("notice not before the first form\n%s", got)
	}
}

func TestExportNoticesSectionAndChildMarker(t *testing.T) {
	in := noticeHead + `<main><section data-hm-section="a" data-hm-needs-live><div data-hm-needs-live>cart</div></section></main>`
	got := string(exportNotices("/p", []byte(in)))
	if n := strings.Count(got, `<p class="hm-export-notice"`); n != 1 {
		t.Fatalf("notices = %d, want 1\n%s", n, got)
	}
}
