package designcheck

import (
	"os"
	"strings"
	"testing"
)

// The Overview is one centred column (no grid, no second column), and its rows
// use only the shared tokens for spacing.
func TestDashboardIsOneCentredColumn(t *testing.T) {
	t.Parallel()

	b, err := os.ReadFile("../../../web/admin/css/pages/dashboard.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(b)
	for _, want := range []string{
		".hm-dash { display: flex; flex-direction: column; gap: var(--space-3);",
		"max-width: 38rem; margin: var(--space-4) auto 0;",
		".hm-dash__top { display: flex; justify-content: center;",
		".hm-dash__items, .hm-dash__rows { list-style: none;",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("dashboard.css lacks %q", want)
		}
	}
	for _, gone := range []string{"grid-template-columns", "hm-dash--cols", "hm-dash__col", "#dash-activity", "hm-dash__kpi", "hm-dash__launch"} {
		if strings.Contains(css, gone) {
			t.Errorf("dashboard.css still has %q: the cards are gone", gone)
		}
	}
}
