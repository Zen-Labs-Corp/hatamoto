package wpimport

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestParseFormExportDispatch(t *testing.T) {
	cases := []struct {
		file   string
		plugin string
	}{
		{"testdata/forms/gf-export.json", PluginGF},
		{"testdata/forms/wpforms-export.json", PluginWPForms},
		{"testdata/forms/ninja-export.nff", PluginNinja},
	}
	for _, c := range cases {
		b, err := os.ReadFile(c.file)
		if err != nil {
			t.Fatal(err)
		}
		forms, err := ParseFormExport(bytes.NewReader(b))
		if err != nil {
			t.Fatalf("%s: %v", c.file, err)
		}
		if len(forms) == 0 {
			t.Fatalf("%s: no forms", c.file)
		}
		for _, f := range forms {
			if f.Plugin != c.plugin || f.Via != ViaExport || len(f.Mapped.Fields) == 0 {
				t.Errorf("%s: plugin=%q via=%q fields=%d", c.file, f.Plugin, f.Via, len(f.Mapped.Fields))
			}
		}
	}
}

func TestParseFormExportRefusals(t *testing.T) {
	cases := map[string]string{
		"empty":   "",
		"html":    "<html><body>hello</body></html>",
		"garbage": "{not json",
		"object":  `{"hello": "world"}`,
		"number":  `[1, 2, 3]`,
		"too big": "[" + strings.Repeat(" ", MaxFormFileBytes) + "]",
	}
	for name, in := range cases {
		_, err := ParseFormExport(strings.NewReader(in))
		if !errors.Is(err, ErrFormFile) {
			t.Errorf("%s: err = %v, want ErrFormFile", name, err)
		}
	}
}

// A .nff the upload accepts must not fail in the PHP reader for its size alone.
func TestMaxFormFileBytesNotAbovePHPReaderCap(t *testing.T) {
	if MaxFormFileBytes > phpMaxLen {
		t.Errorf("MaxFormFileBytes %d exceeds phpMaxLen %d", MaxFormFileBytes, phpMaxLen)
	}
}
