package supervisor

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"hatamoto.dev/core/internal/jsonx"
)

const (
	// EnvRestoreAdminURL carries the restore helper's database URL to the supervisor; it is never passed to the child.
	EnvRestoreAdminURL = "HATAMOTO_RESTORE_ADMIN_URL"
	// EnvRestoreReady tells the child the supervisor can run an in-place restore.
	EnvRestoreReady = "HATAMOTO_SUPERVISOR_RESTORE"
)

// Restore job phases.
const (
	// RestoreBackup is the phase while the pre-restore backup is taken.
	RestoreBackup = "backup"
	// RestoreRequested is the phase once the child asked the supervisor to restore.
	RestoreRequested = "requested"
	// RestoreRestoring is the phase while the site is stopped and the archive is applied.
	RestoreRestoring = "restoring"
	// RestoreGating is the phase while the restored site runs under the health gate.
	RestoreGating = "gating"
	// RestoreFinishing is the phase once the gate passed and the set-aside copy is being deleted. It is the
	// commit point: from here a stopped restore is finished, never put back.
	RestoreFinishing = "finishing"
	// RestoreDone is the final phase of a restore that passed the gate.
	RestoreDone = "done"
	// RestoreRolledBack is the final phase of a restore undone after a failed gate.
	RestoreRolledBack = "rolled_back"
	// RestoreFailed is the final phase of a restore that could not be applied.
	RestoreFailed = "failed"
)

// ErrNoSupervisor means no supervisor process holds the pid lock, so a restore cannot be handed over.
var ErrNoSupervisor = errors.New("no supervisor is running")

// RestoreJob is releases/restore.json, the hand-over between the admin and the supervisor.
type RestoreJob struct {
	V           int       `json:"v"`
	ID          string    `json:"id"`
	Backup      string    `json:"backup"`
	Archive     string    `json:"archive"`
	PreRestore  string    `json:"pre_restore"`
	Actor       string    `json:"actor"`
	Phase       string    `json:"phase"`
	Error       string    `json:"error"`
	RequestedAt time.Time `json:"requested_at"`
	StartedAt   time.Time `json:"started_at"`
	FinishedAt  time.Time `json:"finished_at"`
	Recorded    bool      `json:"recorded"`
}

// Active reports whether the job is still in progress.
func (j *RestoreJob) Active() bool {
	switch j.Phase {
	case RestoreBackup, RestoreRequested, RestoreRestoring, RestoreGating, RestoreFinishing:
		return true
	}
	return false
}

// LoadRestoreJob reads the job file; a missing file gives nil, nil.
func LoadRestoreJob(path string) (*RestoreJob, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|noFollow, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("open restore job: %w", err)
	}
	b, err := io.ReadAll(io.LimitReader(f, 1<<20))
	f.Close()
	if err != nil {
		return nil, fmt.Errorf("read restore job: %w", err)
	}
	var j RestoreJob
	if err := jsonx.Unmarshal(b, &j, jsonx.StoredLoose); err != nil {
		return nil, fmt.Errorf("parse restore job: %w", err)
	}
	if j.V == 0 {
		j.V = 1
	}
	return &j, nil
}

// SaveRestoreJob writes the job file atomically with mode 0600.
func SaveRestoreJob(path string, j *RestoreJob) error {
	b, err := jsonx.Indent(j)
	if err != nil {
		return fmt.Errorf("encode restore job: %w", err)
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".restore-*.tmp")
	if err != nil {
		return fmt.Errorf("create restore job: %w", err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		tmp.Close()
		return fmt.Errorf("write restore job: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("sync restore job: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close restore job: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("replace restore job: %w", err)
	}
	return syncDir(dir)
}

// UpdateRestoreJob loads the job under the state lock, applies fn and saves it; a missing job is passed to fn as an empty one.
func UpdateRestoreJob(c Config, fn func(j *RestoreJob) error) error {
	l := NewLayout(c.Data)
	// A fresh data dir has no releases dir yet; the lock file lives in it.
	if err := os.MkdirAll(l.Releases, 0o755); err != nil {
		return fmt.Errorf("create releases dir: %w", err)
	}
	return WithLock(l.LockPath(), func() error {
		j, err := LoadRestoreJob(l.RestorePath())
		if err != nil {
			return err
		}
		if j == nil {
			j = &RestoreJob{V: 1}
		}
		if err := fn(j); err != nil {
			return err
		}
		return SaveRestoreJob(l.RestorePath(), j)
	})
}

// RequestRestore marks the job requested and wakes the supervisor, which then runs it.
func RequestRestore(c Config) error {
	l := NewLayout(c.Data)
	pid, ok := supervisorPID(l)
	if !ok {
		return ErrNoSupervisor
	}
	err := UpdateRestoreJob(c, func(j *RestoreJob) error {
		j.Phase = RestoreRequested
		return nil
	})
	if err != nil {
		return err
	}
	notify := c.notify
	if notify == nil {
		notify = hupProc
	}
	if err := notify(pid); err != nil {
		return fmt.Errorf("notify supervisor: %w", err)
	}
	return nil
}
