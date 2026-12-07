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
