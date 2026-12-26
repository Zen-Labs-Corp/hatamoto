//go:build integration

package changeset

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// recordUndo applies through the real writer and reports whether the publish
// ran the item's undo.
type recordUndo struct {
	KindWriter
	undone *bool
}

func (w recordUndo) Apply(ctx context.Context, tx Tx, origin string, it Item, target string) (Outcome, error) {
	out, err := w.KindWriter.Apply(ctx, tx, origin, it, target)
	out.Undo = func(context.Context) { *w.undone = true }
	return out, err
}

// The client cannot cancel the COMMIT of a publish: a cancelled request must
// not cut the commit off (it may have committed anyway) and run the undo, which
// would delete files of rows that exist. A deferred trigger slows the commit
// down; the test cancels the request while the server is inside COMMIT. The
// watcher only matches this database's COMMIT sleeping in the trigger: CI runs
// other packages on the same server, and their COMMITs must not cancel early.
func TestPublishCommitIsNotCancelledByTheClient(t *testing.T) {
	f := newFixture(t)
	var undone bool
	f.eng.Writers[KindEntity] = recordUndo{f.eng.Writers[KindEntity], &undone}

	cs := f.begin("acme")
	f.stage(cs, f.entityItem("k"+f.tag, "commit-"+f.tag, "x"))
	for _, q := range []string{
		`CREATE OR REPLACE FUNCTION hm_test_slow_commit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN PERFORM pg_sleep(1.5); RETURN NULL; END $$`,
		fmt.Sprintf(`CREATE CONSTRAINT TRIGGER hm_test_slow_commit AFTER UPDATE ON hatamoto_changesets
			DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (NEW.id = %d AND NEW.state = 'published')
			EXECUTE FUNCTION hm_test_slow_commit()`, cs),
	} {
		if _, err := f.db.Pool().Exec(f.ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		f.db.Pool().Exec(context.Background(), `DROP TRIGGER IF EXISTS hm_test_slow_commit ON hatamoto_changesets`)
		f.db.Pool().Exec(context.Background(), `DROP FUNCTION IF EXISTS hm_test_slow_commit()`)
	})

	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	go func() {
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			var n int
			f.db.Pool().QueryRow(context.Background(),
				`SELECT count(*) FROM pg_stat_activity WHERE datname = current_database()
				 AND state = 'active' AND lower(query) = 'commit' AND wait_event = 'PgSleep'`).Scan(&n)
			if n > 0 {
				cancel()
				return
			}
		}
	}()
	if _, err := f.eng.Publish(ctx, cs); err != nil {
		t.Fatalf("publish: %v", err)
	}
	if undone {
		t.Error("the undo ran for a publish that committed")
	}
	if got := f.state(cs); got != StatePublished {
		t.Errorf("state = %s, want published", got)
	}
}

// slowApply makes the work of a publish outlast the commit timeout.
type slowApply struct {
	KindWriter
	d time.Duration
}

func (w slowApply) Apply(ctx context.Context, tx Tx, origin string, it Item, target string) (Outcome, error) {
	time.Sleep(w.d)
	return w.KindWriter.Apply(ctx, tx, origin, it, target)
}

// The commit timeout starts at COMMIT: a publish whose work takes longer than
// it must still commit. The timeout leaves the COMMIT itself room on a loaded
// CI server (a 300 ms budget timed out there once the history triggers made
// the commit heavier); the work still outlasts it.
func TestPublishWorkMayOutlastTheCommitTimeout(t *testing.T) {
	f := newFixture(t)
	f.eng.Writers[KindEntity] = slowApply{f.eng.Writers[KindEntity], 2500 * time.Millisecond}
	old := publishCommitTimeout
	publishCommitTimeout = 2 * time.Second
	t.Cleanup(func() { publishCommitTimeout = old })

	cs := f.begin("acme")
	f.stage(cs, f.entityItem("k"+f.tag, "slow-"+f.tag, "x"))
	if _, err := f.eng.Publish(f.ctx, cs); err != nil {
		t.Fatalf("publish: %v", err)
	}
	if got := f.state(cs); got != StatePublished {
		t.Errorf("state = %s, want published", got)
	}
}
