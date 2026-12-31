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

	"hatamoto.dev/core/internal/backup"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/supervisor"
)

const restoreInPlaceUsage = "usage: hatamoto backup restore-in-place <run|put-back|finish> <job.json>"

// runBackupRestoreInPlace is run by the supervisor with the site stopped: run restores the job's archive in
// place, put-back returns the set-aside database and media, finish drops them. The superuser URL comes only
// from the environment, never from a flag, so it does not show in a process list.
func runBackupRestoreInPlace(ctx context.Context, args []string, out io.Writer, logger *slog.Logger) error {
	if len(args) != 2 {
		return errors.New(restoreInPlaceUsage)
	}
	mode, jobPath := args[0], args[1]
	switch mode {
	case "run", "put-back", "finish":
	default:
		return fmt.Errorf("unknown mode %q\n%s", mode, restoreInPlaceUsage)
	}
	job, err := supervisor.LoadRestoreJob(jobPath)
	if err != nil {
		return err
	}
	if job == nil {
		return fmt.Errorf("restore job %s does not exist", jobPath)
	}
	layout := supervisor.NewLayout(config.ResolveDataDir())
	if mode == "run" {
		if err := archiveInRestoreDir(layout.RestoreDir(), job.Archive); err != nil {
			return err
		}
	}
	admin := os.Getenv(supervisor.EnvRestoreAdminURL)
	if admin == "" {
		return errors.New(supervisor.EnvRestoreAdminURL + " is not set")
	}
	if err := checkOwner(layout); err != nil {
		return err
	}
	ver, _ := buildInfo()
	mediaStore, err := media.NewStoreFromEnv(os.Getenv, "/media")
	if err != nil {
		return err
	}
	privDir, privStore := privateMediaFromEnv()
	p := backup.InPlace{
		AdminURL:    admin,
		DatabaseURL: directDatabaseURL(),
		MediaDir:    mediaDirOr(os.Getenv("MEDIA_UPLOAD_DIR")),
		PrivateDir:  privDir,
		SecretsDir:  secretsDirFromEnv(),
		Data:        config.ResolveDataDir(),
		Version:     ver,
		ObjectMedia: mediaStore != nil || privStore != nil,
		Exec:        backup.OSExec,
		Trust:       trustIDs(logger),
		Log:         logger,
	}
	switch mode {
	case "run":
		plan, err := p.Run(ctx, job.Archive)
		if err != nil {
			return reportRestoreRefusal(out, err)
		}
		plan.Print(out)
		return nil
	case "put-back":
		return p.PutBack(ctx)
	}
	return p.Finish(ctx)
}

// archiveInRestoreDir refuses an archive path that is not a file under the restore staging directory.
func archiveInRestoreDir(dir, archive string) error {
	if archive == "" {
		return errors.New("the restore job names no archive")
	}
	clean := filepath.Clean(archive)
	if !filepath.IsAbs(clean) || !strings.HasPrefix(clean, filepath.Clean(dir)+string(filepath.Separator)) {
		return fmt.Errorf("the restore archive must be under %s", dir)
	}
	return nil
}

// reportRestoreRefusal prints each refusal reason on its own line and returns the error.
func reportRestoreRefusal(out io.Writer, err error) error {
	if errors.Is(err, backup.ErrLeftover) {
		fmt.Fprintln(out, "refused:", err)
		return exitError{code: supervisor.RestoreExitNotStarted}
	}
	var ref *backup.RefusalError
	if errors.As(err, &ref) {
		for _, r := range ref.Reasons {
			fmt.Fprintln(out, "refused:", r)
		}
	}
	return err
}
