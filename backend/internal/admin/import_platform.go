package admin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/importjob"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/platformimport"
	"hatamoto.dev/core/internal/safefetch"
	"hatamoto.dev/core/internal/wpimport"
)

const (
	platformUploadPath = "/settings/import/platforms"
	// platformBodyLimit bounds an upload of an export file and a little more.
	platformBodyLimit = platformimport.MaxFileBytes + 1<<20
	// platformFormLimit bounds the start and cancel forms.
	platformFormLimit = 64 << 10
)

// The platform import: its pages, replies and 413 texts.
var (
	msgImportPlatformFeed               = i18n.AM("admin.import.platform_feed", "RSS or Atom feed")
	msgImportPlatformStepImport         = i18n.AM("admin.import.platform_step_import", "Import")
	msgImportPlatformURLCheck           = i18n.AM("admin.import.platform_url_check", "URL check")
	msgImportPlatformCrumb              = i18n.AM("admin.import.platform_crumb", "Other platforms")
	msgImportPlatformTitle              = i18n.AM("admin.import.platform_title", "Import from another platform")
	msgImportPlatformRunLabel           = i18n.AM("admin.import.platform_run_label", "{source}, {file}")
	msgImportPlatformSourceNotFoundBody = i18n.AM("admin.import.platform_source_not_found_body", "There is no import from that source.")
	msgImportPlatformReportFail         = i18n.AM("admin.import.platform_report_fail", "The report could not be created.")

	msgImportPlatformFeedAddress     = i18n.AM("admin.import.platform_feed_address", "Feed address")
	msgImportPlatformNotBoth         = i18n.AM("admin.import.platform_not_both", "Give a file or a feed address, not both.")
	msgImportPlatformChoose          = i18n.AM("admin.import.platform_choose", "Choose the export file or enter a feed address.")
	msgImportPlatformTooLarge        = i18n.AM("admin.import.platform_too_large", "The file is larger than the limit.")
	msgImportPlatformUnknownFile     = i18n.AM("admin.import.platform_unknown_file", "This file is not a content export we can read. Upload the export zip, the JSON content export, or an RSS or Atom feed.")
	msgImportPlatformFeedScheme      = i18n.AM("admin.import.platform_feed_scheme", "Enter the feed address starting with http:// or https://.")
	msgImportPlatformFeedTooLarge    = i18n.AM("admin.import.platform_feed_too_large", "The feed is larger than {mb} MB.")
	msgImportPlatformFeedPrivate     = i18n.AM("admin.import.platform_feed_private", "That address points to a private or internal network, which is not allowed.")
	msgImportPlatformFeedFetchFail   = i18n.AM("admin.import.platform_feed_fetch_fail", "The feed could not be fetched.")
	msgImportPlatformFeedNotFeed     = i18n.AM("admin.import.platform_feed_not_feed", "That address did not return an RSS or Atom feed.")
	msgImportPlatformResumeOtherKind = i18n.AM("admin.import.platform_resume_other_kind", "This is not the same kind of file as the first upload. Upload the same export again.")
	msgImportPlatformResumeAgain     = i18n.AM("admin.import.platform_resume_again", "Upload the same export file again.")

	msgImportPlatformTooLargeMB = i18n.AM("admin.import.platform_too_large_mb", "The file is larger than {mb} MB.")

	msgImportPlatformPhaseInspect   = i18n.AM("admin.import.platform_phase_inspect", "Checking the site")
	msgImportPlatformPhaseMedia     = i18n.AM("admin.import.platform_phase_media", "Images")
	msgImportPlatformPhaseAuthors   = i18n.AM("admin.import.platform_phase_authors", "People")
	msgImportPlatformPhaseTerms     = i18n.AM("admin.import.platform_phase_terms", "Tags")
	msgImportPlatformPhaseContent   = i18n.AM("admin.import.platform_phase_content", "Posts and pages")
	msgImportPlatformPhaseRedirects = i18n.AM("admin.import.platform_phase_redirects", "Old addresses")
	msgImportPlatformPhaseFinish    = i18n.AM("admin.import.platform_phase_finish", "Finishing")
	msgImportPlatformProgressTitle  = i18n.AM("admin.import.platform_progress_title", "Importing your posts")
	msgImportPlatformScanningTitle  = i18n.AM("admin.import.platform_scanning_title", "Scanning the file")

	msgImportPlatformSumCreated          = i18n.AM("admin.import.platform_sum_created", "Posts and pages created")
	msgImportPlatformSumUpdated          = i18n.AM("admin.import.platform_sum_updated", "Posts and pages updated")
	msgImportPlatformSumFailed           = i18n.AM("admin.import.platform_sum_failed", "Posts and pages that failed")
	msgImportPlatformSumSkipped          = i18n.AM("admin.import.platform_sum_skipped", "Posts and pages skipped")
	msgImportPlatformSumPeople           = i18n.AM("admin.import.platform_sum_people", "People")
	msgImportPlatformSumTags             = i18n.AM("admin.import.platform_sum_tags", "Tags")
	msgImportPlatformSumImagesCopied     = i18n.AM("admin.import.platform_sum_images_copied", "Images copied")
	msgImportPlatformSumImagesReused     = i18n.AM("admin.import.platform_sum_images_reused", "Images reused")
	msgImportPlatformSumImagesFailed     = i18n.AM("admin.import.platform_sum_images_failed", "Images that failed")
	msgImportPlatformSumRedirectsRemoved = i18n.AM("admin.import.platform_sum_redirects_removed", "Redirects removed")
	msgImportPlatformSumAudioCopied      = i18n.AM("admin.import.platform_sum_audio_copied", "Audio files copied")
	msgImportPlatformSumAudioLinked      = i18n.AM("admin.import.platform_sum_audio_linked", "Audio files kept at their address")

	// The scan page (platform-scan.html and the rows, feed mapping and start replies behind it).
	msgImportPlatformScanPosts            = i18n.AM("admin.import.platform_scan_posts", "{total} ({parts})")
	msgImportPlatformScanPostsPages       = i18n.AP("admin.import.platform_scan_posts_pages", "{total} ({parts}), including {n} pages", "one", "{total} ({parts}), including {n} page")
	msgImportPlatformScanPaid             = i18n.AP("admin.import.platform_scan_paid", "{n} paid", "one", "{n} paid")
	msgImportPlatformScanMembers          = i18n.AP("admin.import.platform_scan_members", "{n} members-only", "one", "{n} members-only")
	msgImportPlatformScanTiers            = i18n.AP("admin.import.platform_scan_tiers", "{n} for tiers", "one", "{n} for tiers")
	msgImportPlatformScanDrafts           = i18n.AP("admin.import.platform_scan_drafts", "{n} drafts", "one", "{n} drafts")
	msgImportPlatformScanScheduled        = i18n.AP("admin.import.platform_scan_scheduled", "{n} scheduled", "one", "{n} scheduled")
	msgImportPlatformScanAuthorsNone      = i18n.AM("admin.import.platform_scan_authors_none", "None named in the file")
	msgImportPlatformScanAuthorsPick      = i18n.AM("admin.import.platform_scan_authors_pick", "None in the file: you pick the author below")
	msgImportPlatformScanAuthors          = i18n.AP("admin.import.platform_scan_authors", "{n} people, bylines kept", "one", "{n} person, bylines kept")
	msgImportPlatformScanRedirects        = i18n.AP("admin.import.platform_scan_redirects", "{n} redirects", "one", "{n} redirect")
	msgImportPlatformScanRedirectsExample = i18n.AP("admin.import.platform_scan_redirects_example", "{n} redirects, {example} to your site's addresses", "one", "{n} redirect, {example} to your site's addresses")
	msgImportPlatformScanImages           = i18n.AP("admin.import.platform_scan_images", "{n} to copy to your media library", "one", "{n} to copy to your media library")
	msgImportPlatformScanAudio            = i18n.AP("admin.import.platform_scan_audio", "{n} items with audio, {size} declared", "one", "{n} item with audio, {size} declared")
	msgImportPlatformRowTags              = i18n.AM("admin.import.platform_row_tags", "Tags")
	msgImportPlatformRowImages            = i18n.AM("admin.import.platform_row_images", "Images")
	msgImportPlatformRowOldAddresses      = i18n.AM("admin.import.platform_row_old_addresses", "Old addresses")
	msgImportPlatformRowKept              = i18n.AM("admin.import.platform_row_kept", "Kept as is")
	msgImportPlatformRowNotImported       = i18n.AM("admin.import.platform_row_not_imported", "Not imported")
	msgImportPlatformRowAudio             = i18n.AM("admin.import.platform_row_audio", "Audio")

	msgImportPlatformFeedSummary      = i18n.AP("admin.import.platform_feed_summary", "Feed: {title}, {n} items", "one", "Feed: {title}, {n} item")
	msgImportPlatformFeedSummaryAudio = i18n.AP("admin.import.platform_feed_summary_audio", "Feed: {title}, {n} items, {audio} with audio", "one", "Feed: {title}, {n} item, {audio} with audio")
	msgImportPlatformMapSkip          = i18n.AM("admin.import.platform_map_skip", "Do not import")
	msgImportPlatformAudioCopy        = i18n.AM("admin.import.platform_audio_copy", "Copies about {size} as declared by the feed.")
	msgImportPlatformAudioCopyLimit   = i18n.AM("admin.import.platform_audio_copy_limit", "Copies about {size} as declared by the feed. Files over {mb} MB stay linked.")
	msgImportPlatformAudioKeepTitle   = i18n.AM("admin.import.platform_audio_keep_title", "Keep the original addresses")
	msgImportPlatformAudioKeepDesc    = i18n.AM("admin.import.platform_audio_keep_desc", "The audio stays where it is; entries point to it.")
	msgImportPlatformAudioCopyTitle   = i18n.AM("admin.import.platform_audio_copy_title", "Copy into the media library")

	msgImportPlatformFieldAudioURL    = i18n.AM("admin.import.platform_field_audio_url", "Audio address")
	msgImportPlatformFieldAudioLength = i18n.AM("admin.import.platform_field_audio_length", "Audio size (bytes)")
	msgImportPlatformFieldAudioType   = i18n.AM("admin.import.platform_field_audio_type", "Audio type")
	msgImportPlatformFieldGUID        = i18n.AM("admin.import.platform_field_guid", "GUID")
	msgImportPlatformFieldDuration    = i18n.AM("admin.import.platform_field_duration", "Duration")
	msgImportPlatformFieldSeason      = i18n.AM("admin.import.platform_field_season", "Season")
	msgImportPlatformFieldEpisode     = i18n.AM("admin.import.platform_field_episode", "Episode number")
	msgImportPlatformFieldEpisodeType = i18n.AM("admin.import.platform_field_episode_type", "Episode type")
	msgImportPlatformFieldExplicit    = i18n.AM("admin.import.platform_field_explicit", "Explicit")

	msgImportPlatformImportPosts  = i18n.AM("admin.import.platform_import_posts", "Import posts")
	msgImportPlatformChooseAuthor = i18n.AM("admin.import.platform_choose_author", "Choose an author from the list.")
	msgImportPlatformChooseType   = i18n.AM("admin.import.platform_choose_type", "Choose a content type from the list.")
	msgImportPlatformMapNotFields = i18n.AM("admin.import.platform_map_not_fields", "Some chosen attributes are not fields of {type}. Check the mapping against its fields, then import.")
	msgImportPlatformMapOnce      = i18n.AM("admin.import.platform_map_once", "Choose each attribute once.")
)

// platformSourceDef is how an import source is named on screen: a product
// name as is (Label) or a catalog id (LabelID).
type platformSourceDef struct{ Label, LabelID string }

// label names the source in l: a product name as is, anything else by its id.
func (d platformSourceDef) label(l i18n.Localizer) string {
	if d.LabelID != "" {
		return l.T(d.LabelID)
	}
	return d.Label
}

// platformSources are the sources the wizard takes, by importer name.
var platformSources = map[string]platformSourceDef{
	platformimport.SourceSubstack: {Label: "Substack"},
	platformimport.SourceGhost:    {Label: "Ghost"},
	platformimport.SourceFeed:     {LabelID: msgImportPlatformFeed},
}

var platformSteps = []string{msgImportStepSource, msgImportStepScan, msgImportPlatformStepImport, msgImportPlatformURLCheck}

func platformStepList(l i18n.Localizer, current int) []ui.Step {
	out := make([]ui.Step, len(platformSteps))
	for i, id := range platformSteps {
		out[i] = ui.Step{Label: l.T(id), Current: i == current, Done: i < current}
	}
	return out
}

// platformImportPath splits p (below the admin prefix) when it belongs to the
// platform import: the upload page gives source "" and rest ""; a registered
// source gives its name and what follows it ("", "/<id>", "/<id>/start", ...).
func platformImportPath(p, prefix string) (source, rest string, ok bool) {
	tail, found := strings.CutPrefix(p, prefix+"/settings/import/")
	if !found {
		return "", "", false
	}
	name, rest, _ := strings.Cut(tail, "/")
	if name == "platforms" {
		return "", rest, rest == ""
	}
	if _, reg := platformSources[name]; !reg {
		return "", "", false
	}
	if rest != "" {
		rest = "/" + rest
	}
	return name, rest, true
}

// platformRunsShown caps the earlier imports listed on the upload page.
const platformRunsShown = 20

// platformExts are the file extensions the upload takes.
// platformAccept is the accept attribute of the file fields.
const platformAccept = ".zip,.json,.xml,.rss,.atom,application/zip,application/json,application/xml,application/rss+xml,application/atom+xml"

var platformExts = map[string]bool{".zip": true, ".json": true, ".xml": true, ".rss": true, ".atom": true}

func (a *Admin) mountImportPlatforms(owner *httpx.Group) {
	owner.HandleFunc("GET "+platformUploadPath, a.handlePlatformSource)
	owner.HandleFunc("POST "+platformUploadPath, a.handlePlatformBegin)
	owner.HandleFunc("GET /settings/import/{source}", a.handlePlatformSource)
	owner.HandleFunc("GET /settings/import/{source}/{id}", a.handlePlatformRun)
	owner.HandleFunc("POST /settings/import/{source}/{id}/start", a.handlePlatformStart)
	owner.HandleFunc("POST /settings/import/{source}/{id}/resume", a.handlePlatformResume)
	owner.HandleFunc("POST /settings/import/{source}/{id}/cancel", a.handlePlatformCancel)
	owner.HandleFunc("GET /settings/import/{source}/{id}/report.json", a.handlePlatformReportJSON)
}

// platformRunURL is the address of a run of a platform importer.
func (a *Admin) platformRunURL(source string, id uuid.UUID) string {
	return a.adminPath + "/settings/import/" + source + "/" + id.String()
}

// memberFileText is the refusal of a member list: it names the members plugin
// when one is installed.
func (a *Admin) memberFileText() string {
	if pa := a.deps.Growth.Plugins; pa != nil {
		for _, p := range pa.Plugins() {
			if p.Name == "members" {
				return platformimport.MemberFileMessage(true)
			}
		}
	}
	return platformimport.MemberFileMessage(false)
}

type platformSourceData struct {
	Steps   []ui.Step
	Errors  map[string]string
	Summary []ui.FieldError
	Recent  []importRunRow
	Trend   ui.Tracker
	Accept  string
	MaxMB   int
	// FeedMaxMB is the size cap of a feed fetched from an address.
	FeedMaxMB int
}

// platformCrumbs is Settings, Tools, Other platforms, then the step. Like the
// CSV wizard, these pages live under the WordPress import tab's path but are
// not that page.
func (a *Admin) platformCrumbs(l i18n.Localizer, step string) []Crumb {
	trail := a.areaCrumbs("import")
	trail = trail[:len(trail)-1]
	if step == "" {
		return append(trail, Crumb{Label: l.T(msgImportPlatformCrumb)})
	}
	return append(trail, Crumb{Label: l.T(msgImportPlatformCrumb), Href: a.adminPath + platformUploadPath}, Crumb{Label: step})
}

func (a *Admin) renderPlatformSource(w http.ResponseWriter, r *http.Request, svc ImportService, status int, d platformSourceData) {
	l := a.requestLocalizer(r)
	d.Steps, d.MaxMB, d.FeedMaxMB = platformStepList(l, 0), platformimport.MaxFileBytes>>20, platformimport.MaxFeedBytes>>20
	d.Accept = platformAccept
	var runs []importjob.Run
	for _, src := range platformimport.Sources() {
		if rs, err := svc.RecentSource(r.Context(), src, platformRunsShown); err == nil {
			runs = append(runs, rs...)
		}
	}
	sort.SliceStable(runs, func(i, j int) bool { return runs[i].Started.After(runs[j].Started) })
	runs = runs[:min(len(runs), platformRunsShown)]
	for _, run := range runs {
		d.Recent = append(d.Recent, importRunRow{Href: a.platformRunURL(run.Source, run.ID), Source: platformRunLabel(l, run), Started: fmtDateTime(run.Started.UTC()), Status: importStatusBadge(l, run.Status)})
	}
	d.Trend = importTrend(l, d.Recent, runs)
	v := a.NewView(w, r, l.T(msgImportPlatformTitle))
	v.Crumbs = a.platformCrumbs(l, "")
	v.Data = d
	v.Width = "narrow"
	a.Render(w, r, status, "import/platform-source", v)
}

// platformRunLabel names a run by its source and file.
func platformRunLabel(l i18n.Localizer, run importjob.Run) string {
	label := platformSources[run.Source].label(l)
	if run.File != "" {
		return l.T(msgImportPlatformRunLabel, i18n.A("source", label), i18n.A("file", run.File))
	}
	return label
}

func (a *Admin) handlePlatformSource(w http.ResponseWriter, r *http.Request) {
	svc, ok := a.importService(w, r)
	if !ok {
		return
	}
	if name := r.PathValue("source"); name != "" {
		if _, reg := platformSources[name]; !reg {
			a.errorBackT(w, r, http.StatusNotFound, msgImportRunNotFound, msgImportPlatformSourceNotFoundBody, a.adminPath+platformUploadPath, msgImportBackImport)
			return
		}
	}
	a.renderPlatformSource(w, r, svc, http.StatusOK, platformSourceData{})
}

func (a *Admin) platformFieldError(w http.ResponseWriter, r *http.Request, svc ImportService, msg string) {
	a.platformFieldErrorOn(w, r, svc, "export", msgImportFieldWXR, msg)
}

// platformFieldErrorOn refuses the source form on one of its two inputs.
func (a *Admin) platformFieldErrorOn(w http.ResponseWriter, r *http.Request, svc ImportService, id, labelID, msg string) {
	a.renderPlatformSource(w, r, svc, http.StatusUnprocessableEntity, platformSourceData{Errors: map[string]string{id: msg},
		Summary: []ui.FieldError{{ID: id, Label: a.T(r, labelID), Message: msg}}})
}

// fetchFeed downloads a feed address the owner typed; private hosts are refused.
func (a *Admin) fetchFeed(ctx context.Context, addr string) (string, error) {
	if a.feedFetch != nil {
		return a.feedFetch(ctx, addr)
	}
	return platformimport.FetchFeed(ctx, addr, false)
}

func (a *Admin) handlePlatformBegin(w http.ResponseWriter, r *http.Request) {
	svc, ok := a.importService(w, r)
	if !ok {
		return
	}
	l := a.requestLocalizer(r)
	if err := parseImportUpload(w, r); err != nil {
		a.platformFieldError(w, r, svc, uploadErrorMessage(l, err))
		return
	}
	f, hdr, err := r.FormFile("export")
	addr := strings.TrimSpace(r.PostFormValue("feed_url"))
	switch {
	case err == nil && addr != "":
		f.Close()
		a.platformFieldErrorOn(w, r, svc, "feed_url", msgImportPlatformFeedAddress, l.T(msgImportPlatformNotBoth))
		return
	case err != nil && addr == "":
		a.platformFieldError(w, r, svc, l.T(msgImportPlatformChoose))
		return
	case err != nil:
		a.beginFromFeedAddress(w, r, svc, addr)
		return
	}
	defer f.Close()
	detected, err := platformimport.Detect(f, hdr.Size, hdr.Filename)
	switch {
	case errors.Is(err, platformimport.ErrMemberFile):
		a.platformFieldError(w, r, svc, a.memberFileText())
		return
	case errors.Is(err, platformimport.ErrTooLarge):
		a.platformFieldError(w, r, svc, l.T(msgImportPlatformTooLarge))
		return
	case err != nil:
		a.platformFieldError(w, r, svc, l.T(msgImportPlatformUnknownFile))
		return
	}
	if !platformExts[strings.ToLower(path.Ext(hdr.Filename))] {
		a.platformFieldError(w, r, svc, l.T(msgImportPlatformUnknownFile))
		return
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		a.platformFieldError(w, r, svc, uploadErrorMessage(l, err))
		return
	}
	a.beginPlatformRun(w, r, svc, detected, f, hdr.Filename)
}

// feedWriteWindow covers the feed download (60 s) plus starting the run.
const feedWriteWindow = 90 * time.Second

// beginFromFeedAddress fetches the feed at addr and starts a feed run on it.
func (a *Admin) beginFromFeedAddress(w http.ResponseWriter, r *http.Request, svc ImportService, addr string) {
	l := a.requestLocalizer(r)
	fail := func(msg string) { a.platformFieldErrorOn(w, r, svc, "feed_url", msgImportPlatformFeedAddress, msg) }
	u, perr := url.Parse(addr)
	if perr != nil || safefetch.CheckScheme(u) != nil || u.Host == "" {
		fail(l.T(msgImportPlatformFeedScheme))
		return
	}
	// The fetch may take up to a minute; keep the response writable after it.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(feedWriteWindow))
	tmp, err := a.fetchFeed(r.Context(), addr)
	if err != nil {
		if errors.Is(err, platformimport.ErrTooLarge) {
			fail(l.T(msgImportPlatformFeedTooLarge, i18n.A("mb", strconv.Itoa(platformimport.MaxFeedBytes>>20))))
			return
		}
		a.logger().Info("import: feed fetch failed", "err", oneLine(err.Error()))
		if errors.Is(err, safefetch.ErrBlocked) {
			fail(l.T(msgImportPlatformFeedPrivate))
			return
		}
		fail(l.T(msgImportPlatformFeedFetchFail))
		return
	}
	defer os.Remove(tmp)
	f, err := os.Open(tmp)
	if err != nil {
		a.logger().Error("import: opening the fetched feed failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgImportBeginFail)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		a.logger().Error("import: reading the fetched feed failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgImportBeginFail)
		return
	}
	name := u.Hostname() + ".xml"
	if detected, err := platformimport.Detect(f, info.Size(), name); err != nil || detected != platformimport.SourceFeed {
		fail(l.T(msgImportPlatformFeedNotFeed))
		return
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		fail(uploadErrorMessage(l, err))
		return
	}
	a.beginPlatformRun(w, r, svc, platformimport.SourceFeed, f, name)
}

// beginPlatformRun hands the file to the import service and shows the run.
func (a *Admin) beginPlatformRun(w http.ResponseWriter, r *http.Request, svc ImportService, source string, f io.Reader, name string) {
	id, err := svc.Begin(r.Context(), importActor(r), importjob.Source{Kind: importjob.KindFile, Platform: source, WXR: f, WXRName: name})
	var verr *importjob.ValidationError
	if errors.As(err, &verr) {
		a.platformFieldError(w, r, svc, verr.Message)
		return
	}
	if err != nil {
		a.logger().Error("import: begin failed", "source", source, "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgImportBeginFail)
		return
	}
	http.Redirect(w, r, a.platformRunURL(source, id), http.StatusSeeOther)
}

// loadPlatformRun reads the run named in the path of a platform route; it
// answers the error page itself.
func (a *Admin) loadPlatformRun(w http.ResponseWriter, r *http.Request) (ImportService, *importjob.Run, bool) {
	svc, ok := a.importService(w, r)
	if !ok {
		return nil, nil, false
	}
	source := r.PathValue("source")
	id, err := uuid.Parse(r.PathValue("id"))
	if _, reg := platformSources[source]; !reg || err != nil {
		a.platformNotFound(w, r)
		return nil, nil, false
	}
	run, err := svc.GetSource(r.Context(), id, source)
	if errors.Is(err, importjob.ErrNotFound) {
		a.platformNotFound(w, r)
		return nil, nil, false
	}
	if err != nil {
		a.logger().Error("import: load run failed", "source", source, "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgImportLoadFail)
		return nil, nil, false
	}
	return svc, run, true
}

func (a *Admin) platformNotFound(w http.ResponseWriter, r *http.Request) {
	a.errorBackT(w, r, http.StatusNotFound, msgImportRunNotFound, msgImportRunNotFoundBody, a.adminPath+platformUploadPath, msgImportBackImport)
}

// platformActionFailed answers a Start error; it reports whether it did.
func (a *Admin) platformActionFailed(w http.ResponseWriter, r *http.Request, run *importjob.Run, err error) bool {
	back := a.platformRunURL(run.Source, run.ID)
	switch {
	case err == nil:
		return false
	case errors.Is(err, importjob.ErrBusy), errors.Is(err, importjob.ErrState):
		a.SetFlash(w, r, "info", a.T(r, msgImportActionMovedOn))
		http.Redirect(w, r, back, http.StatusSeeOther)
	case errors.Is(err, importjob.ErrImportRunning):
		a.SetFlash(w, r, "error", a.T(r, msgImportActionOtherRunning))
		http.Redirect(w, r, back, http.StatusSeeOther)
	case errors.Is(err, importjob.ErrNotFound):
		a.platformNotFound(w, r)
	default:
		var verr *importjob.ValidationError
		if errors.As(err, &verr) {
			a.SetFlash(w, r, "error", verr.Message)
			http.Redirect(w, r, back, http.StatusSeeOther)
			return true
		}
		a.logger().Error("import: action failed", "run", run.ID, "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgImportActionFailed)
	}
	return true
}

// handlePlatformRun shows a run by where it is: progress while it scans or
// imports, the scan report once scanned, the report when it ended.
func (a *Admin) handlePlatformRun(w http.ResponseWriter, r *http.Request) {
	_, run, ok := a.loadPlatformRun(w, r)
	if !ok {
		return
	}
	// A poll that finds the run in another state moves the whole page on.
	if poll := r.URL.Query().Get("poll"); poll != "" && IsHTMX(r) && poll != run.Status {
		Redirect(w, r, a.platformRunURL(run.Source, run.ID))
		return
	}
	switch {
	case run.Status == importjob.StatusScanning || run.Status == importjob.StatusRunning:
		a.renderPlatformProgress(w, r, run)
	case run.Status == importjob.StatusScanned && run.Platform != nil:
		a.renderPlatformScan(w, r, http.StatusOK, run, platformScanForm{Drafts: true})
	default:
		a.renderPlatformReport(w, r, http.StatusOK, run, "")
	}
}

// ---- step 2: scan report ----

// platformRow is one line of the scan report.
type platformRow struct{ Label, Value string }

// platformScanForm is what the scan page shows back after a refused post.
type platformScanForm struct {
	Author, Error string
	Notice        string // shown as information, not as a refusal
	Drafts        bool
	Schema        string            // feed: the chosen content type ("" picks "post" when it exists)
	Fields        map[string]string // feed: field key -> attribute ("" = do not import)
	CopyAudio     bool
	Mapped        bool // Fields came from the form (else each field goes to the attribute of its name)
}

// platformMapRow is one feed field and the attributes it can go into.
type platformMapRow struct {
	ID, Label string
	Options   []ui.Option
}

type platformScanData struct {
	Steps       []ui.Step
	Run         *importjob.Run
	File        string
	Rows        []platformRow
	Warnings    []string
	Count       int
	ImportLabel string
	StartURL    string
	ReportURL   string
	Error       string
	Notice      string
	Drafts      bool
	// ShowAuthor is set when the file names no authors and the site can list people.
	ShowAuthor    bool
	AuthorOptions []ui.Option
	// Feed is set for a feed: the content type, the field mapping and the audio choice.
	Feed         bool
	Types        []ui.Option
	NoTypes      bool // no content type to import into, or the list failed to load
	MapRows      []platformMapRow
	FeedSummary  string // "Feed: Title, 3 items, 2 with audio"
	AudioOptions []ui.RadioCardItem
}

// platformScanRows are the rows of the scan report, as the blueprint shows them.
func platformScanRows(l i18n.Localizer, rep *platformimport.Report) []platformRow {
	posts, pages := rep.Posts, rep.Pages
	num := func(n int) i18n.Arg { return i18n.A("n", fmtNum(int64(n))) } // first match wins over Plural's own {n}
	parts := []string{
		l.Plural(msgImportPlatformScanPaid, posts.Paid+pages.Paid, num(posts.Paid+pages.Paid)),
		l.Plural(msgImportPlatformScanMembers, posts.Members+pages.Members, num(posts.Members+pages.Members)),
	}
	if n := posts.Tiers + pages.Tiers; n > 0 {
		parts = append(parts, l.Plural(msgImportPlatformScanTiers, n, num(n)))
	}
	parts = append(parts, l.Plural(msgImportPlatformScanDrafts, posts.Drafts+pages.Drafts, num(posts.Drafts+pages.Drafts)))
	if n := posts.Scheduled + pages.Scheduled; n > 0 {
		parts = append(parts, l.Plural(msgImportPlatformScanScheduled, n, num(n)))
	}
	total, list := i18n.A("total", fmtNum(int64(posts.Total+pages.Total))), i18n.A("parts", strings.Join(parts, ", "))
	postsText := l.T(msgImportPlatformScanPosts, total, list)
	if pages.Total > 0 {
		postsText = l.Plural(msgImportPlatformScanPostsPages, pages.Total, total, list)
	}
	authors := l.T(msgImportPlatformScanAuthorsNone)
	switch {
	case rep.NeedsAuthor:
		authors = l.T(msgImportPlatformScanAuthorsPick)
	case rep.Authors > 0:
		authors = l.Plural(msgImportPlatformScanAuthors, rep.Authors)
	}
	addresses := l.Plural(msgImportPlatformScanRedirects, rep.OldAddresses)
	if rep.AddressExample != "" {
		addresses = l.Plural(msgImportPlatformScanRedirectsExample, rep.OldAddresses, i18n.A("example", rep.AddressExample))
	}
	var notImported []string
	for _, n := range rep.NotImported {
		if n.Count > 0 {
			notImported = append(notImported, fmt.Sprintf("%s (%d)", n.What, n.Count))
		} else {
			notImported = append(notImported, n.What)
		}
	}
	rows := []platformRow{
		{l.T(msgImportStatPosts), postsText},
		{l.T(msgImportStatAuthors), authors},
		{l.T(msgImportPlatformRowTags), fmtNum(int64(rep.Tags))},
		{l.T(msgImportPlatformRowImages), l.Plural(msgImportPlatformScanImages, rep.Images, num(rep.Images))},
		{l.T(msgImportPlatformRowOldAddresses), addresses},
		{l.T(msgImportPlatformRowKept), strings.Join(rep.KeptAsIs, ", ")},
		{l.T(msgImportPlatformRowNotImported), strings.Join(notImported, ", ")},
	}
	if rep.Audio > 0 {
		rows = append(rows, platformRow{l.T(msgImportPlatformRowAudio), l.Plural(msgImportPlatformScanAudio, rep.Audio, i18n.A("size", humanSize(rep.AudioBytes)))})
	}
	return rows
}

// feedTargetFor is the content type a feed scan offers: the chosen one, else "post".
func feedTargetFor(schemas []*entity.EntitySchema, chosen string) *entity.EntitySchema {
	var first *entity.EntitySchema
	for _, sc := range schemas {
		if entity.IsReuseSchema(sc) {
			continue
		}
		if first == nil {
			first = sc
		}
		if sc.Slug == chosen || (chosen == "" && sc.Slug == "post") {
			return sc
		}
	}
	if chosen == "" {
		return first
	}
	return nil
}

// platformFeedFieldLabels name the mappable feed fields by catalog id; an
// unknown key keeps the engine's English label.
var platformFeedFieldLabels = map[string]string{
	platformimport.FieldAudioURL: msgImportPlatformFieldAudioURL, platformimport.FieldAudioLength: msgImportPlatformFieldAudioLength,
	platformimport.FieldAudioType: msgImportPlatformFieldAudioType, platformimport.FieldGUID: msgImportPlatformFieldGUID,
	platformimport.FieldDuration: msgImportPlatformFieldDuration, platformimport.FieldSeason: msgImportPlatformFieldSeason,
	platformimport.FieldEpisode: msgImportPlatformFieldEpisode, platformimport.FieldEpisodeType: msgImportPlatformFieldEpisodeType,
	platformimport.FieldExplicit: msgImportPlatformFieldExplicit,
}

// feedScanData fills the content type, mapping and audio choice of a feed scan page.
func (a *Admin) feedScanData(r *http.Request, d *platformScanData, rep *platformimport.Report, form platformScanForm) {
	l := a.requestLocalizer(r)
	d.Feed = true
	n := rep.Posts.Total + rep.Pages.Total
	d.FeedSummary = l.Plural(msgImportPlatformFeedSummary, n, i18n.A("title", rep.Title))
	if rep.Audio > 0 {
		d.FeedSummary = l.Plural(msgImportPlatformFeedSummaryAudio, n, i18n.A("title", rep.Title), i18n.A("audio", strconv.Itoa(rep.Audio)))
	}
	schemas, err := a.deps.Content.Entities.ListSchemas(r.Context())
	if err != nil {
		a.logger().Error("import: listing content types failed", "err", err)
	}
	if err == nil {
		target := feedTargetFor(schemas, form.Schema)
		for _, sc := range schemas {
			if !entity.IsReuseSchema(sc) {
				d.Types = append(d.Types, ui.Option{Value: sc.Slug, Label: sc.Name, Selected: target != nil && sc.ID == target.ID})
			}
		}
		if target != nil {
			props := platformimport.SchemaProps(target.Schema)
			suggested := platformimport.SuggestFeedMapping(props, rep.FeedFields)
			for _, f := range platformimport.FeedFields {
				if !slices.Contains(rep.FeedFields, f.Key) {
					continue
				}
				want := suggested[f.Key]
				if form.Mapped {
					want = form.Fields[f.Key]
				}
				label := f.Label
				if id := platformFeedFieldLabels[f.Key]; id != "" {
					label = l.T(id)
				}
				row := platformMapRow{ID: "map_" + f.Key, Label: label, Options: []ui.Option{{Value: "", Label: l.T(msgImportPlatformMapSkip), Selected: true}}}
				for _, p := range props {
					sel := p.Name == want
					row.Options = append(row.Options, ui.Option{Value: p.Name, Label: p.Name, Selected: sel})
					if sel {
						row.Options[0].Selected = false
					}
				}
				d.MapRows = append(d.MapRows, row)
			}
		}
	}
	d.NoTypes = len(d.Types) == 0
	if rep.Audio > 0 && !d.NoTypes {
		copyText := l.T(msgImportPlatformAudioCopy, i18n.A("size", humanSize(rep.AudioBytes)))
		if m := a.deps.Content.Media; m != nil {
			copyText = l.T(msgImportPlatformAudioCopyLimit, i18n.A("size", humanSize(rep.AudioBytes)), i18n.A("mb", strconv.Itoa(m.Limits(r.Context()).LimitMBFor("audio/mpeg"))))
		}
		d.AudioOptions = []ui.RadioCardItem{
			{Value: "keep", Title: l.T(msgImportPlatformAudioKeepTitle), Description: l.T(msgImportPlatformAudioKeepDesc), Checked: !form.CopyAudio},
			{Value: "copy", Title: l.T(msgImportPlatformAudioCopyTitle), Description: copyText, Checked: form.CopyAudio},
		}
	}
}

func (a *Admin) renderPlatformScan(w http.ResponseWriter, r *http.Request, status int, run *importjob.Run, form platformScanForm) {
	rep := run.Platform
	l := a.requestLocalizer(r)
	d := platformScanData{Steps: platformStepList(l, 1), Run: run, File: rep.File, Rows: platformScanRows(l, rep), Warnings: rep.Warnings,
		Count: rep.Posts.Total + rep.Pages.Total, StartURL: a.platformRunURL(run.Source, run.ID) + "/start",
		ReportURL: a.platformRunURL(run.Source, run.ID) + "/report.json", Error: form.Error, Notice: form.Notice, Drafts: form.Drafts}
	if d.File == "" {
		d.File = run.File
	}
	if run.Source == platformimport.SourceFeed && a.deps.Content.Entities != nil {
		a.feedScanData(r, &d, rep, form)
	}
	// No count: the drafts switch changes it in the browser, so a number here could be wrong.
	d.ImportLabel = l.T(msgImportPlatformImportPosts)
	if rep.NeedsAuthor && a.deps.Content.Authors != nil {
		if list, err := a.deps.Content.Authors.List(r.Context()); err == nil {
			d.ShowAuthor = true
			d.AuthorOptions = []ui.Option{{Value: "", Label: l.T(msgEntitiesAuthorNone), Selected: form.Author == ""}}
			for _, p := range list {
				d.AuthorOptions = append(d.AuthorOptions, ui.Option{Value: p.ID.String(), Label: p.Name, Selected: form.Author == p.ID.String()})
			}
		}
	}
	v := a.NewView(w, r, l.T(msgImportStepScan))
	v.Crumbs = a.platformCrumbs(l, v.Title)
	v.Data = d
	v.Width = "narrow"
	a.Render(w, r, status, "import/platform-scan", v)
}

func (a *Admin) handlePlatformStart(w http.ResponseWriter, r *http.Request) {
	svc, run, ok := a.loadPlatformRun(w, r)
	if !ok {
		return
	}
	if run.Platform == nil {
		http.Redirect(w, r, a.adminPath+platformUploadPath, http.StatusSeeOther)
		return
	}
	form := platformScanForm{Author: strings.TrimSpace(r.PostFormValue("author")), Drafts: r.PostFormValue("drafts") != ""}
	// The posted person must be one the picker offers.
	if form.Author != "" {
		known := false
		if id, err := uuid.Parse(form.Author); err == nil && a.deps.Content.Authors != nil {
			if list, err := a.deps.Content.Authors.List(r.Context()); err == nil {
				for _, p := range list {
					known = known || p.ID == id
				}
			}
		}
		if !known {
			form.Author, form.Error = "", a.T(r, msgImportPlatformChooseAuthor)
			a.renderPlatformScan(w, r, http.StatusUnprocessableEntity, run, form)
			return
		}
	}
	o := importjob.Options{Drafts: form.Drafts, Media: true, Author: form.Author}
	if run.Source == platformimport.SourceFeed && a.deps.Content.Entities != nil {
		if done := a.feedStartOptions(w, r, run, &form, &o); done {
			return
		}
	}
	err := svc.Start(r.Context(), run.ID, importActor(r), r.Host, o, nil, nil, nil)
	if a.platformActionFailed(w, r, run, err) {
		return
	}
	http.Redirect(w, r, a.platformRunURL(run.Source, run.ID), http.StatusSeeOther)
}

// feedStartOptions reads the content type, field mapping and audio choice of a
// feed run into o. It reports true when it has already answered: the page is
// shown again for the type's fields, or the post was refused.
func (a *Admin) feedStartOptions(w http.ResponseWriter, r *http.Request, run *importjob.Run, form *platformScanForm, o *importjob.Options) bool {
	l := a.requestLocalizer(r)
	form.Schema = strings.TrimSpace(r.PostFormValue("schema"))
	form.CopyAudio = r.PostFormValue("audio") == "copy"
	form.Fields, form.Mapped = map[string]string{}, true
	for _, f := range platformimport.FeedFields {
		form.Fields[f.Key] = strings.TrimSpace(r.PostFormValue("map_" + f.Key))
	}
	if r.PostFormValue("action") == "fields" {
		form.Mapped = false
		a.renderPlatformScan(w, r, http.StatusOK, run, *form)
		return true
	}
	refuse := func(msg string) bool {
		form.Error = msg
		a.renderPlatformScan(w, r, http.StatusUnprocessableEntity, run, *form)
		return true
	}
	sc := a.orderSchema(r, form.Schema)
	if sc == nil {
		return refuse(l.T(msgImportPlatformChooseType))
	}
	known := map[string]bool{}
	for _, p := range platformimport.SchemaProps(sc.Schema) {
		known[p.Name] = true
	}
	fields, used := map[string]string{}, map[string]bool{}
	for _, f := range platformimport.FeedFields {
		t := form.Fields[f.Key]
		switch {
		case !slices.Contains(run.Platform.FeedFields, f.Key):
			continue // no item has this field, so there is nothing to map
		case t == "":
			continue
		case !known[t]:
			// the mapping was made for another type: offer this type's fields instead
			form.Mapped = false
			form.Notice = l.T(msgImportPlatformMapNotFields, i18n.A("type", sc.Name))
			a.renderPlatformScan(w, r, http.StatusOK, run, *form)
			return true
		case used[t]:
			return refuse(l.T(msgImportPlatformMapOnce))
		}
		used[t], fields[f.Key] = true, t
	}
	o.Schema, o.CopyAudio = sc.Slug, form.CopyAudio
	if len(fields) > 0 {
		o.Fields = fields
	}
	return false
}

// handlePlatformReportJSON downloads the scan report, or the result of a run that has one.
func (a *Admin) handlePlatformReportJSON(w http.ResponseWriter, r *http.Request) {
	_, run, ok := a.loadPlatformRun(w, r)
	if !ok {
		return
	}
	var v any
	switch {
	case run.PlatformResult != nil:
		v = run.PlatformResult
	case run.Platform != nil:
		v = run.Platform
	default:
		a.platformNotFound(w, r)
		return
	}
	body, err := jsonx.Indent(v)
	if err != nil {
		a.logger().Error("import: report encoding failed", "run", run.ID, "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgImportPlatformReportFail)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Content-Disposition", `attachment; filename="import-report.json"`)
	h.Set("Cache-Control", "no-store")
	_, _ = w.Write(body)
}

// ---- step 3: progress ----

// platformPhaseLabels name the phases of a platform run on the progress page.
var platformPhaseLabels = map[string]string{
	"inspect": msgImportPlatformPhaseInspect, "media": msgImportPlatformPhaseMedia, "authors": msgImportPlatformPhaseAuthors,
	"terms": msgImportPlatformPhaseTerms, "content": msgImportPlatformPhaseContent, "redirects": msgImportPlatformPhaseRedirects,
	"finish": msgImportPlatformPhaseFinish, "audit": msgImportPlatformURLCheck,
}

type platformProgressData struct {
	Steps    []ui.Step
	Run      *importjob.Run
	Scanning bool
	Title    string
	Phase    string
	Progress ui.Progress
	Tracker  ui.Tracker
	Log      []string
	PollURL  string
	CancelTo string
}

func (a *Admin) renderPlatformProgress(w http.ResponseWriter, r *http.Request, run *importjob.Run) {
	phases := importjob.PhasesFor(run.Source)
	self := a.platformRunURL(run.Source, run.ID)
	l := a.requestLocalizer(r)
	d := platformProgressData{Run: run, Scanning: run.Status == importjob.StatusScanning, Steps: platformStepList(l, 2), Title: l.T(msgImportPlatformProgressTitle),
		PollURL: self + "?poll=" + run.Status, CancelTo: self + "/cancel"}
	if d.Scanning {
		d.Steps, d.Title = platformStepList(l, 1), l.T(msgImportPlatformScanningTitle)
	}
	phase := func(p string) string { // an unknown phase keeps today's empty name
		if id := platformPhaseLabels[p]; id != "" {
			return l.T(id)
		}
		return ""
	}
	d.Phase = phase(run.Phase)
	if d.Phase == "" {
		d.Phase = l.T(msgImportPhaseStarting)
	}
	if !d.Scanning {
		d.Progress = ui.Progress{Label: l.T(msgImportProgressLabel), Value: l.T(msgImportProgressValue,
			i18n.A("value", strconv.Itoa(run.PhaseIndex)), i18n.A("max", strconv.Itoa(len(phases))), i18n.A("phase", d.Phase)), Kind: "info"}
		if len(phases) > 0 {
			d.Progress.Pct = float64(run.PhaseIndex) / float64(len(phases)) * 100
		}
		d.Tracker = ui.Tracker{Label: l.T(msgImportTrackerLabel)}
		for i, p := range phases {
			kind, tip := "neutral", msgImportPhaseWaiting
			switch {
			case i+1 < run.PhaseIndex:
				kind, tip = "success", msgImportPhaseDone
			case i+1 == run.PhaseIndex:
				kind, tip = "info", msgImportPhaseInProgress
			}
			d.Tracker.Blocks = append(d.Tracker.Blocks, ui.TrackerBlock{Kind: kind, Tip: l.T(tip, i18n.A("phase", phase(p)))})
		}
	}
	d.Log = run.Progress
	if n := len(d.Log); n > 30 {
		d.Log = d.Log[n-30:]
	}
	v := a.NewView(w, r, d.Title)
	v.Crumbs = a.platformCrumbs(l, v.Title)
	v.Refresh = pollSeconds
	v.Data = d
	v.Width = "narrow"
	a.Render(w, r, http.StatusOK, "import/platform-progress", v)
}

func (a *Admin) handlePlatformCancel(w http.ResponseWriter, r *http.Request) {
	svc, run, ok := a.loadPlatformRun(w, r)
	if !ok {
		return
	}
	if a.platformActionFailed(w, r, run, svc.Cancel(r.Context(), run.ID, importActor(r))) {
		return
	}
	a.SetFlash(w, r, "info", a.T(r, msgImportCancelStopping))
	http.Redirect(w, r, a.platformRunURL(run.Source, run.ID), http.StatusSeeOther)
}

// ---- step 4: report and URL check ----

type platformReportData struct {
	Steps     []ui.Step
	Run       *importjob.Run
	File      string
	Res       *platformimport.Result
	Badge     ui.Badge
	Failed    bool // stopped before the end
	HasScan   bool
	Stats     []ui.Stat
	Summary   []countRow
	Errors    []issueRow
	MoreErrs  int
	Images    []linkRow
	MoreImgs  int
	Audio     []linkRow
	MoreAudio int
	Warnings  []string
	Conflicts []linkRow
	Redirects []linkRow
	Audit     *wpimport.AuditResult
	AuditBar  ui.CategoryBar
	AuditBad  []linkRow
	MoreAudit int
	// AuditHidden are old author pages kept 404 until the person is public.
	AuditHidden []linkRow
	ResumeTo    string
	StartOver   string
	// ResumeError is the refusal of the file posted to resume.
	ResumeError string
	Accept      string
}

func (a *Admin) renderPlatformReport(w http.ResponseWriter, r *http.Request, status int, run *importjob.Run, resumeErr string) {
	self := a.platformRunURL(run.Source, run.ID)
	l := a.requestLocalizer(r)
	d := platformReportData{Steps: platformStepList(l, 3), Run: run, File: run.File, Res: run.PlatformResult, Badge: importStatusBadge(l, run.Status),
		Failed: run.Status != importjob.StatusCompleted, HasScan: run.Platform != nil, ResumeTo: self + "/resume", StartOver: a.adminPath + platformUploadPath,
		ResumeError: resumeErr, Accept: platformAccept}
	if res := run.PlatformResult; res != nil {
		d.Summary = []countRow{{l.T(msgImportPlatformSumCreated), res.Created}, {l.T(msgImportPlatformSumUpdated), res.Updated}, {l.T(msgImportPlatformSumFailed), res.Failed},
			{l.T(msgImportPlatformSumSkipped), res.Skipped}, {l.T(msgImportPlatformSumPeople), res.Authors}, {l.T(msgImportPlatformSumTags), res.Terms}, {l.T(msgImportPlatformSumImagesCopied), res.MediaImported},
			{l.T(msgImportPlatformSumImagesReused), res.MediaReused}, {l.T(msgImportPlatformSumImagesFailed), len(res.MediaFailed)}, {l.T(msgImportResultRedirects), res.Redirects}, {l.T(msgImportPlatformSumRedirectsRemoved), res.RedirectsRemoved}}
		d.Stats = []ui.Stat{{Label: l.T(msgImportResultCreated), Value: fmtNum(int64(res.Created))}, {Label: l.T(msgImportResultUpdated), Value: fmtNum(int64(res.Updated))},
			{Label: l.T(msgImportResultFailed), Value: fmtNum(int64(res.Failed))}, {Label: l.T(msgImportResultRedirects), Value: fmtNum(int64(res.Redirects))}}
		for i, e := range res.Errors {
			if i >= listCap {
				d.MoreErrs = len(res.Errors) - listCap
				break
			}
			item := e.Title
			if item == "" {
				item = e.ID
			}
			d.Errors = append(d.Errors, issueRow{Kind: e.Kind, Item: item, Message: e.Err})
		}
		for i, f := range res.MediaFailed {
			if i >= listCap {
				d.MoreImgs = len(res.MediaFailed) - listCap
				break
			}
			d.Images = append(d.Images, linkRow{Path: f.URL, Note: f.Err})
		}
		for i, f := range res.AudioLinked {
			if i >= listCap {
				d.MoreAudio = len(res.AudioLinked) - listCap
				break
			}
			d.Audio = append(d.Audio, linkRow{Path: f.URL, Note: f.Err})
		}
		if res.AudioCopied > 0 || len(res.AudioLinked) > 0 {
			d.Summary = append(d.Summary, countRow{l.T(msgImportPlatformSumAudioCopied), res.AudioCopied}, countRow{l.T(msgImportPlatformSumAudioLinked), len(res.AudioLinked)})
		}
		d.Warnings = res.Warnings
		for _, c := range res.URLConflicts {
			d.Conflicts = append(d.Conflicts, linkRow{Path: c.URL, Link: sitePath(c.URL), Note: c.Reason})
		}
		d.Audit = res.Audit
		if au := res.Audit; au != nil {
			for _, f := range append(append([]wpimport.AuditFailure(nil), au.Failures...), au.Unresolved...) {
				if len(d.AuditBad) >= listCap {
					d.MoreAudit++
					continue
				}
				d.AuditBad = append(d.AuditBad, linkRow{Path: f.URL, Link: sitePath(f.URL), Note: f.Reason})
			}
			broken := float64(len(d.AuditBad) + d.MoreAudit)
			d.AuditBar = ui.CategoryBar{Label: l.T(msgImportAuditBarLabel), Segments: []ui.CategorySegment{
				{Label: l.T(msgImportAuditOK), Value: fmtNum(int64(au.OK)), Kind: "success", N: float64(au.OK)},
				{Label: l.T(msgImportAuditRedirected), Value: fmtNum(int64(au.Redirected)), Kind: "info", N: float64(au.Redirected)},
				{Label: l.T(msgImportAuditBroken), Value: fmtNum(int64(broken)), Kind: "danger", N: broken}}}
			for _, f := range au.Hidden {
				d.AuditHidden = append(d.AuditHidden, linkRow{Path: f.URL, Note: f.Reason})
			}
		}
		for _, rd := range run.Redirects {
			d.Redirects = append(d.Redirects, linkRow{Path: rd.From, Link: sitePath(rd.From), Note: l.T(msgImportRedirectNote, i18n.A("code", strconv.Itoa(rd.Code)), i18n.A("to", rd.To))})
		}
	}
	if d.File == "" && run.Platform != nil {
		d.File = run.Platform.File
	}
	v := a.NewView(w, r, l.T(msgImportReportTitle))
	v.Crumbs = a.platformCrumbs(l, v.Title)
	v.Data = d
	v.Width = "narrow"
	a.Render(w, r, status, "import/platform-report", v)
}

func (a *Admin) handlePlatformResume(w http.ResponseWriter, r *http.Request) {
	svc, run, ok := a.loadPlatformRun(w, r)
	if !ok {
		return
	}
	l := a.requestLocalizer(r)
	if err := parseImportUpload(w, r); err != nil {
		a.renderPlatformReport(w, r, http.StatusUnprocessableEntity, run, uploadErrorMessage(l, err))
		return
	}
	var cred *importjob.Source
	if f, hdr, err := r.FormFile("export"); err == nil {
		defer f.Close()
		detected, derr := platformimport.Detect(f, hdr.Size, hdr.Filename)
		switch {
		case errors.Is(derr, platformimport.ErrMemberFile):
			a.renderPlatformReport(w, r, http.StatusUnprocessableEntity, run, a.memberFileText())
			return
		case derr != nil || detected != run.Source:
			a.renderPlatformReport(w, r, http.StatusUnprocessableEntity, run, l.T(msgImportPlatformResumeOtherKind))
			return
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			a.renderPlatformReport(w, r, http.StatusUnprocessableEntity, run, uploadErrorMessage(l, err))
			return
		}
		cred = &importjob.Source{Platform: run.Source, WXR: f, WXRName: hdr.Filename}
	} else if run.NeedsCredentials {
		a.renderPlatformReport(w, r, http.StatusUnprocessableEntity, run, l.T(msgImportPlatformResumeAgain))
		return
	}
	err := svc.Resume(r.Context(), run.ID, importActor(r), r.Host, cred)
	if a.platformActionFailed(w, r, run, err) {
		return
	}
	http.Redirect(w, r, a.platformRunURL(run.Source, run.ID), http.StatusSeeOther)
}

// oneLine drops line breaks from text that came from a request before it is logged.
func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\n", "")
	return strings.ReplaceAll(s, "\r", "")
}
