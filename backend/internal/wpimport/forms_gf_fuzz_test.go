package wpimport

import (
	"bytes"
	"testing"
)

func FuzzParseGFExport(f *testing.F) {
	f.Add(readFormFixture(f, "gf-export.json"))
	f.Add(readFormFixture(f, "gf-rest-form.json"))
	f.Add([]byte(`[{"title":"A","fields":[{"type":"name","id":1,"inputs":""}],"notifications":"","confirmations":false}]`))
	f.Add([]byte(`{"0":{"title":"A","fields":[{"type":"text","id":"x","conditionalLogic":{"rules":[{"fieldId":1}]}}]}}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		forms, err := ParseGFExport(bytes.NewReader(b))
		if err == nil && len(forms) == 0 {
			t.Fatal("no forms and no error")
		}
		for _, sf := range forms {
			if len(sf.Mapped.Fields) > cf7MaxFields {
				t.Fatalf("%d fields", len(sf.Mapped.Fields))
			}
		}
	})
}
