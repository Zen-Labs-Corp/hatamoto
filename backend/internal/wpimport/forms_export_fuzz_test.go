package wpimport

import (
	"bytes"
	"os"
	"testing"
)

func FuzzParseFormExport(f *testing.F) {
	for _, p := range []string{"testdata/forms/gf-export.json", "testdata/forms/wpforms-export.json", "testdata/forms/ninja-export.nff"} {
		b, err := os.ReadFile(p)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
	}
	f.Add([]byte("a:1:{s:1:\"x\";i:1;}"))
	f.Fuzz(func(t *testing.T, b []byte) {
		_, _ = ParseFormExport(bytes.NewReader(b))
	})
}
