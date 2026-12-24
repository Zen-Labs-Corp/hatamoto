package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/platformimport"
	"hatamoto.dev/core/internal/safefetch"
	"hatamoto.dev/core/internal/wpimport"
)

const importPlatformUsage = `usage: hatamoto import substack <export.zip> [--author NAME|ID] [--no-drafts] [--scan-only] [--resume RUN] [--audit-url URL] [--json] [--allow-private-hosts]
       hatamoto import ghost <export.json|export.zip> [--no-drafts] [--scan-only] [--resume RUN] [--audit-url URL] [--json] [--allow-private-hosts]
       hatamoto import feed <feed.xml|https://...> [--no-drafts] [--scan-only] [--resume RUN] [--audit-url URL] [--json] [--allow-private-hosts]`

type platformFlags struct {
	source, file, author, resume, auditURL   string
	scanOnly, allowPrivate, asJSON, noDrafts bool
	mediaConc                                int
}

// hasHelp reports whether args ask for help.
func hasHelp(args []string) bool {
	for _, a := range args {
		if a == "--help" || a == "-h" || a == "-help" {
			return true
		}
	}
	return false
}

// parsePlatformFlags reads the arguments after `import <source>`: exactly one
// file (or, for feed, address), and --author only for substack.
func parsePlatformFlags(source string, args []string) (*platformFlags, error) {
	f := platformFlags{source: source}
	pos, err := flagSet("import "+source, args, func(fs *flag.FlagSet) {
		if source == platformimport.SourceSubstack {
			fs.StringVar(&f.author, "author", "", "credit every post to this person (name or id) when the export names no authors")
		}
		fs.BoolVar(&f.noDrafts, "no-drafts", false, "skip posts that are drafts in the export (default: import them as drafts)")
		fs.BoolVar(&f.scanOnly, "scan-only", false, "print the scan report and import nothing")
		fs.StringVar(&f.resume, "resume", "", "continue an earlier run (id); finished work is not repeated")
		fs.StringVar(&f.auditURL, "audit-url", "", "check every old URL against this running Hatamoto site (301/200)")
		fs.BoolVar(&f.asJSON, "json", false, "print the final report as JSON on standard output; progress goes to standard error")
		fs.BoolVar(&f.allowPrivate, "allow-private-hosts", false, "allow a feed or images on a private or loopback address")
		fs.IntVar(&f.mediaConc, "media-concurrency", 4, "parallel image downloads")
	})
	if err != nil {
		return nil, err
	}
	if len(pos) != 1 {
		return nil, errors.New(importPlatformUsage)
	}
	f.file = pos[0]
	if f.resume != "" {
		if _, err := uuid.Parse(f.resume); err != nil {
			return nil, fmt.Errorf("--resume: %q is not a run id", f.resume)
		}
	}
	return &f, nil
}

// runImportPlatform is `hatamoto import substack|ghost|feed`.
func runImportPlatform(ctx context.Context, db *database.DB, cfg *config.Config, source string, args []string, logger *slog.Logger, out io.Writer) error {
	f, err := parsePlatformFlags(source, args)
	if err != nil {
		return err
	}
	exp, err := readPlatformExport(ctx, f)
	if err != nil {
		return err
	}
	if err := migrateUpDirect(ctx, db, logger); err != nil {
		return err
	}
	mc, err := media.ConfigFromServer(cfg.Server, os.Getenv, logger)
	if err != nil {
		return err
	}
	secret := cfg.Secret
	if secret == "" {
		if secret, err = storedSecret(secretsDirFromEnv()); err != nil {
			return fmt.Errorf("read the server secret: %w", err)
		}
	}
	deps := wpimport.NewDeps(db, wpimport.DepsConfig{MediaDir: mediaDirOr(cfg.Server.MediaUploadDir), MediaBaseURL: cfg.Server.MediaBaseURL, MediaMaxMB: cfg.Server.MediaMaxSizeMB, MediaMaxAVMB: cfg.Server.MediaMaxAVMB, Store: mc.Store, Secret: secret}, logger)
	defer deps.Close()
	return importPlatform(ctx, deps, f, exp, out)
}

func importPlatform(ctx context.Context, deps *wpimport.Deps, f *platformFlags, exp *platformimport.Export, out io.Writer) error {
	progress := progressOut(out, f.asJSON)
	say := func(phase, msg string) { fmt.Fprintf(progress, "[%s] %s\n", phase, msg) }
	// One import at a time, shared with the admin wizard's jobs.
	release, err := wpimport.AcquireImportLock(ctx, deps.DB.Direct())
	if err != nil {
		if errors.Is(err, wpimport.ErrImportRunning) {
			return fmt.Errorf("%w (the admin wizard or another `hatamoto import`): wait for it to finish", err)
		}
		return err
	}
	defer release()

	var resume uuid.UUID
	if f.resume != "" {
		if resume, err = uuid.Parse(f.resume); err != nil {
			return fmt.Errorf("--resume: %q is not a run id", f.resume)
		}
	}
	st := wpimport.NewSourceStore(deps.DB.Pool(), exp.Source, exp.Ref)
	report := platformimport.Scan(exp)
	if f.scanOnly {
		run, err := st.StartRun(ctx, wpimport.RunScanned, platformStoredOptions(f))
		if err != nil {
			return err
		}
		if err := st.FinishRun(ctx, run.ID, wpimport.RunScanned, report, nil); err != nil {
			return err
		}
		if f.asJSON {
			return printJSON(out, report)
		}
		printPlatformReport(out, report)
		return nil
	}
	if !f.asJSON {
		printPlatformReport(out, report)
	}

	opts := platformimport.Options{
		Drafts: !f.noDrafts, AllowPrivate: f.allowPrivate, MediaConcurrency: f.mediaConc, Progress: say, Stored: platformStoredOptions(f),
	}
	if f.author != "" {
		if id, err := uuid.Parse(f.author); err == nil {
			if _, err := deps.People.Get(ctx, id); err != nil {
				return fmt.Errorf("--author: no person with id %s", id)
			}
			opts.AuthorID = &id
		} else {
			opts.AuthorName = f.author
		}
	}
	if f.auditURL != "" {
		// The audit target is the operator's own new site: trusted, unlike the source.
		opts.Audit = wpimport.HTTPProber{Base: f.auditURL, Client: safefetch.NewClient(safefetch.ClientOptions{AllowPrivate: true, Timeout: 30 * time.Second}),
			Again: wpimport.WaitForRedirects(func(msg string) { say("audit", msg) })}
	}
	runner, err := platformimport.NewRunner(deps, st, exp, opts)
	if err != nil {
		return err
	}
	start := time.Now()
	res, err := runner.Run(ctx, resume)
	if res != nil {
		printPlatformResult(out, res, time.Since(start), f.asJSON)
	}
	if err != nil {
		if res == nil { // the run could not start: nothing to resume
			return fmt.Errorf("import failed to start: %w", err)
		}
		return fmt.Errorf("import failed (resume with --resume %s): %w", res.RunID, err)
	}
	problems := res.Failed + len(res.Errors) + len(res.URLConflicts)
	if res.Audit != nil {
		problems += len(res.Audit.Failures)
	}
	if problems > 0 {
		return fmt.Errorf("import finished with %d problems (run %s): see the report above", problems, res.RunID)
	}
	return nil
}

// platformStoredOptions is written to the run (no secrets, no paths).
func platformStoredOptions(f *platformFlags) map[string]any {
	o := map[string]any{"allow_private": f.allowPrivate}
	if f.author != "" {
		o["author"] = f.author
	}
	if !isHTTPArg(f.file) {
		o["file"] = filepath.Base(f.file)
	}
	return o
}

func isHTTPArg(s string) bool {
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

// readPlatformExport reads the file (or, for feed, the address) into an Export
// of the expected source. Nothing here needs the database.
func readPlatformExport(ctx context.Context, f *platformFlags) (*platformimport.Export, error) {
	path := f.file
	name := filepath.Base(path)
	if isHTTPArg(path) {
		if f.source != platformimport.SourceFeed {
			return nil, fmt.Errorf("%s takes a file, not an address", f.source)
		}
		tmp, err := fetchPlatformFeed(ctx, path, f.allowPrivate)
		if err != nil {
			return nil, err
		}
		defer os.Remove(tmp)
		path = tmp
		if u, err := url.Parse(f.file); err == nil {
			name = u.Host
		}
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, fmt.Errorf("%s is a directory", f.file)
	}
	exp, err := platformimport.Read(ctx, f.source, file, info.Size(), name)
	switch {
	case errors.Is(err, platformimport.ErrMemberFile):
		return nil, errors.New(platformimport.MemberFileMessage(false))
	case err != nil:
		if found, derr := platformimport.Detect(file, info.Size(), name); derr == nil && found != f.source {
			return nil, fmt.Errorf("%s looks like a %s file, not %s: run `hatamoto import %s`", name, found, f.source, found)
		}
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	return exp, nil
}

// fetchPlatformFeed downloads a feed through safefetch into a temp file and
// returns its path; the caller removes it.
func fetchPlatformFeed(ctx context.Context, addr string, allowPrivate bool) (string, error) {
	client := safefetch.NewClient(safefetch.ClientOptions{AllowPrivate: allowPrivate, Timeout: 60 * time.Second})
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
	if err != nil {
		return "", fmt.Errorf("feed address: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("fetch feed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("fetch feed: the site answered %s", resp.Status)
	}
	tmp, err := os.CreateTemp("", "hatamoto-feed-*")
	if err != nil {
		return "", err
	}
	n, err := io.Copy(tmp, io.LimitReader(resp.Body, platformimport.MaxFileBytes+1))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > platformimport.MaxFileBytes {
		err = platformimport.ErrTooLarge
	}
	if err != nil {
		os.Remove(tmp.Name())
		return "", fmt.Errorf("fetch feed: %w", err)
	}
	return tmp.Name(), nil
}

func printPlatformReport(out io.Writer, r *platformimport.Report) {
	fmt.Fprintf(out, "Scan of %s (%s)\n", cliText(r.Title), r.Source)
	count := func(label string, c platformimport.PostCounts) {
		fmt.Fprintf(out, "  %s: %d (public %d, members %d, paid %d, tiers %d; drafts %d, scheduled %d, summary only %d)\n",
			label, c.Total, c.Public, c.Members, c.Paid, c.Tiers, c.Drafts, c.Scheduled, c.SummaryOnly)
	}
	count("posts", r.Posts)
	count("pages", r.Pages)
	fmt.Fprintf(out, "  authors %d, tags %d, images %d, old addresses %d\n", r.Authors, r.Tags, r.Images, r.OldAddresses)
	if r.NeedsAuthor {
		fmt.Fprintln(out, "  the export names no authors: pass --author NAME|ID (substack) or the posts get no byline")
	}
	if len(r.KeptAsIs) > 0 {
		fmt.Fprintf(out, "  kept as is: %s\n", cliText(strings.Join(r.KeptAsIs, ", ")))
	}
	for _, n := range r.NotImported {
		fmt.Fprintf(out, "  not imported: %s (%d) %s\n", cliText(n.What), n.Count, cliText(n.Note))
	}
	for _, w := range r.Warnings {
		fmt.Fprintf(out, "  warning: %s\n", cliText(w))
	}
}

func printPlatformResult(out io.Writer, r *platformimport.Result, took time.Duration, asJSON bool) {
	if asJSON {
		_ = printJSON(out, r)
		return
	}
	fmt.Fprintf(out, "\nRun %s finished in %s\n", r.RunID, took.Round(time.Millisecond))
	fmt.Fprintf(out, "  items: %d created, %d updated, %d failed, %d skipped\n", r.Created, r.Updated, r.Failed, r.Skipped)
	fmt.Fprintf(out, "  terms %d, authors %d, redirects %d\n", r.Terms, r.Authors, r.Redirects)
	fmt.Fprintf(out, "  images: %d imported, %d reused, %d failed\n", r.MediaImported, r.MediaReused, len(r.MediaFailed))
	for _, m := range r.MediaFailed {
		fmt.Fprintf(out, "    image kept at its old address: %s: %s\n", cliText(m.URL), cliText(m.Err))
	}
	for _, e := range r.Errors {
		fmt.Fprintf(out, "  error: %s %s %q: %s\n", e.Kind, e.ID, cliText(e.Title), cliText(e.Err))
	}
	for _, c := range r.URLConflicts {
		fmt.Fprintf(out, "  unresolved URL: %s: %s\n", cliText(c.URL), cliText(c.Reason))
	}
	if r.RedirectsRemoved > 0 {
		fmt.Fprintf(out, "  %d redirects of an earlier run removed\n", r.RedirectsRemoved)
	}
	for _, w := range r.Warnings {
		fmt.Fprintf(out, "  warning: %s\n", cliText(w))
	}
	if a := r.Audit; a != nil {
		fmt.Fprintf(out, "  URL audit: %d checked, %d answer 200, %d answer one 301, %d failed\n", a.Checked, a.OK, a.Redirected, len(a.Failures))
		for _, fl := range a.Failures {
			fmt.Fprintf(out, "    %s: %s\n", cliText(fl.URL), cliText(fl.Reason))
		}
	} else {
		fmt.Fprintln(out, "  URL audit skipped: pass --audit-url https://your-new-site to check every old URL")
	}
}
