package admin

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/wpimport"
)

// A re-sync can overwrite some pages edited here and keep others (a page
// changed in the builder is always kept): the report lists both, each with
// what happened to it. It showed only the overwritten list then.
func TestImportReportListsOverwrittenAndKeptEdits(t *testing.T) {
	g, f, ids := importRig(t)
	run := f.runs[ids["done"]]
	res := *run.Result
	res.OverwrittenEdits = []string{`post "Opening hours" (12)`}
	res.KeptEdits = []string{`page "About" (9)`}
	run.Result = &res
	body := g.do("GET", "/admin/settings/import/wordpress/"+ids["done"].String(), "owner-token", nil, nil).Body.String()
	i := strings.Index(body, `id="edits"`)
	if i < 0 {
		t.Fatal("no Edits made here card")
	}
	card := body[i:]
	card = card[:strings.Index(card, "</section>")]
	over, kept := strings.Index(card, "were overwritten by this run:"), strings.Index(card, "were left alone, so the changes made to them in WordPress are not here:")
	if over < 0 || kept < 0 || over > kept {
		t.Fatalf("card lacks either lead-in, or in the wrong order:\n%s", card)
	}
	if a, b := strings.Index(card, `Opening hours`), strings.Index(card, `About`); a < over || a > kept || b < kept {
		t.Errorf("items sit under the wrong lead-in:\n%s", card)
	}
}

// A re-sync leaves the site settings changed here alone. The report lists
// them by their admin names, with the value here and the one WordPress has, so
// the owner sees what the run did not take over.
func TestImportReportListsSettingsChangedHere(t *testing.T) {
	g, f, ids := importRig(t)
	run := f.runs[ids["done"]]
	res := *run.Result
	res.KeptSettings = []wpimport.KeptSetting{{Name: "Tagline (Settings > General)", Here: "Gutter care since 2009", WordPress: "Gutter repairs and installs"},
		{Name: "Homepage (Settings > General)", Here: "About Us", WordPress: "Home"}}
	run.Result = &res
	body := g.do("GET", "/admin/settings/import/wordpress/"+ids["done"].String(), "owner-token", nil, nil).Body.String()
	i := strings.Index(body, `id="kept-settings"`)
	if i < 0 {
		t.Fatal("no card for the settings changed here")
	}
	card := body[i:]
	card = card[:strings.Index(card, "</section>")]
	for _, want := range []string{"Settings changed here", "left them as they are", "Tagline (Settings &gt; General)", "Gutter care since 2009", "Gutter repairs and installs", "Homepage (Settings &gt; General)", "About Us"} {
		if !strings.Contains(card, want) {
			t.Errorf("card lacks %q:\n%s", want, card)
		}
	}
}

// Items and redirects an earlier import made and the owner deleted are left
// out of a re-run: the report lists them in the same card.
func TestImportReportListsKeptDeleted(t *testing.T) {
	g, f, ids := importRig(t)
	run := f.runs[ids["done"]]
	res := *run.Result
	res.KeptDeleted = []string{`page "Old offer" (123)`, "redirect /old-offer/"}
	run.Result = &res
	body := g.do("GET", "/admin/settings/import/wordpress/"+ids["done"].String(), "owner-token", nil, nil).Body.String()
	i := strings.Index(body, `id="edits"`)
	if i < 0 {
		t.Fatal("no Edits made here card")
	}
	card := body[i:]
	card = card[:strings.Index(card, "</section>")]
	for _, want := range []string{"deleted here after an earlier import", "Old offer", "redirect /old-offer/"} {
		if !strings.Contains(card, want) {
			t.Errorf("card lacks %q:\n%s", want, card)
		}
	}
}

// Items WordPress no longer has are named in a card of their own.
func TestImportReportListsItemsGoneInWordPress(t *testing.T) {
	g, f, ids := importRig(t)
	run := f.runs[ids["done"]]
	path := "/admin/settings/import/wordpress/" + ids["done"].String()
	if body := g.do("GET", path, "owner-token", nil, nil).Body.String(); strings.Contains(body, `id="gone"`) {
		t.Error("the card shows with nothing to list")
	}
	res := *run.Result
	res.GoneAtSource = []string{`post "Summer sale" (12)`}
	run.Result = &res
	_, card, ok := strings.Cut(g.do("GET", path, "owner-token", nil, nil).Body.String(), `id="gone"`)
	if card, _, _ = strings.Cut(card, "</section>"); !ok || !strings.Contains(card, "Summer sale") || !strings.Contains(card, "still public here") {
		t.Errorf("no card for items gone in WordPress: %q", card)
	}
}
