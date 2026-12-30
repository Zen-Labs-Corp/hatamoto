package kit

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func progressApply(t *testing.T, f *fake) (*Plan, []ApplyStep, error) {
	t.Helper()
	pl, err := BuildPlan(context.Background(), f.deps(), kitPackage(t, nil), Options{})
	if err != nil {
		t.Fatal(err)
	}
	var got []ApplyStep
	_, err = Apply(context.Background(), f.deps(), pl, Accepts{ActivateTheme: true}, ApplyOptions{
		Actor:    "owner",
		Progress: func(s ApplyStep) { got = append(got, s) },
	})
	return pl, got, err
}

func TestApplyProgressFollowsTheApplyOrder(t *testing.T) {
	f := newFake(t).withRegistry(t)
	pl, got, err := progressApply(t, f)
	if err != nil {
		t.Fatal(err)
	}
	var plugins []string
	for _, st := range pl.Plugins {
		if st.Action == ActionInstall {
			plugins = append(plugins, st.Name)
		}
	}
	if len(plugins) == 0 {
		t.Fatal("fixture installs no plugin")
	}
	var starts []string
	for _, s := range got {
		if s.Name == "" && !s.Done {
			starts = append(starts, s.Phase)
		}
	}
	want := []string{PhasePlugins, PhasePluginSettings, PhaseSchemas, PhaseForms, PhaseMenus, PhaseThemes, PhaseThemeSettings, PhasePages, PhaseSwitches}
	if !slices.Equal(starts, want) {
		t.Fatalf("phase starts %v, want %v", starts, want)
	}
	// The plugin installs sit between the start and the end of their phase.
	var inner []ApplyStep
	for _, s := range got[1:] {
		if s.Phase != PhasePlugins {
			break
		}
		inner = append(inner, s)
	}
	var wantInner []ApplyStep
	for _, n := range plugins {
		wantInner = append(wantInner, ApplyStep{Phase: PhasePlugins, Name: n}, ApplyStep{Phase: PhasePlugins, Name: n, Done: true})
	}
	wantInner = append(wantInner, ApplyStep{Phase: PhasePlugins, Done: true})
	if !slices.Equal(inner, wantInner) {
		t.Fatalf("plugin steps %v, want %v", inner, wantInner)
	}
	if last := got[len(got)-1]; last != (ApplyStep{Phase: PhaseSwitches, Done: true}) {
		t.Errorf("last step %+v", last)
	}
}

func TestApplyProgressFailingInstallHasNoDone(t *testing.T) {
	f := newFake(t).withRegistry(t)
	f.installErr = errors.New("checksum mismatch")
	_, got, err := progressApply(t, f)
	if err == nil {
		t.Fatal("want an error")
	}
	if len(got) != 2 || got[0] != (ApplyStep{Phase: PhasePlugins}) || got[1].Phase != PhasePlugins || got[1].Name == "" || got[1].Done {
		t.Fatalf("steps %+v", got)
	}
}
