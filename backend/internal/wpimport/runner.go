package wpimport

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/seo"
)

// Options configures a run.
type Options struct {
	// SourceRef identifies the source site; it scopes the id map. Set from the Dump when empty.
	SourceRef string
	// Actor is recorded as the creator of imported rows (nil: none).
	Actor *uuid.UUID
	// AllowPrivate lets media be fetched from a private-network site. It turns
	// the SSRF guard off for everything the source names: set it only from an
	// operator's own command line. Never bind it from request data and never
	// restore it from a stored run's options.
	AllowPrivate bool
	// FormFiles are the spooled form export files to import. Memory only:
	// never put it in Stored.
	FormFiles []string
	// FormEntries also copies the entries of the forms that offer them.
	FormEntries bool
	// NoForms skips the forms step.
	NoForms bool
	// Client downloads media; built from the site URL when nil (WXR).
	Client *Client
	// MediaConcurrency bounds parallel downloads; 0 means 4.
	MediaConcurrency int
	// KeepPermalinks sets the post and page URL patterns to the WordPress
	// structure. Default true (set NoPermalinks to disable).
	NoPermalinks bool
	// WorkDir holds temporary downloads; empty uses the system temp dir.
	WorkDir string
	// Progress receives one line per step.
	Progress func(phase, msg string)
	// Purge clears rendered-page and sitemap caches after the import. The CLI is a
	// separate process and cannot reach the server's caches: it leaves this nil.
	Purge func(ctx context.Context)
	// Audit checks every old URL against the new site; nil skips it.
	Audit Prober
	// KeepEdited leaves entities alone that were edited in Hatamoto after the
	// last import. By default a re-run overwrites them and lists them in the
	// result.
	KeepEdited bool
	// RestoreDeleted creates again the imported items and redirects the owner
	// deleted in Hatamoto after an earlier run. By default a re-run leaves them
	// deleted and lists them in the result (KeptDeleted).
	RestoreDeleted bool
	// SkipMedia imports no files: the library is skipped and images and
	// attachments inside bodies are removed or unlinked, as for a file that
	// cannot be fetched (no wp-content URL is left behind).
	SkipMedia bool
	// NoSEOLive skips reading the global SEO settings from the live site; the
	// zero value reads it.
	NoSEOLive bool
	// NoDesignLive skips reading the live homepage and its stylesheets for the
	// design profile; the zero value reads them. Runner-only: not stored.
	NoDesignLive bool
	// AdminPath is the site's admin address; imported robots.txt lines naming
	// it are dropped. Empty skips that check.
	AdminPath string
	// SEOFile is an uploaded settings export. Memory only: never put it in Stored.
	SEOFile *SEOFile
	// RedirectsFile is an uploaded redirect export. Memory only: never put it in Stored.
	RedirectsFile *RedirectsFile
	// NoProbeRedirects skips asking the old site about unresolved internal links.
	NoProbeRedirects bool
	// Options are written to the run (no secrets) so --resume can reuse them.
	Stored map[string]any
}

// ItemError is one thing that failed, with the reason.
type ItemError struct {
	Kind  string `json:"kind"`
	ID    string `json:"id,omitempty"`
	Title string `json:"title,omitempty"`
	Err   string `json:"error"`
	// Unreachable: the old site did not answer (see mediaError).
	Unreachable bool `json:"unreachable,omitzero"`
}

// Result is what a run did.
type Result struct {
	RunID uuid.UUID `json:"run_id"`

	Created int `json:"created"`
	Updated int `json:"updated"`
	Failed  int `json:"failed"`

	Terms         int `json:"terms"`
	Authors       int `json:"authors"`
	MediaImported int `json:"media_imported"`
	MediaReused   int `json:"media_reused"`
	MediaFailed   int `json:"media_failed"`
	// MediaRetried counts media files a later "Retry failed media" imported.
	MediaRetried int `json:"media_retried,omitzero"`
	Menus        int `json:"menus"`
	Redirects    int `json:"redirects"`

	MediaRewritten int      `json:"media_rewritten"`
	LinksRewritten int      `json:"links_rewritten"`
	Unresolved     []string `json:"unresolved,omitempty"`
	// WPContentLeft lists wp-content URLs still present in imported content;
	// the importer's promise is that it is empty.
	WPContentLeft []string `json:"wp_content_left,omitempty"`
	// WPContentLeftIn is the same list with the title of each item, for the
	// report (nil for runs stored before it existed).
	WPContentLeftIn []LeftURL `json:"wp_content_left_in,omitempty"`

	// SiteMode is how the target was treated: "empty" or "existing".
	SiteMode SiteMode `json:"site_mode"`
	// URLConflicts are old URLs that could not be redirected because a live
	// page, a redirect of the owner or the server itself already answers there.
	URLConflicts []URLConflict `json:"url_conflicts,omitempty"`
	// RedirectsRemoved counts redirects of an earlier run that are no longer needed.
	RedirectsRemoved int `json:"redirects_removed,omitzero"`
	// OverwrittenEdits and KeptEdits list entities edited in Hatamoto since the
	// last import, which a re-run overwrote or (with KeepEdited) left alone.
	OverwrittenEdits []string `json:"overwritten_edits,omitempty"`
	KeptEdits        []string `json:"kept_edits,omitempty"`
	// KeptSettings lists the site settings changed here since the import last
	// wrote them, which a re-sync left alone (see KindSetting).
	KeptSettings []KeptSetting `json:"kept_settings,omitempty"`
	// KeptDeleted lists the items and redirects an earlier run imported and the
	// owner deleted since, left out (without RestoreDeleted).
	KeptDeleted []string `json:"kept_deleted,omitempty"`
	// GoneAtSource lists published items of an earlier run that this source no
	// longer has: deleted or unpublished in WordPress, still live here.
	GoneAtSource []string `json:"gone_at_source,omitempty"`

	Audit    *AuditResult `json:"audit,omitempty"`
	Errors   []ItemError  `json:"errors,omitempty"`
	Warnings []string     `json:"warnings,omitempty"`
	Report   *Report      `json:"report,omitempty"`
	// SEO is what the global SEO settings step applied or would change.
	SEO *SEOResult `json:"seo,omitempty"`
	// Analytics names the tracking tags of the old site; nil when it had none
	// (and for runs stored before it existed).
	Analytics *AnalyticsResult `json:"analytics,omitempty"`
	// Comments is what the comments step did; nil when the source had none
	// (and for runs stored before comments were imported).
	Comments *CommentsResult `json:"comments,omitempty"`
	// ACF and Forms are the custom field and Contact Form 7 results; nil when
	// the source had none (and for runs stored before they were imported).
	ACF   *ACFResult   `json:"acf,omitempty"`
	Forms *FormsResult `json:"forms,omitempty"`
	// Design is the look of the old site; nil when nothing was found (and for
	// runs stored before it was read).
	Design *DesignResult `json:"design,omitempty"`
	// Divi is what the Divi layout conversion did; nil when no body held Divi
	// shortcodes (and for runs stored before it existed).
	Divi *DiviResult `json:"divi,omitempty"`
	// Builders is what the page-builder layouts became; nil when no page had one.
	Builders *BuilderResult `json:"builders,omitempty"`
	// MenuReport is where each imported menu went and what was left out of it;
	// nil when the source had no menus (and for runs stored before it existed).
	MenuReport *MenuResult `json:"menu_report,omitempty"`
	// RedirectRules is what the redirect rules step did; nil when there was no
	// rule (and for runs stored before it existed).
	RedirectRules *RedirectRulesResult `json:"redirect_rules,omitempty"`
	// DeviceRows lists the pages with rows shown on one device only; nil when
	// no page had any.
	DeviceRows *DeviceRowsResult `json:"device_rows,omitempty"`
	// RunNumber counts the runs of this source that are not plain scans, up to
	// and including this one.
	RunNumber int `json:"run_number,omitzero"`
}

type entInfo struct {
	item    *Item
	ent     *entity.Entity
	newPath string
	body    entity.ImportItem
	created bool // this run created the entity: its relation write is part of "new"
}

// URLConflict is an old URL the importer left alone, with the reason.
type URLConflict struct {
	URL    string `json:"url"`
	Target string `json:"target,omitempty"` // where the imported item lives
	Reason string `json:"reason"`
}

// Runner writes a Dump into Hatamoto.
type Runner struct {
	d    *Deps
	st   *Store
	opts Options
	dump *Dump
	// state is the target site before the import; mode follows from it.
	state *SiteState
	run   *Run
	res   *Result

	client *Client
	media  *mediaRegistry
	// mediaByID is the source media by attachment id, for WPBakery images; the
	// Rewriter maps their source URLs to the imported files.
	mediaByID map[string]Media
	// mediaMu serialises the identical-bytes check and upload; hashes caches the result.
	mediaMu sync.Mutex
	hashes  map[string]*media.Media

	hosts    map[string]bool
	siteHost string
	// seoImages are the SEO images (organization logo, default share image)
	// that live in the old site's media library: the SEO step runs before the
	// media step, so they are set once the library is imported.
	seoImages []seoImage
	authorIDs map[string]uuid.UUID
	termIDs   map[string]uuid.UUID
	schemaOf  map[string]string // post type -> schema slug
	// kinds maps a custom taxonomy to the term kind that keeps its WordPress
	// archive address (taxonomyKinds); one missing here is named after itself.
	kinds map[string]string
	// pubSlugs is, per schema, the slugs published items hold in WordPress and
	// the source id that holds each; built on first use by itemSlug.
	pubSlugs map[string]map[string]string
	// prior is the source ids an earlier run imported (a re-sync); itemSlug
	// leaves their slugs to the old rule so a re-sync renames nothing.
	prior map[string]uuid.UUID
	// deleted is the source ids left out this run because the owner deleted
	// them; orphans counts items imported without their deleted parent.
	deleted map[string]bool
	// deletedPaths holds the old URLs of those items: a redirect the owner kept
	// for one is not pruned as stale.
	deletedPaths  map[string]bool
	orphans       int
	menuDeleted   int // menu items left out for a deleted page
	infos         map[string]*entInfo
	byID          map[uuid.UUID]*entity.Entity
	oldPaths      map[string]*entInfo // normalised old path -> info
	children      map[string][]string // parent id -> child slugs (slugOffServerPaths)
	termPaths     map[string]string   // old term/author path -> new path
	hiddenAuthors map[string]string   // old author path of a non-public person -> person name
	schemas       map[string]*entity.EntitySchema
	// acf is the ACF fields mapped per post type, set by the schemas step.
	acf map[string][]acfMapped
	// relIDs maps source post ids to entity ids from the id map, for related
	// items outside this run's selection; loaded on first use.
	relIDs map[string]uuid.UUID
	// formSlugs maps a form key ("cf7:7", "gf:3") to the slug of the imported
	// form, for the shortcodes in bodies; Contact Form 7 also by bare id and hash.
	formSlugs map[string]string
	// ninjaUnbound counts Ninja Forms exports without a form id that could not
	// be matched to a shortcode.
	ninjaUnbound int
	// mem is the id map kept in memory when there is no store (tests).
	mem map[string]map[string]uuid.UUID
	// edited holds the ids edited since the last import (importContent).
	edited map[string]bool
	// chosenTerms and changedRedirects are the owner's changes around imported
	// items since the last import (loadOwnerChoices).
	chosenTerms      map[string][]uuid.UUID
	changedRedirects map[string]bool
	// adoptedHome is the id of the front page that took over the untouched
	// starter home page (adoptStarterHome); it counts as created.
	adoptedHome string
	// renamed lists the items saved under a numbered slug because their own
	// slug was taken (runBatch), for one warning at the end of the content step.
	renamed []string
	// acfWarns counts the ACF value warnings, which are capped.
	acfWarns int
	// heldPaths maps the path of every active redirect rule to its raw target;
	// a page at such a path is imported as a draft (prepareRedirectRules).
	heldPaths map[string]string
	// keptDrafts maps the id of a page forced to draft to its held path.
	keptDrafts map[string]string
	// keptStatus is the status each kept draft had before it was held.
	keptStatus map[string]entity.EntityStatus
	// attachPages maps the old attachment page path of each library file to
	// its source id; attachLinked holds the ones the content links to, with the
	// imported file each now points at (attachmentFile).
	attachPages  map[string]string
	attachLinked map[string]attachTarget
	// unresolvedLinks/unresolvedOrder are the internal link paths that resolved
	// to nothing (rewriteLinks); the probe step asks the old site about them.
	unresolvedLinks map[string]string
	unresolvedOrder []string
	// probe overrides defaultProbeLimits (zero value: defaults); tests set it.
	probe probeLimits
	// writeRule overrides upsertRule for the probe (tests); nil uses upsertRule.
	writeRule func(ctx context.Context, rule RedirectRule, source, target string) (string, error)
	// live caches livePaths for the rules step.
	live map[string]uuid.UUID
	// slash is the site's trailing-slash setting, read by loadSlash before
	// redirects are written: their targets on this site use the public form.
	slash bool
	// slashRead is true once builder layouts have read slash (they are built
	// before the redirects step).
	slashRead bool
	// titleSet is the SEO settings after the SEO step, read once for the
	// default titles (titleDefaults), with the site name.
	titleSet      seo.Settings
	titleSiteName string
	titleSetOnce  sync.Once
	// settingPrints are the fingerprints of the site settings earlier runs of
	// this source left in place, by setting key; firstImport is true when no
	// other run of the source completed. Both are set by loadSettingPrints; a
	// nil map lets every setting be written (tests that run one phase).
	settingPrints map[string]string
	// ledgerBroken is set once a ledger write failed and the run was marked not undoable.
	ledgerBroken atomic.Bool
	// preVersion is the entity version per import key before this run first wrote it.
	preVersion map[string]int
	// adoptedHomeVersion is the version of the starter home page before the import took it over.
	adoptedHomeVersion int
	firstImport        bool
}

// NewRunner prepares a run over dump.
func NewRunner(d *Deps, st *Store, dump *Dump, opts Options) (*Runner, error) {
	if opts.MediaConcurrency <= 0 {
		opts.MediaConcurrency = 4
	}
	if opts.Progress == nil {
		opts.Progress = func(string, string) {}
	}
	if opts.WorkDir == "" {
		opts.WorkDir = os.TempDir()
	}
	var setAside string
	if opts.RedirectsFile == nil && dump.SiteRedirects != nil {
		// Rules read from the Redirection plugin over REST; a file given to
		// the run replaces them.
		opts.RedirectsFile = dump.SiteRedirects
		if opts.SEOFile != nil && opts.SEOFile.Redirects != nil && len(opts.SEOFile.Redirects.Rules) > 0 {
			setAside = fmt.Sprintf("The %d redirections in the Rank Math settings file were not imported: the Redirection plugin's rules on the old site were used. Add the settings file as the redirects file to import those instead.", len(opts.SEOFile.Redirects.Rules))
		}
	}
	if opts.RedirectsFile == nil && opts.SEOFile != nil && opts.SEOFile.Redirects != nil {
		// A Rank Math settings export carries the redirections: one file is enough.
		opts.RedirectsFile = opts.SEOFile.Redirects
	}
	r := &Runner{d: d, st: st, opts: opts, dump: dump, media: newMediaRegistry(), hashes: map[string]*media.Media{}, res: &Result{},
		hosts: map[string]bool{}, authorIDs: map[string]uuid.UUID{}, termIDs: map[string]uuid.UUID{},
		schemaOf: map[string]string{}, infos: map[string]*entInfo{}, byID: map[uuid.UUID]*entity.Entity{},
		oldPaths: map[string]*entInfo{}, termPaths: map[string]string{}, hiddenAuthors: map[string]string{}, schemas: map[string]*entity.EntitySchema{}}
	r.mediaByID = MediaByID(dump.Media)
	r.kinds = taxonomyKinds(dump)
	r.attachPages = attachmentPages(dump.Media)
	if setAside != "" {
		r.res.Warnings = append(r.res.Warnings, setAside)
	}
	u, err := url.Parse(dump.Site.URL)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("the source has no usable site URL (%q)", dump.Site.URL)
	}
	r.siteHost = strings.ToLower(u.Hostname())
	r.hosts[r.siteHost] = true
	r.hosts[strings.TrimPrefix(r.siteHost, "www.")] = true
	r.hosts["www."+strings.TrimPrefix(r.siteHost, "www.")] = true
	r.client = opts.Client
	if r.client == nil {
		r.client, err = NewClient(ClientOptions{URL: dump.Site.URL, AllowPrivate: opts.AllowPrivate})
		if err != nil {
			return nil, err
		}
	}
	return r, nil
}

func (r *Runner) say(phase, format string, a ...any) {
	r.opts.Progress(phase, fmt.Sprintf(format, a...))
}

func (r *Runner) phase(ctx context.Context, name string) {
	_ = r.st.SetPhase(ctx, r.run.ID, name)
	r.say(name, "start")
}

// Run imports the dump. resume names an earlier run to continue (its map rows
// are reused, so finished work is not repeated); uuid.Nil starts a new one.
func (r *Runner) Run(ctx context.Context, resume uuid.UUID) (res *Result, err error) {
	if resume != uuid.Nil {
		if r.run, err = r.st.GetRun(ctx, resume); err != nil {
			return nil, err
		}
		if r.run.SourceRef != r.st.ref {
			return nil, fmt.Errorf("run %s belongs to %s, not %s", r.run.ID, r.run.SourceRef, r.st.ref)
		}
		if err = r.st.ResumeRun(ctx, resume); err != nil {
			return nil, err
		}
	} else if r.run, err = r.st.StartRun(ctx, RunRunning, r.opts.Stored); err != nil {
		return nil, err
	}
	r.res.RunID = r.run.ID
	if n, nerr := r.st.RunNumber(ctx, r.run.ID); nerr != nil {
		r.res.Warnings = append(r.res.Warnings, fmt.Sprintf("run number unavailable: %v", nerr))
	} else {
		r.res.RunNumber = n
	}
	r.res.Warnings = append(r.res.Warnings, r.dump.Warnings...)
	r.paletteLive(ctx)
	r.res.Report = Scan(r.dump, r.st.ref)
	if line := r.res.Report.Shop; line != "" {
		r.res.Warnings = append(r.res.Warnings, line)
	}
	defer func() {
		status := RunCompleted
		if err != nil {
			status = RunFailed
		}
		if ferr := r.st.FinishRun(context.WithoutCancel(ctx), r.run.ID, status, r.res, err); ferr != nil && err == nil {
			err = ferr
		}
		res = r.res
	}()

	if r.state, err = InspectSite(ctx, r.d.DB.Pool(), r.keyPrefix()); err != nil {
		return r.res, err
	}
	r.res.SiteMode = r.state.Mode
	r.res.Report.ApplySiteState(r.state)
	if r.state.Mode == ModeEmpty {
		if err = r.loadSettingPrints(ctx); err != nil {
			return r.res, err
		}
	}
	r.say("inspect", "target site is %s (%d existing items, %d starter)", r.state.Mode, r.state.Existing, r.state.Starter)
	r.res.Warnings = append(r.res.Warnings, fileWarnings(r.dump)...)
	r.postsPageLive(ctx)

	steps := []struct {
		name string
		fn   func(context.Context) error
	}{
		{"settings", r.importSettings},
		{"schemas", r.schemasStep},
		{"seo", r.importSEO},
		{"media", r.mediaStep},
		{"design", r.importDesign},
		{"authors", r.importAuthors},
		{"terms", r.importTerms},
		{"redirect-rules-prep", r.prepareRedirectRules},
		{"content", r.contentStep},
		{"links", r.linksStep},
		{"layout-parts", r.importDiviParts},
		{"menus", r.importMenus},
		{"redirects", r.importRedirects},
		{"redirect-rules", r.importRedirectRules},
		{"redirect-probe", r.probeRedirects},
		{"finish", r.finish},
	}
	for _, s := range steps {
		if err = ctx.Err(); err != nil {
			return r.res, err
		}
		r.phase(ctx, s.name)
		if err = s.fn(ctx); err != nil {
			return r.res, fmt.Errorf("%s: %w", s.name, err)
		}
	}
	if r.opts.Audit != nil {
		r.phase(ctx, "audit")
		r.res.Audit = Audit(ctx, r.dump.Site.URL, r.dump.OldURLs, r.opts.Audit)
		r.res.Audit.hideAuthors(r.hiddenAuthors)
		r.res.Audit.explainHiddenTypes(r.dump.HiddenTypeURLs)
		r.res.Audit.explainShopPages(shopPaths(r.dump))
		r.res.Audit.leaveOut(r.dump.LeftOutURLs)
		for _, c := range r.res.URLConflicts {
			r.res.Audit.Unresolved = append(r.res.Audit.Unresolved, AuditFailure{URL: c.URL, Status: 200, Reason: c.Reason})
		}
		r.say("audit", "%d URLs checked: %d ok, %d redirected, %d failed, %d author pages hidden until their people are public, %d form plugin records left out",
			r.res.Audit.Checked, r.res.Audit.OK, r.res.Audit.Redirected, len(r.res.Audit.Failures), len(r.res.Audit.Hidden), len(r.res.Audit.LeftOut))
	}
	return r.res, nil
}

// mediaStep imports the media library, then the SEO images that live in it.
func (r *Runner) mediaStep(ctx context.Context) error {
	r.importMedia(ctx)
	r.importSEOImages(ctx)
	return nil
}

// schema returns a schema by slug, cached.
func (r *Runner) schema(ctx context.Context, slug string) (*entity.EntitySchema, error) {
	if s, ok := r.schemas[slug]; ok {
		return s, nil
	}
	s, err := r.d.Entities.GetSchemaBySlug(ctx, slug)
	if err != nil {
		return nil, err
	}
	r.schemas[slug] = s
	return s, nil
}

func isBuiltinGone(err error) bool { return errors.Is(err, entity.ErrSchemaNotFound) }

// mediaURL returns the imported public URL for an old-site URL, "" when not importable.
func (r *Runner) mediaURL(ctx context.Context, raw string) string {
	u, err := url.Parse(raw)
	if err != nil || raw == "" {
		return ""
	}
	if got, ok := r.resolveMedia(ctx)(u); ok {
		return got
	}
	return ""
}
