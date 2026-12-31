package supervisor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// execLog records the restore helper calls a test supervisor makes.
type execLog struct {
	mu    sync.Mutex
	modes []string
	envs  [][]string
	fail  map[string]error
}

func (e *execLog) run(_ context.Context, _ string, env []string, mode, _ string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.modes = append(e.modes, mode)
	e.envs = append(e.envs, env)
	return e.fail[mode]
}

func (e *execLog) list() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.modes...)
}

// restoreBox is a harness with one release running, a restore archive staged and the helper faked.
type restoreBox struct {
	*harness
	ex      *execLog
	archive string
}

func newRestoreBox(t *testing.T, phase string) *restoreBox {
	t.Helper()
	h := newHarness(t)
	h.release("v1.0.0")
	h.seed(&State{Run: RunRelease, CurrentSeen: "v1.0.0", SmokeBaseline: map[string]int{"GET /": 200}, BaselineAt: time.Now().UTC()}, "v1.0.0", "")
	b := &restoreBox{harness: h, ex: &execLog{fail: map[string]error{}}}
	if err := os.MkdirAll(h.l.RestoreDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	b.archive = filepath.Join(h.l.RestoreDir(), "a.tar")
	if err := os.WriteFile(b.archive, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	job := &RestoreJob{V: 1, ID: "r1", Archive: b.archive, Phase: phase}
	if err := SaveRestoreJob(h.l.RestorePath(), job); err != nil {
		t.Fatal(err)
	}
	s := h.build()
	s.cfg.restoreExec = b.ex.run
	s.cfg.Env = []string{"PATH=/bin", EnvRestoreAdminURL + "=postgres://admin@h/db"}
	return b
}

func (b *restoreBox) job() *RestoreJob {
	b.t.Helper()
	j, err := LoadRestoreJob(b.l.RestorePath())
	if err != nil || j == nil {
		b.t.Fatalf("job: %v %v", j, err)
	}
	return j
}

func (b *restoreBox) await(phase string) {
	b.t.Helper()
	eventually(b.t, "job phase "+phase, func() bool {
		j, err := LoadRestoreJob(b.l.RestorePath())
		return err == nil && j != nil && j.Phase == phase
	})
}

func (b *restoreBox) gates() (n int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, g := range b.gateCfgs {
		if !g.Initial {
			n++
		}
	}
	return n
}

func (b *restoreBox) wantModes(want ...string) {
	b.t.Helper()
	if got := b.ex.list(); strings.Join(got, ",") != strings.Join(want, ",") {
		b.t.Fatalf("helper modes = %v, want %v", got, want)
	}
}

func TestRestorePassesTheGate(t *testing.T) {
	b := newRestoreBox(t, "")
	b.run()
	eventually(t, "first child", func() bool { return b.lastStart() == "v1.0.0" })
	b.request()
	b.await(RestoreDone)
	b.wantModes("run", "finish")
	if got := b.startsList(); len(got) != 2 || b.gates() != 1 {
		t.Fatalf("starts %v, gates %d", got, b.gates())
	}
	b.mu.Lock()
	stale := b.gateCfgs[len(b.gateCfgs)-1].StaleBaseline
	b.mu.Unlock()
	if !stale {
		t.Error("the gate after a restore must ignore the old baseline")
	}
	if _, err := os.Stat(b.archive); !os.IsNotExist(err) {
		t.Error("archive not removed")
	}
	if j := b.job(); j.Error != "" || j.StartedAt.IsZero() || j.FinishedAt.IsZero() {
		t.Errorf("job %+v", j)
	}
	if st := b.state(); st.Pending != nil || st.Phase != "idle" || len(st.Bad) != 0 {
		t.Errorf("state %+v", st)
	}
	if _, err := os.Stat(b.l.EventsPath()); err == nil {
		t.Error("a restore must not write events.jsonl")
	}
}

func TestRestoreFailingGateRollsBack(t *testing.T) {
	b := newRestoreBox(t, "")
	b.gateErrs = map[string][]error{"v1.0.0": {errors.New("smoke failed: GET / (500)")}}
	b.run()
	eventually(t, "first child", func() bool { return b.lastStart() == "v1.0.0" })
	b.request()
	b.await(RestoreRolledBack)
	eventually(t, "old child again", func() bool { return len(b.startsList()) == 3 })
	b.wantModes("run", "put-back")
	if b.gates() != 1 {
		t.Errorf("gates = %d, want 1 (no gate on the put-back start)", b.gates())
	}
	if j := b.job(); !strings.Contains(j.Error, "500") {
		t.Errorf("job %+v", j)
	}
	if st := b.state(); len(st.Bad) != 0 {
		t.Errorf("a failed restore must not bad-list a release: %+v", st.Bad)
	}
}

func TestRestoreRunErrorPutsBack(t *testing.T) {
	b := newRestoreBox(t, "")
	b.ex.fail["run"] = errors.New("boom")
	b.run()
	eventually(t, "first child", func() bool { return b.lastStart() == "v1.0.0" })
	b.request()
	b.await(RestoreFailed)
	b.wantModes("run", "put-back")
	if j := b.job(); !strings.Contains(j.Error, "boom") {
		t.Errorf("job %+v", j)
	}
	eventually(t, "old child again", func() bool { return len(b.startsList()) == 2 })
	if b.gates() != 0 {
		t.Errorf("gates = %d", b.gates())
	}
}

// A leftover set-aside copy makes the run refuse before it moves anything: no put-back may follow, or the
// older copy would replace the live site.
func TestRestoreRefusedRunDoesNotPutBack(t *testing.T) {
	b := newRestoreBox(t, "")
	b.ex.fail["run"] = errNotStarted
	b.run()
	eventually(t, "first child", func() bool { return b.lastStart() == "v1.0.0" })
	b.request()
	b.await(RestoreFailed)
	b.wantModes("run")
	eventually(t, "site started again", func() bool { return len(b.startsList()) == 2 })
}

func TestRestoreFinishErrorStaysDone(t *testing.T) {
	b := newRestoreBox(t, "")
	b.ex.fail["finish"] = errors.New("drop failed")
	b.run()
	eventually(t, "first child", func() bool { return b.lastStart() == "v1.0.0" })
	b.request()
	b.await(RestoreDone)
	if j := b.job(); !strings.HasPrefix(j.Error, "set-aside copy not removed") {
		t.Errorf("job %+v", j)
	}
}

func TestRecoverInterruptedRestore(t *testing.T) {
	for _, c := range []struct {
		phase, final string
		modes        []string
	}{
		{RestoreGating, RestoreRolledBack, []string{"put-back"}},
		{RestoreRestoring, RestoreRolledBack, []string{"put-back"}},
		{RestoreRequested, RestoreFailed, nil},
		{RestoreBackup, RestoreFailed, nil},
	} {
		t.Run(c.phase, func(t *testing.T) {
			b := newRestoreBox(t, c.phase)
			b.run()
			b.await(c.final)
			b.wantModes(c.modes...)
			eventually(t, "child", func() bool { return b.lastStart() == "v1.0.0" })
			if _, err := os.Stat(b.archive); !os.IsNotExist(err) {
				t.Error("archive not removed")
			}
			if !strings.Contains(b.job().Error, "interrupted") {
				t.Errorf("job %+v", b.job())
			}
		})
	}
}

// A crash while the set-aside copy is being deleted must complete the delete: a put-back would pair the
// restored database with the old media.
func TestRecoverFinishingRestoreFinishes(t *testing.T) {
	b := newRestoreBox(t, RestoreFinishing)
	b.run()
	b.await(RestoreDone)
	b.wantModes("finish")
	eventually(t, "child", func() bool { return b.lastStart() == "v1.0.0" })
	if j := b.job(); j.Error != "" {
		t.Errorf("job %+v", j)
	}
}

func TestRestoreCommitsBeforeFinish(t *testing.T) {
	b := newRestoreBox(t, "")
	var phase string
	b.s.cfg.restoreExec = func(ctx context.Context, bin string, env []string, mode, job string) error {
		if mode == "finish" {
			phase = b.job().Phase
		}
		return b.ex.run(ctx, bin, env, mode, job)
	}
	b.run()
	eventually(t, "first child", func() bool { return b.lastStart() == "v1.0.0" })
	b.request()
	b.await(RestoreDone)
	if phase != RestoreFinishing {
		t.Errorf("phase during finish = %q, want %q", phase, RestoreFinishing)
	}
}

func TestHupWithIdleJobDoesNothing(t *testing.T) {
	b := newRestoreBox(t, RestoreDone)
	b.run()
	eventually(t, "first child", func() bool { return b.lastStart() == "v1.0.0" })
	b.s.poke()
	time.Sleep(50 * time.Millisecond)
	b.wantModes()
	if len(b.startsList()) != 1 {
		t.Fatalf("starts %v", b.startsList())
	}
}

func TestChildRestoreFlag(t *testing.T) {
	var got [][]string
	h := newHarness(t)
	s := h.build()
	s.cfg.launch = func(path string, env []string) (proc, error) { got = append(got, env); return newFakeProc(), nil }
	s.cfg.Env = []string{"PATH=/bin", EnvRestoreAdminURL + "=postgres://admin@h/db"}
	s.startChild(Choice{Bootstrap: true, Name: RunBootstrap})
	s.cfg.Env = []string{"PATH=/bin"}
	s.startChild(Choice{Bootstrap: true, Name: RunBootstrap})
	has := func(env []string, kv string) bool {
		for _, e := range env {
			if e == kv {
				return true
			}
		}
		return false
	}
	if !has(got[0], EnvRestoreReady+"=1") {
		t.Errorf("no ready flag: %v", got[0])
	}
	if has(got[1], EnvRestoreReady+"=1") {
		t.Errorf("ready flag without an admin URL: %v", got[1])
	}
	for _, env := range got {
		if strings.Contains(strings.Join(env, "\n"), EnvRestoreAdminURL) {
			t.Errorf("admin URL leaked to the child: %v", env)
		}
	}
}

func TestRestoreHelperEnvKeepsAdminURL(t *testing.T) {
	b := newRestoreBox(t, "")
	b.run()
	eventually(t, "first child", func() bool { return b.lastStart() == "v1.0.0" })
	b.request()
	b.await(RestoreDone)
	env := strings.Join(b.ex.envs[0], "\n")
	if !strings.Contains(env, EnvRestoreAdminURL+"=postgres://admin@h/db") || !strings.Contains(env, "HATAMOTO_DATA="+b.l.Data) {
		t.Errorf("helper env %v", b.ex.envs[0])
	}
}

// h returns the harness, so a test reads as b.run().
func (b *restoreBox) h() *harness { return b.harness }

// request marks the job requested and wakes the supervisor.
func (b *restoreBox) request() {
	b.t.Helper()
	if err := UpdateRestoreJob(Config{Data: b.l.Data}, func(j *RestoreJob) error { j.Phase = RestoreRequested; return nil }); err != nil {
		b.t.Fatal(err)
	}
	b.s.poke()
}
