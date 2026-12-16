//go:build integration

package webhook

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestIncludePersonalRoundTrips(t *testing.T) {
	svc, _ := testService(t)
	ctx := context.Background()
	s := validSub()
	s.Events, s.IncludePersonal = []string{"plugin.emitter.ping"}, true
	created, _, err := svc.Create(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.repo.Get(ctx, created.ID)
	if err != nil || !got.IncludePersonal {
		t.Fatalf("Get: %+v, %v", got, err)
	}
	listed, err := svc.repo.List(ctx)
	if err != nil || len(listed) != 1 || !listed[0].IncludePersonal {
		t.Fatalf("List: %+v, %v", listed, err)
	}
	off := false
	if err := svc.Update(ctx, created.ID, SubscriptionPatch{IncludePersonal: &off}); err != nil {
		t.Fatal(err)
	}
	if got, _ := svc.repo.Get(ctx, created.ID); got == nil || got.IncludePersonal {
		t.Fatalf("the flag was not cleared: %+v", got)
	}
}

func TestEnqueuePluginPicksThePayloadByFlag(t *testing.T) {
	svc, _ := testService(t)
	ctx := context.Background()
	mk := func(personal bool) Subscription {
		s := validSub()
		s.Events, s.IncludePersonal = []string{"plugin.emitter.ping"}, personal
		created, _, err := svc.Create(ctx, s)
		if err != nil {
			t.Fatal(err)
		}
		return created
	}
	plain, withPersonal := mk(false), mk(true)
	mkSub(t, svc, EventEntityCreated) // not listening
	n, err := svc.repo.EnqueuePlugin(ctx, "plugin.emitter.ping", []byte(`{"count":1,"email":"a@example.com"}`), []byte(`{"count":1}`), time.Now())
	if err != nil || n != 2 {
		t.Fatalf("EnqueuePlugin = %d, %v; want 2", n, err)
	}
	body := func(id string) string {
		var p string
		err := svc.repo.db.Pool().QueryRow(ctx, `SELECT payload FROM hatamoto_webhook_deliveries WHERE subscription_id = $1`, id).Scan(&p)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	if p := body(plain.ID); strings.Contains(p, "email") || !strings.Contains(p, `"event":"plugin.emitter.ping"`) || !strings.Contains(p, `"data":{"count":1}`) {
		t.Errorf("without the flag the body is %s", p)
	}
	if p := body(withPersonal.ID); !strings.Contains(p, `"email":"a@example.com"`) {
		t.Errorf("with the flag the body is %s", p)
	}
	// A payload with nothing personal is the same for both.
	if n, err := svc.repo.EnqueuePlugin(ctx, "plugin.emitter.ping", []byte(`{"count":2}`), nil, time.Now()); err != nil || n != 2 {
		t.Fatalf("no public payload: %d, %v", n, err)
	}
}
