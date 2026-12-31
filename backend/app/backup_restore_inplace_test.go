package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/backup"
	"hatamoto.dev/core/internal/supervisor"
)

func TestRestoreInPlaceArgs(t *testing.T) {
	data := t.TempDir()
	t.Setenv("HATAMOTO_DATA", data)
	t.Setenv(supervisor.EnvRestoreAdminURL, "")
	l := supervisor.NewLayout(data)
	if err := os.MkdirAll(l.RestoreDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	save := func(archive string) string {
		path := filepath.Join(l.Releases, "job.json")
		if err := supervisor.SaveRestoreJob(path, &supervisor.RestoreJob{V: 1, Archive: archive}); err != nil {
			t.Fatal(err)
		}
		return path
	}
	run := func(args ...string) error {
		return runBackupRestoreInPlace(context.Background(), args, io.Discard, slog.New(slog.NewTextHandler(io.Discard, nil)))
	}
	inside := filepath.Join(l.RestoreDir(), "a.tar")
	for _, c := range []struct {
		name string
		args func() []string
		want string
	}{
		{"no args", func() []string { return nil }, "usage"},
		{"unknown mode", func() []string { return []string{"bogus", save(inside)} }, "unknown mode"},
		{"missing job", func() []string { return []string{"run", filepath.Join(data, "none.json")} }, "does not exist"},
		{"outside archive", func() []string { return []string{"run", save(filepath.Join(data, "backups", "a.tar"))} }, "must be under"},
		{"dotdot archive", func() []string { return []string{"run", save(l.RestoreDir() + "/../a.tar")} }, "must be under"},
		{"missing admin url", func() []string { return []string{"put-back", save(inside)} }, "HATAMOTO_RESTORE_ADMIN_URL is not set"},
		{"missing admin url on run", func() []string { return []string{"run", save(inside)} }, "HATAMOTO_RESTORE_ADMIN_URL is not set"},
	} {
		err := run(c.args()...)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
	}
}

func TestLeftoverRefusalExitsNotStarted(t *testing.T) {
	err := reportRestoreRefusal(io.Discard, fmt.Errorf("prepare: %w", backup.ErrLeftover))
	var ee exitError
	if !errors.As(err, &ee) || ee.code != supervisor.RestoreExitNotStarted {
		t.Fatalf("err = %v, want exit %d", err, supervisor.RestoreExitNotStarted)
	}
}
