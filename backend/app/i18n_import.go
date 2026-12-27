package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sort"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18nstore"
)

const maxI18nImportBytes = 4 << 20

type i18nImportOpts struct {
	Locale string
	DryRun bool
	Path   string
}

func parseI18nImportOpts(args []string, errOut io.Writer) (*i18nImportOpts, error) {
	var o i18nImportOpts
	pos, err := flagSet("i18n import", args, func(fs *flag.FlagSet) {
		fs.SetOutput(errOut)
		fs.StringVar(&o.Locale, "locale", "", "locale `tag` the texts are for (required)")
		fs.BoolVar(&o.DryRun, "dry-run", false, "validate and count, save nothing")
	})
	if err != nil {
		return nil, err
	}
	if o.Locale == "" {
		return nil, errors.New("i18n import: --locale is required")
	}
	if len(pos) != 1 {
		return nil, errors.New("usage: hatamoto i18n import --locale TAG [--dry-run] FILE|-")
	}
	o.Path = pos[0]
	return &o, nil
}

// runI18nImport reads the file, validates it against the public catalog and,
// unless --dry-run, saves the rows through the override store.
func runI18nImport(ctx context.Context, databaseURL string, args []string, out, errOut io.Writer) error {
	o, err := parseI18nImportOpts(args, errOut)
	if err != nil {
		return err
	}
	var r io.Reader = os.Stdin
	if o.Path != "-" {
		f, err := os.Open(o.Path)
		if err != nil {
			return err
		}
		defer f.Close()
		r = f
	}
	in, err := io.ReadAll(io.LimitReader(r, maxI18nImportBytes+1))
	if err != nil {
		return err
	}
	if len(in) > maxI18nImportBytes {
		return fmt.Errorf("i18n import: the file is larger than %d MiB", maxI18nImportBytes>>20)
	}
	cat := i18n.Public()
	if o.DryRun {
		return i18nImport(ctx, cat, nil, o, in, out, errOut)
	}
	if databaseURL == "" {
		return errors.New("DATABASE_URL is required")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	cfg.Database.URL = databaseURL
	db, err := database.New(ctx, cfg.Database)
	if err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	defer db.Close()
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	return i18nImport(ctx, cat, i18nstore.New(db, quiet, cat).SetMany, o, in, out, errOut)
}

// i18nImport validates in against cat and passes the rows to set. Refused rows
// are printed and returned as exitError{2} with nothing saved. A nil set (or
// --dry-run) saves nothing.
func i18nImport(ctx context.Context, cat *i18n.Catalog, set func(ctx context.Context, locale string, rows map[string]string) error, o *i18nImportOpts, in []byte, out, errOut io.Writer) error {
	f, err := i18n.ParseFile(in)
	if err != nil {
		return fmt.Errorf("i18n import: %w", err)
	}
	tag, ok := i18n.NormalizeLocale(o.Locale)
	if !ok {
		return fmt.Errorf("i18n import: invalid --locale %q", o.Locale)
	}
	if f.Locale != "" {
		if fileTag, ok := i18n.NormalizeLocale(f.Locale); !ok || fileTag != tag {
			return fmt.Errorf("i18n import: the file is for locale %q, --locale is %q; set \"locale\" in the file", f.Locale, o.Locale)
		}
	}
	rows, skipped, errs := cat.ImportRows(f)
	if len(errs) > 0 {
		lines := make([]string, len(errs))
		for i, e := range errs {
			lines[i] = e.Error()
		}
		sort.Strings(lines)
		for _, l := range lines {
			fmt.Fprintln(errOut, l)
		}
		fmt.Fprintln(errOut, "nothing imported")
		return exitError{2}
	}
	if o.DryRun || set == nil {
		_, err = fmt.Fprintf(out, "would import %d strings for %s, skipped %d\n", len(rows), tag, skipped)
		return err
	}
	if err := set(ctx, tag, rows); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "imported %d strings for %s, skipped %d (empty or same as English); running servers pick them up within 60 seconds\n", len(rows), tag, skipped)
	return err
}
