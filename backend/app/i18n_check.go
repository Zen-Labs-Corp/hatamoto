package app

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/render"
)

// loadLanguagePack reads a .hmp or packs a directory, and decodes the
// language pack it holds.
func loadLanguagePack(arg string) (*packages.LanguagePack, error) {
	var raw []byte
	var err error
	if fi, serr := os.Stat(arg); serr == nil && fi.IsDir() {
		raw, err = packages.PackDir(arg, nil)
	} else {
		raw, err = readBounded(arg, packages.DefaultLimits.Archive)
	}
	if err != nil {
		return nil, err
	}
	p, err := packages.ParseNew(raw, packages.DefaultLimits)
	if err != nil {
		return nil, err
	}
	if p.Kind != packages.KindLanguagePack {
		return nil, fmt.Errorf("%s holds a %s, not a language pack", arg, p.Kind)
	}
	return p.LanguagePack()
}

// runI18nCheck is `hatamoto i18n check FILE.hmp|DIR`, an author tool: it
// lists what a language pack misses, has stale or carries extra against this
// core's English catalog, and exits 2 when there is any. It needs no database
// and no network, and it does not check the signature (install does).
func runI18nCheck(args []string, out io.Writer) error {
	pos, err := flagSet("i18n check", args, func(fs *flag.FlagSet) {})
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return errors.New("usage: hatamoto i18n check FILE.hmp|DIR")
	}
	lp, err := loadLanguagePack(pos[0])
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "%s (version %s, format %d)\n", lp.Tag, lp.Version, lp.Format)
	bad := false
	if lp.Public == nil {
		fmt.Fprintln(out, "public: not in this pack")
	} else {
		themeCat, err := i18n.ThemeCatalog(render.BuiltinStrings())
		if err != nil {
			return err
		}
		core := i18n.Public().CheckPack(lp.Public)
		var extra []string
		for _, id := range core.Extra {
			if _, ok := themeCat.Lookup(id); !ok {
				extra = append(extra, id)
			}
		}
		fmt.Fprintf(out, "public: %d of %d translated%s\n", core.Translated, core.Total, outdatedSuffix(core))
		printCheckLines(out, core, extra)
		bad = len(core.Missing)+len(core.Outdated)+len(extra) > 0
		covered := false
		for _, pe := range lp.Public.Entries {
			covered = covered || strings.HasPrefix(pe.ID, i18n.ThemeNamespace)
		}
		if !covered {
			fmt.Fprintln(out, "built-in theme: not covered")
		} else {
			th := themeCat.CheckPack(lp.Public)
			fmt.Fprintf(out, "built-in theme: %d of %d translated%s\n", th.Translated, th.Total, outdatedSuffix(th))
			printCheckLines(out, th, nil)
			bad = bad || len(th.Missing)+len(th.Outdated) > 0
		}
	}
	if lp.Admin != nil {
		bad = checkAdminScope(out, i18n.Admin(), lp.Admin) || bad
	}
	if bad {
		return exitError{2}
	}
	return nil
}

// checkAdminScope prints the admin block of i18n check and reports whether
// anything is missing, stale or extra. Against an empty catalog nothing is
// measured, and the line is the one cores before the admin catalog printed.
func checkAdminScope(out io.Writer, cat *i18n.Catalog, f *i18n.PackFile) bool {
	if cat.Len() == 0 {
		fmt.Fprintf(out, "admin: %d entries, not measured (core has no admin catalog yet)\n", len(f.Entries))
		return false
	}
	r := cat.CheckPack(f)
	fmt.Fprintf(out, "admin: %d of %d translated%s\n", r.Translated, r.Total, outdatedSuffix(r))
	printCheckLines(out, r, r.Extra)
	return len(r.Missing)+len(r.Outdated)+len(r.Extra) > 0
}

func outdatedSuffix(r *i18n.PackReport) string {
	if len(r.Outdated) == 0 {
		return ""
	}
	return fmt.Sprintf(", %d outdated", len(r.Outdated))
}

// printCheckLines prints the missing, stale and extra lines of r, each sorted
// by ID. extra replaces r.Extra (nil prints none).
func printCheckLines(out io.Writer, r *i18n.PackReport, extra []string) {
	for _, m := range r.Missing {
		if note := m.Note(); note != "" {
			fmt.Fprintf(out, "  missing  %s (%s)\n", m.ID, note)
		} else {
			fmt.Fprintf(out, "  missing  %s\n", m.ID)
		}
	}
	for _, id := range r.Outdated {
		fmt.Fprintf(out, "  stale    %s\n", id)
	}
	for _, id := range extra {
		fmt.Fprintf(out, "  extra    %s        (dropped at install)\n", id)
	}
}
