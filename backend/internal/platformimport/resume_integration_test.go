//go:build integration

package platformimport

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/wpimport"
)

func mustUUID(t *testing.T, s string) uuid.UUID {
	t.Helper()
	id, err := uuid.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// footprint counts what an import of source left behind.
func (e *testEnv) footprint(t *testing.T, source string) map[string]int {
	m := map[string]int{"entities": e.entityCount(t, source)}
	for _, kind := range []string{"term", "media", "redirect", "author", "entity"} {
		m[kind] = e.count(t, `SELECT count(*) FROM hatamoto_import_map WHERE source LIKE $1 AND kind = $2`, source+":%", kind)
	}
	return m
}

func TestImportResume_Ghost(t *testing.T) {
	e := newTestEnv(t, SourceGhost)
	ctx := context.Background()
	exp := readFixtureJSON(t)
	client := cdnStandIn(t)

	// Interrupt when the redirects phase starts.
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	st := wpimport.NewSourceStore(e.pool, exp.Source, exp.Ref)
	r, err := NewRunner(e.d, st, exp, Options{Drafts: true, Client: client, Progress: func(phase, msg string) {
		if phase == "redirects" && msg == "start" {
			cancel()
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	res, err := r.Run(cctx, uuid.Nil)
	if err == nil || res == nil {
		t.Fatalf("interrupted run: res=%v err=%v", res, err)
	}
	var status, phase string
	if err := e.pool.QueryRow(ctx, `SELECT status, phase FROM hatamoto_import_runs WHERE id = $1`, res.RunID).Scan(&status, &phase); err != nil {
		t.Fatal(err)
	}
	if status != wpimport.RunFailed || phase != "redirects" {
		t.Fatalf("run row = %s/%s, want failed/redirects", status, phase)
	}
	if n := e.entityCount(t, SourceGhost); n == 0 {
		t.Fatal("the content phase did not finish before the interruption")
	}

	// Another source site cannot resume it.
	other, _ := NewRunner(e.d, wpimport.NewSourceStore(e.pool, SourceGhost, "https://other.example.test"), exp, Options{SkipMedia: true})
	if _, err := other.Run(ctx, res.RunID); err == nil || !strings.Contains(err.Error(), "belongs to") {
		t.Fatalf("resume under another ref: %v", err)
	}

	// Resume completes.
	r, err = NewRunner(e.d, wpimport.NewSourceStore(e.pool, exp.Source, exp.Ref), exp, Options{Drafts: true, Client: client})
	if err != nil {
		t.Fatal(err)
	}
	res2, err := r.Run(ctx, res.RunID)
	if err != nil {
		t.Fatalf("resume: %v", err)
	}
	if res2.RunID != res.RunID {
		t.Errorf("resume started run %s, not %s", res2.RunID, res.RunID)
	}
	noErrors(t, res2)
	if err := e.pool.QueryRow(ctx, `SELECT status FROM hatamoto_import_runs WHERE id = $1`, res.RunID).Scan(&status); err != nil || status != wpimport.RunCompleted {
		t.Fatalf("run status after resume = %q (%v)", status, err)
	}
	resumed := e.footprint(t, SourceGhost)

	// The same as one clean run.
	e.cleanup(SourceGhost)
	clean := e.run(t, exp, Options{Drafts: true, Client: client})
	noErrors(t, clean)
	if want := e.footprint(t, SourceGhost); !reflect.DeepEqual(resumed, want) {
		t.Errorf("resumed %v, clean %v", resumed, want)
	}
}
