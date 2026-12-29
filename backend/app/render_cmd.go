package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"time"

	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/server"
	"hatamoto.dev/core/internal/siteconfig"
	"hatamoto.dev/core/internal/staticexport"
)

const renderUsageErr = "usage: hatamoto render --as-of TIME [--out DIR] (--all | PATH...)"

const renderUsage = `  render --as-of TIME [--out DIR] (--all | PATH...)
                                   write the public site's HTML as it was at TIME (RFC 3339, or YYYY-MM-DD[THH:MM] in the site timezone)`

type renderArgs struct {
	AsOf, Out string
	All       bool
	Paths     []string
}

// parseRenderArgs reads the arguments after "render". Exactly one of --all and one or
// more paths is required; a path starts with "/" and has no "..", "?" or "#".
func parseRenderArgs(args []string) (renderArgs, error) {
	var a renderArgs
	pos, err := flagSet("render", args, func(fs *flag.FlagSet) {
		fs.StringVar(&a.AsOf, "as-of", "", "the time to render the site at")
		fs.StringVar(&a.Out, "out", "", "directory to write to")
		fs.BoolVar(&a.All, "all", false, "render every page of the sitemap set")
	})
	if err != nil || a.AsOf == "" || a.All == (len(pos) > 0) {
		return a, errors.New(renderUsageErr)
	}
	for _, p := range pos {
		if !strings.HasPrefix(p, "/") || strings.Contains(p, "..") || strings.ContainsAny(p, "?#") {
			return a, errors.New(renderUsageErr)
		}
	}
	a.Paths = pos
	return a, nil
}

// runRender runs `hatamoto render`: it renders the public site as of a past time through
// the router in this process and writes the HTML to a directory. It needs no admin
// session, never records traffic and never touches the live caches.
func runRender(ctx context.Context, args []string, out io.Writer) error {
	a, err := parseRenderArgs(args)
	if err != nil {
		return err
	}
	logger := slog.New(noSetupCode{slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn})})
	ip, closeIP, err := openInProcess(ctx, logger)
	if err != nil {
		return err
	}
	defer closeIP()

	loc := time.UTC
	if c, err := siteconfig.NewStore(ip.db, logger).Get(ctx); err == nil && c != nil && c.Timezone != "" {
		if l, err := time.LoadLocation(c.Timezone); err == nil {
			loc = l
		}
	}
	at, err := history.ParseAsOf(a.AsOf, loc)
	if err != nil {
		return renderUsageFailure(err.Error())
	}
	if at.After(time.Now()) {
		return renderUsageFailure("--as-of is in the future")
	}
	ar, err := ip.srv.AsOfRender(ctx, at)
	if errors.Is(err, server.ErrAsOfOutsideRetention) {
		fmt.Fprintln(out, "render: "+a.AsOf+" is before the kept history")
		return exitError{1}
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "render: as of %s %s (%s)\n", at.In(loc).Format("2006-01-02 15:04"), loc, at.Format(time.RFC3339))
	if ar.At.After(ar.Requested) {
		fmt.Fprintf(out, "render: history starts at %s; showing the earliest recorded state\n", ar.At.In(loc).Format("2006-01-02 15:04"))
	}
	dir := a.Out
	if dir == "" {
		dir = "render-" + at.UTC().Format("20060102T1504")
	}

	src := ar.Source(ctx)
	site, err := src.Site(ctx)
	if err != nil {
		if errors.Is(err, staticexport.ErrRefused) || errors.Is(err, staticexport.ErrSiteAccessOn) {
			fmt.Fprintf(out, "render: refused: %v\n", err)
			return exitError{1}
		}
		return err
	}

	var written, failed int
	if a.All {
		if err := requireEmptyDir(dir); err != nil {
			return renderUsageFailure("--out must be empty for --all")
		}
		_, rep, err := staticexport.Build(ctx, src, site, dir, staticexport.BuildOptions{
			Concurrency: 4,
			Progress:    func(format string, v ...any) { fmt.Fprintf(os.Stderr, format+"\n", v...) },
		})
		// Build returns the first page error alongside the report; keep going
		// so every page error and the summary line are printed before exit 1.
		if err != nil && len(rep.Errors) == 0 {
			return err
		}
		written, failed = rep.Pages, len(rep.Errors)
		for _, e := range rep.Errors {
			fmt.Fprintf(os.Stderr, "render: %s\n", e)
		}
	} else {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		for _, p := range a.Paths {
			if err := renderPath(ctx, src, dir, p); err != nil {
				failed++
				fmt.Fprintf(os.Stderr, "render: %s: %v\n", p, err)
				continue
			}
			written++
		}
	}

	theme, err := ar.ThemeName()
	if err != nil {
		theme = "unavailable"
	}
	fmt.Fprintf(out, "render: %d pages written to %s (%d failed), theme %s\n", written, dir, failed, theme)
	if note := ar.ThemeNote(); note != "" {
		fmt.Fprintln(out, "render: "+note)
	}
	if failed > 0 {
		return exitError{1}
	}
	return nil
}

// renderUsageFailure prints msg and returns the usage exit code.
func renderUsageFailure(msg string) error {
	fmt.Fprintln(os.Stderr, "render: "+msg)
	return exitError{2}
}

// requireEmptyDir accepts a directory that does not exist or has no entries.
func requireEmptyDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(entries) > 0 {
		return errors.New("not empty")
	}
	return nil
}

// renderPath fetches one path and writes a 200 response to its place under dir. The body
// goes to a temporary file first, so a failed page leaves nothing behind.
func renderPath(ctx context.Context, src staticexport.Source, dir, path string) (err error) {
	tmp, err := os.CreateTemp(dir, ".render-*")
	if err != nil {
		return err
	}
	defer func() {
		tmp.Close()
		if err != nil {
			os.Remove(tmp.Name())
		}
	}()
	resp, err := src.Fetch(ctx, path, tmp)
	if err != nil {
		return err
	}
	if resp.Status != 200 {
		return fmt.Errorf("HTTP %d", resp.Status)
	}
	mt, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	rel, err := staticexport.FilePath(path, mt == "text/html")
	if err != nil {
		return err
	}
	dest := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dest)
}
