package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sync"
	"time"

	"hatamoto.dev/core/internal/admin"
	"hatamoto.dev/core/internal/backup"
	"hatamoto.dev/core/internal/supervisor"
)

// adminBackupRestore implements admin.BackupRestoreService over the backup engine and the supervisor files.
type adminBackupRestore struct {
	eng         *backup.Engine
	sup         supervisor.Config // only Data is set
	version     string            // the version this site runs
	objectMedia bool              // media lives in object storage
	getenv      func(string) string
	running     func() bool // whether a supervisor holds the pid lock
	base        func() context.Context
	audit       func(ctx context.Context, e admin.AuditEvent)
	logger      *slog.Logger
	wg          sync.WaitGroup // background pre-restore backups
	poll        time.Duration  // how often watch looks at the job
}

var _ admin.BackupRestoreService = (*adminBackupRestore)(nil)

// newAdminBackupRestore builds the adapter; running defaults to the supervisor pid lock.
func newAdminBackupRestore(eng *backup.Engine, dataDir, version string, objectMedia bool, audit func(context.Context, admin.AuditEvent), logger *slog.Logger, base func() context.Context) *adminBackupRestore {
	if logger == nil {
		logger = slog.Default()
	}
	cfg := supervisor.Config{Data: dataDir}
	return &adminBackupRestore{
		eng: eng, sup: cfg, version: version, objectMedia: objectMedia, getenv: os.Getenv,
		running: func() bool { return supervisor.Running(cfg) },
		base:    base, audit: audit, logger: logger, poll: 2 * time.Second,
	}
}

// layout is the supervisor's file layout under the data directory.
func (r *adminBackupRestore) layout() supervisor.Layout { return supervisor.NewLayout(r.sup.Data) }

// Available says whether this site can restore from the admin at all.
func (r *adminBackupRestore) Available(context.Context) (bool, string) {
	switch {
	case !r.running():
		return false, "Restore needs the supervisor: this site is not running under hatamoto supervise."
	case r.getenv(supervisor.EnvRestoreReady) != "1":
		return false, "The supervisor has no restore database address (HATAMOTO_RESTORE_ADMIN_URL) or is older than this release."
	case r.objectMedia:
		return false, "Media is in object storage; restore with the command line."
	}
	return true, ""
}

// Check says whether backup id can be restored now.
func (r *adminBackupRestore) Check(ctx context.Context, id string) (bool, string) {
	if ok, reason := r.Available(ctx); !ok {
		return false, reason
	}
	if job, err := supervisor.LoadRestoreJob(r.layout().RestorePath()); err == nil && job != nil && job.Active() {
		return false, "A restore is already running."
	}
	infos, err := r.eng.List()
	if err != nil {
		r.logger.Error("restore check: list backups", "err", err)
		return false, "The backups could not be listed."
	}
	for _, i := range infos {
		if i.State == backup.StateRunning {
			return false, "Wait for the running backup to finish."
		}
	}
	const notRestorable = "Only a finished backup can be restored."
	info, err := r.eng.Get(id)
	if err != nil || info.State != backup.StateOK {
		return false, notRestorable
	}
	f, _, err := r.eng.Open(id)
	if err != nil {
		return false, notRestorable
	}
	path := f.Name()
	_ = f.Close()
	v, err := backup.ArchiveVersion(path)
	if err != nil {
		r.logger.Error("restore check: read the archive version", "id", id, "err", err)
		return false, "This backup cannot be read."
	}
	if v != r.version {
		return false, fmt.Sprintf("This backup is from %s, this site runs %s.", v, r.version)
	}
	return true, ""
}

// Start records the job, takes the pre-restore backup in the background and then asks the supervisor to restore.
func (r *adminBackupRestore) Start(ctx context.Context, id, actor string) error {
	if ok, reason := r.Check(ctx, id); !ok {
		return errors.New(reason)
	}
	now := time.Now().UTC()
	err := supervisor.UpdateRestoreJob(r.sup, func(j *supervisor.RestoreJob) error {
		if j.Active() {
			return errors.New("a restore is already running")
		}
		*j = supervisor.RestoreJob{V: 1, ID: now.Format("20060102T150405Z"), Backup: id, Actor: actor, Phase: supervisor.RestoreBackup, RequestedAt: now}
		return nil
	})
	if err != nil {
		return fmt.Errorf("record restore job: %w", err)
	}
	parent := context.Background()
	if r.base != nil {
		if c := r.base(); c != nil {
			parent = c
		}
	}
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		r.run(parent, id)
	}()
	go r.watch(parent)
	return nil
}

// run takes the pre-restore backup, stages the archive and requests the restore; any failure ends the job as failed.
func (r *adminBackupRestore) run(ctx context.Context, id string) {
	info, work, err := r.eng.Begin(ctx, backup.Request{Kind: backup.KindPreRestore, Wait: backup.DefaultWait})
	if err == nil {
		_, err = work(ctx)
	}
	if err != nil {
		r.fail(fmt.Errorf("take the fresh backup: %w", err))
		return
	}
	dst, err := r.stage(id)
	if err != nil {
		r.fail(err)
		return
	}
	err = supervisor.UpdateRestoreJob(r.sup, func(j *supervisor.RestoreJob) error {
		j.Archive, j.PreRestore = dst, info.ID
		return nil
	})
	if err == nil {
		err = supervisor.RequestRestore(r.sup)
	}
	if err != nil {
		_ = os.Remove(dst)
		r.fail(err)
	}
}

// stage puts the archive of backup id where the supervisor reads it: a hard link, or a copy across file systems.
func (r *adminBackupRestore) stage(id string) (string, error) {
	f, _, err := r.eng.Open(id)
	if err != nil {
		return "", fmt.Errorf("open the backup: %w", err)
	}
	defer f.Close()
	dir := r.layout().RestoreDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create the restore directory: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil { // MkdirAll keeps the mode of a directory that exists
		return "", fmt.Errorf("secure the restore directory: %w", err)
	}
	dst := dir + string(os.PathSeparator) + id + ".tar"
	_ = os.Remove(dst)
	if err := os.Link(f.Name(), dst); err == nil {
		return dst, nil
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", fmt.Errorf("stage the backup: %w", err)
	}
	_, err = io.Copy(out, f)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(dst)
		return "", fmt.Errorf("stage the backup: %w", err)
	}
	return dst, nil
}

// fail ends the job as failed with the reason.
func (r *adminBackupRestore) fail(cause error) {
	r.logger.Error("backup restore", "err", cause)
	err := supervisor.UpdateRestoreJob(r.sup, func(j *supervisor.RestoreJob) error {
		j.Phase, j.Error, j.FinishedAt = supervisor.RestoreFailed, cause.Error(), time.Now().UTC()
		return nil
	})
	if err != nil {
		r.logger.Error("backup restore: record failure", "err", err)
	}
}

// Status is the current or last restore.
func (r *adminBackupRestore) Status(context.Context) (admin.RestoreStatus, bool) {
	j, err := supervisor.LoadRestoreJob(r.layout().RestorePath())
	if err != nil || j == nil || j.Phase == "" {
		return admin.RestoreStatus{}, false
	}
	return admin.RestoreStatus{
		Backup: j.Backup, PreRestore: j.PreRestore, Phase: j.Phase, Error: j.Error,
		RequestedAt: j.RequestedAt, FinishedAt: j.FinishedAt,
	}, true
}

// failOrphaned ends a job still in the backup phase when the site boots: the process that took the fresh
// backup is gone, and the job would otherwise block every restore.
func (r *adminBackupRestore) failOrphaned() {
	err := supervisor.UpdateRestoreJob(r.sup, func(j *supervisor.RestoreJob) error {
		if j.Phase == supervisor.RestoreBackup {
			j.Phase, j.Error, j.FinishedAt = supervisor.RestoreFailed, "the site restarted before the restore began", time.Now().UTC()
		}
		return nil
	})
	if err != nil {
		r.logger.Error("backup restore: end orphaned job", "err", err)
	}
}

// watch records the outcome of the job once it ends, also while this site keeps running: a restore that
// passes the gate ends under the site it restored, a failure before the hand-over under the old one.
func (r *adminBackupRestore) watch(ctx context.Context) {
	for {
		r.RecordOutcome(ctx)
		j, err := supervisor.LoadRestoreJob(r.layout().RestorePath())
		if err != nil || j == nil || !j.Active() {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(r.poll):
		}
	}
}

// RecordOutcome audits a restore that ended while the site was down, once.
func (r *adminBackupRestore) RecordOutcome(ctx context.Context) {
	err := supervisor.UpdateRestoreJob(r.sup, func(j *supervisor.RestoreJob) error {
		if j.Phase == "" || j.Active() || j.Recorded {
			return nil
		}
		r.audit(ctx, admin.AuditEvent{
			Actor: j.Actor, Action: "backups.restore." + j.Phase, Target: j.Backup,
			Detail: map[string]any{"id": j.Backup, "pre_restore": j.PreRestore, "actor": j.Actor, "requested_at": j.RequestedAt, "error": j.Error},
		})
		j.Recorded = true
		return nil
	})
	if err != nil {
		r.logger.Error("backup restore: record outcome", "err", err)
	}
}
