package admin

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/wpimport"
)

// A re-sync of a site that holds only what an earlier import brought in is
// not an empty site: the scan and the report say it is a re-sync. They said
// "This site is empty ... no content of its own yet" and "Target site was
// empty when the import began" on a site holding the imported pages.
func TestImportResyncScanAndReportSayResync(t *testing.T) {
	g, f, ids := importRig(t)
	scanned := f.runs[ids["scanned"]]
	rep := *scanned.Report
	rep.ImportedItems, rep.ModeNote = 14, "the target site holds only what earlier imports of this WordPress site brought in (14 items): this run updates them in place and never makes duplicates"
	scanned.Report = &rep
	body := g.do("GET", "/admin/settings/import/wordpress/"+ids["scanned"].String(), "owner-token", nil, nil).Body.String()
	for _, want := range []string{"This is a re-sync of your earlier import", ">Re-sync</span>", "brought from this WordPress site (14 items)", "Keep my edits on re-import"} {
		if !strings.Contains(body, want) {
			t.Errorf("scan lacks %q", want)
		}
	}
	for _, bad := range []string{"This site is empty", "no content of its own yet", ">Empty site</span>"} {
		if strings.Contains(body, bad) {
			t.Errorf("scan of a re-sync says %q", bad)
		}
	}

	done := f.runs[ids["done"]]
	res := *done.Result
	resRep := *res.Report
	resRep.ImportedItems = 14
	res.Report = &resRep
	done.Result = &res
	body = g.do("GET", "/admin/settings/import/wordpress/"+ids["done"].String(), "owner-token", nil, nil).Body.String()
	if !strings.Contains(body, "This run updated what earlier imports brought from this WordPress site.") || strings.Contains(body, "Target site was empty") {
		t.Error("the report of a re-sync does not say it updated the earlier import")
	}

	// A resumed first import finds the items it imported before it stopped:
	// it is still the first import.
	res.RunNumber = 1
	body = g.do("GET", "/admin/settings/import/wordpress/"+ids["done"].String(), "owner-token", nil, nil).Body.String()
	if strings.Contains(body, "This run updated what earlier imports") || !strings.Contains(body, "Target site was empty when the import began.") {
		t.Error("the report of a resumed first import calls it a re-sync")
	}
}

// The wp-content addresses left in the text are listed under the title of
// their page, with a link to edit it. They were listed by entity id.
func TestImportReportNamesPagesWithWPContentLeft(t *testing.T) {
	g, f, ids := importRig(t)
	done := f.runs[ids["done"]]
	res := *done.Result
	const chart = "https://old.example.com/wp-content/uploads/2026/12/downpipe-chart.pdf"
	res.WPContentLeft = []string{fixedID(8).String() + ": " + chart}
	res.WPContentLeftIn = []wpimport.LeftURL{{EntityID: fixedID(8), Title: "Downpipe sizes", URL: chart}}
	done.Result = &res
	body := g.do("GET", "/admin/settings/import/wordpress/"+ids["done"].String(), "owner-token", nil, nil).Body.String()
	i := strings.Index(body, `id="left"`)
	if i < 0 {
		t.Fatal("no card for the wp-content addresses")
	}
	card := body[i:]
	card = card[:strings.Index(card, "</section>")]
	want := `<a href="/admin/entities/` + fixedID(8).String() + `/edit">Downpipe sizes</a>: <code>` + chart + `</code>`
	if !strings.Contains(card, want) {
		t.Errorf("card lacks %s:\n%s", want, card)
	}
	if strings.Contains(card, fixedID(8).String()+": ") {
		t.Errorf("card still lists the page by id:\n%s", card)
	}

	// A run stored before the titles were kept shows its lines as they are.
	res.WPContentLeftIn = nil
	body = g.do("GET", "/admin/settings/import/wordpress/"+ids["done"].String(), "owner-token", nil, nil).Body.String()
	if !strings.Contains(body, "<code>"+fixedID(8).String()+": "+chart+"</code>") {
		t.Error("an older run lost its wp-content lines")
	}
}
