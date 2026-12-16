package pluginevents

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"
)

type fakeStore struct {
	queue    []Delivery
	linksOff map[string]bool // "emitter>subscriber"
	skipSeen [][]string

	delivered []string
	skipped   map[string]string
	retried   map[string]time.Duration
	dead      map[string]string
}

func newFakeStore(ds ...Delivery) *fakeStore {
	return &fakeStore{queue: ds, linksOff: map[string]bool{}, skipped: map[string]string{}, retried: map[string]time.Duration{}, dead: map[string]string{}}
}

func (f *fakeStore) SettleDead(context.Context) (int64, error) { return 0, nil }
func (f *fakeStore) ClaimOne(_ context.Context, skip []string) (*Delivery, error) {
	f.skipSeen = append(f.skipSeen, append([]string(nil), skip...))
	for i, d := range f.queue {
		if !contains(skip, d.Subscriber) {
			f.queue = append(f.queue[:i], f.queue[i+1:]...)
			return &d, nil
		}
	}
	return nil, nil
}
func (f *fakeStore) LinkOn(_ context.Context, e, s string) (bool, error) {
	return !f.linksOff[e+">"+s], nil
}
func (f *fakeStore) MarkDelivered(_ context.Context, id string) error {
	f.delivered = append(f.delivered, id)
	return nil
}
func (f *fakeStore) MarkSkipped(_ context.Context, id, why string) error {
	f.skipped[id] = why
	return nil
}
func (f *fakeStore) MarkRetry(_ context.Context, id, _ string, after time.Duration) error {
	f.retried[id] = after
	return nil
}
func (f *fakeStore) MarkDead(_ context.Context, id, msg string) error {
	f.dead[id] = msg
	return nil
}

func contains(l []string, s string) bool {
	for _, v := range l {
		if v == s {
			return true
		}
	}
	return false
}

type fakeTarget struct {
	calls []string
	err   func(Delivery) error
}

func (f *fakeTarget) DeliverEvent(_ context.Context, d Delivery) error {
	f.calls = append(f.calls, d.ID)
	if f.err != nil {
		return f.err(d)
	}
	return nil
}

func run(t *testing.T, st *fakeStore, tg *fakeTarget) {
	t.Helper()
	d := newDeliverer(st, tg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := d.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func del(id, sub string, attempts int) Delivery {
	return Delivery{ID: id, Subscriber: sub, Emitter: "emitter", Name: "emitter.done", Attempts: attempts}
}

func TestDeliverSuccess(t *testing.T) {
	st := newFakeStore(del("d1", "one", 0))
	tg := &fakeTarget{}
	run(t, st, tg)
	if len(st.delivered) != 1 || st.delivered[0] != "d1" || len(tg.calls) != 1 {
		t.Fatalf("delivered=%v calls=%v", st.delivered, tg.calls)
	}
}

func TestDeliverRetriesThenDies(t *testing.T) {
	boom := func(Delivery) error { return errors.New("boom") }
	want := []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute}
	for tries, w := range want {
		st := newFakeStore(del("d", "one", tries))
		run(t, st, &fakeTarget{err: boom})
		if got := st.retried["d"]; got != w || len(st.dead) != 0 {
			t.Errorf("failed try %d: retry after %v (dead %v), want %v", tries+1, got, st.dead, w)
		}
	}
	st := newFakeStore(del("d", "one", MaxTries-1))
	run(t, st, &fakeTarget{err: boom})
	if st.dead["d"] != "boom" || len(st.retried) != 0 {
		t.Errorf("5th failure: dead=%v retried=%v, want dead", st.dead, st.retried)
	}
}

func TestDeliverErrSkip(t *testing.T) {
	st := newFakeStore(del("d1", "one", 0))
	run(t, st, &fakeTarget{err: func(Delivery) error { return fmt.Errorf("wrapped: %w", ErrSkip) }})
	if _, ok := st.skipped["d1"]; !ok || len(st.retried)+len(st.dead) != 0 {
		t.Fatalf("skipped=%v retried=%v dead=%v", st.skipped, st.retried, st.dead)
	}
}

func TestDeliverLinkOffSkipsWithoutCalling(t *testing.T) {
	st := newFakeStore(del("d1", "one", 0), del("d2", "two", 0))
	st.linksOff["emitter>one"] = true
	tg := &fakeTarget{}
	run(t, st, tg)
	if _, ok := st.skipped["d1"]; !ok {
		t.Errorf("link off must skip, skipped=%v", st.skipped)
	}
	if len(tg.calls) != 1 || tg.calls[0] != "d2" {
		t.Errorf("target calls = %v, want only d2", tg.calls)
	}
}

func TestDeliverFailedSubscriberIsLeftAloneForTheRun(t *testing.T) {
	st := newFakeStore(del("a1", "bad", 0), del("a2", "bad", 0), del("b1", "good", 0))
	tg := &fakeTarget{err: func(d Delivery) error {
		if d.Subscriber == "bad" {
			return errors.New("down")
		}
		return nil
	}}
	run(t, st, tg)
	if strings.Join(tg.calls, ",") != "a1,b1" {
		t.Errorf("calls = %v, want a1 then b1 (a2 waits for the next run)", tg.calls)
	}
}

func TestClipDropsBadBytes(t *testing.T) {
	got := clip("a\x00b\xffc" + strings.Repeat("x", 600))
	if len(got) > maxErrText || strings.ContainsAny(got, "\x00") || strings.Contains(got, string([]byte{0xff})) {
		t.Errorf("clip = %q", got)
	}
}
