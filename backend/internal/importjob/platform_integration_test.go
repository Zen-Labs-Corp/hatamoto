//go:build integration

package importjob

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/platformimport"
	"hatamoto.dev/core/internal/wpimport"
)

const platformFeed = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/">
  <channel>
    <title>Job Notes</title>
    <link>https://jobs.example.test/</link>
    <item>
      <title>First job note</title>
      <link>https://jobs.example.test/notes/first</link>
      <guid isPermaLink="false">job-1</guid>
      <pubDate>Tue, 15 Apr 2025 10:00:00 +0000</pubDate>
      <content:encoded><![CDATA[<p>Hello from the job.</p>]]></content:encoded>
    </item>
    <item>
      <title>Second job note</title>
      <link>https://jobs.example.test/notes/second</link>
      <guid isPermaLink="false">job-2</guid>
      <pubDate>Wed, 16 Apr 2025 10:00:00 +0000</pubDate>
      <content:encoded><![CDATA[<p>Again.</p>]]></content:encoded>
    </item>
  </channel>
</rss>`

const platformMembersCSV = "email,subscribed_at,status\nreader@example.test,2025-01-01,active\n"

// platformRig is a Manager with the importer's services over a scratch database.
func platformRig(t *testing.T) *rig {
	t.Helper()
	pool := scratchPool(t)
	ctx := context.Background()
	db, err := database.New(ctx, config.DatabaseConfig{URL: pool.Config().ConnString(), MaxConnections: 4, MinConnections: 1, MaxConnLifetime: time.Hour, MaxConnIdleTime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	r := &rig{t: t, pool: pool, release: make(chan struct{})}
	r.m = New(Config{Pool: pool, Deps: wpimport.NewDeps(db, wpimport.DepsConfig{MediaDir: t.TempDir()}, quiet),
		Key: DeriveKey("jwt-secret-of-the-server-0123456789"), SpoolDir: filepath.Join(t.TempDir(), "spool"), Logger: quiet, NoSweepLoop: true})
	t.Cleanup(r.m.Close)
	return r
}

func (r *rig) waitStatus(id uuid.UUID, want string) {
	r.t.Helper()
	for i := 0; i < 1000; i++ {
		if s := r.status(id); s == want {
			return
		} else if s == StatusFailed && want != StatusFailed {
			var msg string
			_ = r.pool.QueryRow(context.Background(), `SELECT error FROM hatamoto_import_runs WHERE id = $1`, id).Scan(&msg)
			r.t.Fatalf("run failed while waiting for %s: %s", want, msg)
		}
		time.Sleep(10 * time.Millisecond)
	}
	r.t.Fatalf("run is %s, want %s", r.status(id), want)
}

func TestPlatformBeginScanStart(t *testing.T) {
	r := platformRig(t)
	ctx := context.Background()
	actor := Actor{ID: uuid.New(), Email: "owner@example.test"}
	if _, err := r.pool.Exec(ctx, `INSERT INTO hatamoto_users (id, email, role) VALUES ($1, $2, 'owner')`, actor.ID, actor.Email); err != nil {
		t.Fatal(err)
	}
	id, err := r.m.Begin(ctx, actor, Source{Platform: platformimport.SourceFeed, WXR: strings.NewReader(platformFeed), WXRName: "notes.xml"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = r.pool.Exec(ctx, `DELETE FROM hatamoto_entities WHERE metadata->>'import_key' LIKE 'feed:%'`)
	})
	r.waitStatus(id, StatusScanned)

	run, err := r.m.GetSource(ctx, id, platformimport.SourceFeed)
	if err != nil {
		t.Fatal(err)
	}
	if run.Platform == nil || run.Platform.Posts.Total != 2 || run.Kind != KindFile || run.Source != platformimport.SourceFeed {
		t.Fatalf("scanned run = %+v, platform %+v", run, run.Platform)
	}
	if _, err := r.m.Get(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("WordPress Get of a platform run = %v, want ErrNotFound", err)
	}

	if err := r.m.Start(ctx, id, actor, "", Options{Drafts: true}, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	r.waitStatus(id, StatusCompleted)
	r.waitFree(id)
	run, err = r.m.GetSource(ctx, id, platformimport.SourceFeed)
	if err != nil {
		t.Fatal(err)
	}
	if run.PlatformResult == nil || run.PlatformResult.Created != 2 || run.Platform == nil {
		t.Fatalf("completed run result = %+v", run.PlatformResult)
	}
	if len(run.Redirects) == 0 {
		t.Fatalf("completed platform run has no redirects for the report: %+v", run.PlatformResult)
	}
	if _, err := os.Stat(r.m.spoolPath(id)); !os.IsNotExist(err) {
		t.Fatalf("the spooled file is still there: %v", err)
	}
}

func TestPlatformMemberFileRefused(t *testing.T) {
	r := platformRig(t)
	ctx := context.Background()
	id, err := r.m.Begin(ctx, Actor{}, Source{Platform: platformimport.SourceSubstack, WXR: strings.NewReader(platformMembersCSV), WXRName: "subscribers.csv"})
	if err != nil {
		t.Fatal(err)
	}
	r.waitStatus(id, StatusFailed)
	run, err := r.m.GetSource(ctx, id, platformimport.SourceSubstack)
	if err != nil {
		t.Fatal(err)
	}
	if run.Error != platformimport.MemberFileMessage(false) {
		t.Fatalf("error = %q", run.Error)
	}
}
