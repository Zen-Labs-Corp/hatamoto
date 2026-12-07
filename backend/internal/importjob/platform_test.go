package importjob

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/platformimport"
)

func TestPlatformPhasesMatchEngine(t *testing.T) {
	if !slices.Equal(PlatformPhases, platformimport.Phases) {
		t.Fatalf("PlatformPhases = %v, engine phases = %v", PlatformPhases, platformimport.Phases)
	}
}

func TestPlatformFileCapMatches(t *testing.T) {
	if platformimport.MaxFileBytes != MaxWXRBytes {
		t.Fatalf("MaxFileBytes = %d, MaxWXRBytes = %d", platformimport.MaxFileBytes, MaxWXRBytes)
	}
}

func TestBeginPlatformValidates(t *testing.T) {
	m := New(Config{NoSweepLoop: true})
	defer m.Close()
	for name, src := range map[string]Source{
		"unknown platform": {Platform: "nope", WXR: strings.NewReader("x"), WXRName: "a.xml"},
		"no file":          {Platform: platformimport.SourceFeed},
	} {
		_, err := m.Begin(context.Background(), Actor{}, src)
		var ve *ValidationError
		if !errors.As(err, &ve) || ve.Field != "export" {
			t.Fatalf("%s: Begin = %v, want a ValidationError on export", name, err)
		}
	}
}
