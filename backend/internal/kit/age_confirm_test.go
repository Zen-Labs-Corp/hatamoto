package kit

import (
	"context"
	"errors"
	"slices"
	"testing"

	"hatamoto.dev/core/internal/packages"
)

func ageKit(t *testing.T, on bool) *packages.Package {
	t.Helper()
	return kitPackage(t, func(k *packages.Kit) {
		k.Switches.AgeConfirm = on
		if on {
			k.Requires = append(k.Requires, packages.KitAgeConfirmFeature)
		}
	})
}

// applyAge applies p with the given tick and counts EnableAgeConfirm calls.
func applyAge(t *testing.T, f *fake, p *packages.Package, tick bool) (*Result, int) {
	t.Helper()
	pl, err := BuildPlan(context.Background(), f.deps(), p, Options{})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	res, err := Apply(context.Background(), f.deps(), pl, Accepts{AgeConfirm: tick}, ApplyOptions{
		Actor:            "owner",
		EnableAgeConfirm: func(context.Context) error { calls++; return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	return res, calls
}

func TestAgeConfirmTickedTurnsOn(t *testing.T) {
	res, calls := applyAge(t, newFake(t).withRegistry(t), ageKit(t, true), true)
	if calls != 1 || !slices.Contains(res.Messages, "Age confirmation is on.") {
		t.Fatalf("calls=%d messages=%v", calls, res.Messages)
	}
}

func TestAgeConfirmUntickedStaysOff(t *testing.T) {
	res, calls := applyAge(t, newFake(t).withRegistry(t), ageKit(t, true), false)
	if calls != 0 || !slices.Contains(res.Messages, "Age confirmation left off: you did not tick it.") {
		t.Fatalf("calls=%d messages=%v", calls, res.Messages)
	}
}

func TestAgeConfirmAlreadyOnIsQuiet(t *testing.T) {
	f := newFake(t).withRegistry(t)
	f.ageOn = true
	res, calls := applyAge(t, f, ageKit(t, true), true)
	if calls != 0 {
		t.Fatalf("calls = %d", calls)
	}
	for _, m := range res.Messages {
		if m == "Age confirmation is on." || m == "Age confirmation left off: you did not tick it." {
			t.Fatalf("unexpected message %q", m)
		}
	}
}

func TestAgeConfirmNotRequestedHasNoStep(t *testing.T) {
	f := newFake(t).withRegistry(t)
	pl, err := BuildPlan(context.Background(), f.deps(), ageKit(t, false), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if pl.AgeConfirm != (AgeConfirmStep{}) {
		t.Fatalf("step = %+v", pl.AgeConfirm)
	}
	if _, calls := applyAge(t, newFake(t).withRegistry(t), ageKit(t, false), true); calls != 0 {
		t.Fatalf("calls = %d", calls)
	}
}

func TestAgeConfirmReadErrorFailsPlan(t *testing.T) {
	f := newFake(t).withRegistry(t)
	f.ageErr = errors.New("read failed")
	if _, err := BuildPlan(context.Background(), f.deps(), ageKit(t, true), Options{}); !errors.Is(err, f.ageErr) {
		t.Fatalf("err = %v", err)
	}
}
