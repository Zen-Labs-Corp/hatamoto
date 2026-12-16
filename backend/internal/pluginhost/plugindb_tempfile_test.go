package pluginhost

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

func TestNoteTempFileOffOncePerStart(t *testing.T) {
	var buf bytes.Buffer
	d := &PluginDB{log: slog.New(slog.NewTextHandler(&buf, nil))}
	for range 3 {
		d.noteTempFileOff()
	}
	out := buf.String()
	if strings.Count(out, "temp_file_limit not set") != 1 || !strings.Contains(out, "level=INFO") || strings.Contains(out, "level=WARN") {
		t.Fatalf("want one INFO line:\n%s", out)
	}

	buf.Reset()
	d = &PluginDB{log: slog.New(slog.NewTextHandler(&buf, nil)), tempFileErr: errors.New("boom")}
	d.noteTempFileOff()
	d.noteTempFileOff()
	out = buf.String()
	if strings.Count(out, "temp_file_limit not set") != 1 || !strings.Contains(out, "level=WARN") {
		t.Fatalf("want one WARN line:\n%s", out)
	}
}
