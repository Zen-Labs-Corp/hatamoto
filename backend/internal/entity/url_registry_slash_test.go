package entity

import (
	"context"
	"errors"
	"testing"

	"hatamoto.dev/core/internal/urlpattern"
)

func slashRegistry(src func(context.Context) (bool, error)) (*URLRegistry, *fakeLister) {
	l := &fakeLister{schemas: []*EntitySchema{schemaWith("page", "")}}
	r := NewURLRegistry(l, nil)
	r.SetTrailingSlash(src)
	return r, l
}

func TestURLSnapshot_TrailingSlash(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	on, _ := slashRegistry(func(context.Context) (bool, error) { return true, nil })
	off, _ := slashRegistry(nil)
	snapOn, err := on.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	snapOff, err := off.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !snapOn.TrailingSlash() || snapOff.TrailingSlash() {
		t.Fatalf("flag: on=%v off=%v", snapOn.TrailingSlash(), snapOff.TrailingSlash())
	}
	if got := snapOn.Public("/a"); got != "/a/" {
		t.Errorf("Public(/a) = %q", got)
	}
	if got := snapOff.Public("/a"); got != "/a" {
		t.Errorf("off Public(/a) = %q", got)
	}
	if got := snapOn.WithLocaleSet(nil); !got.TrailingSlash() {
		t.Error("WithLocaleSet copy lost the flag")
	}
	var nilSnap *URLSnapshot
	if nilSnap.TrailingSlash() || nilSnap.Public("/a") != "/a" {
		t.Error("nil snapshot must be off")
	}
	// Match keys never change with the flag.
	v := urlpattern.Vars{Slug: "about"}
	a, _, err1 := snapOn.Locate("page", nil, v)
	b, _, err2 := snapOff.Locate("page", nil, v)
	if err1 != nil || err2 != nil || a != b || a.Path != "/about" {
		t.Errorf("Locate differs: %+v vs %+v (%v, %v)", a, b, err1, err2)
	}
	if snapOn.WithLocale("en", "/x") != snapOff.WithLocale("en", "/x") {
		t.Error("WithLocale differs")
	}
}

func TestURLRegistry_TrailingSlashErrorNotCached(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fail := true
	r, l := slashRegistry(func(context.Context) (bool, error) {
		if fail {
			return false, errors.New("down")
		}
		return true, nil
	})
	snap, err := r.Snapshot(ctx)
	if err != nil || !snap.Degraded() || snap.TrailingSlash() {
		t.Fatalf("want degraded off snapshot, got %+v err=%v", snap, err)
	}
	fail = false
	snap, err = r.Snapshot(ctx)
	if err != nil || snap.Degraded() || !snap.TrailingSlash() {
		t.Fatalf("degraded snapshot was cached: %+v err=%v", snap, err)
	}
	if l.calls != 2 {
		t.Errorf("lister calls = %d, want 2", l.calls)
	}
}
