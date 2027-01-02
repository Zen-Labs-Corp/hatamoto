package admin

import (
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/importjob"
	"hatamoto.dev/core/internal/platformimport"
)

// addPlatformScan puts a scanned run of a source into the rig's import fake.
func addPlatformScan(f *fakeImport, n int, source string, rep *platformimport.Report) {
	rep.Source = source
	f.runs[pfID(n)] = &importjob.Run{ID: pfID(n), Source: source, Status: importjob.StatusScanned, Kind: importjob.KindFile, File: rep.File,
		Started: time.Date(2026, 4, 5, 6, 7, 0, 0, time.UTC), Options: importjob.DefaultOptions(), Platform: rep}
}

func TestPlatformScanFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)
	sub, ghost, feed := platformimport.SourceSubstack, platformimport.SourceGhost, platformimport.SourceFeed
	// cnt reads a count phrase the way the rows do: {n} in the page's number format.
	cnt := func(id string, n int, args ...i18n.Arg) string {
		return pl.Plural(id, n, append([]i18n.Arg{i18n.A("n", fmtNum(int64(n)))}, args...)...)
	}
	row := func(t *testing.T, body, label, value string) {
		t.Helper()
		wantEsc(t, body, "<dt>"+escaped(label)+"</dt><dd>", value, "</dd>")
	}

	t.Run("rows with an author picker", func(t *testing.T) {
		t.Parallel()
		g, _ := pseudoPlatformRig(t)
		body := g.do("GET", g.a.platformRunURL(sub, pfID(4)), "owner-token", nil, nil).Body.String()
		wantPlatformFrame(t, g, body, "Scan report", true)
		atEsc(t, body, `<p class="hm-muted">`, "Your export: {file}", "</p>", i18n.A("file", "roast-ledger-export.zip"))
		atEsc(t, body, `id="counts-title">`, "What is in the file", "</h2>")
		parts := []string{cnt("admin.import.platform_scan_paid", 38), cnt("admin.import.platform_scan_members", 6), cnt("admin.import.platform_scan_drafts", 9)}
		row(t, body, "Posts", pl.T("admin.import.platform_scan_posts", i18n.A("total", "214"), i18n.A("parts", strings.Join(parts, ", "))))
		row(t, body, "Authors", pl.T("admin.import.platform_scan_authors_pick"))
		row(t, body, "Images", cnt("admin.import.platform_scan_images", 1340))
		row(t, body, "Old addresses", pl.Plural("admin.import.platform_scan_redirects_example", 205, i18n.A("example", "/p/{slug}")))
		row(t, body, "Kept as is", "slugs, publish dates, excerpts, subtitles as excerpts, access levels")
		row(t, body, "Not imported", "comments, stats (12), member list (1)")
		atEsc(t, body, `<label class="hm-field__label" for="author">`, "Author for every post", "</label>")
		atEsc(t, body, `<p class="hm-field__help" id="author-help">`, "The file names no author for its posts. The person you pick is credited on all of them.", "</p>")
		atEsc(t, body, `<option value="" selected>`, "No author", "</option>")
		atEsc(t, body, `<span>`, "Import drafts", "</span>")
		atEsc(t, body, `<p class="hm-field__help" id="drafts-help">`, "Drafts stay drafts. Switch this off to leave them behind.", "</p>")
		atEsc(t, body, `<p class="hm-muted">`, "Nothing has been written yet.", "</p>")
		atEsc(t, body, `<span>`, "Use another file", "</span></a>")
		atEsc(t, body, `<span>`, "Download report", "</span></a>")
		atEsc(t, body, `<span>`, "Import posts", "</span></button>")
		for _, en := range []string{"<dt>Kept as is</dt>", "<dt>Not imported</dt>", ">What is in the file<", ">Import posts<", ">Use another file<", ">Download report<", ">Author for every post<", ">No author<", ">Nothing has been written yet.<", "bylines kept"} {
			if strings.Contains(body, en) {
				t.Errorf("English %q under the pack", en)
			}
		}
	})

	t.Run("rows with pages and a named author list", func(t *testing.T) {
		t.Parallel()
		g, _ := pseudoPlatformRig(t)
		body := g.do("GET", g.a.platformRunURL(ghost, pfID(3)), "owner-token", nil, nil).Body.String()
		parts := []string{cnt("admin.import.platform_scan_paid", 1), cnt("admin.import.platform_scan_members", 1), cnt("admin.import.platform_scan_tiers", 1), cnt("admin.import.platform_scan_drafts", 1)}
		row(t, body, "Posts", pl.Plural("admin.import.platform_scan_posts_pages", 1, i18n.A("total", "6"), i18n.A("parts", strings.Join(parts, ", "))))
		row(t, body, "Authors", pl.Plural("admin.import.platform_scan_authors", 2))
		row(t, body, "Old addresses", pl.Plural("admin.import.platform_scan_redirects_example", 11, i18n.A("example", "/{slug}")))
		atEsc(t, body, `id="warnings-title">`, "Warnings", "</h2>")
		if strings.Contains(body, `for="author"`) {
			t.Errorf("a named author list offers the picker")
		}
	})

	t.Run("singular forms, scheduled, audio", func(t *testing.T) {
		t.Parallel()
		g, f := pseudoPlatformRig(t)
		addPlatformScan(f, 10, sub, &platformimport.Report{File: "x.zip",
			Posts: platformimport.PostCounts{Total: 4, Scheduled: 2, Tiers: 1, Drafts: 1}, Pages: platformimport.PostCounts{Total: 2, Scheduled: 1},
			Authors: 1, Tags: 3, Images: 1, OldAddresses: 1, Audio: 1, AudioBytes: 2048})
		body := g.do("GET", g.a.platformRunURL(sub, pfID(10)), "owner-token", nil, nil).Body.String()
		parts := []string{cnt("admin.import.platform_scan_paid", 0), cnt("admin.import.platform_scan_members", 0), cnt("admin.import.platform_scan_tiers", 1),
			cnt("admin.import.platform_scan_drafts", 1), cnt("admin.import.platform_scan_scheduled", 3)}
		row(t, body, "Posts", pl.Plural("admin.import.platform_scan_posts_pages", 2, i18n.A("total", "6"), i18n.A("parts", strings.Join(parts, ", "))))
		row(t, body, "Authors", pl.Plural("admin.import.platform_scan_authors", 1))
		row(t, body, "Tags", "3")
		row(t, body, "Old addresses", pl.Plural("admin.import.platform_scan_redirects", 1))
		row(t, body, "Audio", pl.Plural("admin.import.platform_scan_audio", 1, i18n.A("size", humanSize(2048))))
		if pl.Plural("admin.import.platform_scan_authors", 1) == pl.Plural("admin.import.platform_scan_authors", 2) {
			t.Errorf("the pseudo pack has one form for authors")
		}
	})

	t.Run("feed card", func(t *testing.T) {
		t.Parallel()
		g, f := platformFeedRig(t)
		pseudoDefault(t, g)
		g.a.deps.Content.Media = newFakeMedia()
		addPlatformScan(f, 13, feed, &platformimport.Report{Title: "Notes", File: "one.xml", Posts: platformimport.PostCounts{Total: 1, Public: 1}, Audio: 1, AudioBytes: 2048,
			FeedFields: []string{"audio_url", "audio_length", "audio_type", "guid", "duration", "season", "episode", "episode_type", "explicit"}})
		addPlatformScan(f, 14, feed, &platformimport.Report{Title: "Notes", File: "none.xml", Posts: platformimport.PostCounts{Total: 1, Public: 1}})
		body := g.do("GET", g.a.platformRunURL(feed, pfID(9)), "owner-token", nil, nil).Body.String()
		wantEsc(t, body, `id="feed-summary">`, pl.Plural("admin.import.platform_feed_summary_audio", 3, i18n.A("title", "Notes"), i18n.A("audio", "2")), "</p>")
		atEsc(t, body, `id="feed-target-title">`, "Import into", "</h2>")
		atEsc(t, body, `<p class="hm-muted">`, "Pick the content type and the attribute each feed field goes into. Fields set to Do not import are listed in the report.", "</p>")
		atEsc(t, body, `<label class="hm-field__label" for="schema">`, "Content type", "</label>")
		atEsc(t, body, `role="region" aria-label="`, "Feed fields", `" tabindex="0">`)
		atEsc(t, body, `<caption class="hm-visually-hidden">`, "Feed fields and the attribute each goes into", "</caption>")
		atEsc(t, body, `<thead><tr><th scope="col">`, "Feed field", `</th><th scope="col">`+P("Goes into")+"</th>")
		atEsc(t, body, `<td data-label="`, "Goes into", `">`)
		atEsc(t, body, `<option value="" selected>`, "Do not import", "</option>")
		atEsc(t, body, `<span>`, "Show the fields of this type", "</span></button>")
		atEsc(t, body, `<legend class="hm-field__label">`, "Audio files", "</legend>")
		atEsc(t, body, `<span class="hm-radiocard__title">`, "Keep the original addresses", "</span>")
		atEsc(t, body, `<span class="hm-muted">`, "The audio stays where it is; entries point to it.", "</span>")
		atEsc(t, body, `<span class="hm-radiocard__title">`, "Copy into the media library", "</span>")
		wantEsc(t, body, `<span class="hm-muted">`, pl.T("admin.import.platform_audio_copy_limit", i18n.A("size", humanSize(1234567)), i18n.A("mb", "300")), "</span>")
		row(t, body, "Audio", pl.Plural("admin.import.platform_scan_audio", 2, i18n.A("size", humanSize(1234567))))
		// Every feed field name shown, and the mapping select's aria-label carrying it.
		body = g.do("GET", g.a.platformRunURL(feed, pfID(13)), "owner-token", nil, nil).Body.String()
		wantEsc(t, body, `id="feed-summary">`, pl.Plural("admin.import.platform_feed_summary_audio", 1, i18n.A("title", "Notes"), i18n.A("audio", "1")), "</p>")
		for _, ff := range platformimport.FeedFields {
			name := pl.T(platformFeedFieldLabels[ff.Key])
			wantEsc(t, body, `<th scope="row" class="hm-table__rowhead">`, name, "</th>")
			wantEsc(t, body, `aria-label="`, pl.T("admin.import.csv_map_column", i18n.A("column", name)), `"`)
			if strings.Contains(body, `<th scope="row" class="hm-table__rowhead">`+ff.Label+"</th>") {
				t.Errorf("English field name %q under the pack", ff.Label)
			}
		}
		row(t, body, "Audio", pl.Plural("admin.import.platform_scan_audio", 1, i18n.A("size", humanSize(2048))))
		// Without audio, and without a media store.
		body = g.do("GET", g.a.platformRunURL(feed, pfID(14)), "owner-token", nil, nil).Body.String()
		wantEsc(t, body, `id="feed-summary">`, pl.Plural("admin.import.platform_feed_summary", 1, i18n.A("title", "Notes")), "</p>")
		g.a.deps.Content.Media = nil
		body = g.do("GET", g.a.platformRunURL(feed, pfID(9)), "owner-token", nil, nil).Body.String()
		wantEsc(t, body, `<span class="hm-muted">`, pl.T("admin.import.platform_audio_copy", i18n.A("size", humanSize(1234567))), "</span>")
	})

	t.Run("no content type", func(t *testing.T) {
		t.Parallel()
		f := &fakeImport{runs: platformRuns()}
		g := newRig(t, func(d *Deps) {
			d.Import = f
			d.Content.Entities = newFakeEntities()
		})
		pseudoDefault(t, g)
		addPlatformScan(f, 9, feed, &platformimport.Report{Title: "Notes", File: "e.xml", Posts: platformimport.PostCounts{Total: 3, Public: 3}})
		body := g.do("GET", g.a.platformRunURL(feed, pfID(9)), "owner-token", nil, nil).Body.String()
		i := strings.Index(body, `id="feed-no-types"`)
		if i < 0 {
			t.Fatal("no notice")
		}
		wantEsc(t, body[i:], `<div class="hm-callout__body">`, P("There is no content type to import into, or the list could not be loaded. Create a content type, then reload this page."), "</div>")
	})
}

func TestPlatformScanRepliesFollowUserLanguage(t *testing.T) {
	t.Parallel()
	pl := pseudoL(t)
	g, f := platformFeedRig(t)
	pseudoDefault(t, g)
	post := func(source string, n int, v url.Values) (int, string) {
		rec := g.do("POST", g.a.platformRunURL(source, pfID(n))+"/start", "owner-token", v, nil)
		return rec.Code, rec.Body.String()
	}
	type reply struct {
		name, source string
		run          int
		form         url.Values
		status       int
		role, id     string
		args         []i18n.Arg
	}
	for _, tc := range []reply{
		{"unknown author", platformimport.SourceSubstack, 4, url.Values{"author": {"not-an-id"}}, http.StatusUnprocessableEntity, "alert", "admin.import.platform_choose_author", nil},
		{"unknown type", platformimport.SourceFeed, 9, url.Values{"schema": {"nope"}}, http.StatusUnprocessableEntity, "alert", "admin.import.platform_choose_type", nil},
		{"duplicate target", platformimport.SourceFeed, 9, url.Values{"schema": {"items"}, "map_guid": {"guid"}, "map_season": {"guid"}}, http.StatusUnprocessableEntity, "alert", "admin.import.platform_map_once", nil},
		// The type name is data: it prints as it is.
		{"stale mapping", platformimport.SourceFeed, 9, url.Values{"schema": {"items"}, "map_guid": {"missing"}}, http.StatusOK, "status", "admin.import.platform_map_not_fields", []i18n.Arg{i18n.A("type", "Items")}},
	} {
		code, body := post(tc.source, tc.run, tc.form)
		if code != tc.status {
			t.Errorf("%s: status %d, want %d", tc.name, code, tc.status)
		}
		wantEsc(t, body, `role="`+tc.role+`">`, pl.T(tc.id, tc.args...), "</div>")
		if en := adminEnglish().T(tc.id, tc.args...); strings.Contains(body, `">`+template.HTMLEscapeString(en)+"<") {
			t.Errorf("%s: English reply under the pack", tc.name)
		}
		atEsc(t, body, `<span>`, "Import posts", "</span>")
	}
	if len(f.started) != 0 {
		t.Errorf("Start was called %d times", len(f.started))
	}
}

func TestEveryFeedFieldHasALabelID(t *testing.T) {
	t.Parallel()
	for _, ff := range platformimport.FeedFields {
		id := platformFeedFieldLabels[ff.Key]
		if id == "" {
			t.Errorf("feed field %q has no label id", ff.Key)
			continue
		}
		if got := adminEnglish().T(id); got != ff.Label {
			t.Errorf("feed field %q: id %s reads %q, the engine says %q", ff.Key, id, got, ff.Label)
		}
	}
	if len(platformFeedFieldLabels) != len(platformimport.FeedFields) {
		t.Errorf("%d label ids for %d feed fields", len(platformFeedFieldLabels), len(platformimport.FeedFields))
	}
}
