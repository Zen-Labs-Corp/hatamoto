package app

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18nscan"
	"hatamoto.dev/core/internal/packages"
)

const i18nUsage = `  i18n extract [--root DIR] [--out FILE|-] [--check]
                                   write the English catalog of public core strings from the Go source (run in backend/; --check exits 2 on drift)
  i18n import --locale TAG [--dry-run] FILE|-
                                   save a translated catalog file as owner overrides for TAG (exit 2 and nothing saved when a row is refused)
  i18n check FILE.hmp|DIR          list missing, stale and extra IDs of a language pack against this core's English (exit 2 on any)
  i18n pack DIR [--key F] [--out F]
                                   build a language pack .hmp from language-pack.json and catalog/`

const (
	i18nCoreModule  = "hatamoto.dev/core"
	i18nCatalogPath = "internal/i18n/catalog/public.en.json"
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
	var root, outPath string
	var check bool
	pos, err := flagSet("i18n extract", args, func(fs *flag.FlagSet) {
		fs.SetOutput(errOut)
		fs.StringVar(&root, "root", ".", "the core module `dir` (backend/)")
		fs.StringVar(&outPath, "out", "", "catalog `file` to write, or - for stdout (default <root>/"+i18nCatalogPath+")")
		fs.BoolVar(&check, "check", false, "write nothing; exit 2 and list the differences when the file is out of date")
	})
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fmt.Errorf("i18n extract: unexpected argument %q", pos[0])
	}
	if check && outPath == "-" {
		return errors.New("i18n extract: --check and --out - do not combine")
	}
	if err := requireCoreModule(root); err != nil {
		return err
	}
	entries, err := i18nscan.Scan(root)
	if err != nil {
		return fmt.Errorf("i18n extract:\n%w", err)
	}
	b, err := i18n.MarshalFile(i18n.File{Format: i18n.FileFormat, Scope: i18n.ScopePublic, Locale: "en", Entries: entries})
	if err != nil {
		return err
	}
	if outPath == "-" {
		_, err = out.Write(b)
		return err
	}
	if outPath == "" {
		outPath = filepath.Join(root, filepath.FromSlash(i18nCatalogPath))
	}
	old, err := os.ReadFile(outPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if check {
		return i18nCheckDrift(old, b, entries, outPath, out)
	}
	if bytes.Equal(old, b) {
		_, err = fmt.Fprintf(out, "%s is up to date (%d strings)\n", outPath, len(entries))
		return err
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(outPath, b, 0o644); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "wrote %s (%d strings)\n", outPath, len(entries))
	return err
}

// i18nCheckDrift compares the committed file bytes with the extracted ones.
func i18nCheckDrift(old, want []byte, entries []i18n.Entry, path string, out io.Writer) error {
	if bytes.Equal(old, want) {
		_, err := fmt.Fprintf(out, "%s is up to date (%d strings)\n", path, len(entries))
		return err
	}
	var prev []i18n.Entry
	if len(old) > 0 {
		f, err := i18n.ParseFile(old)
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
	fmt.Fprintf(out, "%s is out of date; run: hatamoto i18n extract\n", path)
	return exitError{2}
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
