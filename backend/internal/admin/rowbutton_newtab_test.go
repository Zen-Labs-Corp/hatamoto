package admin

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/admin/a11y"
	"hatamoto.dev/core/internal/admin/ui"
)

// A Button link action with NewTab opens in a new tab and cannot reach back
// into the admin window; one without NewTab stays in the tab.
func TestRowButtonNewTab(t *testing.T) {
	t.Parallel()

	a := newPartialAdmin(t)
	tb := fixtureTable()
	tb.Rows[0].Actions = []ui.Action{
		{Label: "View", Href: "/x", Button: true, NewTab: true, AriaLabel: "View Jo Ng"},
		{Label: "Open", Href: "/y", Button: true},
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
		t.Errorf("NewTab button lacks target/rel: %s", view)
	}
	open := s[strings.Index(s, `href="/y"`):]
	open = open[:strings.Index(open, "</a>")]
	if strings.Contains(open, "target=") {
		t.Errorf("plain button opens a new tab: %s", open)
	}
}
