package admin

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/admin/a11y"
)

func TestGeneralAddressPinned(t *testing.T) {
	t.Parallel()

	g := newOwnerRig(t, true)
	get := func() string {
		return g.do("GET", "/admin/settings/general", "owner-token", nil, nil).Body.String()
	}
	body := get()
	if strings.Contains(body, "Set by the server environment") || strings.Contains(body, "Stored only.") {
		t.Error("unpinned page shows the pin notice")
	}

	g.a.deps.PinnedBaseURL = func() string { return "https://site.example.net" }
	site := g.a.deps.Site.(*fakeSite)
	site.cfg.PublicBaseURL = "https://www.example.com"
	body = get()
	for _, want := range []string{
		"Set by the server environment (PUBLIC_BASE_URL: https://site.example.net).",
		"Your saved address is kept but not used.",
		"Stored only. The server&#39;s domain and certificate are set up by whoever runs the server.",
		`id="url-help"`, `id="domain-help"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %v", issues)
	}
	compareGolden(t, "pages/settings-general-pinned.html", normalizePage(strings.ReplaceAll(body, g.keyID.String(), "KEY-ID")))

	site.cfg.PublicBaseURL = "https://site.example.net/"
	if strings.Contains(get(), "kept but not used") {
		t.Error("same saved address still says kept but not used")
	}

	g.a.deps.PinnedBaseURL = func() string { return "https://user:hunter2pw@site.example.net" }
	if strings.Contains(get(), "hunter2pw") {
		t.Error("credential echoed")
	}
}
