//go:build integration

package importjob

import (
	"context"
	"errors"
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
	if s, p := r.statusPhase(id); s != "running" || p != PhaseRetryMedia {
		t.Fatalf("while retrying: %s/%s", s, p)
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

type atomicCount struct{ v atomic.Int32 }

func (c *atomicCount) add()   { c.v.Add(1) }
func (c *atomicCount) n() int { return int(c.v.Load()) }
