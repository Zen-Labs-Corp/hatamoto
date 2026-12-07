//go:build integration

package platformimport

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/redirect"
	"hatamoto.dev/core/internal/wpimport"
)

// storedRedirects maps source path -> target of the redirects a source owns.
func (e *testEnv) storedRedirects(t *testing.T, source string) map[string]string {
	t.Helper()
	rows, err := e.pool.Query(context.Background(), `
		SELECT r.source_path, r.target_url FROM hatamoto_redirects r
		JOIN hatamoto_import_map m ON m.target_id = r.id AND m.kind = 'redirect' AND m.source LIKE $1`, source+":%")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var from, to string
		if err := rows.Scan(&from, &to); err != nil {
			t.Fatal(err)
		}
		out[from] = to
	}
	return out
}

// newPath is the public path of an imported entity.
func (e *testEnv) newPath(t *testing.T, key string) string {
	t.Helper()
	ctx := context.Background()
	var id string
	if err := e.pool.QueryRow(ctx, `SELECT id::text FROM hatamoto_entities WHERE metadata->>'import_key' = $1`, key).Scan(&id); err != nil {
		t.Fatal(err)
	}
	ent, err := e.d.Entities.GetEntity(ctx, mustUUID(t, id))
	if err != nil {
		t.Fatal(err)
	}
	if ent.Schema, err = e.d.Entities.GetSchema(ctx, ent.SchemaID); err != nil {
		t.Fatal(err)
	}
	snap, err := e.d.Entities.URLRegistry().Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return snap.EntityPath(ent, nil)
}

func TestImportRedirects_PerOldURL(t *testing.T) {
	e := newTestEnv(t, SourceSubstack)
	exp := readFixtureZip(t)
	picked := e.pickedPerson(t, SourceSubstack)
	o := Options{AuthorID: &picked, Drafts: true, SkipMedia: true}

	res := e.run(t, exp, o)
	noErrors(t, res)
	got := e.storedRedirects(t, SourceSubstack)
	if len(got) != 4 || res.Redirects != 4 {
		t.Fatalf("redirects = %v (result %d), want one per published post", got, res.Redirects)
	}
	for _, p := range exp.Posts {
		if p.Status != StatusPublished {
			if _, ok := got["/p/"+p.Slug]; ok {
				t.Errorf("draft %s got a redirect", p.Slug)
			}
			continue
		}
		if want := e.newPath(t, keyOf(SourceSubstack, KindPost, p.ID)); got["/p/"+p.Slug] != want {
			t.Errorf("/p/%s -> %q, want %q", p.Slug, got["/p/"+p.Slug], want)
		}
	}
	// A hit in the redirect service answers 301.
	if rd := e.d.Redirects.CheckRedirect(context.Background(), "/p/first-roast"); rd == nil || rd.StatusCode != 301 {
		t.Errorf("CheckRedirect = %+v", rd)
	}

	res = e.run(t, exp, o)
	noErrors(t, res)
	if again := e.storedRedirects(t, SourceSubstack); len(again) != 4 || res.Redirects != 0 || res.RedirectsRemoved != 0 {
		t.Errorf("second run: %v, new %d, removed %d", again, res.Redirects, res.RedirectsRemoved)
	}
}

func TestImportRedirects_JSON(t *testing.T) {
	e := newTestEnv(t, SourceGhost)
	exp := readFixtureJSON(t)
	o := Options{Drafts: true, SkipMedia: true}
	res := e.run(t, exp, o)
	noErrors(t, res)
	got := e.storedRedirects(t, SourceGhost)
	// The redirects file: a target that is an old address of a post goes to
	// that post's new address.
	if want := e.newPath(t, "ghost:post:p3"); got["/old-field-report"] != want {
		t.Errorf("/old-field-report -> %q, want %q", got["/old-field-report"], want)
	}
	if want := e.newPath(t, "ghost:page:p6"); got["/notebook"] != want {
		t.Errorf("/notebook -> %q, want %q", got["/notebook"], want)
	}
	// Every old address either redirects or already is the new address.
	for _, p := range exp.Posts {
		if p.Status != StatusPublished {
			continue
		}
		for _, old := range p.OldPaths {
			if _, ok := got[old]; !ok && old != e.newPath(t, keyOf(SourceGhost, p.Kind, p.ID)) {
				t.Errorf("%s has no redirect and is not the new address", old)
			}
		}
	}
	for _, a := range exp.Authors {
		if _, ok := got[a.OldPath]; !ok && a.OldPath != e.newPath(t, keyOf(SourceGhost, "author", a.ID)) {
			t.Errorf("author address %s has no redirect and is not the person path", a.OldPath)
		}
	}
	n := len(got)
	res = e.run(t, exp, o)
	noErrors(t, res)
	if again := e.storedRedirects(t, SourceGhost); len(again) != n || res.Redirects != 0 || res.RedirectsRemoved != 0 {
		t.Errorf("second run: %d rows (was %d), new %d, removed %d", len(again), n, res.Redirects, res.RedirectsRemoved)
	}
}

func TestImportRedirects_OwnerRedirectWins(t *testing.T) {
	e := newTestEnv(t, SourceSubstack)
	ctx := context.Background()
	_, _ = e.pool.Exec(ctx, `DELETE FROM hatamoto_redirects WHERE source_path = '/p/first-roast'`)
	t.Cleanup(func() { _, _ = e.pool.Exec(ctx, `DELETE FROM hatamoto_redirects WHERE source_path = '/p/first-roast'`) })
	if _, err := e.d.Redirects.CreateRedirect(ctx, &redirect.CreateRedirectInput{SourcePath: "/p/first-roast", TargetURL: "/owner-page", StatusCode: 302}); err != nil {
		t.Fatal(err)
	}
	picked := e.pickedPerson(t, SourceSubstack)
	res := e.run(t, readFixtureZip(t), Options{AuthorID: &picked, SkipMedia: true})
	noErrors(t, res)
	if len(res.URLConflicts) != 1 || res.URLConflicts[0].URL != "/p/first-roast" {
		t.Fatalf("conflicts = %+v", res.URLConflicts)
	}
	if rd := e.d.Redirects.CheckRedirect(ctx, "/p/first-roast"); rd == nil || rd.TargetURL != "/owner-page" {
		t.Errorf("the owner's redirect was changed: %+v", rd)
	}
	if _, ok := e.storedRedirects(t, SourceSubstack)["/p/first-roast"]; ok {
		t.Error("the owner's redirect is in the import map")
	}
}

// siteProber answers like the site: stored redirects with 301, imported
// entity paths with 200, anything else 404. blind paths answer 404 anyway.
func (e *testEnv) siteProber(t *testing.T, source string, blind ...string) wpimport.Prober {
	t.Helper()
	var live []string
	rows, err := e.pool.Query(context.Background(), `SELECT metadata->>'import_key' FROM hatamoto_entities WHERE metadata->>'import_key' LIKE $1 AND status = 'published'`, source+":%")
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var key string
		_ = rows.Scan(&key)
		live = append(live, key)
	}
	rows.Close()
	return wpimport.HandlerProber{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if slices.Contains(blind, r.URL.Path) {
			http.NotFound(w, r)
			return
		}
		if rd := e.d.Redirects.CheckRedirect(r.Context(), r.URL.Path); rd != nil {
			http.Redirect(w, r, rd.TargetURL, rd.StatusCode)
			return
		}
		for _, key := range live {
			if e.newPath(t, key) == r.URL.Path {
				w.WriteHeader(http.StatusOK)
				return
			}
		}
		http.NotFound(w, r)
	})}
}

func TestImportAudit_Substack(t *testing.T) {
	e := newTestEnv(t, SourceSubstack)
	exp := readFixtureZip(t)
	picked := e.pickedPerson(t, SourceSubstack)
	o := Options{AuthorID: &picked, Drafts: true, SkipMedia: true}
	e.run(t, exp, o) // entities and redirects exist; the audit run below only checks

	o.Audit = e.siteProber(t, SourceSubstack)
	res := e.run(t, exp, o)
	noErrors(t, res)
	if a := res.Audit; a == nil || a.Checked != 4 || a.Redirected != 4 || len(a.Failures) != 0 || len(a.Unresolved) != 0 {
		t.Fatalf("audit = %+v", a)
	}

	// An old address that does not resolve is listed.
	o.Audit = e.siteProber(t, SourceSubstack, "/p/paid-deep-dive")
	res = e.run(t, exp, o)
	if a := res.Audit; a == nil || len(a.Failures) != 1 || a.Failures[0].URL != "/p/paid-deep-dive" || a.Failures[0].Status != 404 {
		t.Fatalf("audit = %+v", a)
	}
}

func TestImportAudit_ConflictIsUnresolved(t *testing.T) {
	e := newTestEnv(t, SourceSubstack)
	ctx := context.Background()
	_, _ = e.pool.Exec(ctx, `DELETE FROM hatamoto_redirects WHERE source_path = '/p/first-roast'`)
	t.Cleanup(func() { _, _ = e.pool.Exec(ctx, `DELETE FROM hatamoto_redirects WHERE source_path = '/p/first-roast'`) })
	if _, err := e.d.Redirects.CreateRedirect(ctx, &redirect.CreateRedirectInput{SourcePath: "/p/first-roast", TargetURL: "/owner-page", StatusCode: 301}); err != nil {
		t.Fatal(err)
	}
	picked := e.pickedPerson(t, SourceSubstack)
	exp := readFixtureZip(t)
	e.run(t, exp, Options{AuthorID: &picked, SkipMedia: true})
	res := e.run(t, exp, Options{AuthorID: &picked, SkipMedia: true, Audit: e.siteProber(t, SourceSubstack)})
	if a := res.Audit; a == nil || len(a.Unresolved) != 1 || a.Unresolved[0].URL != "/p/first-roast" {
		t.Fatalf("audit = %+v", res.Audit)
	}
}

// An old address with pattern characters (a feed link ending in /news/**) is
// listed and never stored: a wildcard source would redirect a whole prefix.
func TestImportRedirects_PatternOldPathNotStored(t *testing.T) {
	e := newTestEnv(t, SourceFeed)
	exp := readFixtureFeed(t, "rss.xml")
	exp.Posts[0].OldPaths = []string{"/news/**"}
	res := e.run(t, exp, Options{Drafts: true, SkipMedia: true})
	noErrors(t, res)
	for from := range e.storedRedirects(t, SourceFeed) {
		if strings.ContainsAny(from, redirectPatternChars) {
			t.Errorf("pattern source stored: %q", from)
		}
	}
	if !slices.ContainsFunc(res.Warnings, func(w string) bool { return strings.Contains(w, `"/news/**"`) }) {
		t.Errorf("rejected address not listed: %v", res.Warnings)
	}
	if n := e.count(t, `SELECT count(*) FROM hatamoto_redirects WHERE source_path LIKE '/news/%'`); n != 0 {
		t.Errorf("%d /news/ redirects stored", n)
	}
}

// Every redirect source is checked for pattern characters, not only the old
// addresses of posts: an author slug of "**" must not become a catch-all.
func TestImportRedirects_PatternAuthorAndTagPathsNotStored(t *testing.T) {
	e := newTestEnv(t, SourceGhost)
	exp := readFixtureJSON(t)
	exp.Authors[0].OldPath = "/author/**"
	exp.Tags[0].OldPath = "/tag/a/**"
	res := e.run(t, exp, Options{Drafts: true, SkipMedia: true})
	noErrors(t, res)
	for from := range e.storedRedirects(t, SourceGhost) {
		if strings.ContainsAny(from, redirectPatternChars) {
			t.Errorf("pattern source stored: %q", from)
		}
	}
	for _, old := range []string{`"/author/**"`, `"/tag/a/**"`} {
		if !slices.ContainsFunc(res.Warnings, func(w string) bool { return strings.Contains(w, old) }) {
			t.Errorf("%s not listed: %v", old, res.Warnings)
		}
	}
	if n := e.count(t, `SELECT count(*) FROM hatamoto_redirects WHERE source_path LIKE '/author/%' OR source_path LIKE '/tag/a/%'`); n != 0 {
		t.Errorf("%d pattern redirects stored", n)
	}
}
