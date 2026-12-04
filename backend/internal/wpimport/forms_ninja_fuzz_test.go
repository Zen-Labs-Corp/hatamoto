package wpimport

import (
	"os"
	"strings"
	"testing"
)

// FuzzParseNinjaExport feeds arbitrary bytes to the Ninja Forms export
// reader. An upload is untrusted: the parser must return forms or an error.
func FuzzParseNinjaExport(f *testing.F) {
	if b, err := os.ReadFile("testdata/forms/ninja-export.nff"); err == nil {
		f.Add(string(b))
	}
	f.Add(`a:2:{s:8:"settings";a:1:{s:5:"title";s:4:"Test";}s:6:"fields";a:1:{i:0;a:2:{s:4:"type";s:7:"textbox";s:3:"key";s:1:"a";}}}`)
	f.Add(`[{"fields":[{"type":"email","key":"e"}],"actions":[{"type":"email","to":"{system:admin_email}"}]}]`)
	f.Add("")
	f.Fuzz(func(t *testing.T, doc string) {
		_, _ = ParseNinjaExport(strings.NewReader(doc))
	})
}
