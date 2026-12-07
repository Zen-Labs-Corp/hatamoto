package importjob

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/platformimport"
	"hatamoto.dev/core/internal/wpimport"
)

// beginPlatform records a run for an uploaded export of another platform and
// scans it in the background.
func (m *Manager) beginPlatform(ctx context.Context, actor Actor, src Source) (uuid.UUID, error) {
	if !platformimport.Valid(src.Platform) {
		return uuid.Nil, &ValidationError{"export", "Choose where to import from."}
	}
	if src.WXR == nil {
		return uuid.Nil, &ValidationError{"export", "Choose the export file."}
	}
	st := stored{Kind: KindFile, File: filepath.Base(src.WXRName), StartedBy: actor.Email}
	opts, _ := jsonx.Marshal(st)
	var id uuid.UUID
	if err := m.cfg.Pool.QueryRow(ctx, `INSERT INTO hatamoto_import_runs (source, source_ref, status, options) VALUES ($1, $2, $3, $4) RETURNING id`,
		src.Platform, src.Platform+":upload", StatusScanning, opts).Scan(&id); err != nil {
		return uuid.Nil, err
	}
	if err := m.spoolFile(id, src.WXR, "export", fmt.Sprintf("The file is larger than %d MB.", MaxWXRBytes>>20)); err != nil {
		m.deleteRun(ctx, id)
		return uuid.Nil, err
	}
	m.audit(ctx, actor, "import.scan", id, map[string]any{"kind": st.Kind, "source": src.Platform, "file": st.File})
	j, err := m.reserve(id, true)
	if err != nil {
		return uuid.Nil, err
	}
	m.launch(id, j, func(ctx context.Context, j *job) { m.scanJob(ctx, id, j) })
	return id, nil
}

// readPlatform reads the spooled file of a platform run.
func (m *Manager) readPlatform(ctx context.Context, id uuid.UUID, rec *record) (*platformimport.Export, error) {
	f, err := os.Open(m.spoolPath(id))
	if err != nil {
		return nil, errors.New("the uploaded file is no longer on the server: upload it again")
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	exp, err := platformimport.Read(ctx, rec.source, f, fi.Size(), rec.st.File)
	if errors.Is(err, platformimport.ErrMemberFile) {
		return nil, errors.New(platformimport.MemberFileMessage(false))
	}
	return exp, err
}

func (m *Manager) platformScanJob(ctx context.Context, id uuid.UUID, rec *record, j *job) {
	_, _ = m.cfg.Pool.Exec(ctx, `UPDATE hatamoto_import_runs SET phase = $2 WHERE id = $1`, id, PlatformPhases[0])
	j.say("inspect", "reading the file")
	exp, err := m.readPlatform(ctx, id, rec)
	if err != nil {
		m.settle(id, j, err)
		return
	}
	rep := platformimport.Scan(exp)
	rep.File = rec.st.File
	st := wpimport.NewSourceStore(m.cfg.Pool, rec.source, exp.Ref)
	raw, _ := jsonx.Marshal(rep)
	if _, err := m.cfg.Pool.Exec(ctx, `UPDATE hatamoto_import_runs SET status = 'scanned', phase = 'scanned', source_ref = $2, report = $3, error = '', finished_at = now() WHERE id = $1`,
		id, st.Ref(), raw); err != nil {
		m.settle(id, j, err)
		return
	}
	m.mu.Lock()
	m.cache = &cached{id: id, export: exp, at: time.Now()}
	m.mu.Unlock()
	j.say("scan", "scan finished")
}

func (m *Manager) platformRunJob(ctx context.Context, id uuid.UUID, rec *record, o Options, actor Actor, host string, j *job) {
	fail := func(err error) {
		how := m.settle(id, j, err)
		m.audit(context.Background(), actor, "import.stopped", id, map[string]any{"error": err.Error(), "canceled": how == "canceled", "shutdown": how == "shutdown"})
	}
	exp := m.takeCachedExport(id)
	if exp == nil {
		var err error
		if exp, err = m.readPlatform(ctx, id, rec); err != nil {
			fail(err)
			return
		}
	}
	st := wpimport.NewSourceStore(m.cfg.Pool, rec.source, exp.Ref)
	if st.Ref() != rec.sourceRef {
		fail(fmt.Errorf("the file now identifies as %s, not %s: start again from the first step", st.Ref(), rec.sourceRef))
		return
	}
	opts := platformimport.Options{
		Actor: &actor.ID, Drafts: o.Drafts, SkipMedia: !o.Media, AllowPrivate: m.AllowPrivate,
		Progress: j.say, Purge: m.cfg.Purge, Stored: map[string]any{"kind": rec.st.Kind, "file": rec.st.File, "wizard": o},
	}
	if o.Author != "" {
		pid, err := uuid.Parse(o.Author)
		if err != nil {
			fail(errors.New("the chosen author is not valid: choose the author again"))
			return
		}
		opts.AuthorID = &pid
	}
	if m.cfg.Handler != nil {
		if h := m.cfg.Handler(); h != nil {
			opts.Audit = wpimport.HandlerProber{Handler: h, Host: host}
		}
	}
	runner, err := platformimport.NewRunner(m.cfg.Deps, st, exp, opts)
	if err != nil {
		fail(err)
		return
	}
	res, err := runner.Run(ctx, id)
	if err != nil {
		fail(err)
		return
	}
	m.dropCredentials(context.WithoutCancel(ctx), id)
	m.audit(context.WithoutCancel(ctx), actor, "import.completed", id, map[string]any{
		"created": res.Created, "updated": res.Updated, "failed": res.Failed, "redirects": res.Redirects, "media": res.MediaImported,
	})
}

func (m *Manager) takeCachedExport(id uuid.UUID) *platformimport.Export {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.cache
	m.cache = nil
	if c == nil || c.id != id || c.export == nil || time.Since(c.at) > cacheTTL {
		return nil
	}
	return c.export
}

// decodePlatformReport fills run from the report column of a platform run: a
// finished import stores the Result, a scan only the Report.
func decodePlatformReport(raw []byte, run *Run) {
	var res platformimport.Result
	if jsonx.Unmarshal(raw, &res, jsonx.StoredLoose) == nil && res.RunID != uuid.Nil {
		run.PlatformResult, run.Platform = &res, res.Report
		return
	}
	var rep platformimport.Report
	if jsonx.Unmarshal(raw, &rep, jsonx.StoredLoose) == nil && rep.Source != "" {
		run.Platform = &rep
	}
}
