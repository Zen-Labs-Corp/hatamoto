package admin

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/admin/a11y"
	"hatamoto.dev/core/internal/admin/ui"
)

// A Button link action with OpenNew opens in a new tab and cannot reach back
// into the admin window; one without OpenNew stays in the tab.
func TestRowButtonOpenNew(t *testing.T) {
	t.Parallel()

	a := newPartialAdmin(t)
	tb := fixtureTable()
	tb.Rows[0].Actions = []ui.Action{
		{Label: "View", Href: "/x", Button: true, OpenNew: true, AriaLabel: "View Jo Ng"},
		{Label: "Open", Href: "/y", Button: true},
		{Label: "Legacy", Href: "/z", Button: true, NewTab: true},
	}
	out, err := a.RenderPartial("hm/table", tb)
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if issues := a11y.Check(s, a11y.Options{}); len(issues) > 0 {
		t.Errorf("a11y: %s", strings.Join(issues, "; "))
	}
	view := s[strings.Index(s, `href="/x"`):]
	view = view[:strings.Index(view, "</a>")]
	if !strings.Contains(view, `target="_blank"`) || !strings.Contains(view, `rel="noopener"`) {
		t.Errorf("OpenNew button lacks target/rel: %s", view)
	}
	open := s[strings.Index(s, `href="/y"`):]
	open = open[:strings.Index(open, "</a>")]
	if strings.Contains(open, "target=") {
		t.Errorf("plain button opens a new tab: %s", open)
	}
	// NewTab stays a menu-item flag: a Button action ignores it.
	legacy := s[strings.Index(s, `href="/z"`):]
	legacy = legacy[:strings.Index(legacy, "</a>")]
	if strings.Contains(legacy, "target=") {
		t.Errorf("NewTab opens a Button action in a new tab: %s", legacy)
	}
}
