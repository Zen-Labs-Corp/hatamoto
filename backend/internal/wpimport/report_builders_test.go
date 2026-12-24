package wpimport

import (
	"bytes"
	"strings"
	"testing"
)

func TestBuilderLayoutDispatch(t *testing.T) {
	t.Run("json data wins", func(t *testing.T) {
		it := &Item{ID: "7", Type: "page", Meta: map[string]string{elementorDataKey: elTestClassic, elementorEditModeKey: "builder"}, Content: "<p>x</p>"}
		res, ok := buildLayout(it, nil, layoutEnv{})
		if !ok || res.Route != RouteJSON || res.Doc == nil {
			t.Fatalf("got ok=%v route=%q doc=%v note=%q", ok, res.Route, res.Doc != nil, res.Note)
		}
	})
	t.Run("rendered html", func(t *testing.T) {
		it := &Item{ID: "8", Type: "page", Content: `<div class="elementor"><div class="e-con"><h2>Hello there</h2></div></div>`}
		res, ok := buildLayout(it, DetectBuilders(it.Content), layoutEnv{})
		if !ok || res.Route != RouteHTML {
			t.Fatalf("got ok=%v route=%q note=%q", ok, res.Route, res.Note)
		}
	})
	t.Run("marker without readable structure keeps text", func(t *testing.T) {
		res, ok := buildLayout(&Item{ID: "9"}, []string{"Elementor"}, layoutEnv{})
		if !ok || res.Doc != nil || res.Note == "" {
			t.Fatalf("got ok=%v doc=%v note=%q", ok, res.Doc != nil, res.Note)
		}
	})
	t.Run("plain item", func(t *testing.T) {
		if _, ok := buildLayout(&Item{ID: "10", Type: "post", Content: "<p>plain</p>"}, nil, layoutEnv{}); ok {
			t.Fatal("plain item has no layout")
		}
	})
	t.Run("bad json falls through", func(t *testing.T) {
		it := &Item{ID: "11", Meta: map[string]string{elementorDataKey: "{not json"}}
		if _, ok := buildLayout(it, nil, layoutEnv{}); ok {
			t.Fatal("bad data without marker has no layout")
		}
	})
}

func builderTestResult() *BuilderResult {
	return &BuilderResult{
		PlainItems: 3,
		Pages: []BuilderPage{
			{Title: "Home", Path: "/", Builder: "Elementor", Route: RouteJSON, Mapped: 12, Layout: true},
			{Title: "About", Path: "/about/", Builder: "Elementor", Route: RouteHTML, Mapped: 4, Dropped: []string{"Testimonial Carousel"}, Layout: true},
			{Title: "Edited", Path: "/edited/", Builder: "Elementor", Route: RouteJSON, Note: "edited in Hatamoto since the import: layout left alone"},
		},
	}
}

func TestBuilderSectionLines(t *testing.T) {
	sec := builderSection(builderTestResult())
	if sec.Title != "Page builders" || sec.Summary != "Elementor (3 pages)" {
		t.Fatalf("section = %q / %q", sec.Title, sec.Summary)
	}
	var text []string
	for _, l := range sec.Lines {
		text = append(text, reportLineText(l))
	}
	all := strings.Join(text, "\n")
	for _, want := range []string{
		"Layouts kept: 2 pages opened as builder layouts",
		"Needs a look: 2 pages",
		"/: Elementor · 12 mapped · 0 dropped",
		"/about/: Elementor* · 4 mapped · 1 dropped: Testimonial Carousel (text kept)",
		"layout left alone",
		"* rebuilt from the finished page",
		"Posts (no builder on type): 3, text kept as clean HTML",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
	if sec.Lines[2].Status != LineMapped || sec.Lines[3].Status != LinePartly || sec.Lines[4].Status != LineNote {
		t.Errorf("statuses = %v %v %v", sec.Lines[2].Status, sec.Lines[3].Status, sec.Lines[4].Status)
	}
}

func TestBuilderSectionCapsLines(t *testing.T) {
	b := &BuilderResult{}
	for i := 0; i < builderLinesMax+5; i++ {
		b.Pages = append(b.Pages, BuilderPage{Title: "P", Layout: true})
	}
	sec := builderSection(b)
	if last := sec.Lines[len(sec.Lines)-1]; last.Detail != "and 5 more" {
		t.Fatalf("last line = %q", last.Detail)
	}
}

func TestBuilderReportText(t *testing.T) {
	res := &Result{Builders: builderTestResult()}
	if len(ReportSections(res)) != 1 {
		t.Fatal("ReportSections ignores Builders")
	}
	var buf bytes.Buffer
	WriteReportText(&buf, res)
	out := buf.String()
	if !strings.Contains(out, "WordPress import report") || !strings.Contains(out, "Page builders") || !strings.Contains(out, "/about/") {
		t.Errorf("text report:\n%s", out)
	}
	buf.Reset()
	WriteReportText(&buf, &Result{})
	if buf.Len() != 0 {
		t.Errorf("empty result printed %q", buf.String())
	}
}
