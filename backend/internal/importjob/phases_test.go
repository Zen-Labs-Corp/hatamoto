package importjob

import (
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
)

func TestPhasesFor(t *testing.T) {
	for _, src := range []string{"", "wordpress"} {
		if !slices.Equal(PhasesFor(src), Phases) {
			t.Fatalf("PhasesFor(%q) = %v", src, PhasesFor(src))
		}
	}
	if got := PhasesFor("feed"); !slices.Equal(got, PlatformPhases) || got[len(got)-1] != "audit" {
		t.Fatalf("PhasesFor(feed) = %v", got)
	}
}

func TestOptionsAuthorOmittedWhenEmpty(t *testing.T) {
	b, err := jsonx.Marshal(Options{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "author") {
		t.Fatalf("empty author written: %s", b)
	}
	b, err = jsonx.Marshal(Options{Author: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"author":"p1"`) {
		t.Fatalf("author missing: %s", b)
	}
}

// The runner reports these phases; one missing here shows as "Starting" with
// no step lit for as long as it runs.
func TestPhasesIncludeRedirectSteps(t *testing.T) {
	idx := func(p string) int { return slices.Index(Phases, p) }
	order := []string{"terms", "redirect-rules-prep", "content", "redirects", "redirect-rules", "redirect-probe", "finish"}
	for i, p := range order {
		if idx(p) < 0 || (i > 0 && idx(p) <= idx(order[i-1])) {
			t.Fatalf("phase %q missing or out of order in %v", p, Phases)
		}
	}
}
