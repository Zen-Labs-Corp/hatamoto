package app

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18nscan"
	"hatamoto.dev/core/internal/packages"
)

const i18nUsage = `  i18n extract [--root DIR] [--scope public|admin] [--out FILE|-] [--check] [--literals]
                                   write the English catalogs (public and admin core strings) from the source (run in backend/; --check exits 2 on drift; --literals prints the admin literal counts per directory)
  i18n import --locale TAG [--dry-run] FILE|-
                                   save a translated catalog file as owner overrides for TAG (exit 2 and nothing saved when a row is refused)
  i18n check FILE.hmp|DIR          list missing, stale and extra IDs of a language pack against this core's English (exit 2 on any)
  i18n pack DIR [--key F] [--out F]
                                   build a language pack .hmp from language-pack.json and catalog/`

const (
	i18nCoreModule  = "hatamoto.dev/core"
	i18nCatalogPath = "internal/i18n/catalog/public.en.json"
	i18nAdminPath   = "internal/i18n/catalog/admin.en.json"
)

// runI18n dispatches `hatamoto i18n extract|import|check|pack`.
func runI18n(ctx context.Context, databaseURL string, args []string, out, errOut io.Writer) error {
	if len(args) > 0 {
		switch args[0] {
		case "extract":
			return runI18nExtract(args[1:], out, errOut)
		case "import":
			return runI18nImport(ctx, databaseURL, args[1:], out, errOut)
		case "check":
			return runI18nCheck(args[1:], out)
		case "pack":
			return runPack(packages.KindLanguagePack, args[1:], out)
		}
	}
	return errors.New("usage: hatamoto i18n extract|import|check|pack")
}

func runI18nExtract(args []string, out, errOut io.Writer) error {
	var root, outPath, scope string
	var check, literals bool
	pos, err := flagSet("i18n extract", args, func(fs *flag.FlagSet) {
		fs.SetOutput(errOut)
		fs.StringVar(&root, "root", ".", "the core module `dir` (backend/)")
		fs.StringVar(&scope, "scope", "", "write only the `public` or `admin` catalog (default both; with --out, public)")
		fs.StringVar(&outPath, "out", "", "catalog `file` to write, or - for stdout (default <root>/"+i18nCatalogPath+" or "+i18nAdminPath+")")
		fs.BoolVar(&check, "check", false, "write nothing; exit 2 and list the differences when a file is out of date")
		fs.BoolVar(&literals, "literals", false, "write nothing; print the admin literal counts per directory")
	})
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fmt.Errorf("i18n extract: unexpected argument %q", pos[0])
	}
	if scope != "" && scope != i18n.ScopePublic && scope != i18n.ScopeAdmin {
		return fmt.Errorf("i18n extract: --scope must be %s or %s", i18n.ScopePublic, i18n.ScopeAdmin)
	}
	if literals && (check || outPath != "") {
		return errors.New("i18n extract: --literals writes nothing; drop --check/--out")
	}
	if literals && scope == i18n.ScopePublic {
		return errors.New("i18n extract: --literals counts admin literals; drop --scope public")
	}
	if check && outPath == "-" {
		return errors.New("i18n extract: --check and --out - do not combine")
	}
	if err := requireCoreModule(root); err != nil {
		return err
	}
	if literals {
		return printI18nLiterals(root, out)
	}
	type target struct {
		scope   string
		entries []i18n.Entry
		path    string
	}
	all := []target{
		{scope: i18n.ScopePublic, path: filepath.Join(root, filepath.FromSlash(i18nCatalogPath))},
		{scope: i18n.ScopeAdmin, path: filepath.Join(root, filepath.FromSlash(i18nAdminPath))},
	}
	var targets []target
	for _, t := range all {
		switch {
		case scope != "" && t.scope != scope:
		case scope == "" && outPath != "" && t.scope != i18n.ScopePublic:
		default:
			targets = append(targets, t)
		}
	}
	// Without an admin target only the public declarations are scanned, so a
	// broken admin template cannot block a public extract.
	var res *i18nscan.Result
	if slices.ContainsFunc(targets, func(t target) bool { return t.scope == i18n.ScopeAdmin }) {
		res, err = i18nscan.ScanAll(root)
	} else {
		var pub []i18n.Entry
		pub, err = i18nscan.Scan(root)
		res = &i18nscan.Result{Public: pub}
	}
	if err != nil {
		return fmt.Errorf("i18n extract:\n%w", err)
	}
	for i := range targets {
		if targets[i].scope == i18n.ScopePublic {
			targets[i].entries = res.Public
		} else {
			targets[i].entries = res.Admin
		}
	}
	drift := false
	for _, t := range targets {
		b, err := i18n.MarshalFile(i18n.File{Format: i18n.FileFormat, Scope: t.scope, Locale: "en", Entries: t.entries})
		if err != nil {
			return err
		}
		path := t.path
		if outPath == "-" {
			if _, err := out.Write(b); err != nil {
				return err
			}
			continue
		}
		if outPath != "" {
			path = outPath
		}
		old, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if check {
			d, err := i18nCheckDrift(old, b, t.entries, t.scope, path, out)
			if err != nil {
				return err
			}
			drift = drift || d
			continue
		}
		if bytes.Equal(old, b) {
			if _, err := fmt.Fprintf(out, "%s is up to date (%d strings)\n", path, len(t.entries)); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, b, 0o644); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(out, "wrote %s (%d strings)\n", path, len(t.entries)); err != nil {
			return err
		}
	}
	if drift {
		return exitError{2}
	}
	return nil
}

// printI18nLiterals prints the admin literal counts per directory and the total.
func printI18nLiterals(root string, out io.Writer) error {
	lits, err := i18nscan.ScanLiterals(root)
	if err != nil {
		return fmt.Errorf("i18n extract:\n%w", err)
	}
	counts := i18nscan.CountByDir(lits)
	for _, dir := range slices.Sorted(maps.Keys(counts)) {
		if _, err := fmt.Fprintf(out, "%6d  %s\n", counts[dir], dir); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintf(out, "%6d  total\n", len(lits))
	return err
}

// i18nCheckDrift compares the committed file bytes with the extracted ones and
// prints the differences. It reports whether the file is out of date.
func i18nCheckDrift(old, want []byte, entries []i18n.Entry, scope, path string, out io.Writer) (bool, error) {
	if bytes.Equal(old, want) {
		_, err := fmt.Fprintf(out, "%s is up to date (%d strings)\n", path, len(entries))
		return false, err
	}
	var prev []i18n.Entry
	if len(old) > 0 {
		f, err := i18n.ParseScopeFile(old, scope)
		if err != nil {
			fmt.Fprintf(out, "%s: %v\n", path, err)
		} else {
			prev = f.Entries
		}
	}
	added, removed, changed := i18nscan.Diff(prev, entries)
	for _, id := range added {
		fmt.Fprintf(out, "+ %s\n", id)
	}
	for _, id := range removed {
		fmt.Fprintf(out, "- %s\n", id)
	}
	for _, id := range changed {
		fmt.Fprintf(out, "~ %s\n", id)
	}
	_, err := fmt.Fprintf(out, "%s is out of date; run: hatamoto i18n extract\n", path)
	return true, err
}

// requireCoreModule checks that root holds the core go.mod.
func requireCoreModule(root string) error {
	errWrong := errors.New("i18n extract: run it in the backend directory or pass --root")
	b, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return errWrong
	}
	for line := range strings.SplitSeq(string(b), "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "module "); ok {
			if strings.TrimSpace(rest) == i18nCoreModule {
				return nil
			}
			break
		}
	}
	return errWrong
}
