//go:build integration

package pluginhost

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/hooks"
	"hatamoto.dev/core/internal/pluginhost/plugintest"
	"hatamoto.dev/core/internal/plugrun"
	"hatamoto.dev/sdk"
)

const cronPlugin = "cronplug"

// fakeGate stands in for the server's StandingGate.
type fakeGate struct {
	mu        sync.Mutex
	active    bool
	readStore bool
	activeAsk int
	published []int64
}

func (g *fakeGate) Active(context.Context, string, string) (bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.activeAsk++
	return g.active, nil
}

func (g *fakeGate) ReadStore(context.Context, string, string) (bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.readStore, nil
}

func (g *fakeGate) AutoPublish(_ context.Context, _, _ string, id int64) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.published = append(g.published, id)
	return nil
}

type cronRig struct {
	*driverRig
	rt    *Runtime
	sched *fakeScheduler
	gate  *fakeGate
	feed  *httptest.Server
	hits  atomic.Int32 // requests the feed has served
}

// newCronRig loads a plugin whose "tick" cron job is bound to a run with a
// standing approval block, over the driver rig's run store and changesets.
func newCronRig(t *testing.T) *cronRig {
	t.Helper()
	d := newDriverRig(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	rt, err := NewRuntime(log, hooks.New(log), cacheDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rt.Close(context.Background()) })
	r := &cronRig{driverRig: d, rt: rt, sched: &fakeScheduler{}, gate: &fakeGate{active: true}}
	r.feed = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		r.hits.Add(1)
		w.Write([]byte(`{}`))
	}))
	t.Cleanup(r.feed.Close)
	feedURL, _ := url.Parse(r.feed.URL)
	rt.Configure(Config{Services: Services{Runs: d.runs, Changesets: d.eng, Fetcher: NewFetcherForTests()}, Scheduler: r.sched})
	if err := rt.Grants().Set(context.Background(), cronPlugin, []sdk.Permission{sdk.PermHTTPFetch}); err != nil {
		t.Fatal(err)
	}
	rt.SetStandingGate(r.gate)
	m := sdk.Manifest{Name: cronPlugin, Version: "0.1.0", SDK: "^0.17",
		Permissions: []sdk.Permission{sdk.PermHTTPFetch, sdk.PermHTTPFetchAny}, AllowedHosts: []string{feedURL.Host, "*"},
		Cron: []sdk.CronJob{{Name: "tick", Every: "1h"}},
		Runs: []sdk.Run{{Name: "sync", Title: "Sync", Stages: []string{sdk.RunPhaseFetch, sdk.RunPhaseTransform},
			Cron: "tick", StandingApproval: &sdk.StandingApproval{Fields: []string{"price"}, Schemas: []string{"calendar-event"}}}}}
	if err := m.Validate(); err != nil {
		t.Fatal(err)
	}
	if st := rt.Load(context.Background(), m, plugintest.Build(t, "cronrun")); !st.Loaded {
		t.Fatalf("plugin not loaded: %s", st.Error)
	}
	t.Cleanup(func() {
		_, _ = d.db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_runs WHERE plugin = $1`, cronPlugin)
	})
	return r
}

func (r *cronRig) tick() error {
	r.sched.mu.Lock()
	fn := r.sched.fns[cronID(cronPlugin, "tick")]
	r.sched.mu.Unlock()
	if fn == nil {
		r.t.Fatal("the bound cron job is not scheduled")
	}
	return fn(context.Background())
}

func (r *cronRig) runs2() []plugrun.Run {
	r.t.Helper()
	all, err := r.runs.Recent(context.Background(), cronPlugin, 10)
	if err != nil {
		r.t.Fatal(err)
	}
	return all
}

// A tick starts the run through StartRun: the run row says "cron", it has a
// changeset that is still staged when the gate is asked, and the runtime
// itself publishes nothing (ADR 0004 invariant 1).
func TestCronRunAutoPublishUsesChangeset(t *testing.T) {
	r := newCronRig(t)
	if err := r.tick(); err != nil {
		t.Fatal(err)
	}
	r.rt.WaitRuns()
	runs := r.runs2()
	if len(runs) != 1 || runs[0].Trigger != plugrun.TriggerCron || runs[0].State != plugrun.StateFinished {
		t.Fatalf("runs = %+v", runs)
	}
	if runs[0].ChangesetID == nil {
		t.Fatal("the cron run has no changeset")
	}
	if got := r.gate.published; len(got) != 1 || got[0] != *runs[0].ChangesetID {
		t.Fatalf("gate was asked about %v, want the run's changeset %d", got, *runs[0].ChangesetID)
	}
	if got := r.changesetState(*runs[0].ChangesetID); got != changeset.StateStaged {
		t.Fatalf("changeset is %s: only the gate may publish", got)
	}
}

// A cron started run has no owner to confirm hosts, so it gets the manifest's
// allowed_hosts (never "*") and its fetch phase can read from them.
func TestCronStartedRunFetchesFromAllowedHost(t *testing.T) {
	r := newCronRig(t)
	if err := r.tick(); err != nil {
		t.Fatal(err)
	}
	r.rt.WaitRuns()
	run := r.runs2()[0]
	if run.State != plugrun.StateFinished || r.hits.Load() != 1 {
		t.Fatalf("state %s (%q), feed served %d requests", run.State, run.Reason, r.hits.Load())
	}
	for _, h := range run.Hosts {
		if h == "*" {
			t.Fatalf("hosts %v include the wildcard", run.Hosts)
		}
	}
}

// A cron started run goes through the same phase table as an owner's run.
func TestCronStartedRunUsesRunPhases(t *testing.T) {
	r := newCronRig(t)
	if err := r.tick(); err != nil {
		t.Fatal(err)
	}
	r.rt.WaitRuns()
	run := r.runs2()[0]
	if run.Phase != plugrun.PhaseTransform || run.Steps != 2 { // fetch, then transform
		t.Fatalf("phase %s after %d steps, reason %q", run.Phase, run.Steps, run.Reason)
	}
}

// Without an active approval a tick starts nothing, and a busy plugin skips
// the tick without an error.
func TestCronTickWithoutApprovalOrWhileBusy(t *testing.T) {
	r := newCronRig(t)
	r.gate.active = false
	if err := r.tick(); err != nil {
		t.Fatal(err)
	}
	r.rt.WaitRuns()
	if n := len(r.runs2()); n != 0 {
		t.Fatalf("%d runs started without an approval", n)
	}

	r.gate.active = true
	busy, err := r.runs.Create(context.Background(), plugrun.Run{Plugin: cronPlugin, Name: "sync"})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.tick(); err != nil {
		t.Fatalf("a busy tick must be skipped quietly: %v", err)
	}
	if n := len(r.runs2()); n != 1 {
		t.Fatalf("%d runs, want only the busy one %s", n, busy.ID)
	}
	if len(r.gate.published) != 0 {
		t.Fatalf("gate asked about %v", r.gate.published)
	}
}

// A runtime with no gate never starts a bound run.
func TestCronTickWithoutGate(t *testing.T) {
	r := newCronRig(t)
	r.rt.SetStandingGate(nil)
	if err := r.tick(); err != nil {
		t.Fatal(err)
	}
	r.rt.WaitRuns()
	if n := len(r.runs2()); n != 0 {
		t.Fatalf("%d runs started without a gate", n)
	}
}

// ADR 0004 invariant 1: starting a run from cron adds no host function. The
// list is the committed contract; a new entry needs a deliberate edit here.
func TestNoRunStartHostFunction(t *testing.T) {
	want := []string{
		"access.visitor",
		"buffer.get",
		"buffer.list",
		"buffer.put",
		"changeset.delete",
		"changeset.entity.suggest",
		"changeset.entity.suggestions",
		"changeset.entity.upsert",
		"changeset.media.alt",
		"changeset.media.attach",
		"changeset.menu.upsert",
		"changeset.person.upsert",
		"changeset.propose",
		"changeset.redirect.upsert",
		"changeset.term.upsert",
		"comments.by_author",
		"comments.counts",
		"comments.identity.ensure",
		"comments.identity.revoke",
		"comments.mark_dead",
		"comments.restore",
		"comments.set_rank",
		"comments.set_viewer",
		"comments.subtree",
		"comments.thread",
		"data.open",
		"data.seal",
		"db.exec",
		"db.query",
		"entities.create",
		"entities.delete",
		"entities.get",
		"entities.list",
		"entities.slug_taken",
		"entities.translations",
		"entities.update",
		"events.emit",
		"forms.file_link",
		"forms.list",
		"forms.submissions",
		"http.fetch",
		"kv.delete",
		"kv.get",
		"kv.list",
		"kv.set",
		"log",
		"mail.send",
		"media.bundle",
		"media.get",
		"media.import_url",
		"media.list",
		"media.sign",
		"menus.get",
		"menus.list",
		"packages.inspect",
		"permissions",
		"redirects.list",
		"run.checkpoint",
		"run.fail",
		"run.finish",
		"run.info",
		"run.progress",
		"settings.get",
		"site.info",
		"terms.get",
		"terms.list",
		"upload.read",
	}
	if got := HostFunctionsFor(sdk.Permissions); !reflect.DeepEqual(got, want) {
		t.Fatalf("host functions changed:\n got %q\nwant %q", got, want)
	}
}

// Only cron runs are offered to the standing gate; an owner-started run
// stays staged for review.
func TestAutoPublishOnlyCronRuns(t *testing.T) {
	r := newCronRig(t)
	id := int64(42)
	run := plugrun.Run{Plugin: cronPlugin, Name: "sync", ChangesetID: &id}
	run.Trigger = plugrun.TriggerOwner
	r.rt.autoPublish(context.Background(), run)
	if got := r.gate.published; len(got) != 0 {
		t.Fatalf("an owner run was offered to the gate: %v", got)
	}
	run.Trigger = plugrun.TriggerCron
	r.rt.autoPublish(context.Background(), run)
	if got := r.gate.published; !reflect.DeepEqual(got, []int64{42}) {
		t.Fatalf("gate was asked about %v, want [42]", got)
	}
}

// A cron run under an approval that carries read_store gets kv.get in its
// transform step; the same definition started by the owner keeps phase_denied.
func TestCronRunReadStoreOnlyForCron(t *testing.T) {
	const name = "cronread"
	r := newCronRig(t)
	svc := r.rt.caps.api.svc
	svc.DB = NewPluginDB(r.db.Pool(), quiet())
	r.rt.Configure(Config{Services: svc, Scheduler: r.sched})
	ctx := context.Background()
	if err := r.rt.Grants().Set(ctx, name, []sdk.Permission{sdk.PermKV}); err != nil {
		t.Fatal(err)
	}
	r.gate.readStore = true
	m := sdk.Manifest{Name: name, Version: "0.1.0", SDK: "^0.32", Permissions: []sdk.Permission{sdk.PermKV},
		Cron: []sdk.CronJob{{Name: "tick", Every: "1h"}},
		Runs: []sdk.Run{{Name: "sync", Title: "Sync", Stages: []string{sdk.RunPhaseFetch, sdk.RunPhaseTransform}, Cron: "tick",
			StandingApproval: &sdk.StandingApproval{Fields: []string{"price"}, Schemas: []string{"calendar-event"}, ReadStore: true}}}}
	if err := m.Validate(); err != nil {
		t.Fatal(err)
	}
	if st := r.rt.Load(ctx, m, plugintest.Build(t, "cronread")); !st.Loaded {
		t.Fatalf("plugin not loaded: %s", st.Error)
	}
	t.Cleanup(func() {
		_, _ = r.db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_runs WHERE plugin = $1`, name)
		_ = svc.DB.Drop(context.Background(), name)
	})
	latest := func() plugrun.Run {
		t.Helper()
		all, err := r.runs.Recent(ctx, name, 1)
		if err != nil || len(all) != 1 {
			t.Fatalf("runs = %+v, %v", all, err)
		}
		return all[0]
	}

	r.sched.mu.Lock()
	fn := r.sched.fns[cronID(name, "tick")]
	r.sched.mu.Unlock()
	if fn == nil {
		t.Fatal("the bound cron job is not scheduled")
	}
	if err := fn(ctx); err != nil {
		t.Fatal(err)
	}
	r.rt.WaitRuns()
	if run := latest(); run.Trigger != plugrun.TriggerCron || run.State != plugrun.StateFinished {
		t.Fatalf("cron run: trigger %s state %s (%q), want kv.get to succeed", run.Trigger, run.State, run.Reason)
	}

	if _, err := r.rt.StartRun(ctx, name, "sync", StartRunInput{}); err != nil {
		t.Fatal(err)
	}
	r.rt.WaitRuns()
	run := latest()
	if run.State != plugrun.StateFailed || !strings.Contains(run.Reason, sdk.ErrPhaseDenied) {
		t.Fatalf("owner run: state %s (%q), want phase_denied", run.State, run.Reason)
	}
}
