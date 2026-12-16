package server

import (
	"context"
	"errors"
	"testing"
	"time"

	"hatamoto.dev/core/internal/pluginevents"
)

func TestPluginEventJobsAreKnown(t *testing.T) {
	have := map[string]bool{}
	for _, j := range knownWorkerJobs {
		have[j] = true
	}
	for _, want := range []string{pluginEventDeliverJob, pluginEventPruneJob} {
		if !have[want] {
			t.Errorf("knownWorkerJobs missing %q", want)
		}
	}
}

func TestPluginEventAdaptersAreNilSafe(t *testing.T) {
	s := &Server{}
	rt, hooks := eventRuntime{s}, eventWebhooks{s}
	if subs := rt.SubscribersOf("emitter.ping"); len(subs) != 0 {
		t.Errorf("subscribers without a runtime = %v", subs)
	}
	if err := rt.DeliverEvent(context.Background(), pluginevents.Delivery{}); !errors.Is(err, pluginevents.ErrSkip) {
		t.Errorf("DeliverEvent without a runtime = %v, want ErrSkip", err)
	}
	if n, err := hooks.EnqueuePlugin(context.Background(), "plugin.emitter.ping", []byte(`{}`), nil, time.Now()); n != 0 || err != nil {
		t.Errorf("EnqueuePlugin without webhooks = %d, %v", n, err)
	}
}

func TestSchedulePluginEventsNeedsAServiceAndScheduler(t *testing.T) {
	s := &Server{}
	s.schedulePluginEvents() // neither set: no panic
	s.pluginEvents = pluginevents.NewService(nil, nil, nil, nil, nil)
	s.schedulePluginEvents() // no scheduler: no panic
}
