package pluginhost

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"hatamoto.dev/core/internal/plugrun"
	"hatamoto.dev/sdk"
)

// readStoreGate is a StandingGate that only answers ReadStore.
type readStoreGate struct {
	ok    bool
	err   error
	asked int
}

func (g *readStoreGate) Active(context.Context, string, string) (bool, error) { return false, nil }
func (g *readStoreGate) AutoPublish(context.Context, string, string, int64) error {
	return nil
}
func (g *readStoreGate) ReadStore(context.Context, string, string) (bool, error) {
	g.asked++
	return g.ok, g.err
}

func TestRunReadStoreDecision(t *testing.T) {
	rule := sdk.Run{Name: "r", StandingApproval: &sdk.StandingApproval{ReadStore: true}}
	plain := sdk.Run{Name: "r", StandingApproval: &sdk.StandingApproval{}}
	cron := plugrun.Run{Plugin: "p", Name: "r", Trigger: plugrun.TriggerCron, Phase: sdk.RunPhaseTransform}
	with := func(f func(*plugrun.Run)) plugrun.Run { r := cron; f(&r); return r }

	for _, tc := range []struct {
		name      string
		run       plugrun.Run
		def       sdk.Run
		gate      *readStoreGate
		want      bool
		wantAsked int
	}{
		{"cron transform rule approved", cron, rule, &readStoreGate{ok: true}, true, 1},
		{"owner started", with(func(r *plugrun.Run) { r.Trigger = plugrun.TriggerOwner }), rule, &readStoreGate{ok: true}, false, 0},
		{"fetch phase", with(func(r *plugrun.Run) { r.Phase = sdk.RunPhaseFetch }), rule, &readStoreGate{ok: true}, false, 0},
		{"rule without read_store", cron, plain, &readStoreGate{ok: true}, false, 0},
		{"no standing approval", cron, sdk.Run{Name: "r"}, &readStoreGate{ok: true}, false, 0},
		{"gate says no", cron, rule, &readStoreGate{}, false, 1},
		{"gate errors", cron, rule, &readStoreGate{ok: true, err: errors.New("boom")}, false, 1},
		{"no gate", cron, rule, nil, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt := &Runtime{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
			if tc.gate != nil {
				rt.SetStandingGate(tc.gate)
			}
			if got := rt.runReadStore(context.Background(), tc.run, tc.def); got != tc.want {
				t.Fatalf("runReadStore = %v, want %v", got, tc.want)
			}
			if tc.gate != nil && tc.gate.asked != tc.wantAsked {
				t.Fatalf("gate asked %d times, want %d", tc.gate.asked, tc.wantAsked)
			}
		})
	}
}
