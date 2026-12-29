package admin

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/wpimport"
)

// A site on plain permalinks (?p=12) has old addresses no redirect rule can
// match. The scan said every old address "gets a 301 redirect" and the report
// said "None were needed: the old addresses are served as they are"; both now
// say that the ?p=, ?page_id=, ?cat= and ?tag= addresses forward by their WordPress id.
func TestImportPlainPermalinksScanAndReportSayHowTheyForward(t *testing.T) {
	g, f, ids := importRig(t)
	rep := *f.runs[ids["scanned"]].Report
	rep.Permalink, rep.PermalinkPattern, rep.PermalinkKept, rep.PlainPermalinks = "", "", false, true
	f.runs[ids["scanned"]].Report = &rep
	body := g.do("GET", "/admin/settings/import/wordpress/"+ids["scanned"].String(), "owner-token", nil, nil).Body.String()
	if strings.Contains(body, "every old address gets a 301 redirect") {
		t.Error("scan promises 301 redirects for plain permalinks")
	}
	if !strings.Contains(body, "addresses forward to them") {
		t.Error("scan does not say how the ?p= addresses are forwarded")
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
	if !strings.Contains(body, "No redirect rules: the old <code>?p=</code>, <code>?page_id=</code>, <code>?cat=</code> and <code>?tag=</code> addresses forward") {
		t.Error("report does not say how the old addresses are forwarded")
	}
}
