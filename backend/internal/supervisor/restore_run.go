package supervisor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Restore helper modes passed to `hatamoto backup restore-in-place`.
const (
	restoreModeRun     = "run"
	restoreModePutBack = "put-back"
	restoreModeFinish  = "finish"
)

// RestoreExitNotStarted is the helper exit status for a run that refused before it moved anything aside.
const RestoreExitNotStarted = 3

// errNotStarted marks a helper run that changed nothing, so there is nothing of this job to put back.
var errNotStarted = errors.New("the restore changed nothing")

// execRestore runs one restore helper mode through the test seam or the real command.
func (s *sup) execRestore(ctx context.Context, bin, mode string) error {
	return s.cfg.restoreExec(ctx, bin, s.restoreEnv(), mode, s.layout.RestorePath())
}

// restoreEnv is the helper's environment: the base environment, which carries the admin URL, with the data dir set.
func (s *sup) restoreEnv() []string {
	base := s.baseEnv()
	out := make([]string, 0, len(base)+1)
	for _, kv := range base {
		if !strings.HasPrefix(kv, "HATAMOTO_DATA=") {
			out = append(out, kv)
		}
	}
	return append(out, "HATAMOTO_DATA="+s.cfg.Data)
}

// baseEnv is the configured environment, or the process one.
func (s *sup) baseEnv() []string {
	if s.cfg.Env != nil {
		return s.cfg.Env
	}
	return os.Environ()
}

// restoreEnabled reports whether the base environment carries the admin URL, so children may offer a restore.
func (s *sup) restoreEnabled() bool {
	for _, kv := range s.baseEnv() {
		if v, ok := strings.CutPrefix(kv, EnvRestoreAdminURL+"="); ok && v != "" {
			return true
		}
	}
	return false
}

// defaultRestoreExec runs the helper binary and logs its output line by line; it never logs the environment.
func defaultRestoreExec(log *slog.Logger) func(ctx context.Context, binary string, env []string, mode, job string) error {
	return func(ctx context.Context, binary string, env []string, mode, job string) error {
		cmd := exec.CommandContext(ctx, binary, "backup", "restore-in-place", mode, job)
		cmd.Env = env
		w := &lineLog{log: log, mode: mode}
		cmd.Stdout, cmd.Stderr = w, w
		err := cmd.Run()
		w.flush()
		if err != nil {
			var ee *exec.ExitError
			if mode == restoreModeRun && errors.As(err, &ee) && ee.ExitCode() == RestoreExitNotStarted {
				err = fmt.Errorf("%w: %w", errNotStarted, err)
			}
			return fmt.Errorf("restore helper %s: %w", mode, err)
		}
		return nil
	}
}

// lineLog is an io.Writer that logs each complete line it is given.
type lineLog struct {
	log  *slog.Logger
	mode string
	buf  bytes.Buffer
}

// Write logs the complete lines in p and keeps the rest for the next call.
func (w *lineLog) Write(p []byte) (int, error) {
	w.buf.Write(p)
	for {
		line, err := w.buf.ReadString('\n')
		if err != nil {
			w.buf.WriteString(line)
			return len(p), nil
		}
		w.emit(line)
	}
}

// flush logs a last line that had no newline.
func (w *lineLog) flush() {
	if w.buf.Len() > 0 {
		w.emit(w.buf.String())
		w.buf.Reset()
	}
}

// emit logs one line of helper output.
func (w *lineLog) emit(line string) {
	if line = strings.TrimRight(line, "\r\n"); line != "" {
		w.log.Info(line, "event", "restore", "mode", w.mode)
	}
}

// setRestorePhase records a phase change on the job file.
func (s *sup) setRestorePhase(phase string, mutate func(*RestoreJob)) {
	err := UpdateRestoreJob(s.cfg, func(j *RestoreJob) error {
		j.Phase = phase
		if mutate != nil {
			mutate(j)
		}
		return nil
	})
	if err != nil {
		s.log.Warn("cannot record restore phase", "event", "restore", "phase", phase, "err", err)
	}
}

// finishRestore removes the job's archive, then ends the job in a final phase.
func (s *sup) finishRestore(phase, errText string) {
	if job, err := LoadRestoreJob(s.layout.RestorePath()); err == nil && job != nil && job.Archive != "" &&
		strings.HasPrefix(filepath.Clean(job.Archive), s.layout.RestoreDir()+string(filepath.Separator)) {
		_ = os.Remove(job.Archive)
	}
	s.setRestorePhase(phase, func(j *RestoreJob) { j.Error, j.FinishedAt = errText, time.Now().UTC() })
	s.log.Info("restore ended", "event", "restore", "phase", phase, "reason", errText)
}

// restoreChoice names the binary the site is running now, so the helper and the gate use the same one.
func (s *sup) restoreChoice() Choice {
	if s.childName != "" {
		return Choice{Name: s.childName, Bootstrap: s.childName == RunBootstrap, Reason: "restore"}
	}
	c, err := s.choose()
	if err != nil {
		return Choice{Bootstrap: true, Name: RunBootstrap, Reason: "choice failed"}
	}
	return c
}

// runRestore restores the requested archive with the site stopped, then gates the restored site. A failed
// gate or restore puts the old database and media back. It returns errStopped when a stop request cut it short;
// the job then stays restoring or gating for recoverRestore.
func (s *sup) runRestore(ctx context.Context) error {
	job, err := LoadRestoreJob(s.layout.RestorePath())
	if err != nil || job == nil || job.Phase != RestoreRequested {
		return nil
	}
	s.setRestorePhase(RestoreRestoring, func(j *RestoreJob) { j.StartedAt = time.Now().UTC() })
	choice := s.restoreChoice()
	bin := s.binaryPath(choice)
	s.log.Info("restore starting", "event", "restore", "backup", job.Backup, "version", choice.Name)
	s.stopChild()
	if ctx.Err() != nil {
		return errStopped
	}
	if err := s.execRestore(ctx, bin, restoreModeRun); err != nil {
		if ctx.Err() != nil {
			return errStopped
		}
		s.log.Warn("restore failed, putting the site back", "event", "restore", "err", err)
		msg := err.Error()
		// A refused run moved nothing; a put-back would swap in a copy an earlier restore left.
		if !errors.Is(err, errNotStarted) {
			if perr := s.execRestore(ctx, bin, restoreModePutBack); perr != nil {
				s.log.Error("put back failed", "event", "restore", "err", perr)
				msg += "; put back failed: " + perr.Error()
			}
		}
		s.startChosen()
		s.finishRestore(RestoreFailed, msg)
		return nil
	}
	s.setRestorePhase(RestoreGating, nil)
	reason := s.probationWith(ctx, choice.Name, true)
	switch {
	case errors.Is(reason, errStopped):
		s.log.Info("restore interrupted by stop, will be undone at next start", "event", "restore")
		return errStopped
	case reason == nil:
		return s.finishRestoreOK(ctx, bin)
	}
	s.stopChild()
	msg := reason.Error()
	if perr := s.execRestore(ctx, bin, restoreModePutBack); perr != nil {
		s.log.Error("put back failed", "event", "restore", "err", perr)
		msg += "; put back failed: " + perr.Error()
	}
	s.startChosen()
	s.finishRestore(RestoreRolledBack, msg)
	s.crashes.reset()
	return nil
}

// finishRestoreOK drops the set-aside copy and records the restored site as the healthy baseline.
func (s *sup) finishRestoreOK(ctx context.Context, bin string) error {
	// Commit before deleting anything: a stop or crash from here on is finished at the next start.
	s.setRestorePhase(RestoreFinishing, nil)
	var note string
	if err := s.execRestore(ctx, bin, restoreModeFinish); err != nil {
		if ctx.Err() != nil {
			return errStopped
		}
		s.log.Warn("set-aside copy not removed", "event", "restore", "err", err)
		note = "set-aside copy not removed: " + err.Error()
	}
	err := s.update(func(st *State) error {
		st.PluginErrors, st.SmokeBaseline, st.RenderBaseline, st.BootFaultBaseline = s.pluginErrors, s.baseline, s.renderFirst, s.bootFaults
		st.BaselineAt = time.Now().UTC()
		return nil
	})
	if err != nil {
		s.log.Warn("cannot record restore baseline", "event", "restore", "err", err)
	}
	s.armProven()
	s.crashes.reset()
	s.finishRestore(RestoreDone, note)
	return nil
}

// recoverChoice is the binary a recovery helper runs from.
func (s *sup) recoverChoice() Choice {
	c, err := s.choose()
	if err != nil {
		return Choice{Bootstrap: true, Name: RunBootstrap}
	}
	return c
}

// recoverRestore settles a job a stopped supervisor left behind: a restore cut short is undone, one past the
// commit point is finished, a job that never started is failed.
func (s *sup) recoverRestore() {
	job, err := LoadRestoreJob(s.layout.RestorePath())
	if err != nil || job == nil || !job.Active() {
		return
	}
	switch job.Phase {
	case RestoreFinishing:
		msg := ""
		if err := s.execRestore(context.Background(), s.binaryPath(s.recoverChoice()), restoreModeFinish); err != nil {
			s.log.Warn("set-aside copy not removed", "event", "restore", "err", err)
			msg = "set-aside copy not removed: " + err.Error()
		}
		s.finishRestore(RestoreDone, msg)
	case RestoreRestoring, RestoreGating:
		msg := "interrupted: the supervisor stopped during the restore"
		if perr := s.execRestore(context.Background(), s.binaryPath(s.recoverChoice()), restoreModePutBack); perr != nil {
			s.log.Error("put back failed", "event", "restore", "err", perr)
			msg += "; put back failed: " + perr.Error()
		}
		s.finishRestore(RestoreRolledBack, msg)
	default:
		s.finishRestore(RestoreFailed, "interrupted")
	}
}
