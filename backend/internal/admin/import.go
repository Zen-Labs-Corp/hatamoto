package admin

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/entitycsv"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/importjob"
	"hatamoto.dev/core/internal/platformimport"
	"hatamoto.dev/core/internal/safefetch"
	"hatamoto.dev/core/internal/wpimport"
)

// ImportService is importjob.Manager as the WordPress import wizard uses it.
// Nothing on it can lift the engine's private-host guard: that is a flag of
// the command line only.
type ImportService interface {
	Begin(ctx context.Context, actor importjob.Actor, src importjob.Source) (uuid.UUID, error)
	Get(ctx context.Context, id uuid.UUID) (*importjob.Run, error)
	Recent(ctx context.Context, limit int) ([]importjob.Run, error)
	// GetSource and RecentSource are Get and Recent for a run of another
	// platform's importer (the WordPress ones only ever see WordPress runs).
	GetSource(ctx context.Context, id uuid.UUID, source string) (*importjob.Run, error)
	RecentSource(ctx context.Context, source string, limit int) ([]importjob.Run, error)
	Start(ctx context.Context, id uuid.UUID, actor importjob.Actor, host string, o importjob.Options, seo *wpimport.SEOFile, rules *wpimport.RedirectsFile, forms []importjob.FormUpload) error
	Resume(ctx context.Context, id uuid.UUID, actor importjob.Actor, host string, cred *importjob.Source) error
	Cancel(ctx context.Context, id uuid.UUID, actor importjob.Actor) error
	// RetryMedia fetches again the media files a completed run recorded as failed.
	RetryMedia(ctx context.Context, id uuid.UUID, actor importjob.Actor) (int, error)
	// RecordLook records, before Pick your look changes the theme, what Undo has to
	// put back. It does nothing for a run that cannot be undone and fails when the
	// record could not be written.
	RecordLook(ctx context.Context, id uuid.UUID, entries []wpimport.LedgerEntry) error
}

const (
	importBase = "/settings/import/wordpress"
	// importBodyLimit bounds an import form: the export file and a little more.
	importBodyLimit = importjob.MaxWXRBytes + 1<<20
	// importFormLimit bounds the options and cancel forms: the optional
	// settings file or its pasted text (both, to answer with a clear
	// message), the optional form exports and a little more.
	importFormLimit = 2*wpimport.MaxSEOFileBytes + wpimport.MaxRedirectsFileBytes + wpimport.MaxFormFiles*wpimport.MaxFormFileBytes + 1<<20
	// pollEvery is how often the progress panel asks again (htmx), and how
	// often a browser without JS reloads the page.
	pollSeconds = 3
	listCap     = 200
)

// The WordPress import wizard, shared by every step.
var (
	msgImportStepSource  = i18n.AM("admin.import.step_source", "Source")
	msgImportStepScan    = i18n.AM("admin.import.step_scan", "Scan report")
	msgImportStepOptions = i18n.AM("admin.import.step_options", "Options")
	msgImportStepRun     = i18n.AM("admin.import.step_run", "Run")
	msgImportStepReport  = i18n.AM("admin.import.step_report", "Report")
	msgImportStepLook    = i18n.AM("admin.import.step_look", "Pick your look")

	msgImportUnavailable     = i18n.AM("admin.import.unavailable", "The WordPress import is not available on this server.")
	msgImportRunNotFound     = i18n.AM("admin.import.run_not_found", "Import not found")
	msgImportRunNotFoundBody = i18n.AM("admin.import.run_not_found_body", "There is no import with that address.")
	msgImportBackImport      = i18n.AM("admin.import.back_import", "Back to the import")
	msgImportLoadFail        = i18n.AM("admin.import.load_fail", "The import could not be loaded.")

	msgImportStatusIncomplete  = i18n.AM("admin.import.status_incomplete", "Incomplete")
	msgImportStatusCompleted   = i18n.AM("admin.import.status_completed", "Completed")
	msgImportStatusFailed      = i18n.AM("admin.import.status_failed", "Failed")
	msgImportStatusStopped     = i18n.AM("admin.import.status_stopped", "Stopped")
	msgImportStatusInterrupted = i18n.AM("admin.import.status_interrupted", "Interrupted")
	msgImportStatusImporting   = i18n.AM("admin.import.status_importing", "Importing")
	msgImportStatusScanning    = i18n.AM("admin.import.status_scanning", "Scanning")
	msgImportStatusScanned     = i18n.AM("admin.import.status_scanned", "Scanned")

	msgImportUploadTooLarge   = i18n.AM("admin.import.upload_too_large", "The file is larger than the limit. Export fewer content types, or import from the site's address instead.")
	msgImportUploadUnreadable = i18n.AM("admin.import.upload_unreadable", "The upload could not be read. Check the connection and try again.")

	// The source step.
	msgImportTrendLabel = i18n.AM("admin.import.trend_label", "Earlier imports, oldest first")
	msgImportTrendTip   = i18n.AM("admin.import.trend_tip", "{source}, {started}: {status}")

	msgImportPasswordHelp       = i18n.AM("admin.import.password_help", "Create one under Users, Profile, Application Passwords in WordPress. It is used for this import only, kept encrypted until the import completes so it can be resumed, and never shown again.")
	msgImportResyncTitle        = i18n.AM("admin.import.resync_title", "Re-sync from {source}")
	msgImportResyncWXR          = i18n.AM("admin.import.resync_wxr", "Choose the export file again: the file of the last import is not kept. Make a fresh one in WordPress under Tools, Export, All content, so it holds the latest changes.")
	msgImportResyncREST         = i18n.AM("admin.import.resync_rest", "The address and username of the last import are filled in. Enter the application password again: it is kept only until an import completes, so it is not stored any more.")
	msgImportResyncPasswordHelp = i18n.AM("admin.import.resync_password_help", "Enter it again for this re-sync. If you no longer have it, create a new one under Users, Profile, Application Passwords in WordPress. It is used for this import only and never shown again.")
	msgImportResyncURL          = i18n.AM("admin.import.resync_url", "The address of the last import is filled in. Scan the site to see what changed.")

	msgImportWaitingScannedTitle  = i18n.AM("admin.import.waiting_scanned_title", "Your scan is ready")
	msgImportWaitingScannedText   = i18n.AM("admin.import.waiting_scanned_text", "The scan of {source} is done. Read its report and choose what to import.")
	msgImportWaitingScannedLabel  = i18n.AM("admin.import.waiting_scanned_label", "Open the scan report")
	msgImportWaitingScanningTitle = i18n.AM("admin.import.waiting_scanning_title", "A scan is running")
	msgImportWaitingScanningText  = i18n.AM("admin.import.waiting_scanning_text", "The scan of {source} is still running.")
	msgImportWaitingScanningLabel = i18n.AM("admin.import.waiting_scanning_label", "See the scan")
	msgImportWaitingRunningTitle  = i18n.AM("admin.import.waiting_running_title", "An import is running")
	msgImportWaitingRunningText   = i18n.AM("admin.import.waiting_running_text", "The import from {source} is still running.")
	msgImportWaitingRunningLabel  = i18n.AM("admin.import.waiting_running_label", "See its progress")

	msgImportScanFailedTitle      = i18n.AM("admin.import.scan_failed_title", "The scan did not finish")
	msgImportScanFailedHint       = i18n.AM("admin.import.scan_failed_hint", "Check the site address and the username below, enter the application password again, then select Scan the site.")
	msgImportScanStoppedTitle     = i18n.AM("admin.import.scan_stopped_title", "The scan was stopped")
	msgImportScanInterruptedTitle = i18n.AM("admin.import.scan_interrupted_title", "The scan stopped when the server restarted")
	msgImportScanFailedHintWXR    = i18n.AM("admin.import.scan_failed_hint_wxr", "Choose the export file again below, then select Scan the site.")

	msgImportSourceFile       = i18n.AM("admin.import.source_file", "File {name}")
	msgImportSourceExportFile = i18n.AM("admin.import.source_export_file", "Export file")

	msgImportKindREST     = i18n.AM("admin.import.kind_rest", "From the site's address")
	msgImportKindRESTDesc = i18n.AM("admin.import.kind_rest_desc", "Recommended. Includes menus, settings and, with an application password, drafts.")
	msgImportRecommended  = i18n.AM("admin.import.recommended", "Recommended")
	msgImportKindWXR      = i18n.AM("admin.import.kind_wxr", "From an export file")
	msgImportKindWXRDesc  = i18n.AM("admin.import.kind_wxr_desc", "A file from Tools, Export, All content in WordPress.")
	msgImportTitle        = i18n.AM("admin.import.title", "Import from WordPress")

	msgImportFieldURL           = i18n.AM("admin.import.field_url", "Site address")
	msgImportFieldUser          = i18n.AM("admin.import.field_user", "Username")
	msgImportFieldPassword      = i18n.AM("admin.import.field_password", "Application password")
	msgImportFieldWXR           = i18n.AM("admin.import.field_wxr", "Export file")
	msgImportFieldSEOFile       = i18n.AM("admin.import.field_seo_file", "Plugin settings file")
	msgImportFieldRedirectsFile = i18n.AM("admin.import.field_redirects_file", "Redirects file")
	msgImportFieldKind          = i18n.AM("admin.import.field_kind", "Source")

	msgImportBeginFail = i18n.AM("admin.import.begin_fail", "The import could not be started.")

	// The scan report.
	msgImportScanMissing     = i18n.AM("admin.import.scan_missing", "Scan report missing")
	msgImportScanMissingBody = i18n.AM("admin.import.scan_missing_body", "The scan finished without a report. Scan again.")

	msgImportModeExisting      = i18n.AM("admin.import.mode_existing", "This site already has content")
	msgImportModeExistingBadge = i18n.AM("admin.import.mode_existing_badge", "Site with content")
	msgImportModeResync        = i18n.AM("admin.import.mode_resync", "This is a re-sync of your earlier import")
	msgImportModeResyncBadge   = i18n.AM("admin.import.mode_resync_badge", "Re-sync")
	msgImportModeEmpty         = i18n.AM("admin.import.mode_empty", "This site is empty")
	msgImportModeEmptyBadge    = i18n.AM("admin.import.mode_empty_badge", "Empty site")
	msgImportModeTextResync    = i18n.AP("admin.import.mode_text_resync",
		"Your Hatamoto site holds what an earlier import brought from this WordPress site ({n} items) and no content of its own. This run updates those items in place and never makes duplicates, and adds what is new in WordPress. Pages you edited here since the last import are overwritten unless you turn on Keep my edits on re-import on the next step.",
		"one", "Your Hatamoto site holds what an earlier import brought from this WordPress site ({n} item) and no content of its own. This run updates those items in place and never makes duplicates, and adds what is new in WordPress. Pages you edited here since the last import are overwritten unless you turn on Keep my edits on re-import on the next step.")
	msgImportModeTextExisting = i18n.AM("admin.import.mode_text_existing",
		"Your Hatamoto site already has published content, so the import changes nothing about how it works: your URL patterns, site settings and home page stay as they are. Imported pages and posts follow your patterns, and every old WordPress address that moves gets a permanent (301) redirect. If an imported item's address is already taken by one of your pages, your page keeps it and the import is renamed (about-2).")
	msgImportModeTextEmpty = i18n.AM("admin.import.mode_text_empty",
		"Your Hatamoto site has no content of its own yet (only the first-run home page and starter content), so the import can set the site up like the WordPress site: its permalink structure becomes your URL pattern for posts and pages, and the title, tagline, time zone, language and home page are copied. Most old addresses keep working without a redirect.")

	msgImportStatPosts   = i18n.AM("admin.import.stat_posts", "Posts")
	msgImportStatPages   = i18n.AM("admin.import.stat_pages", "Pages")
	msgImportStatMedia   = i18n.AM("admin.import.stat_media", "Media files")
	msgImportStatTerms   = i18n.AM("admin.import.stat_terms", "Categories and tags")
	msgImportStatAuthors = i18n.AM("admin.import.stat_authors", "Authors")
	msgImportStatMenus   = i18n.AM("admin.import.stat_menus", "Menus")

	msgImportFidelityText   = i18n.AP("admin.import.fidelity_text", "{high} of {n} items import without changes", "one", "{high} of {n} items import without changes")
	msgImportFidelityLabel  = i18n.AM("admin.import.fidelity_label", "Items by expected fidelity")
	msgImportFidelityHigh   = i18n.AM("admin.import.fidelity_high", "Without changes")
	msgImportFidelityMedium = i18n.AM("admin.import.fidelity_medium", "Small losses")
	msgImportFidelityLow    = i18n.AM("admin.import.fidelity_low", "Need a look")

	msgImportCountCustomType = i18n.AM("admin.import.count_custom_type", "Custom type {type}")
	msgImportCountDrafts     = i18n.AM("admin.import.count_drafts", "Drafts")
	msgImportCountPrivate    = i18n.AM("admin.import.count_private", "Private posts")
	msgImportCountOldURLs    = i18n.AM("admin.import.count_old_urls", "Addresses in the old sitemap")
	msgImportCountComments   = i18n.AM("admin.import.count_comments", "Comments")
	msgImportCountPings      = i18n.AM("admin.import.count_pings", "Pingbacks and trackbacks (skipped)")

	msgImportFormNeedsExport = i18n.AM("admin.import.form_needs_export", "needs an export file")
	msgImportFormCF7NoUpload = i18n.AM("admin.import.form_cf7_no_upload", "add an application password, or include Contact Forms in the WordPress export")
	msgImportFormViaREST     = i18n.AM("admin.import.form_via_rest", "read with the app password")
	msgImportFormViaWXR      = i18n.AM("admin.import.form_via_wxr", "in the export file")
	msgImportFormCaptcha     = i18n.AP("admin.import.form_captcha",
		"they had a captcha, so their spam check is switched on here; it runs once captcha keys are set under Forms {sep} Spam protection",
		"one", "it had a captcha, so its spam check is switched on here; it runs once captcha keys are set under Forms {sep} Spam protection")
	msgImportFormCaptchaSome = i18n.AP("admin.import.form_captcha_some",
		"{n} of them had a captcha, so their spam check is switched on here; it runs once captcha keys are set under Forms {sep} Spam protection",
		"one", "{n} of them had a captcha, so its spam check is switched on here; it runs once captcha keys are set under Forms {sep} Spam protection")

	// The options page.
	msgImportOptionsTitle              = i18n.AM("admin.import.options_title", "Import options")
	msgImportScanFirst                 = i18n.AM("admin.import.scan_first", "Scan first")
	msgImportScanFirstBody             = i18n.AM("admin.import.scan_first_body", "This import has no scan report yet.")
	msgImportOptTypePosts              = i18n.AP("admin.import.opt_type_posts", "Posts ({n})", "one", "Posts ({n})")
	msgImportOptTypePages              = i18n.AP("admin.import.opt_type_pages", "Pages ({n})", "one", "Pages ({n})")
	msgImportOptTypeCustom             = i18n.AP("admin.import.opt_type_custom", "Custom type {type} ({n})", "one", "Custom type {type} ({n})")
	msgImportOptForms                  = i18n.AM("admin.import.opt_forms", "Forms")
	msgImportOptFormsCount             = i18n.AP("admin.import.opt_forms_count", "Forms ({n})", "one", "Forms ({n})")
	msgImportURLsSame                  = i18n.AM("admin.import.urls_same", "Most old addresses keep working as they are.")
	msgImportURLsSamePlain             = i18n.AM("admin.import.urls_same_plain", "Pages and the blog page keep their addresses. Posts move, and their old addresses redirect.")
	msgImportURLsWordPress             = i18n.AM("admin.import.urls_wordpress", "Use the WordPress URL structure")
	msgImportURLsKeep                  = i18n.AM("admin.import.urls_keep", "Keep this site's URL patterns")
	msgImportURLsKeepDesc              = i18n.AM("admin.import.urls_keep_desc", "Every moved address gets a 301 redirect.")
	msgImportPickContent               = i18n.AM("admin.import.pick_content", "Choose at least one kind of content to import.")
	msgImportFileRefused               = i18n.AM("admin.import.file_refused", "A file was refused: see the marked field below.")
	msgImportKeepFile                  = i18n.AM("admin.import.keep_file", "Keep {name}")
	msgImportPastedSettings            = i18n.AM("admin.import.pasted_settings", "the pasted settings")
	msgImportTheFile                   = i18n.AM("admin.import.the_file", "the file")
	msgImportSEOFileRefused            = i18n.AM("admin.import.seo_file_refused", "That is not a supported settings file. Use a settings export of Rank Math, Yoast, All in One SEO, SEOPress or The SEO Framework, up to 1 MiB.")
	msgImportSEOFileAndText            = i18n.AM("admin.import.seo_file_and_text", "Choose the settings file or paste its text, not both.")
	msgImportRedirectsFileRefused      = i18n.AM("admin.import.redirects_file_refused", "That is not a supported redirects file. Use a Redirection, Rank Math or Yoast Premium export (.json or .csv) or Rank Math's .htaccess export, up to 1 MiB.")
	msgImportFormFileRefused           = i18n.AM("admin.import.form_file_refused", "That is not a supported form export. Use a Gravity Forms, WPForms or Ninja Forms export (.json or .nff), up to {mb} MiB each and at most {max} files.")
	msgImportFormFileTooBig            = i18n.AM("admin.import.form_file_too_big", "That form export is larger than {mb} MiB, more than any Gravity Forms, WPForms or Ninja Forms export should be.")
	msgImportSEOExportRankMath         = i18n.AM("admin.import.seo_export_rankmath", "Rank Math SEO {sep} Status & Tools {sep} Import & Export {sep} Export Settings. The same file carries your redirections.")
	msgImportSEOExportYoast            = i18n.AM("admin.import.seo_export_yoast", "Yoast SEO {sep} Tools {sep} Import and Export {sep} Export settings {sep} Export your Yoast SEO settings. Copy the text it shows into the box above.")
	msgImportSEOExportAIOSEO           = i18n.AM("admin.import.seo_export_aioseo", "All in One SEO {sep} Tools {sep} Import/Export {sep} Export Settings.")
	msgImportSEOExportSEOPress         = i18n.AM("admin.import.seo_export_seopress", "SEO {sep} Tools {sep} Export settings (SEOPress names its menu SEO).")
	msgImportSEOExportTSF              = i18n.AM("admin.import.seo_export_tsf", "It has no settings export: keep Read SEO settings from the live site on.")
	msgImportRedirectExportRedirection = i18n.AM("admin.import.redirect_export_redirection", "Read from the old site when you scanned with an application password. Otherwise Tools {sep} Redirection {sep} Export: include Redirects, format JSON, Download.")
	msgImportRedirectExportRankMath    = i18n.AM("admin.import.redirect_export_rankmath", "Nothing to add when the settings file above is Rank Math's: its redirections are read from it. Or Rank Math SEO {sep} Redirections {sep} Export Options {sep} Export to .htaccess.")
	msgImportRedirectExportYoast       = i18n.AM("admin.import.redirect_export_yoast", "Its redirects export (.csv).")

	// The progress page.
	msgImportPhaseRead              = i18n.AM("admin.import.phase_read", "Reading the source")
	msgImportPhaseSettings          = i18n.AM("admin.import.phase_settings", "Site settings")
	msgImportPhaseSchemas           = i18n.AM("admin.import.phase_schemas", "Content types")
	msgImportPhaseMedia             = i18n.AM("admin.import.phase_media", "Media files")
	msgImportPhaseAuthors           = i18n.AM("admin.import.phase_authors", "Authors")
	msgImportPhaseTerms             = i18n.AM("admin.import.phase_terms", "Categories and tags")
	msgImportPhaseContent           = i18n.AM("admin.import.phase_content", "Pages and posts")
	msgImportPhaseLinks             = i18n.AM("admin.import.phase_links", "Internal links")
	msgImportPhaseMenus             = i18n.AM("admin.import.phase_menus", "Menus")
	msgImportPhaseRedirects         = i18n.AM("admin.import.phase_redirects", "Redirects")
	msgImportPhaseRedirectRulesPrep = i18n.AM("admin.import.phase_redirect_rules_prep", "Reading redirect rules")
	msgImportPhaseRedirectRules     = i18n.AM("admin.import.phase_redirect_rules", "Redirect rules")
	msgImportPhaseRedirectProbe     = i18n.AM("admin.import.phase_redirect_probe", "Checking old links")
	msgImportPhaseSEO               = i18n.AM("admin.import.phase_seo", "SEO settings")
	msgImportPhaseDesign            = i18n.AM("admin.import.phase_design", "Design")
	msgImportPhaseFinish            = i18n.AM("admin.import.phase_finish", "Final checks")
	msgImportPhaseAudit             = i18n.AM("admin.import.phase_audit", "Checking every old URL")
	msgImportPhaseRetryMedia        = i18n.AM("admin.import.phase_retry_media", "Retrying failed media")
	msgImportPhaseStarting          = i18n.AM("admin.import.phase_starting", "Starting")
	msgImportProgressTitle          = i18n.AM("admin.import.progress_title", "Importing your site")
	msgImportScanningTitle          = i18n.AM("admin.import.scanning_title", "Scanning the old site")
	msgImportRetryTitle             = i18n.AM("admin.import.retry_title", "Retrying failed media")
	msgImportProgressLabel          = i18n.AM("admin.import.progress_label", "Import progress")
	msgImportProgressValue          = i18n.AM("admin.import.progress_value", "{value} of {max}: {phase}")
	msgImportTrackerLabel           = i18n.AM("admin.import.tracker_label", "Import steps")
	msgImportPhaseDone              = i18n.AM("admin.import.phase_done", "{phase}: done")
	msgImportPhaseInProgress        = i18n.AM("admin.import.phase_in_progress", "{phase}: in progress")
	msgImportPhaseWaiting           = i18n.AM("admin.import.phase_waiting", "{phase}: waiting")

	// Run actions and upload limits.
	msgImportActionMovedOn      = i18n.AM("admin.import.action_moved_on", "That import has already moved on. This is where it is now.")
	msgImportActionOtherRunning = i18n.AM("admin.import.action_other_running", "Another import is running. Wait for it to finish, then try again.")
	msgImportActionFailed       = i18n.AM("admin.import.action_failed", "The import could not be changed.")
	msgImportWXRTooLarge        = i18n.AM("admin.import.wxr_too_large", "The file is larger than {mb} MB. Export fewer content types, or import from the site's address instead.")
	msgImportFormTooLarge       = i18n.AM("admin.import.form_too_large", "That upload is too large. Settings files up to {seo} MiB, redirects files up to {redirects} MiB, form exports up to {forms} MiB each.")

	// Stop and resume.
	msgImportStopImport          = i18n.AM("admin.import.stop_import", "Stop the import")
	msgImportStopRetrying        = i18n.AM("admin.import.stop_retrying", "Stop retrying")
	msgImportRetryStarted        = i18n.AP("admin.import.retry_started", "Retrying {n} failed media files. Imported pages are left as they are.", "one", "Retrying {n} failed media file. Imported pages are left as they are.")
	msgImportCancelTitle         = i18n.AM("admin.import.cancel_title", "Stop the import?")
	msgImportCancelBody          = i18n.AM("admin.import.cancel_body", "What was already imported stays, and you can resume it.")
	msgImportCancelRetryTitle    = i18n.AM("admin.import.cancel_retry_title", "Stop retrying?")
	msgImportCancelRetryBody     = i18n.AM("admin.import.cancel_retry_body", "The files already fetched stay. The others stay listed and you can retry them later.")
	msgImportCancelStopping      = i18n.AM("admin.import.cancel_stopping", "Stopping the import. What was already imported stays, and you can resume it.")
	msgImportCancelRetryStopping = i18n.AM("admin.import.cancel_retry_stopping", "Stopping the retry. The files already fetched stay; the others stay listed.")

	// The report page.
	msgImportReportTitle      = i18n.AM("admin.import.report_title", "Import report")
	msgImportModeLineExisting = i18n.AM("admin.import.mode_line_existing", "Target site was a site with content when the import began.")
	msgImportModeLineResync   = i18n.AM("admin.import.mode_line_resync", "This run updated what earlier imports brought from this WordPress site.")
	msgImportModeLineEmpty    = i18n.AM("admin.import.mode_line_empty", "Target site was empty when the import began.")
	msgImportResultCreated    = i18n.AM("admin.import.result_created", "Created")
	msgImportResultUpdated    = i18n.AM("admin.import.result_updated", "Updated")
	msgImportResultFailed     = i18n.AM("admin.import.result_failed", "Failed")
	msgImportResultRedirects  = i18n.AM("admin.import.result_redirects", "Redirects")
	msgImportMediaLine        = i18n.AM("admin.import.media_line", "Media: {imported} imported, {failed} not imported.")
	msgImportNoAnswer         = i18n.AP("admin.import.no_answer", "The old site stopped answering, so {n} files are missing here. Pages that use them show without the picture or the link. Check that the old site opens in your browser. Then press",
		"one", "The old site stopped answering, so {n} file is missing here. Pages that use them show without the picture or the link. Check that the old site opens in your browser. Then press")
	msgImportEditsOverwritten = i18n.AM("admin.import.edits_overwritten", "These items were edited here after the last import and were overwritten by this run:")
	msgImportEditsKept        = i18n.AM("admin.import.edits_kept", "These items were edited here after the last import and were left alone, so the changes made to them in WordPress are not here:")
	msgImportEditsDeleted     = i18n.AM("admin.import.edits_deleted", "These items and redirects were deleted here after an earlier import and were left out, so they stay deleted. Turn on {option} to create them again:")
	msgImportRestoreDeleted   = i18n.AM("admin.import.restore_deleted", "Bring back items I deleted")
	msgImportUntitled         = i18n.AM("admin.import.untitled", "(untitled)")
	msgImportAuditBarLabel    = i18n.AM("admin.import.audit_bar_label", "Old addresses by result")
	msgImportAuditOK          = i18n.AM("admin.import.audit_ok", "Answer directly")
	msgImportAuditRedirected  = i18n.AM("admin.import.audit_redirected", "One redirect")
	msgImportAuditBroken      = i18n.AM("admin.import.audit_broken", "Do not resolve")
	msgImportAuditLeftOut     = i18n.AM("admin.import.audit_left_out", "Left out on purpose")
	msgImportRedirectNote     = i18n.AM("admin.import.redirect_note", "{code} to {to}")

	// The report page's lower cards.
	msgImportSumCreated             = i18n.AM("admin.import.sum_created", "Pages and posts created")
	msgImportSumUpdated             = i18n.AM("admin.import.sum_updated", "Pages and posts updated")
	msgImportSumFailed              = i18n.AM("admin.import.sum_failed", "Pages and posts that failed")
	msgImportSumTerms               = i18n.AM("admin.import.sum_terms", "Categories and tags")
	msgImportSumAuthors             = i18n.AM("admin.import.sum_authors", "Authors")
	msgImportSumMediaImported       = i18n.AM("admin.import.sum_media_imported", "Media files imported")
	msgImportSumMediaReused         = i18n.AM("admin.import.sum_media_reused", "Media files reused")
	msgImportSumMediaFailed         = i18n.AM("admin.import.sum_media_failed", "Media files that failed")
	msgImportSumMenus               = i18n.AM("admin.import.sum_menus", "Menus")
	msgImportSumLinks               = i18n.AM("admin.import.sum_links", "Internal links rewritten")
	msgImportSumMediaRetried        = i18n.AM("admin.import.sum_media_retried", "Media files imported by a retry")
	msgImportCommentsImported       = i18n.AM("admin.import.comments_imported", "Comments imported")
	msgImportCommentsApproved       = i18n.AM("admin.import.comments_approved", "Approved")
	msgImportCommentsPending        = i18n.AM("admin.import.comments_pending", "Waiting for review")
	msgImportCommentsSpam           = i18n.AM("admin.import.comments_spam", "Spam")
	msgImportCommentsTrash          = i18n.AM("admin.import.comments_trash", "Trash")
	msgImportCommentsCommenters     = i18n.AM("admin.import.comments_commenters", "Commenters created")
	msgImportCommentsCommentersNote = i18n.AM("admin.import.comments_commenters_note", "(marked as known at most, never as trusted)")
	msgImportCommentsPings          = i18n.AM("admin.import.comments_pings", "Pingbacks and trackbacks skipped")
	msgImportCommentsNoEmail        = i18n.AM("admin.import.comments_no_email", "Skipped without an email address")
	msgImportCommentsNoPost         = i18n.AM("admin.import.comments_no_post", "Skipped (page not imported)")
	msgImportCommentsBody           = i18n.AM("admin.import.comments_body", "Skipped (empty or too long)")
	msgImportCommentsReparented     = i18n.AM("admin.import.comments_reparented", "Moved to the top level")
	msgImportCommentsURLs           = i18n.AM("admin.import.comments_urls", "Author website addresses dropped")
	msgImportCommentsURLsNote       = i18n.AM("admin.import.comments_urls_note", "(not stored)")
	msgImportLineMapped             = i18n.AM("admin.import.line_mapped", "Mapped")
	msgImportLineImported           = i18n.AM("admin.import.line_imported", "Imported")
	msgImportLinePartly             = i18n.AM("admin.import.line_partly", "Partly")
	msgImportLineReplaced           = i18n.AM("admin.import.line_replaced", "Replaced")
	msgImportLineSkipped            = i18n.AM("admin.import.line_skipped", "Skipped")
	msgImportLineDraft              = i18n.AM("admin.import.line_draft", "Draft")
	msgImportStatusPrefix           = i18n.AM("admin.import.status_prefix", "Status:")
)

var importSteps = []string{msgImportStepSource, msgImportStepScan, msgImportStepOptions, msgImportStepRun, msgImportStepReport, msgImportStepLook}

func importStepList(l i18n.Localizer, current int) []ui.Step {
	out := make([]ui.Step, len(importSteps))
	for i, id := range importSteps {
		out[i] = ui.Step{Label: l.T(id), Current: i == current, Done: i < current}
	}
	return out
}

// limitImportBody caps what an import form may upload before anything reads
// it (the CSRF check parses the body). Only the options (/start), cancel and
// look forms take the small cap; every other route, the begin and resume uploads
// included, may carry the export file. A declared size over the cap is refused
// with a clear message in the site's admin language: the user is not known yet.
func limitImportBody(prefix string, loc func(*http.Request) i18n.Localizer) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// The CSV import: only its upload carries a file; its other forms are small.
			if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, prefix+csvBase) {
				limit, upload := int64(csvFormLimit), false
				if r.URL.Path == prefix+csvBase {
					limit, upload = csvBodyLimit, true
				}
				if r.ContentLength > limit {
					l := loc(r)
					msg := l.T(msgImportFormTooLargeShort)
					if upload {
						msg = l.T(msgImportCSVTooLarge, i18n.A("mb", strconv.Itoa(entitycsv.MaxFileBytes>>20)))
					}
					http.Error(w, msg, http.StatusRequestEntityTooLarge)
					return
				}
				r.Body = http.MaxBytesReader(w, r.Body, limit)
			}
			if _, rest, ok := platformImportPath(r.URL.Path, prefix); r.Method == http.MethodPost && ok {
				// The upload and the resume carry the export file; the start and cancel forms do not.
				limit, upload := int64(platformBodyLimit), true
				if rest != "" && !strings.HasSuffix(rest, "/resume") {
					limit, upload = platformFormLimit, false
				}
				if r.ContentLength > limit {
					l := loc(r)
					msg := l.T(msgImportFormTooLargeShort)
					if upload {
						msg = l.T(msgImportPlatformTooLargeMB, i18n.A("mb", strconv.Itoa(platformimport.MaxFileBytes>>20)))
					}
					http.Error(w, msg, http.StatusRequestEntityTooLarge)
					return
				}
				r.Body = http.MaxBytesReader(w, r.Body, limit)
			}
			if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, prefix+importBase) {
				limit, form := int64(importBodyLimit), false
				if strings.HasSuffix(r.URL.Path, "/start") || strings.HasSuffix(r.URL.Path, "/cancel") || strings.HasSuffix(r.URL.Path, "/look") {
					limit, form = importFormLimit, true
				}
				if r.ContentLength > limit {
					l := loc(r)
					msg := l.T(msgImportWXRTooLarge, i18n.A("mb", strconv.Itoa(importjob.MaxWXRBytes>>20)))
					if form {
						msg = l.T(msgImportFormTooLarge, i18n.A("seo", strconv.Itoa(wpimport.MaxSEOFileBytes>>20)),
							i18n.A("redirects", strconv.Itoa(wpimport.MaxRedirectsFileBytes>>20)), i18n.A("forms", strconv.Itoa(wpimport.MaxFormFileBytes>>20)))
					}
					http.Error(w, msg, http.StatusRequestEntityTooLarge)
					return
				}
				r.Body = http.MaxBytesReader(w, r.Body, limit)
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (a *Admin) mountImport(authed *httpx.Group) {
	owner := authed.Group("", a.RequireCan(authz.ActionImportRun))
	// The tab URL and the wizard base show the same source page.
	owner.HandleFunc("GET /settings/import", a.handleImportSource)
	owner.HandleFunc("GET /settings/import/wordpress", a.handleImportSource)
	owner.HandleFunc("POST /settings/import/wordpress", a.handleImportBegin)
	owner.HandleFunc("GET /settings/import/wordpress/{id}", a.handleImportRun)
	owner.HandleFunc("GET /settings/import/wordpress/{id}/options", a.handleImportOptions)
	owner.HandleFunc("POST /settings/import/wordpress/{id}/start", a.handleImportStart)
	owner.HandleFunc("POST /settings/import/wordpress/{id}/resume", a.handleImportResume)
	owner.HandleFunc("GET /settings/import/wordpress/{id}/cancel", a.handleImportCancelForm)
	owner.HandleFunc("POST /settings/import/wordpress/{id}/cancel", a.handleImportCancel)
	owner.HandleFunc("GET /settings/import/wordpress/{id}/look", a.handleImportLook)
	owner.HandleFunc("POST /settings/import/wordpress/{id}/look", a.handleImportLookApply)
	owner.HandleFunc("GET /settings/import/wordpress/{id}/undo", a.handleImportUndoForm)
	// Undo deletes and rewrites content, so it asks for the password again.
	owner.Group("", a.RequireSudo).HandleFunc("POST /settings/import/wordpress/{id}/undo", a.handleImportUndo)
	a.mountImportCSV(owner)
	a.mountImportPlatforms(owner)
}

func (a *Admin) importService(w http.ResponseWriter, r *http.Request) (ImportService, bool) {
	if a.deps.Import == nil {
		a.unavailableT(w, r, msgImportUnavailable)
		return nil, false
	}
	return a.deps.Import, true
}

func importActor(r *http.Request) importjob.Actor {
	u := userFrom(r.Context())
	if u == nil {
		return importjob.Actor{}
	}
	id, _ := uuid.Parse(u.ID)
	return importjob.Actor{ID: id, Email: u.Email}
}

// loadRun reads the run named in the path; it answers the error page itself.
func (a *Admin) loadRun(w http.ResponseWriter, r *http.Request) (ImportService, *importjob.Run, bool) {
	svc, ok := a.importService(w, r)
	if !ok {
		return nil, nil, false
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		a.errorBackT(w, r, http.StatusNotFound, msgImportRunNotFound, msgImportRunNotFoundBody, a.adminPath+importBase, msgImportBackImport)
		return nil, nil, false
	}
	run, err := svc.Get(r.Context(), id)
	if errors.Is(err, importjob.ErrNotFound) {
		a.errorBackT(w, r, http.StatusNotFound, msgImportRunNotFound, msgImportRunNotFoundBody, a.adminPath+importBase, msgImportBackImport)
		return nil, nil, false
	}
	if err != nil {
		a.logger().Error("import: load run failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgImportLoadFail)
		return nil, nil, false
	}
	return svc, run, true
}

func (a *Admin) runURL(id uuid.UUID) string { return a.adminPath + importBase + "/" + id.String() }

// ---- step 1: source ----

type importRunRow struct {
	Href, Source, Started string
	Status                ui.Badge
}

// importTrend is one block per earlier run, oldest first (runs arrive newest
// first), coloured by how the run ended.
func importTrend(l i18n.Localizer, rows []importRunRow, runs []importjob.Run) ui.Tracker {
	t := ui.Tracker{Label: l.T(msgImportTrendLabel)}
	for i := len(runs) - 1; i >= 0; i-- {
		kind := "neutral"
		switch runs[i].Status {
		case importjob.StatusCompleted:
			kind = "success"
			if runs[i].Incomplete {
				kind = "warning"
			}
		case importjob.StatusFailed:
			kind = "danger"
		case importjob.StatusCanceled, importjob.StatusInterrupted:
			kind = "warning"
		}
		t.Blocks = append(t.Blocks, ui.TrackerBlock{Kind: kind, Tip: l.T(msgImportTrendTip, i18n.A("source", rows[i].Source), i18n.A("started", rows[i].Started), i18n.A("status", rows[i].Status.Label))})
	}
	return t
}

type importSourceData struct {
	Steps   []ui.Step
	Kind    string
	URL     string
	User    string
	Errors  map[string]string
	Summary []ui.FieldError
	Recent  []importRunRow
	Trend   ui.Tracker
	Kinds   []ui.RadioCardItem
	MaxMB   int
	// Waiting points back at the latest run when it waits for the owner (a
	// finished scan) or is still working, so leaving the wizard loses nothing.
	Waiting *importWaiting
	// Failed is the scan that did not finish, shown on this step so the
	// owner can fix the address or password and scan again.
	Failed *failedScan
	// Resync is the note of a re-sync: what was filled in from the last
	// import and what the owner has to give again. Nil on a first import.
	Resync *importResync
	// PasswordHelp is the help of the application password field.
	PasswordHelp string
}

// importResync is the callout of a re-sync on the source step.
type importResync struct{ Title, Text string }

// resyncNote says what a re-sync from run needs from the owner: the
// application password, or a fresh export file, is never kept after an import.
func resyncNote(l i18n.Localizer, run importjob.Run) (*importResync, string) {
	n := &importResync{Title: l.T(msgImportResyncTitle, i18n.A("source", runSource(l, run)))}
	help := l.T(msgImportPasswordHelp)
	switch {
	case run.Kind == importjob.KindWXR:
		n.Text = l.T(msgImportResyncWXR)
	case run.User != "":
		n.Text = l.T(msgImportResyncREST)
		help = l.T(msgImportResyncPasswordHelp)
	default:
		n.Text = l.T(msgImportResyncURL)
	}
	return n, help
}

// importWaiting is the callout that leads back to a run in progress.
type importWaiting struct{ Title, Text, Href, Label string }

// failedScan is a scan that stopped before its report.
type failedScan struct{ Title, Error, Hint string }

// waitingFor describes the newest run when the owner still has a step to
// take there; nil otherwise.
func (a *Admin) waitingFor(l i18n.Localizer, run importjob.Run) *importWaiting {
	src := runSource(l, run)
	switch run.Status {
	case importjob.StatusScanned:
		return &importWaiting{Title: l.T(msgImportWaitingScannedTitle), Text: l.T(msgImportWaitingScannedText, i18n.A("source", src)), Href: a.runURL(run.ID), Label: l.T(msgImportWaitingScannedLabel)}
	case importjob.StatusScanning:
		return &importWaiting{Title: l.T(msgImportWaitingScanningTitle), Text: l.T(msgImportWaitingScanningText, i18n.A("source", src)), Href: a.runURL(run.ID), Label: l.T(msgImportWaitingScanningLabel)}
	case importjob.StatusRunning:
		return &importWaiting{Title: l.T(msgImportWaitingRunningTitle), Text: l.T(msgImportWaitingRunningText, i18n.A("source", src)), Href: a.runURL(run.ID), Label: l.T(msgImportWaitingRunningLabel)}
	}
	return nil
}

// isFailedScan reports a run that stopped before its scan report: the owner
// is still on the first step.
func isFailedScan(run *importjob.Run) bool {
	if run.Report != nil {
		return false
	}
	switch run.Status {
	case importjob.StatusFailed, importjob.StatusCanceled, importjob.StatusInterrupted:
		return true
	}
	return false
}

// renderFailedScan shows a scan that did not finish on the source step, with
// the reason and the address and user filled in (never the password).
func (a *Admin) renderFailedScan(w http.ResponseWriter, r *http.Request, svc ImportService, run *importjob.Run) {
	l := a.requestLocalizer(r)
	f := &failedScan{Title: l.T(msgImportScanFailedTitle), Error: run.Error, Hint: l.T(msgImportScanFailedHint)}
	switch run.Status {
	case importjob.StatusCanceled:
		f.Title, f.Error = l.T(msgImportScanStoppedTitle), ""
	case importjob.StatusInterrupted:
		f.Title, f.Error = l.T(msgImportScanInterruptedTitle), ""
	}
	if run.Kind == importjob.KindWXR {
		f.Hint = l.T(msgImportScanFailedHintWXR)
	}
	a.renderImportSource(w, r, svc, http.StatusOK, importSourceData{Kind: run.Kind, URL: run.URL, User: run.User, Failed: f})
}

// importRunBadge is importStatusBadge that tells an import with files missing
// because the old site did not answer from a complete one.
func importRunBadge(l i18n.Localizer, run *importjob.Run) ui.Badge {
	if run.Status == importjob.StatusCompleted && run.Incomplete {
		return ui.Badge{Label: l.T(msgImportStatusIncomplete), Kind: "warning"}
	}
	return importStatusBadge(l, run.Status)
}

func importStatusBadge(l i18n.Localizer, status string) ui.Badge {
	switch status {
	case importjob.StatusCompleted:
		return ui.Badge{Label: l.T(msgImportStatusCompleted), Kind: "success"}
	case importjob.StatusFailed:
		return ui.Badge{Label: l.T(msgImportStatusFailed), Kind: "danger"}
	case importjob.StatusCanceled:
		return ui.Badge{Label: l.T(msgImportStatusStopped), Kind: "warning"}
	case importjob.StatusInterrupted:
		return ui.Badge{Label: l.T(msgImportStatusInterrupted), Kind: "warning"}
	case importjob.StatusRunning:
		return ui.Badge{Label: l.T(msgImportStatusImporting), Kind: "info"}
	case importjob.StatusScanning:
		return ui.Badge{Label: l.T(msgImportStatusScanning), Kind: "info"}
	}
	return ui.Badge{Label: l.T(msgImportStatusScanned), Kind: "info"}
}

func runSource(l i18n.Localizer, run importjob.Run) string {
	if run.Kind == importjob.KindWXR {
		if run.File != "" {
			return l.T(msgImportSourceFile, i18n.A("name", run.File))
		}
		return l.T(msgImportSourceExportFile)
	}
	return run.URL
}

func (a *Admin) renderImportSource(w http.ResponseWriter, r *http.Request, svc ImportService, status int, d importSourceData) {
	l := a.requestLocalizer(r)
	d.Steps, d.MaxMB = importStepList(l, 0), importjob.MaxWXRBytes>>20
	if d.Kind == "" {
		d.Kind = importjob.KindREST
	}
	if d.PasswordHelp == "" {
		d.PasswordHelp = l.T(msgImportPasswordHelp)
	}
	if runs, err := svc.Recent(r.Context(), 10); err == nil {
		for _, run := range runs {
			d.Recent = append(d.Recent, importRunRow{Href: a.runURL(run.ID), Source: runSource(l, run), Started: fmtDateTime(run.Started.UTC()), Status: importRunBadge(l, &run)})
		}
		d.Trend = importTrend(l, d.Recent, runs)
		if len(runs) > 0 && d.Failed == nil {
			d.Waiting = a.waitingFor(l, runs[0]) // newest first
		}
	}
	d.Kinds = []ui.RadioCardItem{
		{Value: importjob.KindREST, Title: l.T(msgImportKindREST), Description: l.T(msgImportKindRESTDesc), Checked: d.Kind == importjob.KindREST, Tag: &ui.Badge{Label: l.T(msgImportRecommended), Kind: "info", Size: "sm"}},
		{Value: importjob.KindWXR, Title: l.T(msgImportKindWXR), Description: l.T(msgImportKindWXRDesc), Checked: d.Kind == importjob.KindWXR},
	}
	v := a.NewView(w, r, l.T(msgImportTitle))
	v.Data = d
	v.Width = "narrow"
	a.Render(w, r, status, "import/source", v)
}

func (a *Admin) handleImportSource(w http.ResponseWriter, r *http.Request) {
	svc, ok := a.importService(w, r)
	if !ok {
		return
	}
	d := importSourceData{}
	// Re-sync: the address and user of an earlier run, never its password.
	if from, err := uuid.Parse(r.URL.Query().Get("from")); err == nil {
		if run, err := svc.Get(r.Context(), from); err == nil {
			d.Kind, d.URL, d.User = run.Kind, run.URL, run.User
			d.Resync, d.PasswordHelp = resyncNote(a.requestLocalizer(r), *run)
		}
	}
	a.renderImportSource(w, r, svc, http.StatusOK, d)
}

func (a *Admin) handleImportBegin(w http.ResponseWriter, r *http.Request) {
	svc, ok := a.importService(w, r)
	if !ok {
		return
	}
	l := a.requestLocalizer(r)
	if err := parseImportUpload(w, r); err != nil {
		msg := uploadErrorMessage(l, err)
		a.renderImportSource(w, r, svc, http.StatusUnprocessableEntity, importSourceData{Errors: map[string]string{"wxr": msg}, Summary: []ui.FieldError{{ID: "wxr", Label: fieldLabel(l, "wxr"), Message: msg}}})
		return
	}
	src := importjob.Source{
		Kind: r.PostFormValue("kind"), URL: r.PostFormValue("url"), User: strings.TrimSpace(r.PostFormValue("user")),
		Password: r.PostFormValue("password"),
	}
	if src.Kind == importjob.KindWXR {
		if f, hdr, err := r.FormFile("wxr"); err == nil {
			defer f.Close()
			src.WXR, src.WXRName = f, hdr.Filename
		}
	}
	id, err := svc.Begin(r.Context(), importActor(r), src)
	var verr *importjob.ValidationError
	if errors.As(err, &verr) {
		// The password is never sent back to the browser.
		d := importSourceData{Kind: src.Kind, URL: src.URL, User: src.User, Errors: map[string]string{verr.Field: verr.Message}}
		d.Summary = []ui.FieldError{{ID: fieldID(verr.Field), Label: fieldLabel(l, verr.Field), Message: verr.Message}}
		a.renderImportSource(w, r, svc, http.StatusUnprocessableEntity, d)
		return
	}
	if err != nil {
		a.logger().Error("import: begin failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgImportBeginFail)
		return
	}
	http.Redirect(w, r, a.runURL(id), http.StatusSeeOther)
}

// importUploadWindow is how long an upload may take: the server's read timeout
// is meant for ordinary requests, not for a 256 MB export on a slow line.
const importUploadWindow = 15 * time.Minute

// parseImportUpload reads the multipart form (a plain form is fine too).
func parseImportUpload(w http.ResponseWriter, r *http.Request) error {
	// Not every ResponseWriter can extend the deadline (tests); the default stays then.
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(importUploadWindow))
	if err := r.ParseMultipartForm(8 << 20); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		return err
	}
	return nil
}

// uploadErrorMessage tells "too large" from "could not be read".
func uploadErrorMessage(l i18n.Localizer, err error) string {
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		return l.T(msgImportUploadTooLarge)
	}
	return l.T(msgImportUploadUnreadable)
}

func fieldID(f string) string {
	if f == "kind" {
		return "kind-0"
	}
	return f
}

func fieldLabel(l i18n.Localizer, f string) string {
	switch f {
	case "url":
		return l.T(msgImportFieldURL)
	case "user":
		return l.T(msgImportFieldUser)
	case "password":
		return l.T(msgImportFieldPassword)
	case "wxr":
		return l.T(msgImportFieldWXR)
	case "seo_file":
		return l.T(msgImportFieldSEOFile)
	case "redirects_file":
		return l.T(msgImportFieldRedirectsFile)
	}
	return l.T(msgImportFieldKind)
}

// ---- the run page: scanning, scan report, importing, report ----

type importProgressData struct {
	Steps    []ui.Step
	Run      *importjob.Run
	Scanning bool
	// Retry is a completed run fetching its failed media files again.
	Retry    bool
	Title    string
	Phase    string
	Value    int
	Max      int
	Progress ui.Progress
	Tracker  ui.Tracker
	Log      []string
	PollURL  string
	CancelTo string
}

var phaseLabels = map[string]string{
	"read": msgImportPhaseRead, "settings": msgImportPhaseSettings, "schemas": msgImportPhaseSchemas, "media": msgImportPhaseMedia, "authors": msgImportPhaseAuthors,
	"terms": msgImportPhaseTerms, "content": msgImportPhaseContent, "links": msgImportPhaseLinks, "menus": msgImportPhaseMenus, "redirects": msgImportPhaseRedirects,
	"redirect-rules-prep": msgImportPhaseRedirectRulesPrep, "redirect-rules": msgImportPhaseRedirectRules, "redirect-probe": msgImportPhaseRedirectProbe,
	"seo": msgImportPhaseSEO, "design": msgImportPhaseDesign, "finish": msgImportPhaseFinish, "audit": msgImportPhaseAudit,
	importjob.PhaseRetryMedia: msgImportPhaseRetryMedia,
}

func (a *Admin) handleImportRun(w http.ResponseWriter, r *http.Request) {
	svc, run, ok := a.loadRun(w, r)
	if !ok {
		return
	}
	// A poll that finds the run in another state moves the whole page on.
	if poll := r.URL.Query().Get("poll"); poll != "" && IsHTMX(r) && poll != run.Status {
		Redirect(w, r, a.runURL(run.ID))
		return
	}
	if isFailedScan(run) {
		a.renderFailedScan(w, r, svc, run)
		return
	}
	switch run.Status {
	case importjob.StatusScanning, importjob.StatusRunning:
		a.renderImportProgress(w, r, run)
	case importjob.StatusScanned:
		a.renderImportScan(w, r, run)
	default:
		a.renderImportReport(w, r, run)
	}
}

func (a *Admin) renderImportProgress(w http.ResponseWriter, r *http.Request, run *importjob.Run) {
	l := a.requestLocalizer(r)
	d := importProgressData{Run: run, Scanning: run.Status == importjob.StatusScanning, Max: len(importjob.Phases), Value: run.PhaseIndex,
		PollURL: a.runURL(run.ID) + "?poll=" + run.Status, CancelTo: a.runURL(run.ID) + "/cancel"}
	d.Steps = importStepList(l, 3)
	d.Title = l.T(msgImportProgressTitle)
	if d.Scanning {
		d.Steps = importStepList(l, 1)
		d.Title = l.T(msgImportScanningTitle)
		d.Max, d.Value = 1, 0
	}
	if run.Phase == importjob.PhaseRetryMedia {
		d.Retry, d.Steps, d.Title = true, importStepList(l, 4), l.T(msgImportRetryTitle)
	}
	d.Phase = l.T(msgImportPhaseStarting)
	if id := phaseLabels[run.Phase]; id != "" {
		d.Phase = l.T(id)
	}
	if !d.Scanning && !d.Retry {
		d.Progress = ui.Progress{Label: l.T(msgImportProgressLabel), Value: l.T(msgImportProgressValue, i18n.A("value", strconv.Itoa(d.Value)), i18n.A("max", strconv.Itoa(d.Max)), i18n.A("phase", d.Phase)), Kind: "info"}
		if d.Max > 0 {
			d.Progress.Pct = float64(d.Value) / float64(d.Max) * 100
		}
		d.Tracker = ui.Tracker{Label: l.T(msgImportTrackerLabel)}
		for i, p := range importjob.Phases {
			kind, tip := "neutral", msgImportPhaseWaiting
			switch {
			case i+1 < run.PhaseIndex:
				kind, tip = "success", msgImportPhaseDone
			case i+1 == run.PhaseIndex:
				kind, tip = "info", msgImportPhaseInProgress
			}
			d.Tracker.Blocks = append(d.Tracker.Blocks, ui.TrackerBlock{Kind: kind, Tip: l.T(tip, i18n.A("phase", l.T(phaseLabels[p])))})
		}
	}
	if n := len(run.Progress); n > 30 {
		d.Log = run.Progress[n-30:]
	} else {
		d.Log = run.Progress
	}
	v := a.NewView(w, r, d.Title)
	v.Refresh = pollSeconds
	v.Data = d
	v.Width = "narrow"
	a.Render(w, r, http.StatusOK, "import/progress", v)
}

// ---- step 2: scan report ----

type countRow struct {
	Label string
	Value int
}

type noteRow struct{ Title, Reason, Link, Type string }

type importScanData struct {
	Steps               []ui.Step
	Run                 *importjob.Run
	Rep                 *wpimport.Report
	Existing            bool
	ModeTitle           string
	ModeBadge           ui.Badge
	ModeText            string
	Stats               []ui.Stat
	Fidelity            ui.CategoryBar
	FidelityPct         int    // the headline percent shown in the fidelity card
	FidelityText        string // "N of M items import without changes"; empty when nothing was scanned
	Counts              []countRow
	Permalink           string
	Detected            []countRow // unused label/value pairs are rendered by name below
	SEO                 string
	SEOTitlesOnly       bool // the source holds no canonical and noindex
	Shortcodes          []countRow
	ShortcodesConverted []countRow // shortcodes the import turns into blocks, by name
	FormSources         []formSourceView
	// OtherForms names the form plugins found that cannot be imported; their markup is removed.
	OtherForms []string
	Low        []noteRow
	MoreLow    int
	OptionsURL string
	StartURL   string
}

func seoName(s string) string {
	switch s {
	case "yoast":
		return "Yoast SEO"
	case "rankmath":
		return "Rank Math"
	case "seopress":
		return "SEOPress"
	case "aioseo":
		return "All in One SEO"
	case "tsf":
		return "The SEO Framework"
	case "slimseo":
		return "Slim SEO"
	case "":
		return ""
	}
	return s
}

// scanStats are the headline counts; scanCounts is the
// long tail (custom types, drafts, private posts, old sitemap addresses).
func scanStats(l i18n.Localizer, rep *wpimport.Report) []ui.Stat {
	stats := []ui.Stat{{Label: l.T(msgImportStatPosts), Value: fmtNum(int64(rep.Posts))}, {Label: l.T(msgImportStatPages), Value: fmtNum(int64(rep.Pages))},
		{Label: l.T(msgImportStatMedia), Value: fmtNum(int64(rep.Media))}, {Label: l.T(msgImportStatTerms), Value: fmtNum(int64(rep.Terms))}, {Label: l.T(msgImportStatAuthors), Value: fmtNum(int64(rep.Authors))}}
	if rep.Menus > 0 {
		stats = append(stats, ui.Stat{Label: l.T(msgImportStatMenus), Value: fmtNum(int64(rep.Menus))})
	}
	return stats
}

// scanFidelityText is the sentence next to the fidelity percent. It is empty
// for a scan that found no items, which has no fidelity to state.
func scanFidelityText(l i18n.Localizer, f wpimport.Fidelity) string {
	total := f.High + f.Medium + f.Low
	if total == 0 {
		return ""
	}
	return l.Plural(msgImportFidelityText, total, i18n.A("high", strconv.Itoa(f.High)))
}

// scanFidelity splits the scanned items by how faithfully they import.
func scanFidelity(l i18n.Localizer, f wpimport.Fidelity) ui.CategoryBar {
	seg := func(label, kind string, n int) ui.CategorySegment {
		return ui.CategorySegment{Label: label, Value: strconv.Itoa(n), Kind: kind, N: float64(n)}
	}
	return ui.CategoryBar{Label: l.T(msgImportFidelityLabel), Segments: []ui.CategorySegment{
		seg(l.T(msgImportFidelityHigh), "success", f.High), seg(l.T(msgImportFidelityMedium), "warning", f.Medium), seg(l.T(msgImportFidelityLow), "danger", f.Low)}}
}

func scanCounts(l i18n.Localizer, rep *wpimport.Report) []countRow {
	var rows []countRow
	var types []string
	for t := range rep.CustomTypes {
		types = append(types, t)
	}
	sort.Strings(types)
	for _, t := range types {
		rows = append(rows, countRow{l.T(msgImportCountCustomType, i18n.A("type", t)), rep.CustomTypes[t]})
	}
	rows = append(rows, countRow{l.T(msgImportCountDrafts), rep.Drafts}, countRow{l.T(msgImportCountPrivate), rep.Private}, countRow{l.T(msgImportCountOldURLs), rep.OldURLs})
	// Only a source with comments shows these rows, so the pages of a source without any are unchanged.
	if rep.Comments > 0 {
		rows = append(rows, countRow{l.T(msgImportCountComments), rep.Comments})
	}
	if rep.CommentPings > 0 {
		rows = append(rows, countRow{l.T(msgImportCountPings), rep.CommentPings})
	}
	return rows
}

// shortcodeRows lists a name->items tally as "[name]" rows sorted by name.
func shortcodeRows(m map[string]int) []countRow {
	names := make([]string, 0, len(m))
	for n := range m {
		names = append(names, n)
	}
	sort.Strings(names)
	var rows []countRow
	for _, n := range names {
		rows = append(rows, countRow{"[" + n + "]", m[n]})
	}
	return rows
}

func (a *Admin) renderImportScan(w http.ResponseWriter, r *http.Request, run *importjob.Run) {
	rep := run.Report
	if rep == nil {
		a.errorBackT(w, r, http.StatusInternalServerError, msgImportScanMissing, msgImportScanMissingBody, a.adminPath+importBase, msgImportBackImport)
		return
	}
	l := a.requestLocalizer(r)
	d := importScanData{Steps: importStepList(l, 1), Run: run, Rep: rep, Existing: rep.SiteMode == wpimport.ModeExisting, Stats: scanStats(l, rep), Fidelity: scanFidelity(l, rep.Fidelity), FidelityPct: rep.Fidelity.Percent, FidelityText: scanFidelityText(l, rep.Fidelity), Counts: scanCounts(l, rep),
		SEO: seoName(rep.SEOPlugin), SEOTitlesOnly: rep.SEOTitlesOnly, OptionsURL: a.runURL(run.ID) + "/options", FormSources: formSourceViews(l, rep.FormSources), OtherForms: otherFormPlugins(rep)}
	switch {
	case d.Existing:
		d.ModeTitle, d.ModeBadge = l.T(msgImportModeExisting), ui.Badge{Label: l.T(msgImportModeExistingBadge), Kind: "warning"}
	case rep.ImportedItems > 0:
		d.ModeTitle, d.ModeBadge = l.T(msgImportModeResync), ui.Badge{Label: l.T(msgImportModeResyncBadge), Kind: "info"}
	default:
		d.ModeTitle, d.ModeBadge = l.T(msgImportModeEmpty), ui.Badge{Label: l.T(msgImportModeEmptyBadge), Kind: "success"}
	}
	d.ModeText = importModeText(l, d.Existing, rep.ImportedItems)
	d.Shortcodes = shortcodeRows(rep.Shortcodes)
	d.ShortcodesConverted = shortcodeRows(rep.ShortcodesConverted)
	for i, n := range rep.LowFidelity {
		if i >= listCap {
			d.MoreLow = len(rep.LowFidelity) - listCap
			break
		}
		d.Low = append(d.Low, noteRow{Title: n.Title, Reason: n.Reason, Type: n.Type})
	}
	v := a.NewView(w, r, l.T(msgImportStepScan))
	v.Data = d
	v.Width = "narrow"
	a.Render(w, r, http.StatusOK, "import/scan", v)
}

// importModeText explains the two ways an import treats the target site, and
// a re-sync of a site that holds only what earlier imports brought in.
func importModeText(l i18n.Localizer, existing bool, imported int) string {
	if !existing && imported > 0 {
		return l.Plural(msgImportModeTextResync, imported)
	}
	if existing {
		return l.T(msgImportModeTextExisting)
	}
	return l.T(msgImportModeTextEmpty)
}

// ---- step 3: options ----

type optionRow struct {
	ID, Name, Label, Value string
	Checked                bool
}

// formSourceView is one form plugin found on the old site: its name, how many
// forms it has and how they are read.
type formSourceView struct {
	Plugin string
	Count  int
	How    string
}

func formPluginName(p string) string {
	switch p {
	case wpimport.PluginCF7:
		return "Contact Form 7"
	case wpimport.PluginGF:
		return "Gravity Forms"
	case wpimport.PluginWPForms:
		return "WPForms"
	case wpimport.PluginNinja:
		return "Ninja Forms"
	}
	return p
}

// otherFormPlugins lists the form plugins whose markup the import removes: the
// ones the scan found that have no form source.
func otherFormPlugins(rep *wpimport.Report) []string {
	known := map[string]bool{}
	for _, fs := range rep.FormSources {
		known[formPluginName(fs.Plugin)] = true
	}
	var out []string
	for _, name := range rep.Forms {
		if !known[name] {
			out = append(out, name)
		}
	}
	return out
}

// formSourceViews words the scan's form plugins for the scan and options pages.
func formSourceViews(l i18n.Localizer, src []wpimport.FormSource) []formSourceView {
	out := make([]formSourceView, 0, len(src))
	for _, fs := range src {
		how := l.T(msgImportFormNeedsExport)
		if fs.Plugin == wpimport.PluginCF7 {
			// Contact Form 7 has no export upload.
			how = l.T(msgImportFormCF7NoUpload)
		}
		switch fs.Via {
		case wpimport.ViaREST:
			how = l.T(msgImportFormViaREST)
		case wpimport.ViaWXR:
			how = l.T(msgImportFormViaWXR)
		}
		if fs.Captcha > 0 {
			how += "; " + captchaFormsLine(l, fs.Captcha, fs.Count)
		}
		out = append(out, formSourceView{Plugin: formPluginName(fs.Plugin), Count: fs.Count, How: how})
	}
	return out
}

// captchaFormsLine tells the owner that n of a plugin's count forms had a
// captcha: the import switches their spam check on, and it needs keys here.
func captchaFormsLine(l i18n.Localizer, n, count int) string {
	sep := i18n.A("sep", ">")
	if n < count {
		return l.Plural(msgImportFormCaptchaSome, n, sep)
	}
	return l.Plural(msgImportFormCaptcha, n, sep)
}

type importOptionsData struct {
	Steps    []ui.Step
	Run      *importjob.Run
	Types    []optionRow
	Drafts   bool
	Menus    bool
	Media    bool
	Edited   bool
	Restore  bool
	Existing bool
	// SEO is the live-read switch; SEOPlugin the detected plugin's name;
	// SEOFileError the refusal of an uploaded settings file.
	SEO          bool
	SEOPlugin    string
	SEOFileError string
	// SEOText is the pasted settings text (sent back after a refusal) and
	// SEOTextError its refusal; SEOWhere says where the detected plugin keeps
	// its export, and SEOExports and RedirectExports list every plugin's.
	SEOText         string
	SEOTextError    string
	SEOWhere        string
	SEOExports      []exportWhere
	RedirectExports []exportWhere
	// FormSources are the form plugins found; FormEntries the switch for
	// copying past entries.
	FormSources []formSourceView
	FormEntries bool
	// FormFileError the refusal of an uploaded form export.
	FormFileError string
	// Probe is the old-site link check switch; RedirectsFileError the refusal
	// of an uploaded redirects file.
	Probe              bool
	RedirectsFileError string
	// KeptSEO and KeptRedirects are files the last try accepted while it
	// refused another one, offered again so the owner need not pick them a
	// second time. FormsDropped: form exports of that try were accepted but
	// are not kept.
	KeptSEO       *keptFileView
	KeptRedirects *keptFileView
	FormsDropped  bool
	// ProbeHost is the scheme://host the old-site check asks; "" = the check is
	// off because the scan found no usable site address.
	ProbeHost string
	Patterns  []ui.RadioCardItem
	Pattern   string // the WordPress structure as a URL pattern ("" when none)
	Error     string
	Action    string
	Back      string
}

// probeHost is the host the redirect probe will ask for a scanned site URL,
// by the same validation the probe uses; "" when it would skip the check.
func probeHost(siteURL string) string {
	u, err := url.Parse(siteURL)
	if err != nil || safefetch.CheckScheme(u) != nil {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// optionFiles is what the options form shows of its file fields after a try:
// the refusals and the files kept from it.
type optionFiles struct {
	SEOErr, FormErr, RedirErr string
	SEO, Redirects            *keptFileView
	FormsDropped              bool
}

// exportWhere says where in WordPress a plugin keeps an export file.
type exportWhere struct{ Plugin, Where string }

// seoExports are the settings exports the options page explains, keyed by the
// scan's plugin key. The menu paths are those of Rank Math 1.0.285, Yoast SEO
// 29.1, All in One SEO 5.0.6.2, SEOPress 10.5.1 and The SEO Framework 5.2.3.
var seoExports = []struct{ key, plugin, where string }{
	{"rankmath", "Rank Math", msgImportSEOExportRankMath},
	{"yoast", "Yoast SEO", msgImportSEOExportYoast},
	{"aioseo", "All in One SEO", msgImportSEOExportAIOSEO},
	{"seopress", "SEOPress", msgImportSEOExportSEOPress},
	{"tsf", "The SEO Framework", msgImportSEOExportTSF},
}

var redirectExports = []struct{ plugin, where string }{
	{"Redirection", msgImportRedirectExportRedirection},
	{"Rank Math", msgImportRedirectExportRankMath},
	{"Yoast SEO Premium", msgImportRedirectExportYoast},
}

func (a *Admin) renderImportOptions(w http.ResponseWriter, r *http.Request, status int, run *importjob.Run, o importjob.Options, errMsg string, files optionFiles) {
	l := a.requestLocalizer(r)
	rep := run.Report
	if rep == nil {
		a.errorBackT(w, r, http.StatusConflict, msgImportScanFirst, msgImportScanFirstBody, a.runURL(run.ID), msgImportBackImport)
		return
	}
	existing := rep.SiteMode == wpimport.ModeExisting
	d := importOptionsData{Steps: importStepList(l, 2), Run: run, Drafts: o.Drafts, Menus: o.Menus, Media: o.Media, Edited: o.KeepEdited, Restore: o.RestoreDeleted, SEO: !o.NoSEOLive, SEOPlugin: seoName(rep.SEOPlugin), SEOFileError: files.SEOErr, FormFileError: files.FormErr, Probe: !o.NoProbeRedirects && probeHost(rep.Site.URL) != "", RedirectsFileError: files.RedirErr, ProbeHost: probeHost(rep.Site.URL),
		KeptSEO: files.SEO, KeptRedirects: files.Redirects, FormsDropped: files.FormsDropped,
		FormSources: formSourceViews(l, rep.FormSources), FormEntries: o.FormEntries,
		Existing: existing, Pattern: rep.PermalinkPattern, Error: errMsg, Action: a.runURL(run.ID) + "/start", Back: a.runURL(run.ID)}
	sep := i18n.A("sep", ">")
	for _, e := range seoExports {
		where := l.T(e.where, sep)
		d.SEOExports = append(d.SEOExports, exportWhere{e.plugin, where})
		if e.key == rep.SEOPlugin {
			d.SEOWhere = where
		}
	}
	for _, e := range redirectExports {
		d.RedirectExports = append(d.RedirectExports, exportWhere{e.plugin, l.T(e.where, sep)})
	}
	// A refused paste is sent back so the owner can correct it; its error
	// shows on the text box, not on the file field.
	if r.Method == http.MethodPost {
		if d.SEOText = r.PostFormValue("seo_text"); d.SEOText != "" && files.SEOErr != "" {
			d.SEOFileError, d.SEOTextError = "", files.SEOErr
		}
	}
	want := map[string]bool{}
	for _, t := range o.Types {
		want[t] = true
	}
	all := o.Types == nil
	// A plugin's own content type starts unchecked.
	off := func(slug string) bool { return wpimport.DefaultOffType(slug) || slices.Contains(rep.OffTypes, slug) }
	add := func(slug, label string, n int) {
		if n == 0 {
			return
		}
		d.Types = append(d.Types, optionRow{ID: "type-" + slug, Name: "types", Label: label, Value: slug, Checked: (all && !off(slug)) || want[slug]})
	}
	add("post", l.Plural(msgImportOptTypePosts, rep.Posts), rep.Posts)
	add("page", l.Plural(msgImportOptTypePages, rep.Pages), rep.Pages)
	var custom []string
	for t := range rep.CustomTypes {
		custom = append(custom, t)
	}
	sort.Strings(custom)
	for _, t := range custom {
		add(t, l.Plural(msgImportOptTypeCustom, rep.CustomTypes[t], i18n.A("type", t)), rep.CustomTypes[t])
	}
	forms := 0
	for _, fs := range rep.FormSources {
		forms += fs.Count
	}
	label := l.T(msgImportOptForms)
	if forms > 0 {
		label = l.Plural(msgImportOptFormsCount, forms)
	}
	d.Types = append(d.Types, optionRow{ID: "opt-forms-on", Name: "forms", Label: label, Value: "1", Checked: !o.NoForms})
	keep := o.KeepPatterns || existing
	same := l.T(msgImportURLsSame)
	if rep.PermalinkPattern == "" {
		// Post ids, categories and authors cannot be part of a pattern, but the
		// pages and the page that lists the posts still keep their addresses.
		same = l.T(msgImportURLsSamePlain)
	}
	d.Patterns = []ui.RadioCardItem{
		{Value: "wordpress", Title: l.T(msgImportURLsWordPress), Description: same, Checked: !keep},
		{Value: "keep", Title: l.T(msgImportURLsKeep), Description: l.T(msgImportURLsKeepDesc), Checked: keep},
	}
	v := a.NewView(w, r, l.T(msgImportOptionsTitle))
	v.Data = d
	v.Width = "narrow"
	a.Render(w, r, status, "import/options", v)
}

func (a *Admin) handleImportOptions(w http.ResponseWriter, r *http.Request) {
	_, run, ok := a.loadRun(w, r)
	if !ok {
		return
	}
	if run.Status != importjob.StatusScanned {
		http.Redirect(w, r, a.runURL(run.ID), http.StatusSeeOther)
		return
	}
	a.renderImportOptions(w, r, http.StatusOK, run, run.Options, "", optionFiles{})
}

func (a *Admin) handleImportStart(w http.ResponseWriter, r *http.Request) {
	svc, run, ok := a.loadRun(w, r)
	if !ok {
		return
	}
	l := a.requestLocalizer(r)
	if run.Report == nil {
		http.Redirect(w, r, a.runURL(run.ID), http.StatusSeeOther)
		return
	}
	if err := parseImportUpload(w, r); err != nil {
		a.renderImportOptions(w, r, http.StatusUnprocessableEntity, run, run.Options, uploadErrorMessage(l, err), optionFiles{})
		return
	}
	valid := map[string]bool{"post": run.Report.Posts > 0, "page": run.Report.Pages > 0}
	for t, n := range run.Report.CustomTypes {
		valid[t] = n > 0
	}
	types := []string{}
	for _, t := range r.PostForm["types"] {
		if valid[t] {
			types = append(types, t)
		}
	}
	existing := run.Report.SiteMode == wpimport.ModeExisting
	o := importjob.Options{
		Types: types, Drafts: r.PostFormValue("drafts") != "", Menus: r.PostFormValue("menus") != "", Media: r.PostFormValue("media") != "",
		KeepPatterns: r.PostFormValue("patterns") == "keep" || existing, KeepEdited: r.PostFormValue("keep_edited") != "", RestoreDeleted: r.PostFormValue("restore_deleted") != "", NoSEOLive: r.PostFormValue("seo_live") == "",
		NoProbeRedirects: r.PostFormValue("probe_redirects") == "",
		NoForms:          r.PostFormValue("forms") == "", FormEntries: r.PostFormValue("form_entries") == "1",
	}
	// Every file is read before anything is refused, so one refusal names
	// every problem and the files that were fine are offered again.
	files := a.readImportFiles(r, run.ID)
	if len(types) == 0 {
		a.renderImportOptions(w, r, http.StatusUnprocessableEntity, run, o, l.T(msgImportPickContent), a.keepImportFiles(r, run.ID, files))
		return
	}
	if files.refused() {
		a.renderImportOptions(w, r, http.StatusUnprocessableEntity, run, o, l.T(msgImportFileRefused), a.keepImportFiles(r, run.ID, files))
		return
	}
	o.FormFiles = len(files.forms)
	err := svc.Start(r.Context(), run.ID, importActor(r), r.Host, o, files.seo, files.rules, files.forms)
	if a.importActionFailed(w, r, run.ID, err) {
		return
	}
	http.Redirect(w, r, a.runURL(run.ID), http.StatusSeeOther)
}

// importFiles are the file fields of one options form post.
type importFiles struct {
	seo                       *wpimport.SEOFile
	rules                     *wpimport.RedirectsFile
	forms                     []importjob.FormUpload
	seoName, rulesName        string
	seoErr, redirErr, formErr string
}

func (f importFiles) refused() bool { return f.seoErr != "" || f.redirErr != "" || f.formErr != "" }

// importUserKey is the signed-in user a kept file belongs to.
func importUserKey(r *http.Request) string {
	if u := userFrom(r.Context()); u != nil {
		return u.ID
	}
	return ""
}

// readImportFiles reads the settings, redirects and form files of the options
// form. A settings or redirects file the last try kept (its switch is sent
// with a token) stands in for one not picked again; a new file wins.
func (a *Admin) readImportFiles(r *http.Request, run uuid.UUID) importFiles {
	var f importFiles
	l := a.requestLocalizer(r)
	user := importUserKey(r)
	f.seo, f.seoErr = readSEOFile(l, r)
	f.seoName = uploadName(r, "seo_file")
	if f.seo != nil && f.seoName == "" {
		f.seoName = l.T(msgImportPastedSettings) // read from the seo_text box
	}
	if f.seo == nil && f.seoErr == "" {
		if k, ok := a.importKept.get(r.PostFormValue("seo_file_kept"), run, user); ok && k.seo != nil {
			f.seo, f.seoName = k.seo, k.name
		}
	}
	f.rules, f.redirErr = readRedirectsFile(l, r)
	f.rulesName = uploadName(r, "redirects_file")
	if f.rules == nil && f.redirErr == "" {
		if k, ok := a.importKept.get(r.PostFormValue("redirects_file_kept"), run, user); ok && k.rule != nil {
			f.rules, f.rulesName = k.rule, k.name
		}
	}
	f.forms, f.formErr = readFormFiles(l, r)
	return f
}

// keepImportFiles holds on to the settings and redirects files a refused try
// accepted and says what the form shows of them. Form exports are not kept:
// they can be several MiB, so the form asks for them again.
func (a *Admin) keepImportFiles(r *http.Request, run uuid.UUID, f importFiles) optionFiles {
	l := a.requestLocalizer(r)
	out := optionFiles{SEOErr: f.seoErr, RedirErr: f.redirErr, FormErr: f.formErr, FormsDropped: len(f.forms) > 0}
	user := importUserKey(r)
	if f.seo != nil {
		name := keptFileName(l, f.seoName)
		if tok := a.importKept.put(keptFile{run: run, user: user, name: name, seo: f.seo}); tok != "" {
			out.SEO = &keptFileView{Token: tok, Label: l.T(msgImportKeepFile, i18n.A("name", name))}
		}
	}
	if f.rules != nil {
		name := keptFileName(l, f.rulesName)
		if tok := a.importKept.put(keptFile{run: run, user: user, name: name, rule: f.rules}); tok != "" {
			out.Redirects = &keptFileView{Token: tok, Label: l.T(msgImportKeepFile, i18n.A("name", name))}
		}
	}
	return out
}

// uploadName is the name of the file sent in field, "" when none was.
func uploadName(r *http.Request, field string) string {
	if r.MultipartForm == nil {
		return ""
	}
	for _, h := range r.MultipartForm.File[field] {
		if h.Filename != "" {
			return h.Filename
		}
	}
	return ""
}

// readSEOFile parses the optional settings file of the options form, or the
// settings text pasted in its place (Yoast shows its export as text). The
// bytes are dropped here: only the parsed values go on, in memory.
func readSEOFile(l i18n.Localizer, r *http.Request) (*wpimport.SEOFile, string) {
	text := r.PostFormValue("seo_text")
	f, hdr, err := r.FormFile("seo_file")
	if err != nil {
		if strings.TrimSpace(text) == "" {
			return nil, ""
		}
		if len(text) > wpimport.MaxSEOFileBytes {
			return nil, l.T(msgImportSEOFileRefused)
		}
		seo, err := wpimport.ParseSEOFile(strings.NewReader(text))
		if err != nil {
			return nil, l.T(msgImportSEOFileRefused)
		}
		return seo, ""
	}
	if strings.TrimSpace(text) != "" {
		f.Close()
		return nil, l.T(msgImportSEOFileAndText)
	}
	defer f.Close()
	if hdr.Size > wpimport.MaxSEOFileBytes {
		return nil, l.T(msgImportSEOFileRefused)
	}
	seo, err := wpimport.ParseSEOFile(f)
	if err != nil {
		return nil, l.T(msgImportSEOFileRefused)
	}
	return seo, ""
}

// readRedirectsFile parses the optional redirects file of the options form,
// in memory only, like readSEOFile.
func readRedirectsFile(l i18n.Localizer, r *http.Request) (*wpimport.RedirectsFile, string) {
	f, hdr, err := r.FormFile("redirects_file")
	if err != nil {
		return nil, ""
	}
	defer f.Close()
	if hdr.Size > wpimport.MaxRedirectsFileBytes {
		return nil, l.T(msgImportRedirectsFileRefused)
	}
	rules, err := wpimport.ParseRedirectsFile(f)
	if err != nil {
		return nil, l.T(msgImportRedirectsFileRefused)
	}
	return rules, ""
}

// readFormFiles validates the optional form exports of the options form: the
// extension, the size and a full parse. The refusal is a fixed sentence: the
// file's content and name are never echoed. The bytes go on to the spool only.
func readFormFiles(l i18n.Localizer, r *http.Request) ([]importjob.FormUpload, string) {
	mb := i18n.A("mb", strconv.Itoa(wpimport.MaxFormFileBytes>>20))
	refused := l.T(msgImportFormFileRefused, mb, i18n.A("max", strconv.Itoa(wpimport.MaxFormFiles)))
	tooBig := l.T(msgImportFormFileTooBig, mb)
	if r.MultipartForm == nil {
		return nil, ""
	}
	var hdrs []*multipart.FileHeader
	for _, h := range r.MultipartForm.File["form_files"] {
		if h.Filename != "" {
			hdrs = append(hdrs, h)
		}
	}
	if len(hdrs) > wpimport.MaxFormFiles {
		return nil, refused
	}
	var out []importjob.FormUpload
	for _, h := range hdrs {
		ext := strings.ToLower(path.Ext(h.Filename))
		if ext != ".json" && ext != ".nff" {
			return nil, refused
		}
		if h.Size > wpimport.MaxFormFileBytes {
			return nil, tooBig
		}
		f, err := h.Open()
		if err != nil {
			return nil, refused
		}
		b, err := io.ReadAll(io.LimitReader(f, wpimport.MaxFormFileBytes+1))
		_ = f.Close()
		if err != nil {
			return nil, refused
		}
		if len(b) > wpimport.MaxFormFileBytes {
			return nil, tooBig
		}
		if _, err := wpimport.ParseFormExport(bytes.NewReader(b)); err != nil {
			return nil, refused
		}
		out = append(out, importjob.FormUpload{Ext: ext, Data: b})
	}
	return out, ""
}

// importActionFailed answers a Start, Resume or Cancel error; it reports
// whether it did.
func (a *Admin) importActionFailed(w http.ResponseWriter, r *http.Request, id uuid.UUID, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, importjob.ErrBusy), errors.Is(err, importjob.ErrState):
		// Someone (or another tab) already moved it on: show where it is.
		a.SetFlash(w, r, "info", a.T(r, msgImportActionMovedOn))
		http.Redirect(w, r, a.runURL(id), http.StatusSeeOther)
	case errors.Is(err, importjob.ErrImportRunning):
		a.SetFlash(w, r, "error", a.T(r, msgImportActionOtherRunning))
		http.Redirect(w, r, a.runURL(id), http.StatusSeeOther)
	case errors.Is(err, importjob.ErrNotFound):
		a.errorBackT(w, r, http.StatusNotFound, msgImportRunNotFound, msgImportRunNotFoundBody, a.adminPath+importBase, msgImportBackImport)
	default:
		var verr *importjob.ValidationError
		if errors.As(err, &verr) {
			a.SetFlash(w, r, "error", verr.Message)
			http.Redirect(w, r, a.runURL(id), http.StatusSeeOther)
			return true
		}
		a.logger().Error("import: action failed", "run", id, "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgImportActionFailed)
	}
	return true
}

func (a *Admin) handleImportResume(w http.ResponseWriter, r *http.Request) {
	svc, run, ok := a.loadRun(w, r)
	if !ok {
		return
	}
	if err := parseImportUpload(w, r); err != nil {
		a.SetFlash(w, r, "error", uploadErrorMessage(a.requestLocalizer(r), err))
		http.Redirect(w, r, a.runURL(run.ID), http.StatusSeeOther)
		return
	}
	if r.PostFormValue("action") == "retry-media" {
		n, err := svc.RetryMedia(r.Context(), run.ID, importActor(r))
		if a.importActionFailed(w, r, run.ID, err) {
			return
		}
		a.SetFlash(w, r, "info", a.requestLocalizer(r).Plural(msgImportRetryStarted, n))
		http.Redirect(w, r, a.runURL(run.ID), http.StatusSeeOther)
		return
	}
	var cred *importjob.Source
	if pw := r.PostFormValue("password"); pw != "" {
		cred = &importjob.Source{Password: pw}
	}
	if f, hdr, err := r.FormFile("wxr"); err == nil {
		defer f.Close()
		if cred == nil {
			cred = &importjob.Source{}
		}
		cred.WXR, cred.WXRName = f, hdr.Filename
	}
	err := svc.Resume(r.Context(), run.ID, importActor(r), r.Host, cred)
	if a.importActionFailed(w, r, run.ID, err) {
		return
	}
	http.Redirect(w, r, a.runURL(run.ID), http.StatusSeeOther)
}

// handleImportCancelForm asks before stopping: the Stop button is a link here.
func (a *Admin) handleImportCancelForm(w http.ResponseWriter, r *http.Request) {
	_, run, ok := a.loadRun(w, r)
	if !ok {
		return
	}
	id := run.ID
	if run.Status != importjob.StatusRunning && run.Status != importjob.StatusScanning {
		http.Redirect(w, r, a.runURL(id), http.StatusSeeOther)
		return
	}
	l := a.requestLocalizer(r)
	c := confirmData{Title: l.T(msgImportCancelTitle), Message: l.T(msgImportCancelBody),
		Post: a.runURL(id) + "/cancel", Label: l.T(msgImportStopImport), Back: a.runURL(id), Danger: true}
	if run.Phase == importjob.PhaseRetryMedia {
		c.Title, c.Message, c.Label = l.T(msgImportCancelRetryTitle), l.T(msgImportCancelRetryBody), l.T(msgImportStopRetrying)
	}
	a.renderConfirm(w, r, c)
}

func (a *Admin) handleImportCancel(w http.ResponseWriter, r *http.Request) {
	// loadRun: only a WordPress run is stopped from the WordPress route.
	svc, run, ok := a.loadRun(w, r)
	if !ok {
		return
	}
	id := run.ID
	if a.importActionFailed(w, r, id, svc.Cancel(r.Context(), id, importActor(r))) {
		return
	}
	if run.Phase == importjob.PhaseRetryMedia {
		a.SetFlash(w, r, "info", a.T(r, msgImportCancelRetryStopping))
	} else {
		a.SetFlash(w, r, "info", a.T(r, msgImportCancelStopping))
	}
	http.Redirect(w, r, a.runURL(id), http.StatusSeeOther)
}

// ---- step 5: report ----

// editGroup is one list of the report's Edits made here card, with its lead-in.
type editGroup struct {
	Note  string
	Items []string
}

type issueRow struct{ Kind, Item, Message string }

// leftRow is a wp-content address left in an imported item: the item's title
// and edit link, or only the stored line for runs from before titles were kept.
type leftRow struct{ Title, Edit, URL string }

type linkRow struct {
	Path, Note string
	Link       string // a path on this site, "" when it is not safe to link
}

type importReportData struct {
	Steps     []ui.Step
	Run       *importjob.Run
	Res       *wpimport.Result
	Badge     ui.Badge
	Failed    bool // stopped before the end
	Resumable bool
	Title     string
	Summary   []countRow
	Stats     []ui.Stat
	AuditBar  ui.CategoryBar
	Errors    []issueRow
	MoreErrs  int
	Warnings  []string
	Conflicts []linkRow
	Edits     []editGroup // the overwritten edits, the kept ones, then the kept deletions
	// Kept are the site settings changed here that a re-sync left alone.
	Kept []wpimport.KeptSetting
	Left []leftRow
	// Gone are items of an earlier import that WordPress no longer has.
	Gone      []string
	Redirects []linkRow
	// RuleRedirects counts the redirect rules the run added; they are listed
	// in their own section, not under Redirects.
	RuleRedirects int
	// PlainPermalinks is true when the old site used ?p=12 addresses, which no
	// redirect rule can match: the site forwards them by WordPress id.
	PlainPermalinks bool
	Audit           *wpimport.AuditResult
	AuditBad        []linkRow
	MoreAudit       int
	// AuditHidden are old author pages kept 404 until the person is public.
	AuditHidden []linkRow
	Low         []lowRow
	MoreLow     int
	SiteMode    string
	// ModeLine says how the run found the site: empty, with content, or
	// holding what earlier imports brought in (a re-sync).
	ModeLine  string
	SEO       *seoReportView
	Analytics *analyticsReportView
	Comments  *commentsReportView
	// AuditLeftOut are old addresses of form plugin records the import
	// leaves out on purpose.
	AuditLeftOut []linkRow
	// Extra are the custom field and form cards.
	Extra []extraSectionView
	// Design is the card of the old site's look; LookURL opens the Pick your look step
	// and is set only for a finished run that found a design.
	Design  *extraSectionView
	LookURL string
	// Undo is the Undo card; its zero value hides the card.
	Undo      importUndoCard
	ResyncURL string
	ResumeTo  string
	CSRFHint  bool
	// RetryMedia is how many failed media files the Retry button fetches again
	// (a completed run only); MediaLine is the one-line media summary above them.
	RetryMedia int
	MediaLine  string
	NoAnswer   string // the incomplete callout's first sentences, up to "Then press"
}

// seoReportView is the "SEO settings" card: Applied on a new site, Would on
// a site with content, never both.
type seoReportView struct {
	Existing  bool
	Applied   []wpimport.SEORow
	Would     []wpimport.SEORow
	NotMapped []string
	URL       string
}

// analyticsRow is one tracking tag the old site loaded.
type analyticsRow struct{ Label, ID string }

// analyticsReportView is the "Analytics on the old site" card: the tags found,
// or Unchecked when the old site's pages were not read.
type analyticsReportView struct {
	Rows      []analyticsRow
	Unchecked bool
	URL       string
}

// commentsRow is a countRow with an optional muted note after the value.
type commentsRow struct {
	Label string
	Value int
	Note  string
}

// commentsReportView is the "Comments" card: only set when the run has comment results.
type commentsReportView struct {
	Rows      []commentsRow
	Pings     []string
	MorePings int
	Off       bool // comments are still off: say how to turn them on
}

func newCommentsReportView(l i18n.Localizer, c *wpimport.CommentsResult) *commentsReportView {
	v := &commentsReportView{Off: !c.Enabled, Rows: []commentsRow{
		{l.T(msgImportCommentsImported), c.Imported, ""}, {l.T(msgImportCommentsApproved), c.Approved, ""}, {l.T(msgImportCommentsPending), c.Pending, ""},
		{l.T(msgImportCommentsSpam), c.Spam, ""}, {l.T(msgImportCommentsTrash), c.Trash, ""},
		{l.T(msgImportCommentsCommenters), c.CommentersCreated, l.T(msgImportCommentsCommentersNote)}, {l.T(msgImportCommentsPings), c.PingsTotal, ""},
		{l.T(msgImportCommentsNoEmail), c.SkippedNoEmail, ""}, {l.T(msgImportCommentsNoPost), c.SkippedNoPost, ""},
		{l.T(msgImportCommentsBody), c.SkippedBody, ""}, {l.T(msgImportCommentsReparented), c.Reparented, ""},
		{l.T(msgImportCommentsURLs), c.URLsDropped, l.T(msgImportCommentsURLsNote)}}}
	for i, p := range c.Pings {
		if i >= listCap {
			break
		}
		v.Pings = append(v.Pings, p)
	}
	if c.PingsTotal > len(v.Pings) {
		v.MorePings = c.PingsTotal - len(v.Pings)
	}
	return v
}

// extraLineView is one line of an ACF or forms card. Kind is the badge kind;
// Prefix is the visually hidden "Status:" before the badge, with its trailing space.
type extraLineView struct{ Badge, Kind, Label, Detail, Edit, Prefix string }

// extraSectionView is one card of the custom fields and forms report: lines
// with a status badge, then notes without one.
type extraSectionView struct {
	Title, Summary string
	Headline       string // the one-line outcome of the run, on the first card without a table
	Lines          []extraLineView
	Table          *wpimport.ReportTable
	Notes          []string
}

// newExtraSections turns the report sections of a result into card views.
func (a *Admin) newExtraSections(l i18n.Localizer, secs []wpimport.ReportSection) []extraSectionView {
	var out []extraSectionView
	prefix := l.T(msgImportStatusPrefix) + " "
	for _, s := range secs {
		v := extraSectionView{Title: s.Title, Summary: s.Summary, Table: s.Table}
		for _, ln := range s.Lines {
			line := extraLineView{Label: ln.Label, Detail: ln.Detail, Prefix: prefix}
			if id, err := uuid.Parse(ln.EntityID); err == nil {
				line.Edit = a.adminPath + "/entities/" + id.String() + "/edit"
			}
			switch ln.Status {
			case wpimport.LineMapped:
				line.Badge, line.Kind = l.T(msgImportLineMapped), "success"
			case wpimport.LineImported:
				line.Badge, line.Kind = l.T(msgImportLineImported), "success"
			case wpimport.LinePartly:
				line.Badge, line.Kind = l.T(msgImportLinePartly), "warning"
			case wpimport.LineReplaced:
				line.Badge, line.Kind = l.T(msgImportLineReplaced), "success"
			case wpimport.LineSkipped:
				line.Badge, line.Kind = l.T(msgImportLineSkipped), "neutral"
			case wpimport.LineDraft:
				line.Badge, line.Kind = l.T(msgImportLineDraft), "warning"
			default:
				note := ln.Detail
				if ln.Label != "" {
					note = ln.Label + " · " + ln.Detail
				}
				v.Notes = append(v.Notes, note)
				continue
			}
			v.Lines = append(v.Lines, line)
		}
		out = append(out, v)
	}
	return out
}

type lowRow struct {
	Title, Reason, Edit string
}

// sitePath returns p when it is a path on this site that is safe to link to.
func sitePath(p string) string {
	if strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "//") && !strings.ContainsAny(p, "\\\r\n") {
		return p
	}
	return ""
}

func (a *Admin) renderImportReport(w http.ResponseWriter, r *http.Request, run *importjob.Run) {
	l := a.requestLocalizer(r)
	d := importReportData{Steps: importStepList(l, 4), Run: run, Res: run.Result, Badge: importRunBadge(l, run),
		ResyncURL: a.adminPath + importBase + "?from=" + run.ID.String(), ResumeTo: a.runURL(run.ID) + "/resume"}
	d.Failed = run.Status != importjob.StatusCompleted
	d.Resumable = d.Failed
	d.Title = l.T(msgImportReportTitle)
	if run.Status != importjob.StatusRunning && run.Status != importjob.StatusScanning {
		d.Undo = a.undoCard(l, run)
	}
	if res := run.Result; res != nil {
		d.SiteMode = string(res.SiteMode)
		switch {
		case res.SiteMode == wpimport.ModeExisting:
			d.ModeLine = l.T(msgImportModeLineExisting)
		case res.Report != nil && res.Report.ImportedItems > 0 && res.RunNumber != 1:
			// A resumed first import (run 1) finds its own items: not a re-sync.
			d.ModeLine = l.T(msgImportModeLineResync)
		case res.SiteMode != "":
			d.ModeLine = l.T(msgImportModeLineEmpty)
		}
		// Redirects counts every redirect the run added: its own for moved
		// addresses, and the rules from a file, the old site or the link check.
		if rr := res.RedirectRules; rr != nil {
			d.RuleRedirects = rr.Added
		}
		d.PlainPermalinks = res.Report != nil && res.Report.PlainPermalinks
		redirects := res.Redirects + d.RuleRedirects
		d.Summary = []countRow{{l.T(msgImportSumCreated), res.Created}, {l.T(msgImportSumUpdated), res.Updated}, {l.T(msgImportSumFailed), res.Failed},
			{l.T(msgImportSumTerms), res.Terms}, {l.T(msgImportSumAuthors), res.Authors}, {l.T(msgImportSumMediaImported), res.MediaImported}, {l.T(msgImportSumMediaReused), res.MediaReused},
			{l.T(msgImportSumMediaFailed), res.MediaFailed}, {l.T(msgImportSumMenus), res.Menus}, {l.T(msgImportResultRedirects), redirects}, {l.T(msgImportSumLinks), res.LinksRewritten}}
		d.Stats = []ui.Stat{{Label: l.T(msgImportResultCreated), Value: fmtNum(int64(res.Created))}, {Label: l.T(msgImportResultUpdated), Value: fmtNum(int64(res.Updated))},
			{Label: l.T(msgImportResultFailed), Value: fmtNum(int64(res.Failed))}, {Label: l.T(msgImportResultRedirects), Value: fmtNum(int64(redirects))}}
		if run.Status == importjob.StatusCompleted {
			if n := len(wpimport.FailedMedia(res)); n > 0 {
				d.RetryMedia = n
				d.MediaLine = l.T(msgImportMediaLine, i18n.A("imported", strconv.Itoa(res.MediaImported+res.MediaReused)), i18n.A("failed", strconv.Itoa(n)))
			}
			if n := res.Unreachable(); n > 0 {
				d.NoAnswer = l.Plural(msgImportNoAnswer, n, i18n.A("n", fmtNum(int64(n))))
			}
		}
		if res.MediaRetried > 0 {
			d.Summary = append(d.Summary, countRow{l.T(msgImportSumMediaRetried), res.MediaRetried})
		}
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
		d.Warnings = res.Warnings
		for _, c := range res.URLConflicts {
			d.Conflicts = append(d.Conflicts, linkRow{Path: c.URL, Link: sitePath(c.URL), Note: c.Reason})
		}
		// One run can do both: with Keep my edits off, a page changed in the builder is still kept.
		if len(res.OverwrittenEdits) > 0 {
			d.Edits = append(d.Edits, editGroup{Note: l.T(msgImportEditsOverwritten), Items: res.OverwrittenEdits})
		}
		if len(res.KeptEdits) > 0 {
			d.Edits = append(d.Edits, editGroup{Note: l.T(msgImportEditsKept), Items: res.KeptEdits})
		}
		d.Kept = res.KeptSettings
		if len(res.KeptDeleted) > 0 {
			d.Edits = append(d.Edits, editGroup{Note: l.T(msgImportEditsDeleted, i18n.A("option", l.T(msgImportRestoreDeleted))), Items: res.KeptDeleted})
		}
		if res.WPContentLeftIn != nil {
			for _, left := range res.WPContentLeftIn {
				d.Left = append(d.Left, leftRow{Title: firstOf(left.Title, l.T(msgImportUntitled)), Edit: a.adminPath + "/entities/" + left.EntityID.String() + "/edit", URL: left.URL})
			}
		} else {
			for _, left := range res.WPContentLeft {
				d.Left = append(d.Left, leftRow{URL: left})
			}
		}
		d.Gone = res.GoneAtSource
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
			if n := len(au.LeftOut); n > 0 {
				d.AuditBar.Segments = append(d.AuditBar.Segments, ui.CategorySegment{Label: l.T(msgImportAuditLeftOut), Value: fmtNum(int64(n)), Kind: "neutral", N: float64(n)})
			}
			for _, f := range au.LeftOut {
				d.AuditLeftOut = append(d.AuditLeftOut, linkRow{Path: f.URL, Note: f.Reason})
			}
		}
		if sr := res.SEO; sr != nil {
			d.SEO = &seoReportView{Existing: res.SiteMode == wpimport.ModeExisting, Applied: sr.Applied, Would: sr.Would, NotMapped: sr.NotMapped, URL: a.adminPath + seoTitlesPath}
		}
		if an := res.Analytics; an != nil {
			v := &analyticsReportView{Unchecked: an.Unchecked, URL: a.adminPath + trackingPath}
			for _, t := range an.Tags {
				v.Rows = append(v.Rows, analyticsRow{Label: wpimport.AnalyticsLabel(t.Kind), ID: t.ID})
			}
			d.Analytics = v
		}
		if res.Comments != nil {
			d.Comments = newCommentsReportView(l, res.Comments)
		}
		if secs := wpimport.ReportSections(res); secs != nil {
			d.Extra = a.newExtraSections(l, secs)
			// A card with a table opens with its own summary, so the run headline goes on the first card
			// without one, or after the summary of the first card when every card has a table.
			at := 0
			for i := range d.Extra {
				if d.Extra[i].Table == nil {
					at = i
					break
				}
			}
			d.Extra[at].Headline = wpimport.Headline(res)
		}
		if sec := wpimport.DesignSection(res); sec != nil {
			d.Design = &a.newExtraSections(l, []wpimport.ReportSection{*sec})[0]
			if run.Status == importjob.StatusCompleted {
				d.LookURL = a.runURL(run.ID) + "/look"
			}
		}
		for _, rd := range run.Redirects {
			d.Redirects = append(d.Redirects, linkRow{Path: rd.From, Link: sitePath(rd.From), Note: l.T(msgImportRedirectNote, i18n.A("code", strconv.Itoa(rd.Code)), i18n.A("to", rd.To))})
		}
		if rep := run.Report; rep != nil {
			for i, n := range rep.LowFidelity {
				if i >= listCap {
					d.MoreLow = len(rep.LowFidelity) - listCap
					break
				}
				row := lowRow{Title: n.Title, Reason: n.Reason}
				if id, ok := run.EntityIDs[n.ID]; ok {
					row.Edit = a.adminPath + "/entities/" + id.String() + "/edit"
				}
				d.Low = append(d.Low, row)
			}
		}
	}
	v := a.NewView(w, r, d.Title)
	v.Data = d
	v.Width = "narrow"
	a.Render(w, r, http.StatusOK, "import/report", v)
}
