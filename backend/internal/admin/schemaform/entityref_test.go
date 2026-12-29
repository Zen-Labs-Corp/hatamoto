package schemaform

import (
	"encoding/json/jsontext"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

const (
	refSchema = `{"type":"object","properties":{"guests":{"type":"array","x-entity-schema":"guest","items":{"type":"string"}}}}`
	refID1    = "6f1c3f5e-1d6a-4a41-9a77-0a9bd1d3a001"
	refID2    = "6f1c3f5e-1d6a-4a41-9a77-0a9bd1d3a002"
)

func TestEntityRefPicker(t *testing.T) {
	t.Parallel()

	opt := Options{
		EntityPickURL: "/admin/pick/entities",
		EntityLabel: func(id string) string {
			if id == refID1 {
				return "Ada"
			}
			return ""
		},
	}
	out, err := Render(jsontext.Value(refSchema), map[string]any{"guests": []any{refID1, refID2}}, opt)
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	for _, want := range []string{
		`data-hm-entityref`,
		`data-src="/admin/pick/entities?schema=guest"`,
		`data-multiple`,
		`<li class="hm-chip" data-value="` + refID1 + `"><span>Ada</span></li>`,
		`<li class="hm-chip" data-value="` + refID2 + `"><span>` + refID2 + `</span></li>`, // unnamed: the id
		`name="guests"`,
		`value="` + refID1 + `, ` + refID2 + `"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("picker output lacks %q:\n%s", want, got)
		}
	}
}

func TestEntityRefPlainWithoutPickURL(t *testing.T) {
	t.Parallel()

	out, err := Render(jsontext.Value(refSchema), map[string]any{"guests": []any{refID1}}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	if strings.Contains(got, "data-hm-entityref") || strings.Contains(got, "hm-chip") {
		t.Errorf("a form without EntityPickURL must render the plain box:\n%s", got)
	}
	if !strings.Contains(got, `placeholder="Entity IDs, separated by commas"`) {
		t.Errorf("plain box lost its placeholder:\n%s", got)
	}
}

func TestEntityRefDecodeCommaIDs(t *testing.T) {
	t.Parallel()

	form := url.Values{"_present.guests": {"1"}, "guests": {refID1 + ", " + refID2}}
	got, errs := Decode(jsontext.Value(refSchema), form, nil, Options{EntityPickURL: "/admin/pick/entities"})
	if len(errs) > 0 {
		t.Fatalf("errors: %v", errs)
	}
	if !reflect.DeepEqual(got["guests"], []any{refID1, refID2}) && !reflect.DeepEqual(got["guests"], []string{refID1, refID2}) {
		t.Errorf("guests = %#v", got["guests"])
	}
}
