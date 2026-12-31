package importjob

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"os"
	"regexp"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/platformimport"
	"hatamoto.dev/core/internal/wpimport"
)

// record is a row of hatamoto_import_runs.
type record struct {
	id        uuid.UUID
	source    string
	sourceRef string
	status    string
	phase     string
	st        stored
	report    jsontext.Value
	errText   string
	started   time.Time
	finished  *time.Time
	undo      RunUndo
}

// record loads a run. A source filters on that source family; "" matches any.
func (m *Manager) record(ctx context.Context, id uuid.UUID, source string) (*record, error) {
	r := &record{id: id}
	var opts jsontext.Value
	err := m.cfg.Pool.QueryRow(ctx, `SELECT source, source_ref, status, phase, options, report, error, started_at, finished_at, COALESCE(undo_state, ''), undo_since, undone_at, undone_by FROM hatamoto_import_runs WHERE id = $1 AND ($2 = '' OR source = $2)`, id, source).
		Scan(&r.source, &r.sourceRef, &r.status, &r.phase, &opts, &r.report, &r.errText, &r.started, &r.finished,
			&r.undo.State, &r.undo.Since, &r.undo.At, &r.undo.By)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.undo.State = wpimport.NormalizeUndoState(r.undo.State)
	_ = jsonx.Unmarshal(opts, &r.st, jsonx.StoredLoose)
	if r.st.Kind == "" && r.source == wpimport.SourceName { // a run of the CLI
		r.st.Kind = KindREST
		if r.st.URL == "" {
			r.st.Kind = KindWXR
		}
	}
	return r, nil
}

// unreachableRe finds an ItemError marked Unreachable in a stored report
// without decoding it, which can take megabytes. Quotes inside a JSON string
// are escaped, so text of the old site cannot match.
var unreachableRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`"unreachable"\s*:\s*true`) })

func (r *record) hasReport() bool { return len(r.report) > 2 }

// effective is the status the wizard shows: a run that says it is running but
// has no job in this process was interrupted by a restart.
//
// A retry of failed media keeps the run completed in the database (only the
// phase says "media-retry"), so a crash cannot turn a finished import into an
// interrupted one: it shows as running only while this process has the job.
func (r *record) effective(active bool) string {
	if r.status == StatusCompleted && r.phase == PhaseRetryMedia && active {
		return StatusRunning
	}
	if (r.status == StatusRunning || r.status == StatusScanning) && !active {
		return StatusInterrupted
	}
	return r.status
}

// Run is a run as the wizard shows it.
type Run struct {
	ID      uuid.UUID
	Source  string // the source family, "wordpress" for the WordPress importer
	Status  string
	Phase   string
	Kind    string
	URL     string
	User    string
	File    string
	Options Options
	// Undo is the undo state of the run (see the wpimport ledger).
	Undo   RunUndo
	Report *wpimport.Report // the scan: set once the source was read
	Result *wpimport.Result // set once an import ran (also a failed one)
	// Platform and PlatformResult are Report and Result of a run of another
	// platform's importer.
	Platform       *platformimport.Report
	PlatformResult *platformimport.Result
	Error          string
	// Incomplete: a WordPress import ran to its end, but files are missing
	// because the old site did not answer. Set by Recent too.
	Incomplete bool
	Started    time.Time
	Finished   *time.Time
	// NeedsCredentials: resuming asks for the password or the file again.
	NeedsCredentials bool
	Progress         []string
	// PhaseIndex is how far the run is in Phases (1-based; 0 before the first).
	PhaseIndex int
	// EntityIDs maps a WordPress item id to the Hatamoto entity it became.
	EntityIDs map[string]uuid.UUID
	// Redirects are the redirects this run wrote or confirmed.
	Redirects []RedirectRow
	// StartedBy is the address of the person who started it.
	StartedBy string
}

// RunUndo says whether and how a run can be undone.
type RunUndo struct {
	// State is none, ready, broken, undoing, partial or undone.
	State string
	// Since is the instant before the run's first ledgered write; At and By say
	// when and by whom the run was undone.
	Since, At *time.Time
	By        *uuid.UUID
}

// RedirectRow is one redirect of a finished run.
type RedirectRow struct {
	From, To string
	Code     int
}

// Get loads a run for display; the report, the id map and the redirects are
// included.
func (m *Manager) Get(ctx context.Context, id uuid.UUID) (*Run, error) {
	return m.GetSource(ctx, id, wpimport.SourceName)
}

// GetSource is Get for a run of the given source family; a run of another
// source is ErrNotFound.
func (m *Manager) GetSource(ctx context.Context, id uuid.UUID, source string) (*Run, error) {
	rec, err := m.record(ctx, id, source)
	if err != nil {
		return nil, err
	}
	j := m.job(id)
	run := m.view(rec, j)
	if rec.hasReport() && rec.source != wpimport.SourceName {
		decodePlatformReport(rec.report, run)
	} else if rec.hasReport() {
		var res wpimport.Result
		if jsonx.Unmarshal(rec.report, &res, jsonx.StoredLoose) == nil && res.RunID != uuid.Nil {
			run.Result, run.Report = &res, res.Report
		} else {
			var rep wpimport.Report
			if jsonx.Unmarshal(rec.report, &rep, jsonx.StoredLoose) == nil && rep.Source != "" {
				run.Report = &rep
			}
		}
	}
	// The id map and the redirects are for the report page: a running or
	// scanning run (polled every few seconds) does not need them.
	if (run.Result != nil || run.PlatformResult != nil) && run.Status != StatusRunning && run.Status != StatusScanning {
		if run.EntityIDs, err = m.entityIDs(ctx, rec.sourceRef); err != nil {
			return nil, err
		}
		if run.Redirects, err = m.redirects(ctx, rec); err != nil {
			return nil, err
		}
	}
	switch run.Kind {
	case KindREST:
		_, has, _ := m.getSecret(ctx, id)
		run.NeedsCredentials = rec.st.User != "" && !has
	default:
		_, statErr := os.Stat(m.spoolPath(id))
		run.NeedsCredentials = statErr != nil
	}
	return run, nil
}

func (m *Manager) view(rec *record, j *job) *Run {
	run := &Run{
		ID: rec.id, Source: rec.source, Status: rec.effective(j != nil), Phase: rec.phase, Kind: rec.st.Kind, URL: rec.st.URL, User: rec.st.User,
		File: rec.st.File, Error: rec.errText, Started: rec.started, Finished: rec.finished, StartedBy: rec.st.StartedBy,
		Options: DefaultOptions(), Undo: rec.undo,
	}
	if rec.st.Options != nil {
		run.Options = *rec.st.Options
	}
	run.Incomplete = run.Status == StatusCompleted && unreachableRe().Match(rec.report)
	if j != nil {
		run.Progress = j.tail()
	}
	if rec.status == StatusCompleted && rec.phase == PhaseRetryMedia && j == nil {
		run.Phase = settledPhase(rec) // a retry the server never finished
	}
	for i, p := range PhasesFor(rec.source) {
		if p == run.Phase {
			run.PhaseIndex = i + 1
		}
	}
	return run
}

// Recent lists the latest runs (without their reports).
func (m *Manager) Recent(ctx context.Context, limit int) ([]Run, error) {
	return m.RecentSource(ctx, wpimport.SourceName, limit)
}

// RecentSource lists the latest runs of one source family.
func (m *Manager) RecentSource(ctx context.Context, source string, limit int) ([]Run, error) {
	rows, err := m.cfg.Pool.Query(ctx, `SELECT id FROM hatamoto_import_runs WHERE source = $1 ORDER BY started_at DESC LIMIT $2`, source, limit)
	if err != nil {
		return nil, err
	}
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	var out []Run
	for _, id := range ids {
		rec, err := m.record(ctx, id, source)
		if err != nil {
			return nil, err
		}
		out = append(out, *m.view(rec, m.job(id)))
	}
	return out, rows.Err()
}

func (m *Manager) entityIDs(ctx context.Context, ref string) (map[string]uuid.UUID, error) {
	rows, err := m.cfg.Pool.Query(ctx, `SELECT source_id, target_id FROM hatamoto_import_map WHERE source = $1 AND kind = $2`, ref, wpimport.KindEntity)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]uuid.UUID{}
	for rows.Next() {
		var k string
		var id uuid.UUID
		if err := rows.Scan(&k, &id); err != nil {
			return nil, err
		}
		out[k] = id
	}
	return out, rows.Err()
}

// maxRedirectRows bounds the list shown on the report page.
const maxRedirectRows = 1000

func (m *Manager) redirects(ctx context.Context, rec *record) ([]RedirectRow, error) {
	rows, err := m.cfg.Pool.Query(ctx, `
		SELECT r.source_path, r.target_url, r.status_code FROM hatamoto_import_map m
		JOIN hatamoto_redirects r ON r.id = m.target_id
		WHERE m.source = $1 AND m.kind = $2 AND m.run_id = $3 ORDER BY r.source_path LIMIT $4`,
		rec.sourceRef, wpimport.KindRedirect, rec.id, maxRedirectRows)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RedirectRow
	for rows.Next() {
		var r RedirectRow
		if err := rows.Scan(&r.From, &r.To, &r.Code); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
