package admin

import (
	"context"
	"encoding/json/jsontext"
	"html/template"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/sectiontemplate"
)

func pseudoL(t *testing.T) i18n.Localizer {
	t.Helper()
	a := &Admin{deps: Deps{AdminLanguages: shippedLanguages(t)}}
	return a.adminLocalizerFor(context.Background(), nil, i18ntest.PseudoTag)
}

func TestLocalizedFillsLocalizer(t *testing.T) {
	pl := pseudoL(t)
	v := &View{loc: pl}
	tag := i18ntest.PseudoTag

	if got := localized(v, ui.Table{ID: "x"}).(ui.Table).L.Locale(); got != tag {
		t.Errorf("Table L locale %v", got)
	}
	orig := &ui.Table{ID: "x"}
	if got := localized(v, orig).(ui.Table); got.L.Locale() != tag || !orig.L.IsZero() {
		t.Errorf("*Table: copy L %v, original L zero %v", got.L.Locale(), orig.L.IsZero())
	}
	if got := localized(v, (*ui.Table)(nil)); got != any((*ui.Table)(nil)) {
		t.Errorf("nil *Table = %#v", got)
	}
	if got := localized(v, ui.Pagination{}).(ui.Pagination).L.Locale(); got != tag {
		t.Errorf("Pagination L locale %v", got)
	}
	po := &ui.Pagination{}
	if got := localized(v, po).(ui.Pagination); got.L.Locale() != tag || !po.L.IsZero() {
		t.Error("*Pagination not copied")
	}
	if got := localized(v, (*ui.Pagination)(nil)); got != any((*ui.Pagination)(nil)) {
		t.Errorf("nil *Pagination = %#v", got)
	}
	if got := localized(v, ui.DataTable{}).(ui.DataTable).L.Locale(); got != tag {
		t.Errorf("DataTable L locale %v", got)
	}
	do := &ui.DataTable{}
	if got := localized(v, do).(ui.DataTable); got.L.Locale() != tag || !do.L.IsZero() {
		t.Error("*DataTable not copied")
	}
	if got := localized(v, (*ui.DataTable)(nil)); got != any((*ui.DataTable)(nil)) {
		t.Errorf("nil *DataTable = %#v", got)
	}

	if got := localized(v, ui.DangerConfirm{}).(ui.DangerConfirm).CancelLabel; got != i18ntest.Pseudo("Cancel") {
		t.Errorf("CancelLabel %q", got)
	}
	if got := localized(v, ui.DangerConfirm{CancelLabel: "Keep"}).(ui.DangerConfirm).CancelLabel; got != "Keep" {
		t.Errorf("CancelLabel overwritten: %q", got)
	}
	if got := localized(v, &ui.DangerConfirm{}).(ui.DangerConfirm).CancelLabel; got != i18ntest.Pseudo("Cancel") {
		t.Errorf("*DangerConfirm CancelLabel %q", got)
	}
	if got := localized(v, (*ui.DangerConfirm)(nil)); got != any((*ui.DangerConfirm)(nil)) {
		t.Errorf("nil *DangerConfirm = %#v", got)
	}

	if got := localized(v, "text"); got != "text" {
		t.Errorf("string = %#v", got)
	}
	if got := localized(v, 42); got != 42 {
		t.Errorf("int = %#v", got)
	}
	if got := localized(nil, ui.Table{}).(ui.Table).L.T(msgCommonCancel); got != "Cancel" {
		t.Errorf("nil view Cancel = %q", got)
	}
}

func TestAdminLocalizerOfStructs(t *testing.T) {
	pl := pseudoL(t)
	for name, v := range map[string]any{
		"Table": ui.Table{}, "*Table": &ui.Table{}, "nil *Table": (*ui.Table)(nil),
		"Pagination": ui.Pagination{}, "DataTable": ui.DataTable{}, "*DataTable": &ui.DataTable{},
	} {
		if got := adminLocalizerOf(v); got.T(msgCommonCancel) != "Cancel" {
			t.Errorf("%s with zero L: Cancel %q", name, got.T(msgCommonCancel))
		}
	}
	for name, v := range map[string]any{
		"Table": ui.Table{L: pl}, "*Table": &ui.Table{L: pl},
		"Pagination": ui.Pagination{L: pl}, "*Pagination": &ui.Pagination{L: pl},
		"DataTable": ui.DataTable{L: pl}, "*DataTable": &ui.DataTable{L: pl},
	} {
		if got := adminLocalizerOf(v); got.Locale() != i18ntest.PseudoTag {
			t.Errorf("%s with L: locale %v", name, got.Locale())
		}
	}
	if got := (ui.Table{L: pl}).Pager().L; got.Locale() != i18ntest.PseudoTag {
		t.Errorf("Pager L locale %v", got.Locale())
	}
}

// chromeWant is the pseudo text of an English id with its arguments, as the
// page prints it (HTML-escaped).
func chromeWant(en string, args ...i18n.Arg) string {
	return template.HTMLEscapeString(i18n.Format(i18ntest.Pseudo(en), args...))
}

func renderChrome(t *testing.T, g *rig, name string, data any) string {
	t.Helper()
	out, err := g.a.RenderPartial(name, data)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return string(out)
}

func chromeTable(l i18n.Localizer) ui.Table {
	tb := fixtureTable()
	tb.PopoverFilters = []ui.Filter{{Name: "from", Label: "From", Input: "date"}}
	tb.Chips = []ui.Chip{{Label: "Author: Ann", RemoveHref: "/x"}}
	tb.ClearHref = "/admin/users"
	tb.ViewTabs = []ui.Tab{{Label: "Default", Href: "/a", Active: true}, {Label: "SEO", Href: "/b"}}
	tb.CreatedID = "u1"
	tb.Rows[0].Actions = []ui.Action{{Label: "Edit", Href: "/admin/users/u1"}}
	tb.Page = ui.Pagination{Page: 2, PerPage: 10, Total: 35, BaseURL: "/admin/users", Query: url.Values{}}
	tb.L = l
	return tb
}

func TestTableChromeFollowsLanguage(t *testing.T) {
	t.Parallel()

	g := newRig(t)
	pl := pseudoL(t)
	body := renderChrome(t, g, "hm/table", chromeTable(pl))
	for _, w := range []string{
		chromeWant("Loading results"), chromeWant("Tick rows, then choose:"), chromeWant("Columns"), chromeWant("Actions"),
		chromeWant("Select all rows in {caption}", i18n.A("caption", "Users")),
		chromeWant("Select {label}", i18n.A("label", "Jo Ng")),
		chromeWant("(new)"), chromeWant("Filters"), chromeWant("Apply"), chromeWant("Clear all"), chromeWant("Active filters"),
		chromeWant("Remove filter: {label}", i18n.A("label", "Author: Ann")),
		chromeWant("Actions for {name}", i18n.A("name", "Jo Ng")),
		chromeWant("Showing {from}–{to} of {n}", i18n.A("from", "11"), i18n.A("to", "20"), i18n.A("n", "35")),
		chromeWant("Previous"), chromeWant("Next"), chromeWant("Page"), chromeWant("Pagination"),
	} {
		if !strings.Contains(body, w) {
			t.Errorf("popover table missing %q in:\n%s", w, firstLines(body, 12))
		}
	}
	if !strings.Contains(body, chromeWant("active")) {
		t.Errorf("table missing the pseudo active count word")
	}

	plain := fixtureTable()
	plain.L = pl
	if b := renderChrome(t, g, "hm/table", plain); !strings.Contains(b, chromeWant("Apply filters")) || !strings.Contains(b, chromeWant("Loading results")) {
		t.Errorf("plain bar misses Apply filters / Loading results")
	}
	broken := fixtureTable()
	broken.L, broken.Error = pl, "x"
	if b := renderChrome(t, g, "hm/table", broken); !strings.Contains(b, chromeWant("Could not load the list")) {
		t.Errorf("error state misses its pseudo title")
	}

	for name, tb := range map[string]ui.Table{"popover": chromeTable(i18n.Localizer{}), "plain": fixtureTable()} {
		b := renderChrome(t, g, "hm/table", tb)
		if strings.Contains(b, "[") && strings.Contains(b, i18ntest.Pseudo("Pagination")) {
			t.Errorf("%s table without L carries pseudo text", name)
		}
		for _, w := range []string{"Previous", "Showing ", "Actions for Jo Ng", "Apply filters"} {
			if name == "popover" && w == "Apply filters" {
				continue
			}
			if !strings.Contains(b, w) {
				t.Errorf("%s table without L misses English %q", name, w)
			}
		}
	}
	if b := renderChrome(t, g, "hm/table", chromeTable(i18n.Localizer{})); !strings.Contains(b, "Filters") || strings.Contains(b, chromeWant("Filters")) {
		t.Error("zero L table is not English")
	}
}

func TestPaginationFollowsLanguage(t *testing.T) {
	t.Parallel()

	g := newRig(t)
	v := &View{loc: pseudoL(t)}
	p := ui.Pagination{Page: 2, PerPage: 10, Total: 35, BaseURL: "/x"}
	body := renderChrome(t, g, "hm/pagination", localized(v, p))
	for _, w := range []string{
		chromeWant("Pagination"), chromeWant("Previous"), chromeWant("Next"), chromeWant("Page"),
		chromeWant("Showing {from}–{to} of {n}", i18n.A("from", "11"), i18n.A("to", "20"), i18n.A("n", "35")),
	} {
		if !strings.Contains(body, w) {
			t.Errorf("pager missing %q", w)
		}
	}
	if en := renderChrome(t, g, "hm/pagination", p); !strings.Contains(en, "Showing 11–20 of 35") || !strings.Contains(en, ">Previous<") {
		t.Errorf("English pager changed:\n%s", en)
	}
}

func TestDataTableFollowsLanguage(t *testing.T) {
	t.Parallel()

	g := newRig(t)
	v := &View{loc: pseudoL(t)}
	rows := make([]ui.DataRow, 9)
	for i := range rows {
		rows[i] = ui.DataRow{Label: "r", Cells: []string{"1"}}
	}
	dt := ui.DataTable{Caption: "Hits", Columns: []string{"Day", "Hits"}, Rows: rows}
	if b := renderChrome(t, g, "hm/datatable", localized(v, dt)); !strings.Contains(b, chromeWant("{n} rows. Scroll inside the table to see them all.", i18n.N(9))) {
		t.Errorf("rows note not in the pseudo language:\n%s", b)
	}
	empty := ui.DataTable{Caption: "Hits"}
	if b := renderChrome(t, g, "hm/datatable", localized(v, empty)); !strings.Contains(b, chromeWant("No data in this range.")) {
		t.Error("empty note not in the pseudo language")
	}
	if b := renderChrome(t, g, "hm/datatable", dt); !strings.Contains(b, "9 rows. Scroll inside the table to see them all.") {
		t.Error("English rows note changed")
	}
	if b := renderChrome(t, g, "hm/datatable", empty); !strings.Contains(b, "No data in this range.") {
		t.Error("English empty note changed")
	}
}

func TestFormChromeFollowsLanguage(t *testing.T) {
	t.Parallel()

	g := newRig(t)
	pl := pseudoL(t)
	pv := &View{loc: pl, Section: "general", User: &CurrentUser{ID: "u-owner", Role: "owner"}}
	opts := []ui.Option{{Value: "a", Label: "A"}}
	type tc struct {
		name, partial string
		data          map[string]any
		en            []string // English words the page shows without a view
	}
	with := func(m map[string]any) map[string]any { // the same data with the view
		c := map[string]any{"V": pv}
		for k, v := range m {
			c[k] = v
		}
		return c
	}
	cases := []tc{
		{"field input", "hm/field", map[string]any{"ID": "f", "Name": "f", "Label": "Name", "Required": true}, []string{"Required"}},
		{"field radio", "hm/field", map[string]any{"ID": "f", "Name": "f", "Label": "Name", "Control": "radio", "Options": opts, "Required": true}, []string{"Required"}},
		{"field chipradio", "hm/field", map[string]any{"ID": "f", "Name": "f", "Label": "Name", "Control": "chipradio", "Options": opts, "Required": true}, []string{"Required"}},
		{"searchselect", "hm/searchselect", map[string]any{"ID": "s", "Name": "s", "Label": "Page", "Src": "/x", "Required": true}, []string{"Required", "Type to search", "Page results", "Type a name and pick a result."}},
		{"confirmcard", "hm/confirmcard-end", map[string]any{"Back": "/b", "Label": "Go"}, []string{"Cancel"}},
		{"dialog", "hm/dialog-end", map[string]any{"Primary": "Save", "PrimaryAttrs": map[string]string{"form": "f"}}, []string{"Cancel"}},
		{"callout", "hm/callout", map[string]any{"Kind": "info", "Body": "Hi", "DismissKey": "k"}, []string{"Dismiss"}},
		{"tabs", "hm/tabs", map[string]any{"Label": "Kinds", "Items": []ui.Tab{{Label: "All", Href: "/"}}, "More": ui.TabMore{ID: "m", Label: "More", Filter: "Filter", Items: []ui.Tab{{Label: "X", Href: "/x"}}}}, []string{"No match"}},
		{"section head", "hm/sectionheadact", map[string]any{"Overflow": []ui.Action{{Label: "Del", Href: "/d"}}}, []string{"More actions"}},
	}
	for _, c := range cases {
		body := renderChrome(t, g, c.partial, with(c.data))
		for _, en := range c.en {
			w := chromeWant(en)
			if en == "Page results" {
				w = chromeWant("{label} results", i18n.A("label", "Page"))
			}
			if !strings.Contains(body, w) {
				t.Errorf("%s: missing pseudo %q in:\n%s", c.name, en, firstLines(body, 8))
			}
		}
		if c.name == "section head" {
			continue // English needs a section; covered by the pseudo half
		}
		plain := renderChrome(t, g, c.partial, c.data)
		for _, en := range c.en {
			if !strings.Contains(plain, en) || strings.Contains(plain, i18ntest.Pseudo(en)) {
				t.Errorf("%s: without a view want English %q", c.name, en)
			}
		}
	}

	errs := func(n int) map[string]any {
		e := make([]ui.FieldError, n)
		for i := range e {
			e[i] = ui.FieldError{ID: "x", Label: "Email", Message: "bad"}
		}
		return map[string]any{"Errors": e, "V": pv}
	}
	if b := renderChrome(t, g, "hm/formerrors", errs(1)); !strings.Contains(b, chromeWant("There is a problem with this form")) {
		t.Errorf("one problem: %s", b)
	}
	if b := renderChrome(t, g, "hm/formerrors", errs(3)); !strings.Contains(b, chromeWant("There are {n} problems with this form", i18n.N(3))) {
		t.Errorf("three problems: %s", b)
	}
	plain := errs(3)
	delete(plain, "V")
	if b := renderChrome(t, g, "hm/formerrors", plain); !strings.Contains(b, "There are 3 problems with this form") {
		t.Errorf("English three problems: %s", b)
	}
	plain = errs(1)
	delete(plain, "V")
	if b := renderChrome(t, g, "hm/formerrors", plain); !strings.Contains(b, "There is a problem with this form") {
		t.Errorf("English one problem: %s", b)
	}

	dc := sampleDanger()
	if b := renderChrome(t, g, "hm/danger-confirm", localized(pv, dc)); !strings.Contains(b, chromeWant("Cancel")) {
		t.Error("danger card: Cancel not in the pseudo language")
	}
	if b := renderChrome(t, g, "hm/danger-confirm", dc); !strings.Contains(b, "Cancel") || strings.Contains(b, chromeWant("Cancel")) {
		t.Error("danger card: English Cancel lost")
	}
}

func TestConvertedPagesCarryChromeLanguage(t *testing.T) {
	// Sign-in: the Required markers follow the default language.
	ag := newAuthRig(t, true)
	pseudoDefault(t, ag.rig)
	wantAll(t, ag.do("GET", "/admin/login", "", nil, nil).Body.String(), "Required")
	en := newAuthRig(t, true).do("GET", "/admin/login", "", nil, nil).Body.String()
	if !strings.Contains(en, "Required") || strings.Contains(en, i18ntest.Pseudo("Required")) {
		t.Error("English sign-in lost its Required marker")
	}

	// Theme > Templates: the list table, the edit form errors, the confirm page.
	fs := &fakeSections{m: map[uuid.UUID]*sectiontemplate.SectionTemplate{}}
	tmpl := &sectiontemplate.SectionTemplate{ID: uuid.New(), Name: "Hero with CTA", SectionType: "hero", Content: jsontext.Value(`{"heading":"Hi"}`), UpdatedAt: time.Now()}
	fs.m[tmpl.ID] = tmpl
	g := newRig(t, func(d *Deps) { d.Growth.Sections = fs })
	pseudoDefault(t, g)
	wantAll(t, g.do("GET", "/admin/theme/templates", "owner-token", nil, nil).Body.String(), "Apply filters", "Loading results")
	u := "/admin/theme/templates/" + tmpl.ID.String()
	rec := g.do("POST", u, "owner-token", url.Values{"name": {""}}, nil)
	if rec.Code != 422 {
		t.Fatalf("blank name = %d", rec.Code)
	}
	wantAll(t, rec.Body.String(), "Required", "There is a problem with this form")
	wantAll(t, g.do("GET", u+"/delete", "owner-token", nil, nil).Body.String(), "Cancel")
}

func TestConvertedHistoryTableCarriesChromeLanguage(t *testing.T) {
	h := &fakeHistory{earliest: time.Date(2026, 1, 5, 8, 0, 0, 0, time.UTC)}
	g := newRig(t, func(d *Deps) {
		d.History = h
		d.AsOfLink = fakeAsOfLink
	})
	pseudoDefault(t, g)
	h.page = history.TimelinePage{Changes: []history.Change{
		{Kind: history.KindMenuItem, Verb: history.VerbAdded, At: time.Date(2026, 3, 13, 16, 0, 0, 0, time.UTC), Label: "Contact", Count: 3},
	}}
	body := g.do("GET", "/admin/history", "owner-token", nil, nil).Body.String()
	wantAll(t, body, "Apply filters", "Loading results")
}
