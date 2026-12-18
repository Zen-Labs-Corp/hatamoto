package admin

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/wpimport"
)

// A site on plain permalinks (?p=12) has old addresses no redirect can match.
// The scan said every old address "gets a 301 redirect" and the report said
// "None were needed: the old addresses are served as they are"; both now say
// that the old addresses cannot be forwarded.
func TestImportPlainPermalinksScanAndReportSayTheyCannotBeForwarded(t *testing.T) {
	g, f, ids := importRig(t)
	rep := *f.runs[ids["scanned"]].Report
	rep.Permalink, rep.PermalinkPattern, rep.PermalinkKept, rep.PlainPermalinks = "", "", false, true
	f.runs[ids["scanned"]].Report = &rep
	body := g.do("GET", "/admin/settings/import/wordpress/"+ids["scanned"].String(), "owner-token", nil, nil).Body.String()
	if strings.Contains(body, "every old address gets a 301 redirect") {
		t.Error("scan promises 301 redirects for plain permalinks")
	}
	if !strings.Contains(body, "cannot be forwarded and will show the home page") {
		t.Error("scan does not say the ?p= addresses cannot be forwarded")
	}

	run := f.runs[ids["done"]]
	res := *run.Result
	res.Redirects, res.RedirectRules = 0, nil
	res.Report = &wpimport.Report{PlainPermalinks: true}
	run.Result = &res
	run.Redirects = nil
	body = g.do("GET", "/admin/settings/import/wordpress/"+ids["done"].String(), "owner-token", nil, nil).Body.String()
	if strings.Contains(body, "None were needed") {
		t.Error("report says no redirects were needed for a plain-permalink site")
	}
	if !strings.Contains(body, "None could be made: the old addresses use <code>?p=</code>") {
		t.Error("report does not say why no redirect was made")
	}
}
