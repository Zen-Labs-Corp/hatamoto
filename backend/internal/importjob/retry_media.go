package importjob

import (
	"cmp"
	"context"
	"fmt"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/wpimport"
)

// PhaseRetryMedia is the phase of a completed run whose failed media are fetched again.
// The run stays completed in the database meanwhile.
const PhaseRetryMedia = "media-retry"

// settledPhase is the phase a run that was retrying goes back to: the one it
// had before, or the last one when a crash lost it.
func settledPhase(rec *record) string {
	if rec.phase != PhaseRetryMedia {
		return rec.phase
	}
	ph := PhasesFor(rec.source)
	return ph[len(ph)-1]
}

// RetryMedia fetches again, in the background, the media files a completed
// WordPress run recorded as failed, and says how many it will try. The run
// is completed again, with its old phase and an updated report, when the job
// ends, whatever way it ends.
func (m *Manager) RetryMedia(ctx context.Context, id uuid.UUID, actor Actor) (int, error) {
	j, err := m.reserve(id, false)
	if err != nil {
		return 0, err
	}
	launched := false
	defer func() {
		if !launched {
			j.finish(id)
		}
	}()
	rec, err := m.record(ctx, id, wpimport.SourceName)
	if err != nil {
		return 0, err
	}
	if rec.effective(false) != StatusCompleted {
		return 0, ErrState
	}
	var prev wpimport.Result
	if jsonx.Unmarshal(rec.report, &prev, jsonx.StoredLoose) != nil || prev.RunID == uuid.Nil || prev.Report == nil {
		return 0, ErrState
	}
	n := len(wpimport.FailedMedia(&prev))
	if n == 0 {
		return 0, &ValidationError{Message: "No media files failed in this import."}
	}
	if j.release, err = wpimport.AcquireImportLock(ctx, m.sessions()); err != nil {
		return 0, err
	}
	tag, err := m.cfg.Pool.Exec(ctx, `UPDATE hatamoto_import_runs SET phase = $2, error = '' WHERE id = $1 AND status = 'completed'`, id, PhaseRetryMedia)
	if err != nil {
		return 0, err
	}
	if tag.RowsAffected() == 0 {
		return 0, ErrState
	}
	m.audit(ctx, actor, "import.retry_media", id, map[string]any{"files": n})
	j.retry = true
	launched = true
	m.launch(id, j, func(ctx context.Context, j *job) { m.retryFn(ctx, id, rec, &prev, actor, j) })
	return n, nil
}

func (m *Manager) retryMediaJob(ctx context.Context, id uuid.UUID, rec *record, prev *wpimport.Result, actor Actor, j *job) {
	res := prev
	var err error
	defer func() {
		// Back to completed with the old phase, whatever happened above. A panic
		// is recorded and ends the retry here: it must not reach launch, which
		// would turn the completed run into a failed one.
		if p := recover(); p != nil {
			m.cfg.Logger.Error("retry of failed media panicked", "run", id, "panic", p)
			err = fmt.Errorf("the retry stopped unexpectedly: %v", p)
		}
		bg := context.WithoutCancel(ctx)
		if err != nil {
			res.Warnings = append(res.Warnings, "Retrying the failed media files stopped: "+m.scrub(id, err))
		}
		raw, _ := jsonx.Marshal(res)
		if _, uerr := m.cfg.Pool.Exec(bg, `UPDATE hatamoto_import_runs SET status = 'completed', phase = $2, report = $3, error = '', finished_at = now() WHERE id = $1`, id, settledPhase(rec), raw); uerr != nil {
			m.cfg.Logger.Error("could not restore the run after retrying failed media", "run", id, "err", uerr)
		}
		detail := map[string]any{"imported": res.MediaRetried - prev.MediaRetried, "still_failing": len(wpimport.FailedMedia(res))}
		if err != nil {
			detail["error"] = m.scrub(id, err)
		}
		m.audit(bg, actor, "import.retry_media.finished", id, detail)
	}()
	store := wpimport.NewStore(m.cfg.Pool, prev.Report.Site.Key())
	if store.Ref() != rec.sourceRef {
		err = fmt.Errorf("the source now identifies as %s, not %s", store.Ref(), rec.sourceRef)
		return
	}
	// The original run read an authenticated REST source: files behind the
	// login need the same credentials now.
	var pw string
	if rec.st.Kind == KindREST && rec.st.User != "" {
		if pw, _, err = m.getSecret(ctx, id); err != nil {
			return
		}
	}
	var client *wpimport.Client
	if client, err = wpimport.NewClient(wpimport.ClientOptions{URL: cmp.Or(rec.st.URL, prev.Report.Site.URL), User: rec.st.User, AppPassword: pw, AllowPrivate: m.AllowPrivate}); err != nil {
		return
	}
	var runner *wpimport.Runner
	runner, err = wpimport.NewRunner(m.cfg.Deps, store, &wpimport.Dump{Site: prev.Report.Site},
		wpimport.Options{Actor: &actor.ID, AllowPrivate: m.AllowPrivate, Client: client, Progress: j.say})
	if err != nil {
		return
	}
	res = runner.RetryMedia(ctx, id, prev)
}
