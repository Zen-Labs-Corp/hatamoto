package platformimport

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sync"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/wpimport"
)

// Options configures a run.
type Options struct {
	// Actor is recorded as the creator of imported rows (nil: none).
	Actor *uuid.UUID
	// AuthorID credits every post of an export that names no authors; AuthorName
	// is the fallback by name when no person is picked.
	AuthorID   *uuid.UUID
	AuthorName string
	// Drafts also imports posts that are drafts in the source.
	Drafts bool
	// OverwriteEdited replaces entities the owner edited after their last
	// import. By default they are left as they are.
	OverwriteEdited bool
	// SkipMedia rehosts no images: bodies keep the original addresses.
	SkipMedia bool
	// AllowPrivate lets images be fetched from a private network. Set it only
	// from an operator's own command line (or a test); never bind it from
	// request data.
	AllowPrivate bool
	// SchemaSlug is the content type feed items are imported into; empty is "post".
	SchemaSlug string
	// FieldMap maps a FeedField key to a top-level attribute of SchemaSlug's type.
	FieldMap map[string]string
	// CopyAudio copies mapped audio into the media library; false keeps the addresses.
	CopyAudio bool
	// Client downloads images; tests only. nil builds a safefetch client.
	Client *http.Client
	// MediaConcurrency bounds parallel downloads; 0 means 4.
	MediaConcurrency int
	// WorkDir holds temporary downloads; empty uses the system temp dir.
	WorkDir string
	// Audit checks every old URL against the new site; nil skips it.
	Audit wpimport.Prober
	// Progress receives one line per step.
	Progress func(phase, msg string)
	// Purge clears rendered-page and sitemap caches after the import.
	Purge func(ctx context.Context)
	// Stored is written to the run (no secrets) so a resume can reuse it.
	Stored any
}

// FailedImage is an image that could not be rehosted; its original address
// stays in the content.
type FailedImage struct {
	URL string `json:"url"`
	Err string `json:"error"`
}

// Result is what a run did.
type Result struct {
	RunID  uuid.UUID `json:"run_id"`
	Report *Report   `json:"report,omitzero"`

	Created int `json:"created"`
	Updated int `json:"updated"`
	Failed  int `json:"failed"`
	Skipped int `json:"skipped"`
	// KeptEdits lists entities edited in Hatamoto since their last import,
	// left alone by this run.
	KeptEdits []string `json:"kept_edits,omitzero"`
	Authors   int      `json:"authors"`
	Terms     int      `json:"terms"`

	MediaImported int           `json:"media_imported"`
	MediaReused   int           `json:"media_reused,omitzero"`
	MediaFailed   []FailedImage `json:"media_failed,omitzero"`

	// Schema is the content type a feed was imported into (omitted for posts).
	Schema string `json:"schema,omitzero"`
	// AudioCopied counts audio files now in the media library.
	AudioCopied int `json:"audio_copied,omitzero"`
	// AudioLinked lists audio kept at its original address, with the reason.
	AudioLinked []FailedImage `json:"audio_linked,omitzero"`
	// Unmapped lists the labels of feed fields present but not imported.
	Unmapped []string `json:"unmapped,omitzero"`

	Redirects        int                    `json:"redirects"`
	RedirectsRemoved int                    `json:"redirects_removed,omitzero"`
	URLConflicts     []wpimport.URLConflict `json:"url_conflicts,omitzero"`
	Audit            *wpimport.AuditResult  `json:"audit,omitzero"`

	Errors   []wpimport.ItemError `json:"errors,omitzero"`
	Warnings []string             `json:"warnings,omitzero"`
}

// Runner writes an Export into Hatamoto.
type Runner struct {
	d    *wpimport.Deps
	st   *wpimport.Store
	exp  *Export
	opts Options
	run  *wpimport.Run
	res  *Result

	authorIDs map[string]uuid.UUID // author id -> person id
	termIDs   map[string]uuid.UUID // tag id -> term id
	// auditPaths are the old addresses the audit phase checks.
	auditPaths []string
	ents       map[string]*entity.Entity
	schemas    map[string]*entity.EntitySchema
	// props (attribute name -> JSON type of the chosen content type) and
	// fieldMap (the valid feed field -> attribute pairs) are set by
	// prepareMapping; props is nil when no type was chosen.
	props    map[string]string
	fieldMap map[string]string

	// mediaURLs maps a source image address to its media URL; mediaMu
	// serialises the identical-bytes check and upload (media.go).
	mediaURLs map[string]string
	mediaMu   sync.Mutex
	hashes    map[string]*media.Media
}

// NewRunner prepares a run over exp.
func NewRunner(d *wpimport.Deps, st *wpimport.Store, exp *Export, o Options) (*Runner, error) {
	if exp == nil || !Valid(exp.Source) {
		return nil, errors.New("platformimport: the export has no known source")
	}
	if o.MediaConcurrency <= 0 {
		o.MediaConcurrency = 4
	}
	if o.Progress == nil {
		o.Progress = func(string, string) {}
	}
	if o.WorkDir == "" {
		o.WorkDir = os.TempDir()
	}
	return &Runner{d: d, st: st, exp: exp, opts: o, res: &Result{},
		authorIDs: map[string]uuid.UUID{}, termIDs: map[string]uuid.UUID{},
		ents: map[string]*entity.Entity{}, schemas: map[string]*entity.EntitySchema{},
		mediaURLs: map[string]string{}, hashes: map[string]*media.Media{}}, nil
}

func (r *Runner) say(phase, format string, a ...any) {
	r.opts.Progress(phase, fmt.Sprintf(format, a...))
}

func (r *Runner) phase(ctx context.Context, name string) {
	_ = r.st.SetPhase(ctx, r.run.ID, name)
	r.say(name, "start")
}

// Run imports the export. resume names an earlier run to continue (its map
// rows are reused, so finished work is not repeated); uuid.Nil starts a new one.
func (r *Runner) Run(ctx context.Context, resume uuid.UUID) (res *Result, err error) {
	if resume != uuid.Nil {
		if r.run, err = r.st.GetRun(ctx, resume); err != nil {
			return nil, err
		}
		if r.run.SourceRef != r.st.Ref() {
			return nil, fmt.Errorf("run %s belongs to %s, not %s", r.run.ID, r.run.SourceRef, r.st.Ref())
		}
		if err = r.st.ResumeRun(ctx, resume); err != nil {
			return nil, err
		}
	} else if r.run, err = r.st.StartRun(ctx, wpimport.RunRunning, r.opts.Stored); err != nil {
		return nil, err
	}
	r.res.RunID = r.run.ID
	r.res.Report = Scan(r.exp)
	defer func() {
		status := wpimport.RunCompleted
		if err != nil {
			status = wpimport.RunFailed
		}
		if ferr := r.st.FinishRun(context.WithoutCancel(ctx), r.run.ID, status, r.res, err); ferr != nil && err == nil {
			err = ferr
		}
		res = r.res
	}()

	steps := []struct {
		name string
		fn   func(context.Context) error
	}{
		{"inspect", r.inspect},
		{"media", func(ctx context.Context) error { r.importMedia(ctx); return nil }},
		{"authors", r.importAuthors},
		{"terms", r.importTerms},
		{"content", r.importContent},
		{"redirects", r.importRedirects},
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
		r.runAudit(ctx)
	}
	return r.res, nil
}

// inspect reports what the run is about to do. It also resolves a feed's
// chosen content type and field mapping, which the media step needs.
func (r *Runner) inspect(ctx context.Context) error {
	r.res.Warnings = append(r.res.Warnings, r.exp.Warnings...)
	r.say("inspect", "%d posts and pages, %d authors, %d tags", len(r.exp.Posts), len(r.exp.Authors), len(r.exp.Tags))
	return r.prepareMapping(ctx)
}

// finish drops the caches of rendered pages.
func (r *Runner) finish(ctx context.Context) error {
	r.d.Entities.URLRegistry().Invalidate()
	if r.opts.Purge != nil {
		r.opts.Purge(ctx)
	}
	return nil
}

// mediaURL returns the media URL a source image was rehosted to.
func (r *Runner) mediaURL(raw string) (string, bool) {
	u, ok := r.mediaURLs[raw]
	return u, ok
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
