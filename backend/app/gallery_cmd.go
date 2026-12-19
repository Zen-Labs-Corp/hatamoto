package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/pressly/goose/v3"

	"hatamoto.dev/core/internal/gallery"
	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/sdk"
)

const galleryUsageErr = "usage: hatamoto gallery build|build-kit|publish|list|gc (run `hatamoto help` for the flags)"

const galleryUsage = `  gallery build <theme>@<version> --package FILE --bundle PATH --out DIR [--base-url URL] [--timeout 120s] [--max-files 5000] [--max-bytes 50MB]
                                   render one theme over a seed bundle into <out>/demos/<theme>/<version>/ (needs ` + galleryPGEnv + `; see docs/THEME_GALLERY.md)
  gallery build-kit <kit>@<version>|FILE --out DIR [--grant P,P] [--base-url URL] [--timeout 300s] [--max-files 5000] [--max-bytes 50MB]
                                   apply one site kit to a throwaway site and export it into <out>/kits/<kit>/<version>/ for /k/<kit>/ (needs ` + galleryPGEnv + `; see docs/THEME_GALLERY.md)
  gallery publish <theme>@<version> --out DIR [--kit]
                                   point <out>/demos/<theme>/current at a built version (an older version is the rollback); --kit: <out>/kits/<kit>/current
  gallery list [--theme T] [--failed] [--limit N]
                                   list recorded builds (needs DATABASE_URL)
  gallery gc <theme> --out DIR [--keep 3] [--kit]
                                   remove failed and old versions, never the published one`

// defaultGalleryBaseURL is the placeholder origin of a build: the rebase pass rewrites it away, so
// it never reaches the folder.
const defaultGalleryBaseURL = "https://gallery.invalid"

type galleryArgs struct {
	sub         string
	theme       string // build, publish, gc, list --theme
	version     string
	pkg, bundle string
	out         string
	baseURL     string
	limits      gallery.Limits
	failed      bool
	listLimit   int
	keep        int
	kit         bool     // publish, gc: act on <out>/kits and the kit ledger key
	kitRef      string   // build-kit: registry kit name, with version
	kitFile     string   // build-kit: local kit package
	grants      []string // build-kit --grant
}

// parseGalleryRef splits <theme>@<version>. The folder store validates the characters.
func parseGalleryRef(s string) (theme, version string, err error) {
	theme, version, ok := strings.Cut(s, "@")
	if !ok || theme == "" || version == "" || strings.Contains(version, "@") {
		return "", "", fmt.Errorf("%q is not <theme>@<version>", s)
	}
	return theme, version, nil
}

// parseKitRef reads a registry reference <kit>@<version>. Anything else, such as a path or a
// name that is not a package name, is a local file; ./name@x.hmp names a file that has an @.
func parseKitRef(s string) (name, version string, ok bool) {
	name, version, ok = strings.Cut(s, "@")
	if !ok || version == "" || strings.ContainsAny(s, "/\\") || strings.Contains(version, "@") || !sdk.NamePattern.MatchString(name) {
		return "", "", false
	}
	return name, version, true
}

// parseGallerySize reads a byte count such as 50MB, 512K or 1048576.
func parseGallerySize(s string) (int64, error) {
	t := strings.ToUpper(strings.TrimSpace(s))
	mult := int64(1)
	for _, u := range []struct {
		suffix string
		mult   int64
	}{{"GB", 1 << 30}, {"MB", 1 << 20}, {"KB", 1 << 10}, {"G", 1 << 30}, {"M", 1 << 20}, {"K", 1 << 10}, {"B", 1}} {
		if strings.HasSuffix(t, u.suffix) {
			t, mult = strings.TrimSuffix(t, u.suffix), u.mult
			break
		}
	}
	n, err := strconv.ParseInt(strings.TrimSpace(t), 10, 64)
	if err != nil || n <= 0 || n > (1<<62)/mult {
		return 0, fmt.Errorf("%q is not a positive size", s)
	}
	return n * mult, nil
}

// parseGalleryArgs reads the arguments after "gallery".
func parseGalleryArgs(args []string) (galleryArgs, error) {
	a := galleryArgs{baseURL: defaultGalleryBaseURL, limits: gallery.DefaultLimits, keep: 3}
	if len(args) == 0 {
		return a, errors.New(galleryUsageErr)
	}
	a.sub = args[0]
	var maxBytes, grant string
	if a.sub == "build-kit" {
		a.limits.Timeout = 300 * time.Second
	}
	pos, err := flagSet("gallery "+a.sub, args[1:], func(fs *flag.FlagSet) {
		switch a.sub {
		case "build":
			fs.StringVar(&a.pkg, "package", "", "theme package (zip)")
			fs.StringVar(&a.bundle, "bundle", "", "seed.json or a directory holding one")
			fs.StringVar(&a.out, "out", "", "gallery root")
			fs.StringVar(&a.baseURL, "base-url", a.baseURL, "origin the throwaway site pretends to have")
			fs.DurationVar(&a.limits.Timeout, "timeout", a.limits.Timeout, "whole-build time limit")
			fs.IntVar(&a.limits.MaxFiles, "max-files", a.limits.MaxFiles, "file count limit")
			fs.StringVar(&maxBytes, "max-bytes", "", "total size limit, e.g. 50MB")
		case "build-kit":
			fs.StringVar(&a.out, "out", "", "gallery root")
			fs.StringVar(&a.baseURL, "base-url", a.baseURL, "origin the throwaway site pretends to have")
			fs.DurationVar(&a.limits.Timeout, "timeout", a.limits.Timeout, "whole-build time limit")
			fs.IntVar(&a.limits.MaxFiles, "max-files", a.limits.MaxFiles, "file count limit")
			fs.StringVar(&maxBytes, "max-bytes", "", "total size limit, e.g. 50MB")
			fs.StringVar(&grant, "grant", "", "permissions to grant beyond what the kit grants itself, as for kit apply")
		case "publish":
			fs.StringVar(&a.out, "out", "", "gallery root")
			fs.BoolVar(&a.kit, "kit", false, "publish a kit build")
		case "list":
			fs.StringVar(&a.theme, "theme", "", "only this theme")
			fs.BoolVar(&a.failed, "failed", false, "only failed builds")
			fs.IntVar(&a.listLimit, "limit", 0, "most rows to show (default 100)")
		case "gc":
			fs.StringVar(&a.out, "out", "", "gallery root")
			fs.IntVar(&a.keep, "keep", a.keep, "built versions to keep")
			fs.BoolVar(&a.kit, "kit", false, "clean a kit build folder")
		}
	})
	if err != nil {
		return a, errors.New(galleryUsageErr)
	}
	bad := func(format string, v ...any) (galleryArgs, error) {
		return a, fmt.Errorf("gallery %s: %s", a.sub, fmt.Sprintf(format, v...))
	}
	switch a.sub {
	case "build", "publish":
		if len(pos) != 1 {
			return bad("expected one <theme>@<version>")
		}
		if a.theme, a.version, err = parseGalleryRef(pos[0]); err != nil {
			return bad("%v", err)
		}
		if a.out == "" {
			return bad("--out is required")
		}
	case "build-kit":
		if len(pos) != 1 {
			return bad("expected one <kit>@<version> or kit file")
		}
		if name, version, ok := parseKitRef(pos[0]); ok {
			a.theme, a.version, a.kitRef = name, version, pos[0]
		} else {
			a.kitFile = pos[0]
		}
		a.grants = splitList(grant)
		if a.out == "" {
			return bad("--out is required")
		}
	case "gc":
		if len(pos) != 1 || strings.Contains(pos[0], "@") {
			return bad("expected one <theme>")
		}
		a.theme = pos[0]
		if a.out == "" {
			return bad("--out is required")
		}
		if a.keep < 1 {
			return bad("--keep must be at least 1")
		}
	case "list":
		if len(pos) != 0 {
			return a, errors.New(galleryUsageErr)
		}
		if a.listLimit < 0 {
			return bad("--limit must not be negative")
		}
	default:
		return a, errors.New(galleryUsageErr)
	}
	if a.sub != "build" && a.sub != "build-kit" {
		return a, nil
	}
	if a.sub == "build" && (a.pkg == "" || a.bundle == "") {
		return bad("--package and --bundle are required")
	}
	if u, err := url.Parse(a.baseURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return bad("--base-url must be an http(s) origin without a path")
	}
	a.baseURL = strings.TrimSuffix(a.baseURL, "/")
	if maxBytes != "" {
		if a.limits.MaxBytes, err = parseGallerySize(maxBytes); err != nil {
			return bad("--max-bytes: %v", err)
		}
	}
	if a.limits.Timeout <= 0 || a.limits.MaxFiles <= 0 {
		return bad("--timeout and --max-files must be positive")
	}
	return a, nil
}

// runGallery runs `hatamoto gallery ...`. Each invocation builds at most one theme, because
// server.New sets package globals.
func runGallery(ctx context.Context, args []string, logger *slog.Logger, out io.Writer) error {
	a, err := parseGalleryArgs(args)
	if err != nil {
		return err
	}
	switch a.sub {
	case "build":
		return runGalleryBuild(ctx, a, logger, out)
	case "build-kit":
		return runGalleryBuildKit(ctx, a, logger, out)
	case "publish":
		return runGalleryPublish(ctx, a, out)
	case "list":
		return runGalleryList(ctx, a, out)
	case "gc":
		return runGalleryGC(a, out)
	default:
		return errors.New(galleryUsageErr)
	}
}

func galleryFolder(out string) gallery.Folder {
	return gallery.Folder{Root: filepath.Join(out, "demos")}
}

// galleryKitFolder is where kit builds live. Kits have their own root because a kit and a theme
// can share a name.
func galleryKitFolder(out string) gallery.Folder {
	return gallery.Folder{Root: filepath.Join(out, "kits")}
}

// kitKeyLedger stamps publishes under the kit's ledger key while the folder keeps the kit name.
type kitKeyLedger struct{ gallery.Ledger }

func (l kitKeyLedger) Published(ctx context.Context, kit, version string, at time.Time) error {
	return l.Ledger.Published(ctx, gallery.KitLedgerKey(kit), version, at)
}

// galleryLedger returns the ledger on DATABASE_URL, or a no-op ledger when it is unset (CI,
// local runs). A database behind this binary's schema is refused, as `static export` does.
func galleryLedger(ctx context.Context) (gallery.Ledger, func(), error) {
	if os.Getenv("DATABASE_URL") == "" {
		return gallery.NopLedger{}, func() {}, nil
	}
	db, err := openDB(ctx)
	if err != nil {
		return nil, nil, err
	}
	pool, closeDirect, err := db.Direct().Pool(ctx, 2)
	if err != nil {
		db.Close()
		return nil, nil, err
	}
	var pending bool
	err = withProvider(pool, func(p *goose.Provider) error {
		var herr error
		pending, herr = p.HasPending(ctx)
		return herr
	})
	closeDirect()
	if err == nil && pending {
		err = errors.New("database schema is behind this binary: run `hatamoto migrate` first")
	}
	if err != nil {
		db.Close()
		return nil, nil, fmt.Errorf("check migrations: %w", err)
	}
	return gallery.NewPGLedger(db.Pool()), db.Close, nil
}

func runGalleryBuild(ctx context.Context, a galleryArgs, logger *slog.Logger, out io.Writer) error {
	ref := a.theme + "@" + a.version
	fail := func(format string, v ...any) error {
		fmt.Fprintf(out, "gallery: "+format+"\n", v...)
		return exitError{1}
	}
	raw, err := readBounded(a.pkg, packages.DefaultLimits.Archive)
	if err != nil {
		return fail("read package: %v", err)
	}
	pkg, err := packages.ParseNew(raw, packages.DefaultLimits)
	if err != nil {
		return fail("%s: %v", a.pkg, err)
	}
	if pkg.Kind != packages.KindTheme || pkg.Name != a.theme || pkg.Version != a.version {
		return fail("package is %s@%s, not %s", pkg.Name, pkg.Version, ref)
	}
	folder := galleryFolder(a.out)
	if prev, ok, err := folder.Existing(a.theme, a.version); err != nil {
		return fail("%v", err)
	} else if ok && prev.Status == gallery.StatusBuilt {
		fmt.Fprintf(out, "already built: %s (demos/%s/%s)\n", ref, a.theme, a.version)
		return nil
	}
	// The ledger lives in the caller's database, so it is opened before the environment is
	// pointed at the throwaway one.
	ledger, closeLedger, err := galleryLedger(ctx)
	if err != nil {
		return fail("%v", err)
	}
	defer closeLedger()
	version, _ := buildInfo()
	id, err := ledger.Start(ctx, a.theme, a.version, version)
	if err != nil {
		return fail("record build in ledger: %v", err)
	}
	built := false

	ctx, cancel := context.WithTimeout(ctx, a.limits.Timeout)
	defer cancel()
	res, err := renderGallery(ctx, a, pkg, raw, folder, ledger, id, version, logger, out, &built)
	if err != nil && !built {
		// Build records its own outcome; a failure before it ran is recorded here, with its reason.
		in := gallery.BuildInput{
			Theme: a.theme, Version: a.version, CoreVersion: version, Folder: folder,
			Limits: a.limits, Ledger: ledger, LedgerID: id,
		}
		if rerr := gallery.RecordFailure(ctx, in, err); rerr != nil {
			fmt.Fprintf(out, "gallery: record failure: %v\n", rerr)
		}
	}
	if err != nil {
		return fail("%v", err)
	}
	if res.Status != gallery.StatusBuilt {
		return exitError{1}
	}
	return nil
}

// renderGallery seeds the throwaway site and runs the build. built is set once gallery.Build has
// taken over recording the outcome.
func renderGallery(ctx context.Context, a galleryArgs, pkg *packages.Package, raw []byte, folder gallery.Folder,
	ledger gallery.Ledger, id int64, coreVersion string, logger *slog.Logger, out io.Writer, built *bool) (gallery.Result, error) {
	env, closeEnv, err := openGalleryEnv(ctx, a.baseURL)
	if err != nil {
		return gallery.Result{}, err
	}
	defer closeEnv()

	seed, err := gallery.LoadSeed(a.bundle)
	if err != nil {
		return gallery.Result{}, fmt.Errorf("load bundle: %w", err)
	}
	mgr, mdb, _, _, err := packageManager(ctx, logger, true)
	if err != nil {
		return gallery.Result{}, err
	}
	defer mdb.Close()
	if _, err := installTheme(ctx, mgr, raw); err != nil {
		return gallery.Result{}, err
	}
	target, err := gallery.NewServiceTarget(ctx, mdb, mgr, a.theme, filepath.Join(env.tmp, "media"), logger)
	if err != nil {
		return gallery.Result{}, err
	}
	seeded, err := gallery.ApplySeed(ctx, seed, target, time.Now())
	if err != nil {
		return gallery.Result{}, fmt.Errorf("seed the site: %w", err)
	}

	// Seeding finished before server.New, so no server cache can hold a stale site.
	srv, sdb, err := newGalleryServer(ctx, logger)
	if err != nil {
		return gallery.Result{}, err
	}
	defer sdb.Close()
	kinds, err := gallery.DeclaredKinds(pkg.FS())
	if err != nil {
		return gallery.Result{}, fmt.Errorf("read page kinds: %w", err)
	}
	probes, reasons := gallery.Probes(kinds, seeded)
	*built = true
	return gallery.Build(ctx, gallery.BuildInput{
		Theme: a.theme, Version: a.version, CoreVersion: coreVersion,
		Source: srv.ExportSource(ctx), Kinds: kinds, Probes: probes, ProbeReasons: reasons,
		SeedWarnings: seeded.Warnings, Package: pkg.FS(), Folder: folder, Prefix: "/t/" + a.theme,
		Limits: a.limits, Ledger: ledger, LedgerID: id, Out: out,
	})
}

func runGalleryPublish(ctx context.Context, a galleryArgs, out io.Writer) error {
	// The ledger is opened first: a database behind this binary must fail before current moves.
	ledger, closeLedger, err := galleryLedger(ctx)
	if err != nil {
		return err
	}
	defer closeLedger()
	if a.kit {
		return publishGallery(ctx, galleryKitFolder(a.out), kitKeyLedger{ledger}, a.theme, a.version, out)
	}
	return publishGallery(ctx, galleryFolder(a.out), ledger, a.theme, a.version, out)
}

// publishGallery moves current, then records it. A version with no ledger row (built elsewhere)
// is published all the same; the ledger step is then only a warning, because current has moved.
func publishGallery(ctx context.Context, folder gallery.Folder, ledger gallery.Ledger, theme, version string, out io.Writer) error {
	if err := folder.Publish(theme, version); err != nil {
		fmt.Fprintf(out, "gallery: %v\n", err)
		return exitError{1}
	}
	if err := folder.WriteIndex(theme); err != nil {
		return fmt.Errorf("write index: %w", err)
	}
	fmt.Fprintf(out, "published %s@%s: current -> %s\n", theme, version, version)
	switch err := ledger.Published(ctx, theme, version, time.Now().UTC()); {
	case errors.Is(err, gallery.ErrNoBuiltRow):
		fmt.Fprintf(out, "warning: %s@%s has no built row in the ledger; the ledger was not updated\n", theme, version)
	case err != nil:
		return fmt.Errorf("current was moved, but recording it in the ledger failed: %w", err)
	}
	return nil
}

func runGalleryList(ctx context.Context, a galleryArgs, out io.Writer) error {
	if os.Getenv("DATABASE_URL") == "" {
		return errors.New("gallery list reads the ledger: DATABASE_URL is required")
	}
	ledger, closeLedger, err := galleryLedger(ctx)
	if err != nil {
		return err
	}
	defer closeLedger()
	rows, err := ledger.List(ctx, gallery.ListFilter{Theme: a.theme, FailedOnly: a.failed, Limit: a.listLimit})
	if err != nil {
		return fmt.Errorf("list builds: %w", err)
	}
	for _, r := range rows {
		reason := ""
		if len(r.Reasons) > 0 {
			reason = r.Reasons[0]
		}
		fmt.Fprintf(out, "%s@%s  %s  %s\n", r.Theme, r.Version, r.Status, reason)
	}
	return nil
}

func runGalleryGC(a galleryArgs, out io.Writer) error {
	folder := galleryFolder(a.out)
	if a.kit {
		folder = galleryKitFolder(a.out)
	}
	removed, err := folder.GC(a.theme, a.keep)
	if err != nil {
		fmt.Fprintf(out, "gallery: %v\n", err)
		return exitError{1}
	}
	for _, name := range removed {
		fmt.Fprintf(out, "removed %s/%s\n", a.theme, name)
	}
	if len(removed) == 0 {
		fmt.Fprintln(out, "nothing to remove")
	}
	return nil
}
