//go:build integration

package server

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"hatamoto.dev/core/audit"
	"hatamoto.dev/core/internal/admin"
	"hatamoto.dev/core/internal/auditlog"
	"hatamoto.dev/core/internal/formlink"
)

// DATABASE_URL=... go test -tags integration ./internal/server -run FormFileLinkCounts
func TestFormFileLinkCountsFromAudit(t *testing.T) {
	dsn := os.Getenv("HATAMOTO_TEST_DB_URL")
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}
	if dsn == "" {
		t.Skip("DATABASE_URL not set: skipping (needs Postgres)")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, scratchMigratedDB(t, dsn))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	sub, other := uuid.NewString(), uuid.NewString()
	rec := auditlog.Recorder{Pool: pool}
	add := func(action, target, field string) {
		t.Helper()
		err := rec.Record(ctx, nil, audit.Event{Actor: "plugin:board", ActorKind: audit.KindPlugin,
			Action: action, Target: target, Detail: map[string]any{"field": field}})
		if err != nil {
			t.Fatal(err)
		}
	}
	add(formlink.ActionLink, sub, "attachment")
	add(formlink.ActionLink, sub, "attachment")
	add(formlink.ActionDownload, sub, "attachment")
	add(formlink.ActionLink, sub, "cv")
	add(formlink.ActionLink, other, "attachment")
	add("forms.file.download", sub, "attachment") // an owner's own download does not count

	got, err := adminAuditLog{pool: pool}.fileLinkCounts(ctx, uuid.MustParse(sub))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]admin.FileLinkCounts{"attachment": {Links: 2, Downloads: 1}, "cv": {Links: 1}}
	if len(got) != len(want) || got["attachment"] != want["attachment"] || got["cv"] != want["cv"] {
		t.Errorf("counts = %+v, want %+v", got, want)
	}
	if got, err := (adminAuditLog{pool: pool}).fileLinkCounts(ctx, uuid.New()); err != nil || len(got) != 0 {
		t.Errorf("unknown submission = %+v %v", got, err)
	}
}
