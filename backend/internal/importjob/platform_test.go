package importjob

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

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

func TestSpoolExportErrorsNameTheExport(t *testing.T) {
	m := &Manager{cfg: Config{SpoolDir: t.TempDir()}}
	var ve *ValidationError
	err := m.spoolExport(uuid.New(), strings.NewReader(""))
	if !errors.As(err, &ve) || ve.Field != "export" {
		t.Fatalf("empty export = %v, want a validation error on the export field", err)
	}
	err = m.spool(uuid.New(), strings.NewReader(""))
	if !errors.As(err, &ve) || ve.Field != "wxr" {
		t.Fatalf("empty WXR = %v, want a validation error on the wxr field", err)
	}
}
