package admin

import (
	"encoding/csv"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/wpimport"
)

func exportRedirectRows(t *testing.T, body string) [][]string {
	t.Helper()
	if !strings.HasPrefix(body, "\xEF\xBB\xBF") {
		t.Error("no BOM")
	}
	rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(body, "\xEF\xBB\xBF"))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func seedRedirects(fr *fakeRedirects, n int) {
	for i := range n {
		fr.add(fmt.Sprintf("/old-%03d", i), fmt.Sprintf("/new-%03d", i), 301)
	}
}

func TestRedirectExport(t *testing.T) {
	t.Parallel()

	g, fr := newRedirectRig(t)
	seedRedirects(fr, 118)
	fr.add("/off", "/elsewhere", 302).IsActive = false
	fr.add("/danger", "=cmd|calc", 301)

	rec := g.do("GET", "/admin/settings/redirects/export.csv", "owner-token", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("export = %d\n%s", rec.Code, rec.Body)
	}
	h := rec.Header()
	if !strings.HasPrefix(h.Get("Content-Type"), "text/csv") || !strings.HasPrefix(h.Get("Content-Disposition"), `attachment; filename="redirects-`) || h.Get("Cache-Control") != "no-store" || h.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("headers = %v", h)
	}
	rows := exportRedirectRows(t, rec.Body.String())
	if got := strings.Join(rows[0], ","); got != "source,target,code,enabled" {
		t.Errorf("header = %s", got)
	}
	if len(rows) != 121 {
		t.Fatalf("%d lines, want a header and 120 rules", len(rows))
	}
	seen := map[string][]string{}
	for _, r := range rows[1:] {
		seen[r[0]] = r
	}
	if got := seen["/danger"][1]; got != "'=cmd|calc" {
		t.Errorf("formula cell = %q, want it neutralised", got)
	}
	if got := seen["/off"]; got[2] != "302" || got[3] != "false" {
		t.Errorf("disabled rule = %v", got)
	}

	rows = exportRedirectRows(t, g.do("GET", "/admin/settings/redirects/export.csv?q=old-00", "owner-token", nil, nil).Body.String())
	if len(rows) != 11 {
		t.Errorf("search export has %d lines, want a header and 10 rules", len(rows))
	}

	if rec := g.do("GET", "/admin/settings/redirects/export.csv", "editor-token", nil, nil); rec.Code != 200 {
		t.Errorf("editor export = %d", rec.Code)
	}
	if rec := g.do("GET", "/admin/settings/redirects/export.csv", "", nil, nil); rec.Code != 303 {
		t.Errorf("signed out export = %d", rec.Code)
	}
	list := g.do("GET", "/admin/settings/redirects?q=old", "owner-token", nil, nil).Body.String()
	if !strings.Contains(list, `href="/admin/settings/redirects/export.csv?q=old"`) || !strings.Contains(list, "Export CSV") {
		t.Error("the list should link to the export with the current search")
	}
}

func TestRedirectExportNeedsStore(t *testing.T) {
	t.Parallel()

	g := newRig(t)
	if rec := g.do("GET", "/admin/settings/redirects/export.csv", "owner-token", nil, nil); rec.Code != 503 {
		t.Errorf("export without a store = %d, want 503", rec.Code)
	}
}

func TestRedirectExportRoundTrip(t *testing.T) {
	t.Parallel()

	g, fr := newRedirectRig(t)
	seedRedirects(fr, 118)
	fr.add("/off", "/elsewhere", 302).IsActive = false
	fr.add("/blog/**", "/articles/$1", 308)

	body := g.do("GET", "/admin/settings/redirects/export.csv", "owner-token", nil, nil).Body.String()
	parsed, err := wpimport.ParseRedirectsCSV(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed.Rows) != 120 {
		t.Fatalf("%d rows re-imported, want 120", len(parsed.Rows))
	}
	for _, row := range parsed.Rows {
		if row.Reason != "" {
			t.Errorf("line %d skipped: %s", row.Line, row.Reason)
			continue
		}
		var stored string
		for _, rd := range fr.rules {
			if rd.SourcePath == row.Rule.Source {
				stored = rd.TargetURL + " " + strconv.Itoa(rd.StatusCode) + " " + strconv.FormatBool(rd.IsActive)
			}
		}
		if want := row.Rule.Target + " " + strconv.Itoa(row.Rule.Code) + " " + strconv.FormatBool(row.Rule.Enabled); stored != want {
			t.Errorf("%s: stored %q, re-imported %q", row.Rule.Source, stored, want)
		}
	}
}
