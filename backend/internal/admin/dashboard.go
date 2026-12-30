package admin

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/form"
)

// The Overview page (GET /admin): the garden, a bounded, one-request summary
// of what needs the viewer (see garden.go), built from the stores the other
// screens already use. The sources are read in parallel, so a failing store
// leaves out only its own items.
//
// Bounds (nothing here is an unbounded read):
//   - entity counts: one grouped query;
//   - forms: at most dashFormCap, each scanned for at most dashSubScan rows of
//     the last 14 days (worst case dashFormCap*dashSubScan = 4,000 rows);
//   - missing pages: one query, at most dash404Page+1 rows seen this week.
const (
	dashTimeout    = 4 * time.Second
	dashWindowDays = 7
	dashFormCap    = 20
	dashSubScan    = 200
	dash404Page    = 50
)

// runDash runs fns in parallel under ctx and returns one error per fn: nil on
// success, the returned error, a recovered panic, or ctx's error when the fn
// had not finished by the deadline. A fn that returns late is ignored, so the
// caller must read what an fn produced only when its error is nil.
func (a *Admin) runDash(ctx context.Context, fns []func(context.Context) error) []error {
	got := make([]error, len(fns))
	done := make([]chan struct{}, len(fns))
	for i, fn := range fns {
		done[i] = make(chan struct{})
		go func() {
			defer close(done[i])
			defer func() {
				if p := recover(); p != nil {
					got[i] = fmt.Errorf("panic: %v", p)
				}
			}()
			got[i] = fn(ctx)
		}()
	}
	out := make([]error, len(fns))
	for i := range fns {
		select {
		case <-done[i]:
			out[i] = got[i]
		case <-ctx.Done():
			select {
			case <-done[i]:
				out[i] = got[i]
			default:
				out[i] = ctx.Err()
			}
		}
	}
	return out
}

// onceRead runs one read at most once and hands every caller its result.
type onceRead[T any] struct {
	once sync.Once
	v    T
	err  error
}

func (o *onceRead[T]) get(f func() (T, error)) (T, error) {
	o.once.Do(func() { o.v, o.err = f() })
	return o.v, o.err
}

// dashCountsRead is the schemas and the grouped entity counts of the site.
type dashCountsRead struct {
	schemas []*entity.EntitySchema
	rows    []entity.SchemaStatusCount
}

// dashReads shares the reads that several cards make between the jobs of one
// page build, like dashScanMemo does for the submissions scan.
type dashReads struct {
	ctx     context.Context // the page build's context: a read outlives the first caller's deadline
	backups onceRead[BackupsState]
	offsite onceRead[OffsiteView]
	counts  onceRead[dashCountsRead]
}

type dashReadsKey struct{}

// dashBackups lists the backups, once per page build when ctx carries a
// dashReads (withDashMemos adds one).
func (a *Admin) dashBackups(ctx context.Context) (BackupsState, error) {
	if m, ok := ctx.Value(dashReadsKey{}).(*dashReads); ok {
		return m.backups.get(func() (BackupsState, error) { return a.deps.Backups.List(m.ctx) })
	}
	return a.deps.Backups.List(ctx)
}

// dashOffsite reads the off-site backup settings, once per page build when ctx
// carries a dashReads.
func (a *Admin) dashOffsite(ctx context.Context) (OffsiteView, error) {
	if m, ok := ctx.Value(dashReadsKey{}).(*dashReads); ok {
		return m.offsite.get(func() (OffsiteView, error) { return a.deps.Offsite.View(m.ctx) })
	}
	return a.deps.Offsite.View(ctx)
}

// dashCounts reads the schemas and the grouped entity counts, once per page
// build when ctx carries a dashReads.
func (a *Admin) dashCounts(ctx context.Context) (dashCountsRead, error) {
	if m, ok := ctx.Value(dashReadsKey{}).(*dashReads); ok {
		return m.counts.get(func() (dashCountsRead, error) { return a.readDashCounts(m.ctx) })
	}
	return a.readDashCounts(ctx)
}

func (a *Admin) readDashCounts(ctx context.Context) (dashCountsRead, error) {
	es := a.deps.Content.Entities
	schemas, err := es.ListSchemas(ctx)
	if err != nil {
		return dashCountsRead{}, err
	}
	rows, err := es.CountEntitiesBySchemaStatus(ctx)
	if err != nil {
		return dashCountsRead{}, err
	}
	return dashCountsRead{schemas: schemas, rows: rows}, nil
}

// The clock is analyticsNow, so tests and goldens can pin it.

// dashSubmissionDays is the window the submissions card reads: this week and
// the one before it, for the change figure.
const dashSubmissionDays = 2 * dashWindowDays

// dashScan is what one bounded read of the forms' recent submissions found.
// The submissions card and the health card both need it, so a page build reads
// it once (see dashScanMemo).
type dashScan struct {
	forms []*form.Form
	subs  []*form.FormSubmission // spam left out
	// spam is the spam of the last 7 days that the scan passed.
	spam []*form.FormSubmission
	// partial is true when the figures are a lower bound: forms past the cap
	// are not read, and a form's scan stops at dashSubScan rows (spam counts).
	partial bool
	now     time.Time
	loc     *time.Location
}

// dashScanMemo shares one dashScan between the jobs of one page build.
type dashScanMemo struct {
	ctx  context.Context // the page build's context: the read outlives the first caller's deadline
	once sync.Once
	scan dashScan
	err  error
}

type dashScanKey struct{}

// scanSubmissions is the scan of the last 14 days, read once per page build
// when ctx carries a dashScanMemo (withDashMemos adds one).
func (a *Admin) scanSubmissions(ctx context.Context) (dashScan, error) {
	if m, ok := ctx.Value(dashScanKey{}).(*dashScanMemo); ok {
		m.once.Do(func() { m.scan, m.err = a.readSubmissions(m.ctx) })
		return m.scan, m.err
	}
	return a.readSubmissions(ctx)
}

func (a *Admin) readSubmissions(ctx context.Context) (dashScan, error) {
	fs := a.deps.Growth.Forms
	forms, err := fs.ListForms(ctx, "")
	if err != nil {
		return dashScan{}, err
	}
	sc := dashScan{partial: len(forms) > dashFormCap}
	if sc.partial {
		forms = forms[:dashFormCap]
	}
	sc.forms = forms
	sc.loc = a.siteLocation(ctx)
	sc.now = analyticsNow().In(sc.loc)
	since := sc.now.AddDate(0, 0, -(dashSubmissionDays - 1))
	since = time.Date(since.Year(), since.Month(), since.Day(), 0, 0, 0, 0, sc.loc)
	week := since.AddDate(0, 0, dashWindowDays)
	for _, f := range forms {
		subs, spam, _, c, err := scanRecentSubmissions(ctx, fs, f.ID, since, dashSubScan)
		if err != nil {
			return dashScan{}, err
		}
		sc.subs = append(sc.subs, subs...)
		for _, s := range spam {
			if !s.CreatedAt.Before(week) {
				sc.spam = append(sc.spam, s)
			}
		}
		sc.partial = sc.partial || c
	}
	return sc, nil
}

// handleDashboard serves GET /admin. A user who may not read the dashboard
// (not possible today) keeps the old behaviour: the landing screen.
func (a *Admin) handleDashboard(w http.ResponseWriter, r *http.Request) {
	if !a.can(r.Context(), authz.ActionDashboardRead) {
		http.Redirect(w, r, a.landing(), http.StatusSeeOther)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dashTimeout)
	defer cancel()
	v := a.newViewT(w, r, msgNavOverview)
	v.Data = a.buildGarden(withAdminHost(ctx, r), v.localizer(), v.viewer(), userFrom(ctx), r.URL.Query().Get("view"))
	a.Render(w, r, http.StatusOK, "dashboard/index", v)
}
