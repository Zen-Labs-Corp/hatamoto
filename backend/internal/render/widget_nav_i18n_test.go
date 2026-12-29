package render

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
)

func TestNavWidgetsLocalized(t *testing.T) {
	nl := i18n.NewResolver(i18n.Public(), i18n.Overrides{"nl": {
		"core.menu.label":        "[nl] Menu",
		"core.breadcrumbs.label": "[nl] Crumbs",
		"core.pager.page":        "[nl] P{n}",
		"core.pager.current":     "[nl] C{n}",
		"core.pager.next":        "[nl] Next",
	}}).For("nl")

	v := minimalView()
	v.Path, v.Localizer = "/about", nl
	v.Doc = dataDoc(t, "menu")
	if pub := renderWithData(t, fakeData{}, v, false); !strings.Contains(pub, `aria-label="[nl] Menu"`) {
		t.Errorf("menu: %s", pub)
	}

	v = minimalView()
	v.Localizer = nl
	v.Doc = dataDoc(t, "breadcrumbs")
	v.Breadcrumb = []Crumb{{Name: "Home", URL: "/"}, {Name: "Post", URL: "/post"}}
	if pub := renderWithData(t, nil, v, false); !strings.Contains(pub, `aria-label="[nl] Crumbs"`) {
		t.Errorf("breadcrumbs: %s", pub)
	}

	v = minimalView()
	v.Path, v.PageNum, v.Localizer = "/news", 1, nl
	paged := loopNode(map[string]any{"schema": "post", "paging": "pages", "limit": float64(4)}, itemKids()...)
	got := renderLoop(t, &loopData{n: 4, pages: 3}, v, paged, false)
	for _, want := range []string{`aria-label="[nl] P2"`, `aria-label="[nl] C1"`, `>[nl] Next</a>`, `aria-label="Pagination"`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
}
