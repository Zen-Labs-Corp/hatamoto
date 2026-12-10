package seo

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/bizprofile"
	"hatamoto.dev/core/internal/jsonx"
)

func orgTypeErrors(s Settings) []FieldError {
	var out []FieldError
	for _, e := range s.Validate() {
		if e.Field == "org_type" {
			out = append(out, e)
		}
	}
	return out
}

func TestValidateOrgType(t *testing.T) {
	s := Defaults()
	values := []string{""}
	for _, o := range bizprofile.OrgTypes {
		values = append(values, o.Value)
	}
	for _, v := range values {
		s.OrgType = v
		if errs := orgTypeErrors(s); len(errs) != 0 {
			t.Errorf("OrgType %q: unexpected errors %v", v, errs)
		}
	}
	s.OrgType = "Band"
	if errs := orgTypeErrors(s); len(errs) != 1 {
		t.Errorf("OrgType Band: want exactly one org_type error, got %v", errs)
	}
}

func TestOrgTypeOmittedWhenEmpty(t *testing.T) {
	raw, err := jsonx.Marshal(Defaults())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "org_type") {
		t.Errorf("empty OrgType must be omitted: %s", raw)
	}
}
