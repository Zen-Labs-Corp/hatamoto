package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/safefetch"
	"hatamoto.dev/core/internal/wpimport"
)

const importWordPressUsage = `usage: hatamoto import wordpress (--url URL [--user U --app-password P] | --wxr FILE) [--scan-only] [--resume RUN]
                                [--audit-url URL] [--allow-private-hosts] [--no-permalinks] [--keep-edited] [--restore-deleted] [--no-seo-live] [--seo-file FILE] [--redirects-file FILE] [--no-probe-redirects]
                                [--form-file FILE]... [--form-entries] [--no-forms] [--woo-pages] [--json]`

type wpFlags struct {
	url, user, pass, wxr, resume, auditURL  string
	scanOnly, allowPrivate, noPerma, asJSON bool
	keepEdited, restoreDeleted              bool
	noSEOLive, noProbe                      bool
	redirectsFile, seoFile                  string
	redirects                               *wpimport.RedirectsFile // parsed redirectsFile
	seo                                     *wpimport.SEOFile       // parsed seoFile
	formFiles                               []string                // WPForms, Ninja Forms or Gravity Forms exports
	formEntries, noForms, wooPages          bool
	mediaConc, maxItems                     int
}

func parseWPFlags(args []string) (*wpFlags, error) {
	var f wpFlags
	if _, err := flagSet("import wordpress", args, func(fs *flag.FlagSet) {
		fs.StringVar(&f.url, "url", "", "WordPress site URL (REST API source)")
		fs.StringVar(&f.user, "user", "", "WordPress user for the application password")
		fs.StringVar(&f.pass, "app-password", "", "application password (or set WP_APP_PASSWORD)")
		fs.StringVar(&f.wxr, "wxr", "", "WordPress export file (WXR source)")
		fs.BoolVar(&f.scanOnly, "scan-only", false, "print the scan report and import nothing")
		fs.StringVar(&f.resume, "resume", "", "continue an earlier run (id); finished work is not repeated")
		fs.StringVar(&f.auditURL, "audit-url", "", "check every old URL against this running Hatamoto site (301/200)")
		fs.BoolVar(&f.allowPrivate, "allow-private-hosts", false, "allow a source on a private or loopback address")
		fs.BoolVar(&f.noPerma, "no-permalinks", false, "keep the current URL patterns instead of the WordPress permalink structure")
		fs.BoolVar(&f.keepEdited, "keep-edited", false, "on a re-run, leave items alone that were edited in Hatamoto since the last import (default: overwrite and list them)")
		fs.BoolVar(&f.restoreDeleted, "restore-deleted", false, "on a re-run, create again the items and redirects you deleted in Hatamoto since the last import (default: leave them deleted and list them)")
		fs.BoolVar(&f.noSEOLive, "no-seo-live", false, "do not read the SEO settings (verification tags, social handle, robots.txt) from the live site")
		fs.StringVar(&f.seoFile, "seo-file", "", "SEO plugin settings export (Rank Math, All in One SEO, SEOPress or TSF .json, or Yoast export text, up to 1 MiB) whose settings are imported")
		fs.StringVar(&f.redirectsFile, "redirects-file", "", "Redirection, Rank Math or Yoast Premium export (.json or .csv, up to 1 MiB, first 5000 rules) whose redirects are imported; replaces the Redirection rules read over REST")
		fs.BoolVar(&f.noProbe, "no-probe-redirects", false, "do not check broken internal links on the old site for redirects")
		fs.Func("form-file", fmt.Sprintf("a WPForms, Ninja Forms or Gravity Forms export whose forms are imported (repeat for each file, up to %d of %d MiB)", wpimport.MaxFormFiles, wpimport.MaxFormFileBytes>>20), func(v string) error {
			f.formFiles = append(f.formFiles, v)
			return nil
		})
		fs.BoolVar(&f.formEntries, "form-entries", false, "also import past form entries where the plugin's forms allow it")
		fs.BoolVar(&f.noForms, "no-forms", false, "import no forms")
		fs.BoolVar(&f.wooPages, "woo-pages", false, "also import the WooCommerce cart, checkout and account pages (default: leave them out)")
		fs.BoolVar(&f.asJSON, "json", false, "print the final report as JSON on standard output; progress goes to standard error")
		fs.IntVar(&f.mediaConc, "media-concurrency", 4, "parallel media downloads")
		fs.IntVar(&f.maxItems, "max-items", 0, "refuse sources with more items than this (default 50000)")
	}); err != nil {
		return nil, err
	}
	if f.pass == "" {
		f.pass = os.Getenv("WP_APP_PASSWORD")
	}
	if (f.url == "") == (f.wxr == "") && f.resume == "" {
		return nil, errors.New(importWordPressUsage)
	}
	if f.url != "" && f.wxr != "" {
		return nil, errors.New("use --url or --wxr, not both")
	}
	if len(f.formFiles) > wpimport.MaxFormFiles {
		return nil, fmt.Errorf("--form-file: at most %d files", wpimport.MaxFormFiles)
	}
	if f.noForms && (len(f.formFiles) > 0 || f.formEntries) {
		return nil, errors.New("--no-forms cannot be combined with --form-file or --form-entries")
	}
	return &f, nil
}

// runImportWordPress is `hatamoto import wordpress`.
func runImportWordPress(ctx context.Context, db *database.DB, cfg *config.Config, args []string, logger *slog.Logger, out io.Writer) error {
	f, err := parseWPFlags(args)
	if err != nil {
		return err
	}
	// Read before any import work starts; a scan imports nothing, so it ignores the files.
	if f.redirectsFile != "" && !f.scanOnly {
		if f.redirects, err = readRedirectsFile(f.redirectsFile); err != nil {
			return err
		}
	}
	if f.seoFile != "" && !f.scanOnly {
		if f.seo, err = readSEOFile(f.seoFile); err != nil {
			return err
		}
	}
	if !f.scanOnly {
		for _, path := range f.formFiles {
			if err := checkFormFile(path); err != nil {
				return err
			}
		}
	}
	if err := migrateUpDirect(ctx, db, logger); err != nil {
		return err
	}
	mc, err := media.ConfigFromServer(cfg.Server, os.Getenv, logger)
	if err != nil {
		return err
	}
	// serve keeps a generated secret only in secrets.env, which the environment
	// does not carry. Read it, read-only, so the comments are not skipped.
	secret := cfg.Secret
	if secret == "" {
		if secret, err = storedSecret(secretsDirFromEnv()); err != nil {
			return fmt.Errorf("read the server secret: %w", err)
		}
	}
	deps := wpimport.NewDeps(db, wpimport.DepsConfig{MediaDir: mediaDirOr(cfg.Server.MediaUploadDir), MediaBaseURL: cfg.Server.MediaBaseURL, MediaMaxMB: cfg.Server.MediaMaxSizeMB, MediaMaxAVMB: cfg.Server.MediaMaxAVMB, Store: mc.Store, Secret: secret}, logger)
	defer deps.Close()
	return importWordPress(ctx, deps, f, out)
}

func importWordPress(ctx context.Context, deps *wpimport.Deps, f *wpFlags, out io.Writer) error {
	progress := progressOut(out, f.asJSON)
	say := func(phase, msg string) { fmt.Fprintf(progress, "[%s] %s\n", phase, msg) }
	// One import at a time, shared with the admin wizard's jobs.
	release, err := wpimport.AcquireImportLock(ctx, deps.DB.Direct())
	if err != nil {
		if errors.Is(err, wpimport.ErrImportRunning) {
			return fmt.Errorf("%w (the admin wizard or another `hatamoto import wordpress`): wait for it to finish", err)
		}
		return err
	}
	defer release()
	var resume uuid.UUID
	if f.resume != "" {
		id, err := uuid.Parse(f.resume)
		if err != nil {
			return fmt.Errorf("--resume: %q is not a run id", f.resume)
		}
		resume = id
		var raw []byte
		if err := deps.DB.Pool().QueryRow(ctx, `SELECT options FROM hatamoto_import_runs WHERE id = $1`, id).Scan(&raw); err != nil {
			return fmt.Errorf("--resume: run %s not found", id)
		}
		stored := readStoredImport(raw)
		if f.url == "" && f.wxr == "" {
			f.url = stored.URL
		}
		if f.user == "" {
			f.user = stored.User
		}
		if f.url == "" && f.wxr == "" {
			return errors.New("--resume: the run was a file import; pass --wxr again")
		}
	}

	var dump *wpimport.Dump
	var client *wpimport.Client
	switch {
	case f.url != "":
		src, err := wpimport.NewRESTSource(wpimport.RESTOptions{
			ClientOptions: wpimport.ClientOptions{URL: f.url, User: f.user, AppPassword: f.pass, AllowPrivate: f.allowPrivate},
			MaxItems:      f.maxItems, Progress: func(m string) { say("read", m) },
		})
		if err != nil {
			return err
		}
		if dump, err = src.Load(ctx); err != nil {
			return err
		}
		client = src.Client()
	default:
		file, err := os.Open(f.wxr)
		if err != nil {
			return err
		}
		defer file.Close()
		say("read", "parsing "+filepath.Base(f.wxr))
		if dump, err = wpimport.ParseWXR(file, wpimport.WXROptions{MaxItems: f.maxItems}); err != nil {
			return err
		}
	}
	st := wpimport.NewStore(deps.DB.Pool(), strings.TrimRight(dump.Site.URL, "/"))

	report := wpimport.Scan(dump, dump.Site.URL)
	state, err := wpimport.InspectSite(ctx, deps.DB.Pool(), wpimport.KeyPrefix(dump.Site.URL))
	if err != nil {
		return err
	}
	report.ApplySiteState(state)
	if f.scanOnly {
		run, err := st.StartRun(ctx, wpimport.RunScanned, storedOptions(f))
		if err != nil {
			return err
		}
		if err := st.FinishRun(ctx, run.ID, wpimport.RunScanned, report, nil); err != nil {
			return err
		}
		if f.asJSON {
			return printJSON(out, report)
		}
		fmt.Fprint(out, report.Summary())
		return nil
	}
	fmt.Fprint(progress, report.Summary())
	importSelection(f).Apply(dump)

	runner, err := wpimport.NewRunner(deps, st, dump, runnerOptions(f, client, say))
	if err != nil {
		return err
	}
	start := time.Now()
	res, err := runner.Run(ctx, resume)
	if res != nil {
		printImportResult(out, res, time.Since(start), f.asJSON)
	}
	if err != nil {
		if res == nil { // the run could not start: nothing to resume
			return fmt.Errorf("import failed to start: %w", err)
		}
		return fmt.Errorf("import failed (resume with --resume %s): %w", res.RunID, err)
	}
	problems := res.Failed + len(res.Errors) + len(res.WPContentLeft) + len(res.URLConflicts)
	if res.Audit != nil {
		problems += len(res.Audit.Failures)
	}
	if problems > 0 {
		return fmt.Errorf("import finished with %d problems (run %s): see the report above", problems, res.RunID)
	}
	return nil
}

// importSelection is what the command imports: everything but the plugin
// types the wizard offers unchecked, and the WooCommerce pages unless --woo-pages.
func importSelection(f *wpFlags) wpimport.Selection {
	s := wpimport.AllSelected()
	s.WooPages = f.wooPages
	return s
}

// jsonProgressOut takes the progress lines of an import run with --json, so
// standard output carries only the JSON report and can be piped to a parser.
// Tests replace it.
var jsonProgressOut io.Writer = os.Stderr

// progressOut is where an import prints its progress and scan summary.
func progressOut(out io.Writer, asJSON bool) io.Writer {
	if asJSON {
		return jsonProgressOut
	}
	return out
}

// runnerOptions turns the flags into the runner's options. The parsed
// settings and redirects files go to the runner only, never to Stored.
func runnerOptions(f *wpFlags, client *wpimport.Client, say func(phase, msg string)) wpimport.Options {
	opts := wpimport.Options{
		AllowPrivate: f.allowPrivate, Client: client, MediaConcurrency: f.mediaConc, NoPermalinks: f.noPerma,
		KeepEdited: f.keepEdited, RestoreDeleted: f.restoreDeleted, NoSEOLive: f.noSEOLive, SEOFile: f.seo, RedirectsFile: f.redirects, NoProbeRedirects: f.noProbe, Progress: say, Stored: storedOptions(f),
		FormFiles: f.formFiles, FormEntries: f.formEntries, NoForms: f.noForms,
	}
	if f.auditURL != "" {
		// The audit target is the operator's own new site: trusted, unlike the
		// source, so --allow-private-hosts does not decide whether it may be local.
		opts.Audit = wpimport.HTTPProber{Base: f.auditURL, Client: safefetch.NewClient(safefetch.ClientOptions{AllowPrivate: true, Timeout: 30 * time.Second}),
			Again: wpimport.WaitForRedirects(func(msg string) { say("audit", msg) })}
	}
	return opts
}

// readRedirectsFile parses the Redirection, Rank Math or Yoast Premium export at path.
func readRedirectsFile(path string) (*wpimport.RedirectsFile, error) {
	fh, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("redirects file: %w", err)
	}
	defer fh.Close()
	rf, err := wpimport.ParseRedirectsFile(fh)
	if err != nil {
		return nil, fmt.Errorf("redirects file %s: %w", filepath.Base(path), err)
	}
	return rf, nil
}

// checkFormFile reads a form export the way the import will, so a wrong or
// unreadable file stops the command before anything is written.
func checkFormFile(path string) error {
	fh, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("form file: %w", err)
	}
	defer fh.Close()
	if _, err := wpimport.ParseFormExport(fh); err != nil {
		return fmt.Errorf("form file %s: %w", filepath.Base(path), err)
	}
	return nil
}

// readSEOFile parses the SEO plugin settings export at path, like the
// wizard's "Plugin settings file". It is kept in memory only.
func readSEOFile(path string) (*wpimport.SEOFile, error) {
	fh, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("SEO settings file: %w", err)
	}
	defer fh.Close()
	sf, err := wpimport.ParseSEOFile(fh)
	if err != nil {
		return nil, fmt.Errorf("SEO settings file %s: %w", filepath.Base(path), err)
	}
	return sf, nil
}

// storedImport is the part of a run's stored options that --resume reuses.
type storedImport struct {
	URL  string `json:"url"`
	User string `json:"user"`
}

// readStoredImport reads the options storedOptions wrote; an unreadable
// document yields empty values, so --resume then asks for the flags again.
func readStoredImport(raw []byte) storedImport {
	var s storedImport
	_ = jsonx.Unmarshal(raw, &s, jsonx.Stored)
	return s
}

func storedOptions(f *wpFlags) map[string]any {
	o := map[string]any{"url": f.url, "user": f.user, "allow_private": f.allowPrivate, "no_permalinks": f.noPerma}
	if f.noSEOLive {
		o["no_seo_live"] = true
	}
	if f.noProbe {
		o["no_probe_redirects"] = true
	}
	if f.formEntries {
		o["form_entries"] = true
	}
	if f.noForms {
		o["no_forms"] = true
	}
	if f.wxr != "" {
		o["wxr"] = filepath.Base(f.wxr)
	}
	return o
}

func printImportResult(out io.Writer, r *wpimport.Result, took time.Duration, asJSON bool) {
	if asJSON {
		_ = printJSON(out, r)
		return
	}
	fmt.Fprintf(out, "\nRun %s finished in %s\n", r.RunID, took.Round(time.Millisecond))
	fmt.Fprintf(out, "  items: %d created, %d updated, %d failed\n", r.Created, r.Updated, r.Failed)
	fmt.Fprintf(out, "  terms %d, authors %d, menus %d, redirects %d\n", r.Terms, r.Authors, r.Menus, r.Redirects)
	fmt.Fprintf(out, "  media: %d imported, %d reused, %d failed; %d links rewritten, %d media URLs rewritten\n", r.MediaImported, r.MediaReused, r.MediaFailed, r.LinksRewritten, r.MediaRewritten)
	if n := r.Unreachable(); n > 0 {
		fmt.Fprintf(out, "  INCOMPLETE: %d files are missing because the old site did not answer. Check that it is online, then run the same command again\n", n)
	}
	for _, e := range r.Errors {
		fmt.Fprintf(out, "  error: %s %s %q: %s\n", e.Kind, e.ID, e.Title, e.Err)
	}
	fmt.Fprintf(out, "  target site: %s\n", r.SiteMode)
	for _, c := range r.URLConflicts {
		fmt.Fprintf(out, "  unresolved URL: %s: %s\n", c.URL, c.Reason)
	}
	if r.RedirectsRemoved > 0 {
		fmt.Fprintf(out, "  %d redirects of an earlier run removed\n", r.RedirectsRemoved)
	}
	for _, e := range r.OverwrittenEdits {
		fmt.Fprintf(out, "  overwrote edits of: %s\n", e)
	}
	for _, e := range r.KeptEdits {
		fmt.Fprintf(out, "  kept edits of: %s\n", e)
	}
	for _, e := range r.KeptDeleted {
		fmt.Fprintf(out, "  kept deleted: %s\n", e)
	}
	for _, e := range r.GoneAtSource {
		fmt.Fprintf(out, "  not in WordPress any more, still public here: %s\n", e)
	}
	for _, w := range r.Warnings {
		fmt.Fprintf(out, "  warning: %s\n", w)
	}
	if an := r.Analytics; an != nil {
		if an.Unchecked {
			fmt.Fprintln(out, "  analytics: not checked (the old site was not read); add its tags in Settings > Tracking")
		}
		for _, t := range an.Tags {
			fmt.Fprintf(out, "  analytics: %s %s (not carried over; add it in Settings > Tracking)\n", wpimport.AnalyticsLabel(t.Kind), t.ID)
		}
	}
	for _, u := range r.WPContentLeft {
		fmt.Fprintf(out, "  wp-content URL left: %s\n", u)
	}
	printSEOResult(out, r.SEO)
	printCommentsResult(out, r.Comments)
	wpimport.WriteReportText(out, r)
	printReview(out, r.Report)
	if a := r.Audit; a != nil {
		fmt.Fprintf(out, "  URL audit: %d checked, %d answer 200, %d answer one 301, %d failed\n", a.Checked, a.OK, a.Redirected, len(a.Failures))
		for _, fl := range a.Failures {
			fmt.Fprintf(out, "    %s: %s\n", fl.URL, fl.Reason)
		}
		for _, fl := range a.LeftOut {
			fmt.Fprintf(out, "    left out on purpose: %s: %s\n", fl.URL, fl.Reason)
		}
	} else {
		fmt.Fprintln(out, "  URL audit skipped: pass --audit-url https://your-new-site to check every old URL")
	}
}

// printReview lists the pages to review as the run left them. The list before
// the run is the scan's: it cannot know the forms the run rebuilt from pages.
func printReview(out io.Writer, rep *wpimport.Report) {
	if rep == nil || len(rep.LowFidelity) == 0 {
		return
	}
	fmt.Fprintln(out, "  Pages to review:")
	for _, n := range rep.LowFidelity {
		fmt.Fprintf(out, "    %s %q: %s\n", n.Type, cliText(n.Title), cliText(n.Reason))
	}
}

// printCommentsResult prints the one-line comments summary; nothing when the
// source had no comments (or the run predates comment import).
func printCommentsResult(out io.Writer, c *wpimport.CommentsResult) {
	if c == nil {
		return
	}
	fmt.Fprintf(out, "  Comments: %d imported (approved %d, pending %d, spam %d, trash %d), %d commenters", c.Imported, c.Approved, c.Pending, c.Spam, c.Trash, c.CommentersCreated)
	if c.PingsTotal > 0 {
		fmt.Fprintf(out, ", %d pingbacks/trackbacks skipped", c.PingsTotal)
	}
	if skipped := c.SkippedNoEmail + c.SkippedNoPost + c.SkippedOtherType + c.SkippedBody; skipped > 0 {
		fmt.Fprintf(out, ", %d skipped", skipped)
	}
	fmt.Fprint(out, "; author URLs dropped")
	if c.Enabled {
		fmt.Fprintln(out)
		return
	}
	fmt.Fprintln(out, "; comments stay off")
}

// printSEOResult lists what the SEO settings step applied, would change or could not map.
func printSEOResult(out io.Writer, s *wpimport.SEOResult) {
	if s == nil {
		return
	}
	fmt.Fprintf(out, "  SEO settings: applied %d, would change %d, not mapped %d\n", len(s.Applied), len(s.Would), len(s.NotMapped))
	for _, row := range s.Applied {
		fmt.Fprintf(out, "    applied: %s: %s\n", cliText(row.Label), cliText(row.Value))
	}
	for _, row := range s.Would {
		fmt.Fprintf(out, "    would change: %s: %q -> %q\n", cliText(row.Label), row.Current, row.Value)
	}
	for _, n := range s.NotMapped {
		fmt.Fprintf(out, "    not mapped: %s\n", cliText(n))
	}
}

// cliText drops control characters from text that came from the source site,
// so it cannot drive the terminal.
func cliText(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}
