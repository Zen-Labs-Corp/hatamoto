package wpimport

import "testing"

func FuzzCF7FromREST(f *testing.F) {
	f.Add(readFormFixture(f, "cf7-rest-form.json"))
	f.Add(readFormFixture(f, "cf7-rest-list.json"))
	f.Add([]byte(`{"id":1,"properties":{"form":"[text a]","mail":[]}}`))
	f.Add(readFormFixture(f, "cf7-rest-form-object.json"))
	f.Add([]byte(`{"id":2,"properties":{"form":{"content":"[text a]","fields":[]},"mail":[]}}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		if form, err := cf7FromREST(b); err == nil {
			cf7SourceForm(form, ViaREST)
		}
		_, _ = cf7ListFromREST(b)
	})
}
