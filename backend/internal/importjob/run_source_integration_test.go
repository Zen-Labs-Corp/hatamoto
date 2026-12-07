//go:build integration

package importjob

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestSourceAwareRuns(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	var feed uuid.UUID
	if err := r.pool.QueryRow(ctx, `INSERT INTO hatamoto_import_runs (source, source_ref, status, options)
		VALUES ('feed', 'feed:example', 'scanned', '{"kind":"file","file":"a.xml"}') RETURNING id`).Scan(&feed); err != nil {
		t.Fatal(err)
	}
	wp := r.run(StatusScanned)

	if _, err := r.m.Get(ctx, feed); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get(feed run) = %v, want ErrNotFound", err)
	}
	got, err := r.m.GetSource(ctx, feed, "feed")
	if err != nil || got.Source != "feed" {
		t.Fatalf("GetSource = %+v, %v", got, err)
	}
	if _, err := r.m.GetSource(ctx, wp, "feed"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetSource(wp run, feed) = %v, want ErrNotFound", err)
	}
	if run, err := r.m.Get(ctx, wp); err != nil || run.Source != "wordpress" {
		t.Fatalf("Get(wp) = %+v, %v", run, err)
	}

	recent, err := r.m.Recent(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range recent {
		if x.ID == feed {
			t.Fatal("Recent lists a feed run")
		}
	}
	if len(recent) != 1 || recent[0].ID != wp {
		t.Fatalf("Recent = %+v", recent)
	}
	rf, err := r.m.RecentSource(ctx, "feed", 10)
	if err != nil || len(rf) != 1 || rf[0].ID != feed {
		t.Fatalf("RecentSource(feed) = %+v, %v", rf, err)
	}
}
