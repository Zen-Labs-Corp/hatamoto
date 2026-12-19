package gallery

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"hatamoto.dev/core/internal/staticexport"
)

// BuildInput is everything Build needs. The caller owns the throwaway site and hands over the
// source that renders it, so this package never imports the server or the app.
type BuildInput struct {
	Theme, Version, CoreVersion string
	// Source is the export source over the seeded site.
	Source       staticexport.Source
	Kinds        []Kind
	Probes       []Probe
	ProbeReasons []string
	SeedWarnings []string
	// Package is the theme package layer, read for the screenshot.
	Package fs.FS
	Folder  Folder
	// Prefix is the sub-path the demo is served under, "/t/<theme>".
	Prefix string
	// RequireExported is set by kit builds: a 200 probe without a query must exist as an exported file.
	RequireExported bool
	Limits          Limits
	Ledger          Ledger
	LedgerID        int64
	Out             io.Writer
	Now             func() time.Time
}

// Build renders the site into a staged folder and commits it as built or failed. ctx must already
// carry Limits.Timeout, because the caller also spends that budget on seeding. A failed build is
// a recorded outcome, not an error: it returns a Result with Status failed and a nil error, and
// the error is kept for problems with the folder or the ledger. A build never publishes.
func Build(ctx context.Context, in BuildInput) (Result, error) {
	now := in.Now
	if now == nil {
		now = time.Now
	}
	out := in.Out
	if out == nil {
		out = io.Discard
	}
	var transcript bytes.Buffer
	say := func(format string, a ...any) {
		line := fmt.Sprintf(format, a...) + "\n"
		transcript.WriteString(line)
		_, _ = io.WriteString(out, line)
	}

	ledger := in.Ledger
	if ledger == nil {
		ledger = NopLedger{}
	}
	started := now().UTC()
	// A folder error ends the build before the outcome is recorded below, so the row must not stay queued.
	failRow := func(err error) {
		lctx, lcancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer lcancel()
		_ = ledger.Finish(lctx, in.LedgerID, BuildRow{Status: StatusFailed, Reasons: []string{err.Error()}, Log: transcript.String()})
	}
	staged, err := in.Folder.Stage(in.Theme, in.Version)
	if err != nil {
		failRow(err)
		return Result{}, err
	}
	// After a successful Commit the staged path no longer exists, so this only cleans up errors.
	defer os.RemoveAll(staged)

	ctx2, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	lim := Limit(in.Source, in.Limits, cancel)

	res := Result{
		Theme: in.Theme, Version: in.Version, CoreVersion: in.CoreVersion, Limits: in.Limits.Stored(),
		StartedAt: started, Reasons: []string{}, Warnings: slices.Clone(in.SeedWarnings),
	}
	res.Reasons = append(res.Reasons, in.ProbeReasons...)
	if site, ok := renderSite(ctx2, in, lim, staged, &res); ok {
		finishSite(ctx2, in, lim, site, staged, &res)
	}

	res.FinishedAt = now().UTC()
	res.DurationMS = res.FinishedAt.Sub(started).Milliseconds()
	res.Status = StatusBuilt
	if len(res.Reasons) > 0 {
		res.Status = StatusFailed
		// A failed version holds only its result, so nothing half-rendered can be served or published.
		if err := os.RemoveAll(staged); err != nil {
			return res, fmt.Errorf("clear failed build: %w", err)
		}
		if err := os.Mkdir(staged, 0o755); err != nil {
			return res, fmt.Errorf("clear failed build: %w", err)
		}
		res.Files, res.Bytes = 0, 0
	}

	okKinds := 0
	for _, k := range res.Kinds {
		if k.OK {
			okKinds++
		}
	}
	say("render   %s ... %d/%d kinds ok", kindNames(res.Kinds), okKinds, len(in.Probes)+len(in.ProbeReasons))
	files, bytesSeen := lim.Counts()
	say("limits   files %d/%d  bytes %s/%s  time %.1fs/%.0fs", files, in.Limits.MaxFiles,
		humanBytes(bytesSeen), humanBytes(in.Limits.MaxBytes), res.FinishedAt.Sub(started).Seconds(), in.Limits.Timeout.Seconds())
	for _, reason := range res.Reasons {
		say("failed   %s", reason)
	}
	for _, w := range res.Warnings {
		say("warning  %s", w)
	}

	if err := in.Folder.Commit(staged, in.Theme, in.Version, res); err != nil {
		failRow(err)
		return res, err
	}
	say("output   %s/  (result.json, manifest.json, screenshots/)", filepath.Join(in.Folder.Root, in.Theme, in.Version))

	// The build context may be spent (a timeout is a normal failure), but the outcome must still be recorded.
	lctx, lcancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer lcancel()
	row := BuildRow{Status: res.Status, Reasons: res.Reasons, Log: transcript.String(),
		Files: res.Files, Bytes: res.Bytes, DurationMS: int(res.DurationMS)}
	if err := ledger.Finish(lctx, in.LedgerID, row); err != nil {
		return res, fmt.Errorf("record build in ledger: %w", err)
	}
	if in.LedgerID != 0 {
		say("ledger   hatamoto_gallery_builds #%d %s", in.LedgerID, res.Status)
	} else {
		say("ledger   not recorded (no site database)")
	}
	if err := in.Folder.WriteIndex(in.Theme); err != nil {
		return res, fmt.Errorf("write index: %w", err)
	}
	return res, nil
}

// renderSite crawls the site into staged. It reports false when there is nothing to check
// further because the crawl did not complete.
func renderSite(ctx context.Context, in BuildInput, lim *limited, staged string, res *Result) (staticexport.Site, bool) {
	site, err := in.Source.Site(ctx)
	if err != nil {
		res.Reasons = append(res.Reasons, fmt.Sprintf("site: %v", err))
		return site, false
	}
	_, rep, err := staticexport.Build(ctx, lim, site, staged, staticexport.BuildOptions{})
	if reason := limitReason(ctx, in.Limits); reason != "" {
		res.Reasons = append(res.Reasons, reason)
		return site, false
	}
	required := map[string]bool{"/": true, "/404.html": true}
	for _, p := range in.Probes {
		required[strings.SplitN(p.Path, "?", 2)[0]] = true
	}
	for _, e := range rep.Errors {
		// Optional endpoints, such as a feed or a search form, may fail without sinking the demo.
		if path, _, _ := strings.Cut(e, ": "); required[path] {
			res.Reasons = append(res.Reasons, "export: "+e)
		} else {
			res.Warnings = append(res.Warnings, "export: "+e)
		}
	}
	if err != nil && len(rep.Errors) == 0 {
		res.Reasons = append(res.Reasons, fmt.Sprintf("export: %v", err))
		return site, false
	}
	for _, w := range rep.Warnings {
		res.Warnings = append(res.Warnings, "export: "+w)
	}
	return site, true
}

// requireExported fails every probe that answered 200 for a plain path whose page is not in the
// staged folder. kinds is in probe order.
func requireExported(probes []Probe, kinds []KindResult, staged string) {
	for i, p := range probes {
		if p.Status != http.StatusOK || strings.Contains(p.Path, "?") || i >= len(kinds) || !kinds[i].OK {
			continue
		}
		file, err := staticexport.FilePath(p.Path, true)
		if err == nil {
			_, err = os.Stat(filepath.Join(staged, file))
		}
		if err != nil {
			kinds[i].OK = false
			kinds[i].Reason = fmt.Sprintf("kind %q: %s not exported", p.Kind, p.Path)
		}
	}
}

// finishSite runs the checks and rewrites that need the crawled folder.
func finishSite(ctx context.Context, in BuildInput, lim *limited, site staticexport.Site, staged string, res *Result) {
	res.Kinds = CheckKinds(ctx, lim, in.Probes)
	if reason := limitReason(ctx, in.Limits); reason != "" {
		res.Reasons = append(res.Reasons, reason)
		return
	}
	if in.RequireExported {
		requireExported(in.Probes, res.Kinds, staged)
	}
	for _, k := range res.Kinds {
		if !k.OK {
			res.Reasons = append(res.Reasons, k.Reason)
		}
	}

	if _, err := Rebase(staged, in.Prefix, site.Base); err != nil {
		res.Reasons = append(res.Reasons, fmt.Sprintf("rebase: %v", err))
		return
	}
	errs, warns, err := CheckLinks(staged, in.Prefix)
	if err != nil {
		res.Reasons = append(res.Reasons, fmt.Sprintf("link check: %v", err))
		return
	}
	res.Reasons = append(res.Reasons, errs...)
	res.Warnings = append(res.Warnings, warns...)

	if in.Package != nil {
		if _, err := CopyScreenshot(in.Package, staged); err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("screenshot: %v", err))
		}
	}
	m, err := ManifestOf(staged)
	if err != nil {
		res.Reasons = append(res.Reasons, fmt.Sprintf("manifest: %v", err))
		return
	}
	raw, err := m.Encode()
	if err == nil {
		err = writeSynced(filepath.Join(staged, "manifest.json"), raw)
	}
	if err != nil {
		res.Reasons = append(res.Reasons, fmt.Sprintf("manifest: %v", err))
		return
	}
	res.Files = len(m.Files)
	for _, e := range m.Files {
		res.Bytes += e.Size
	}
	sort.Strings(res.Warnings)
}

// limitReason names the limit that ended ctx, or returns "" when ctx is still live or ended for
// another reason.
func limitReason(ctx context.Context, lim Limits) string {
	cause := context.Cause(ctx)
	var le *LimitError
	switch {
	case cause == nil:
		return ""
	case errors.As(cause, &le):
		return le.Error()
	case errors.Is(cause, context.DeadlineExceeded):
		return fmt.Sprintf("limit: time %ds", int(lim.Timeout.Seconds()))
	default:
		return fmt.Sprintf("build stopped: %v", cause)
	}
}

func kindNames(ks []KindResult) string {
	names := make([]string, 0, len(ks))
	for _, k := range ks {
		names = append(names, string(k.Kind))
	}
	return strings.Join(names, " ")
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1fMB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1fKB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%dB", n)
}

// RecordFailure records a build that failed before Build ran (theme install, bundle, seeding,
// or a timeout during setup) the way Build records one: a failed result.json in the version
// folder and the reason on the ledger row. A timeout is named as limit: time. It never replaces
// a built version.
func RecordFailure(ctx context.Context, in BuildInput, cause error) error {
	reason := cause.Error()
	if errors.Is(cause, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		reason = fmt.Sprintf("limit: time %ds", int(in.Limits.Timeout.Seconds()))
	}
	now := in.Now
	if now == nil {
		now = time.Now
	}
	ledger := in.Ledger
	if ledger == nil {
		ledger = NopLedger{}
	}
	lctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	at := now().UTC()
	res := Result{
		Theme: in.Theme, Version: in.Version, CoreVersion: in.CoreVersion, Limits: in.Limits.Stored(),
		StartedAt: at, FinishedAt: at, Status: StatusFailed, Reasons: []string{reason}, Warnings: []string{},
	}
	var errs []error
	if staged, err := in.Folder.Stage(in.Theme, in.Version); err != nil {
		errs = append(errs, err)
	} else {
		defer os.RemoveAll(staged)
		if err := in.Folder.Commit(staged, in.Theme, in.Version, res); err != nil {
			errs = append(errs, err)
		}
	}
	row := BuildRow{Status: StatusFailed, Reasons: res.Reasons, Log: "failed   " + reason + "\n"}
	if err := ledger.Finish(lctx, in.LedgerID, row); err != nil {
		errs = append(errs, fmt.Errorf("record build in ledger: %w", err))
	}
	return errors.Join(errs...)
}
