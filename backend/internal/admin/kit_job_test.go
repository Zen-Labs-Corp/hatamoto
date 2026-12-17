package admin

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/kit"
	"hatamoto.dev/core/internal/packages"
)

func testKitJob() *kitJob {
	pl := &kit.Plan{Kit: &packages.Kit{Name: "community", Title: "Community site"}, Plugins: []kit.PackageStep{
		{Kind: packages.KindPlugin, Name: "plugin-one", Action: kit.ActionInstall},
		{Kind: packages.KindPlugin, Name: "plugin-two", Action: kit.ActionInstall},
		{Kind: packages.KindPlugin, Name: "plugin-kept"},
	}}
	return newKitJob(&kitApplyPrep{Name: "community", pl: pl}, url.Values{"_csrf": {"x"}, "plan": {"abc"}})
}

func rowStates(v kitJobView) string {
	var out []string
	for _, r := range v.Rows {
		out = append(out, r.Label+"="+r.State)
	}
	return strings.Join(out, " ")
}

func TestKitJobRowsFollowTheProgress(t *testing.T) {
	t.Parallel()

	var k kitJobs
	job := testKitJob()
	v, started := k.begin(job)
	if !started || v.Title != "Community site" || v.Form.Get("_csrf") != "" || v.Form.Get("plan") != "abc" {
		t.Fatalf("started=%v view=%+v", started, v)
	}
	want := "plugin-one=waiting plugin-two=waiting " + kitContentLabel + "=waiting"
	if got := rowStates(v); got != want {
		t.Fatalf("rows %q, want %q", got, want)
	}
	for _, s := range []kit.ApplyStep{
		{Phase: kit.PhasePlugins},
		{Phase: kit.PhasePlugins, Name: "plugin-one"},
		{Phase: kit.PhasePlugins, Name: "plugin-one", Done: true},
		{Phase: kit.PhasePlugins, Name: "plugin-two"},
	} {
		k.progress(job, s)
	}
	v, _ = k.current("community")
	if got, want := rowStates(v), "plugin-one=done plugin-two=running "+kitContentLabel+"=waiting"; got != want {
		t.Fatalf("rows %q, want %q", got, want)
	}
	k.progress(job, kit.ApplyStep{Phase: kit.PhasePlugins, Name: "plugin-two", Done: true})
	k.progress(job, kit.ApplyStep{Phase: kit.PhaseSchemas})
	v, _ = k.current("community")
	if got, want := rowStates(v), "plugin-one=done plugin-two=done "+kitContentLabel+"=running"; got != want {
		t.Fatalf("rows %q, want %q", got, want)
	}
	k.succeed(job, "Added 2 plugins.")
	v, _ = k.current("community")
	if v.State != kitJobDone || v.Summary != "Added 2 plugins." || strings.Contains(rowStates(v), "running") {
		t.Fatalf("view %+v", v)
	}
	if _, ok := k.current("other"); ok {
		t.Error("another kit sees the job")
	}
}

func TestKitJobFailureNamesTheStepAndAllowsARetry(t *testing.T) {
	t.Parallel()

	var k kitJobs
	job := testKitJob()
	k.begin(job)
	k.progress(job, kit.ApplyStep{Phase: kit.PhasePlugins, Name: "plugin-two"})
	k.fail(job, fmt.Errorf("installing plugin plugin-two: %w", errors.New("checksum mismatch")), "ignored")
	v, _ := k.current("community")
	if v.State != kitJobFailed || v.Failure != "plugin-two could not be installed: checksum mismatch." || !strings.Contains(rowStates(v), "plugin-two=failed") {
		t.Fatalf("view %+v", v)
	}
	if _, ok := k.active(); ok {
		t.Error("a failed job counts as active")
	}
	again := testKitJob()
	if _, started := k.begin(again); !started {
		t.Fatal("Try again did not start a new job")
	}

	// A failure while the content row runs shows the message as given.
	k.progress(again, kit.ApplyStep{Phase: kit.PhasePages})
	k.fail(again, errors.New("boom"), "Applying the kit stopped part-way.")
	v, _ = k.current("community")
	if v.Failure != "Applying the kit stopped part-way." || !strings.Contains(rowStates(v), kitContentLabel+"=failed") {
		t.Fatalf("view %+v", v)
	}
}

func TestKitJobStartsOnceWhileRunningOrDone(t *testing.T) {
	t.Parallel()

	var k kitJobs
	first := testKitJob()
	if _, started := k.begin(first); !started {
		t.Fatal("first start refused")
	}
	if _, started := k.begin(testKitJob()); started {
		t.Error("a second job started while one runs")
	}
	k.succeed(first, "")
	if v, started := k.begin(testKitJob()); started || v.State != kitJobDone {
		t.Errorf("a second job started after the first finished: %+v", v)
	}
	if v, ok := k.active(); !ok || v.State != kitJobDone {
		t.Errorf("active = %+v, %v", v, ok)
	}
}
