//go:build integration

package kit

import (
	"context"
	"encoding/json/jsontext"
	"slices"
	"testing"

	"hatamoto.dev/core/internal/builder"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/packages"
)

func TestApplyKitPageDocOnRealServices(t *testing.T) {
	r := newKitRig(t)
	ctx := context.Background()
	r.publishFixture("", func(k *packages.Kit) {
		k.Requires = append(k.Requires, "kit.page-doc")
		k.Schemas = append(k.Schemas, packages.KitSchema{
			Slug: "event", Name: "Event",
			Schema:   jsontext.Value(`{"type":"object","properties":{"summary":{"type":"string"}}}`),
			Settings: jsontext.Value(`{"url_pattern":"/events/{slug}"}`),
		})
		k.Pages = append(k.Pages, packages.KitPage{Slug: "first", Name: "First", Schema: "event", PageDoc: jsontext.Value(acmeSlotsDoc)})
	})

	pl, res := r.apply(Accepts{})
	if len(pl.Refusals) != 0 {
		t.Fatalf("refusals: %v", pl.Refusals)
	}
	e, err := r.d.Pages.GetPage(ctx, nil, "event", "first")
	if err != nil || e == nil {
		t.Fatalf("first: %+v %v", e, err)
	}
	var attrs struct {
		PageDoc jsontext.Value `json:"page_doc"`
	}
	if err := jsonx.Unmarshal(e.Attributes, &attrs); err != nil {
		t.Fatal(err)
	}
	d, err := builder.Parse(attrs.PageDoc)
	if err != nil {
		t.Fatalf("stored page_doc: %v", err)
	}
	secs, ok := builder.ToSections(d)
	if !ok || len(secs) != 1 || secs[0].Type != "acme_slots" || secs[0].Content["n"] != float64(1) {
		t.Fatalf("sections = %+v (v1=%v)", secs, ok)
	}

	pl, res = r.apply(Accepts{})
	if res.Total() != 0 || !slices.Contains(pl.Kept, "page 'first'") {
		t.Errorf("second apply: created=%v kept=%v", res.Created, pl.Kept)
	}
}
