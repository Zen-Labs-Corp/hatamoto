package render

import (
	"html/template"
	"io"
	"slices"
	"strings"
	"testing"
)

func execOn(t *testing.T, src string, data any) error {
	t.Helper()
	tpl, err := template.New("t").Parse(src)
	if err != nil {
		t.Fatalf("parse %q: %v", src, err)
	}
	return tpl.Execute(io.Discard, data)
}

func TestSectionDotFieldsResolve(t *testing.T) {
	dot, page := SectionDotFields(), SectionPageFields()
	for _, name := range dot {
		if err := execOn(t, "{{."+name+"}}", preparedSection{}); err != nil {
			t.Errorf(".%s listed but does not resolve: %v", name, err)
		}
	}
	for _, name := range page {
		if err := execOn(t, "{{.Page."+name+"}}", preparedSection{}); err != nil {
			t.Errorf(".Page.%s listed but does not resolve: %v", name, err)
		}
	}
	if execOn(t, "{{.Slug}}", preparedSection{}) == nil {
		t.Error(".Slug resolved on a section dot")
	}
	if execOn(t, "{{.Page.Slug}}", preparedSection{}) == nil {
		t.Error(".Page.Slug resolved on a section dot")
	}
	for _, want := range []string{"Content", "Settings", "CommentHTML", "Title", "Page"} {
		if !slices.Contains(dot, want) {
			t.Errorf("SectionDotFields misses %s: %v", want, dot)
		}
	}
	// Update together with sectionPage.
	const wantPage = "Forms Path Submitted FormError PageNum Params Strings Localizer Links Site Kind"
	if got := strings.Join(page, " "); got != wantPage {
		t.Errorf("SectionPageFields = %q, want %q", got, wantPage)
	}
}
