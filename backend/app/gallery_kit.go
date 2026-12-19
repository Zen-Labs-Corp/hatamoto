package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/gallery"
	"hatamoto.dev/core/internal/kit"
	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/siteconfig"
)

// runGalleryBuildKit applies one kit to a throwaway site and exports it into
// <out>/kits/<kit>/<version>/ for serving under /k/<kit>/. The kit is a registry kit@version or a
// local kit file. Like `gallery build`, a failed build is a recorded outcome with exit 1.
func runGalleryBuildKit(ctx context.Context, a galleryArgs, logger *slog.Logger, out io.Writer) error {
	fail := func(format string, v ...any) error {
		fmt.Fprintf(out, "gallery: "+format+"\n", v...)
		return exitError{1}
	}
	var fileRaw []byte
	if a.kitFile != "" {
		raw, err := readBounded(a.kitFile, packages.DefaultLimits.Archive)
		if err != nil {
			return fail("read kit: %v", err)
		}
		pkg, err := packages.ParseNew(raw, packages.DefaultLimits)
		if err != nil {
			return fail("%s: %v", a.kitFile, err)
		}
		if pkg.Kind != packages.KindKit {
			return fail("%s is a %s package, not a kit", a.kitFile, pkg.Kind)
		}
		fileRaw, a.theme, a.version = raw, pkg.Name, pkg.Version
	}
	ref := a.theme + "@" + a.version
	folder := galleryKitFolder(a.out)
	if prev, ok, err := folder.Existing(a.theme, a.version); err != nil {
		return fail("%v", err)
	} else if ok && prev.Status == gallery.StatusBuilt {
		fmt.Fprintf(out, "already built: %s (kits/%s/%s)\n", ref, a.theme, a.version)
		return nil
	}
	// The ledger lives in the caller's database, so it is opened before the environment is
	// pointed at the throwaway one.
	ledger, closeLedger, err := galleryLedger(ctx)
	if err != nil {
		return fail("%v", err)
	}
	defer closeLedger()
	coreVersion, _ := buildInfo()
	id, err := ledger.Start(ctx, gallery.KitLedgerKey(a.theme), a.version, coreVersion)
	if err != nil {
		return fail("record build in ledger: %v", err)
	}
	built := false

	ctx, cancel := context.WithTimeout(ctx, a.limits.Timeout)
	defer cancel()
	res, pages, err := renderKitGallery(ctx, a, fileRaw, folder, ledger, id, coreVersion, logger, out, &built)
	if err != nil && !built {
		in := gallery.BuildInput{
			Theme: a.theme, Version: a.version, CoreVersion: coreVersion, Folder: folder,
			Limits: a.limits, Ledger: ledger, LedgerID: id,
		}
		if rerr := gallery.RecordFailure(ctx, in, err); rerr != nil {
			fmt.Fprintf(out, "gallery: record failure: %v\n", rerr)
		}
	}
	if err != nil {
		return fail("%v", err)
	}
	exported := 0
	for _, k := range res.Kinds {
		if strings.HasPrefix(string(k.Kind), "page:") && k.OK {
			exported++
		}
	}
	fmt.Fprintf(out, "pages    %d/%d declared pages exported\n", exported, pages)
	if res.Status != gallery.StatusBuilt {
		return exitError{1}
	}
	return nil
}

// renderKitGallery applies the kit to the throwaway site and runs the build. fileRaw is the local
// kit package, nil for a registry kit. built is set once gallery.Build has taken over recording
// the outcome. The second result is the number of pages the kit declares.
func renderKitGallery(ctx context.Context, a galleryArgs, fileRaw []byte, folder gallery.Folder, ledger gallery.Ledger,
	id int64, coreVersion string, logger *slog.Logger, out io.Writer, built *bool) (gallery.Result, int, error) {
	_, closeEnv, err := openGalleryEnv(ctx, a.baseURL)
	if err != nil {
		return gallery.Result{}, 0, err
	}
	defer closeEnv()

	mgr, mdb, _, _, err := packageManager(ctx, logger, true)
	if err != nil {
		return gallery.Result{}, 0, err
	}
	defer mdb.Close()
	ctx = packages.WithActor(ctx, packages.Actor{Email: "cli"})
	if err := bootstrapKitSite(ctx, mdb, logger); err != nil {
		return gallery.Result{}, 0, err
	}
	d, comments, err := kitDeps(ctx, mgr, mdb, logger)
	if err != nil {
		return gallery.Result{}, 0, err
	}

	raw, src := fileRaw, packages.SourceDev
	if fileRaw == nil {
		src = packages.SourceRegistry
		if raw, err = mgr.FetchFromRegistry(ctx, packages.KindKit, a.theme); errors.Is(err, packages.ErrNotListed) {
			return gallery.Result{}, 0, fmt.Errorf("the registry has no kit %q", a.theme)
		} else if err != nil {
			return gallery.Result{}, 0, err
		}
	}
	p, origin, err := mgr.VerifyKit(ctx, raw, src)
	if err != nil {
		return gallery.Result{}, 0, err
	}
	if p.Name != a.theme || p.Version != a.version {
		return gallery.Result{}, 0, fmt.Errorf("the registry has kit %s %s, not %s: no other version can be built", p.Name, p.Version, a.version)
	}
	pl, err := kit.BuildPlan(ctx, d, p, kit.Options{Origin: origin})
	if err != nil {
		return gallery.Result{}, 0, err
	}
	if len(pl.Refusals) > 0 {
		return gallery.Result{}, 0, fmt.Errorf("kit %s was refused: %s", a.theme, strings.Join(pl.Refusals, "; "))
	}
	warnings := append([]string(nil), pl.Messages...)
	if pl.AgeConfirm.Requested {
		warnings = append(warnings, "age confirmation left off: the age gate would replace every page an anonymous visitor sees")
	}
	// The site is set up like a real one: theme, homepage, forms, comments and policy on.
	acc := kit.Accepts{
		ActivateTheme: true, Homepage: true, Comments: true, Policy: true, AgeConfirm: false,
		Forms: kitFormSlugs(pl), Extra: pickExtra(pl, a.grants, out),
	}
	res, err := kit.Apply(ctx, d, pl, acc, kitApplyOptions(mdb, logger, comments, a.theme))
	if err != nil {
		return gallery.Result{}, 0, fmt.Errorf("apply kit: %w", err)
	}
	warnings = append(warnings, res.Messages...)

	declared, err := kitPagePaths(ctx, mdb, logger, pl)
	if err != nil {
		return gallery.Result{}, 0, err
	}
	probes, reasons := gallery.KitProbes(declared)

	// The site is complete before server.New, so no server cache can hold a stale site.
	srv, sdb, err := newGalleryServer(ctx, logger)
	if err != nil {
		return gallery.Result{}, 0, err
	}
	defer sdb.Close()
	*built = true
	r, err := gallery.Build(ctx, gallery.BuildInput{
		Theme: a.theme, Version: a.version, CoreVersion: coreVersion,
		Source: srv.KitExportSource(ctx), Probes: probes, ProbeReasons: reasons,
		SeedWarnings: warnings, Folder: folder, Prefix: "/k/" + a.theme, RequireExported: true,
		Limits: a.limits, Ledger: ledger, LedgerID: id, Out: out,
	})
	return r, len(declared), err
}

// bootstrapKitSite makes the migrated, empty database a finished site: the server creates the
// site row and the owner at first boot, which a build never runs, and a site still in setup
// would not serve its pages.
func bootstrapKitSite(ctx context.Context, db *database.DB, logger *slog.Logger) error {
	if _, err := db.Pool().Exec(ctx, `INSERT INTO hatamoto_site_config (company_name) VALUES ('') ON CONFLICT (id) DO NOTHING`); err != nil {
		return fmt.Errorf("create site row: %w", err)
	}
	if _, err := auth.NewBootstrap(db).CreateFirstOwner(ctx, "Gallery", "owner@gallery.invalid", uuid.NewString()); err != nil {
		return fmt.Errorf("create owner: %w", err)
	}
	name, lang, tz := "Kit gallery", "en", "UTC"
	_, err := siteconfig.NewStore(db, logger).Update(ctx, siteconfig.UpdateInput{
		CompanyName: &name, Language: &lang, Timezone: &tz, SetupCompleted: true,
	})
	return err
}

// kitPagePaths finds the public path of every page the kit declares, the way the site routes it.
func kitPagePaths(ctx context.Context, db *database.DB, logger *slog.Logger, pl *kit.Plan) ([]gallery.KitPage, error) {
	sites := siteconfig.NewStore(db, logger)
	ents := entity.NewService(entity.NewPostgresSchemaRepository(db), entity.NewPostgresEntityRepository(db), logger)
	ents.URLRegistry().SetLocales(sites.LocaleSource())
	snap, err := ents.URLRegistry().Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	var pages []gallery.KitPage
	ids := map[string]*uuid.UUID{}
	for _, kp := range pl.Kit.Pages {
		schema := kp.Schema
		if schema == "" {
			schema = "page"
		}
		page := gallery.KitPage{Slug: kp.Slug, Name: kp.Name, Home: kp.Slug == pl.Homepage.Page}
		var parent *uuid.UUID
		var ancestors []string
		if kp.Parent != "" {
			parent, ancestors = ids[kp.Parent], []string{kp.Parent}
		}
		if kp.Parent != "" && parent == nil {
			pages = append(pages, page) // the parent page is missing: no path
			continue
		}
		e, err := ents.GetEntityByParentSlug(ctx, parent, kp.Slug, schema)
		switch {
		case errors.Is(err, entity.ErrEntityNotFound):
			// No path: KitProbes turns this into a failure that names the page.
		case err != nil:
			return nil, fmt.Errorf("find page %s: %w", kp.Slug, err)
		default:
			ids[kp.Slug] = &e.ID
			if e.Schema, err = ents.GetSchemaBySlug(ctx, schema); err != nil {
				return nil, fmt.Errorf("content type %q: %w", schema, err)
			}
			page.Path = snap.Public(snap.EntityPath(e, ancestors))
		}
		pages = append(pages, page)
	}
	return pages, nil
}
