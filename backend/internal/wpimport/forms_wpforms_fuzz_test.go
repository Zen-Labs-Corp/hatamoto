package wpimport

import (
	"bytes"
	"testing"
)

func FuzzParseWPFormsExport(f *testing.F) {
	f.Add(readFormFixture(f, "wpforms-export.json"))
	f.Add([]byte(`[{"id":1,"fields":"","settings":{"notifications":false,"confirmations":""}}]`))
	f.Add([]byte(`{"id":"1","fields":{"1":{"type":"name","conditional_logic":"1","conditionals":[[{"field":1}],[]]}},"settings":{"form_title":"x"}}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		forms, err := ParseWPFormsExport(bytes.NewReader(b))
		if err == nil && len(forms) == 0 {
			t.Fatal("no forms and no error")
		}
		for _, sf := range forms {
			if len(sf.Mapped.Fields) > cf7MaxFields {
				t.Fatalf("%d fields", len(sf.Mapped.Fields))
			}
		}
		_, _ = wpformsFromJSON(b, ViaREST)
	})
}
