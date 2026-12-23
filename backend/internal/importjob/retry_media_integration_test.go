//go:build integration

package importjob

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/wpimport"
)

// runWithReport inserts a run in the given status whose stored report is res.
func (r *rig) runWithReport(status string, res *wpimport.Result) uuid.UUID {
	r.t.Helper()
	raw, err := jsonx.Marshal(res)
	if err != nil {
		r.t.Fatal(err)
	}
	var id uuid.UUID
	err = r.pool.QueryRow(context.Background(), `INSERT INTO hatamoto_import_runs (source, source_ref, status, phase, options, report)
		VALUES ('wordpress', 'wordpress:old.example.test', $1, 'audit', '{"kind":"rest","url":"https://old.example.test"}', $2) RETURNING id`, status, raw).Scan(&id)
	if err != nil {
		r.t.Fatal(err)
	}
	return id
}

func (r *rig) statusPhase(id uuid.UUID) (string, string) {
	r.t.Helper()
	var s, p string
	if err := r.pool.QueryRow(context.Background(), `SELECT status, phase FROM hatamoto_import_runs WHERE id = $1`, id).Scan(&s, &p); err != nil {
		r.t.Fatal(err)
	}
	return s, p
}

func TestRetryMediaJob(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	actor := Actor{}
	withFailure := func() *wpimport.Result {
		return &wpimport.Result{RunID: uuid.New(), Report: &wpimport.Report{Source: "wordpress:old.example.test", Site: wpimport.Site{URL: "https://old.example.test"}},
			MediaFailed: 1, Errors: []wpimport.ItemError{{Kind: "media", ID: "9", Title: "https://old.example.test/a.pdf", Err: "HTTP 404"}}}
	}
	started := make(chan struct{})
	finish := make(chan struct{})
	var retried atomicCount
	r.m.retryFn = func(ctx context.Context, id uuid.UUID, rec *record, prev *wpimport.Result, _ Actor, _ *job) {
		retried.add()
		// What the real job does at its end: completed again with the old phase.
		defer func() {
			_, _ = r.pool.Exec(context.Background(), `UPDATE hatamoto_import_runs SET status = 'completed', phase = $2 WHERE id = $1`, id, rec.phase)
		}()
		close(started)
		<-finish
	}

	id := r.runWithReport("completed", withFailure())
	n, err := r.m.RetryMedia(ctx, id, actor)
	if err != nil || n != 1 {
		t.Fatalf("RetryMedia = %d, %v", n, err)
	}
	<-started
	// The row stays completed, so a crash cannot make it look interrupted.
	if s, p := r.statusPhase(id); s != "completed" || p != PhaseRetryMedia {
		t.Fatalf("while retrying: %s/%s", s, p)
	}
	if run, err := r.m.Get(ctx, id); err != nil || run.Status != StatusRunning || run.Phase != PhaseRetryMedia {
		t.Fatalf("view while retrying = %+v, %v", run, err)
	}
	if _, err := r.m.RetryMedia(ctx, id, actor); !errors.Is(err, ErrBusy) {
		t.Fatalf("second call = %v, want ErrBusy", err)
	}
	close(finish)
	r.waitFree(id)
	if s, p := r.statusPhase(id); s != "completed" || p != "audit" {
		t.Fatalf("after retrying: %s/%s", s, p)
	}
	if retried.n() != 1 {
		t.Fatalf("retryFn ran %d times", retried.n())
	}

	if _, err := r.m.RetryMedia(ctx, r.runWithReport("scanned", withFailure()), actor); !errors.Is(err, ErrState) {
		t.Fatalf("scanned run = %v, want ErrState", err)
	}
	clean := withFailure()
	clean.Errors, clean.MediaFailed = nil, 0
	var ve *ValidationError
	if _, err := r.m.RetryMedia(ctx, r.runWithReport("completed", clean), actor); !errors.As(err, &ve) {
		t.Fatalf("run without media failures = %v, want *ValidationError", err)
	}
	if _, err := r.m.RetryMedia(ctx, uuid.New(), actor); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown run = %v, want ErrNotFound", err)
	}
}

// A retry the server never finished (killed, restarted) leaves a completed row
// in the media-retry phase: it shows as a normal completed run, offers no
// Resume or Stop, and can be retried again.
func TestStrandedRetryIsCompleted(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	res := &wpimport.Result{RunID: uuid.New(), Report: &wpimport.Report{Source: "wordpress:old.example.test", Site: wpimport.Site{URL: "https://old.example.test"}},
		MediaFailed: 1, Errors: []wpimport.ItemError{{Kind: "media", ID: "9", Title: "https://old.example.test/a.pdf", Err: "HTTP 404"}}}
	id := r.runWithReport("completed", res)
	if _, err := r.pool.Exec(ctx, `UPDATE hatamoto_import_runs SET phase = $2 WHERE id = $1`, id, PhaseRetryMedia); err != nil {
		t.Fatal(err)
	}
	run, err := r.m.Get(ctx, id)
	if err != nil || run.Status != StatusCompleted || run.Phase != "audit" || run.Result == nil {
		t.Fatalf("stranded run = %+v, %v", run, err)
	}
	if err := r.m.Resume(ctx, id, Actor{}, "", nil); !errors.Is(err, ErrState) {
		t.Fatalf("Resume = %v, want ErrState", err)
	}
	if err := r.m.Cancel(ctx, id, Actor{}); !errors.Is(err, ErrState) {
		t.Fatalf("Cancel = %v, want ErrState", err)
	}
	if s, _ := r.statusPhase(id); s != "completed" {
		t.Fatalf("status = %s", s)
	}
	r.m.retryFn = func(context.Context, uuid.UUID, *record, *wpimport.Result, Actor, *job) {}
	if n, err := r.m.RetryMedia(ctx, id, Actor{}); err != nil || n != 1 {
		t.Fatalf("RetryMedia = %d, %v", n, err)
	}
	r.waitFree(id)
}

type atomicCount struct{ v atomic.Int32 }

func (c *atomicCount) add()   { c.v.Add(1) }
func (c *atomicCount) n() int { return int(c.v.Load()) }

// A panic inside the retry job ends the retry: the run stays completed (launch
// must not mark it failed) and the audit row says what happened.
func TestRetryMediaJobPanicKeepsRunCompleted(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	id := r.runWithReport("completed", &wpimport.Result{RunID: uuid.New()})
	rec, err := r.m.record(ctx, id, wpimport.SourceName)
	if err != nil {
		t.Fatal(err)
	}
	// A result without a report makes the job dereference nil.
	prev := &wpimport.Result{RunID: uuid.New()}
	j, err := r.m.reserve(id, false)
	if err != nil {
		t.Fatal(err)
	}
	j.retry = true
	r.m.launch(id, j, func(ctx context.Context, j *job) { r.m.retryMediaJob(ctx, id, rec, prev, Actor{}, j) })
	r.waitFree(id)
	if s, p := r.statusPhase(id); s != "completed" || p != "audit" {
		t.Fatalf("after a panic: %s/%s", s, p)
	}
	var detail string
	if err := r.pool.QueryRow(ctx, `SELECT detail::text FROM hatamoto_admin_audit WHERE action = 'import.retry_media.finished' AND target = $1`, "import_run:"+id.String()).Scan(&detail); err != nil || !strings.Contains(detail, "stopped unexpectedly") {
		t.Fatalf("audit detail = %q, %v", detail, err)
	}
}
