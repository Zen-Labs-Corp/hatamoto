package server

import (
	"encoding/json/jsontext"
	"testing"

	"hatamoto.dev/core/internal/entity"
)

// factTestSchema has a scalar leaf, a nested leaf and a rich-text body.
const factTestSchema = `{"type":"object","properties":{
	"price":{"type":"string"},
	"hours":{"type":"object","properties":{"friday":{"type":"string"}}},
	"content":{"type":"string","x-hm-field":"richtext"}}}`

func factEntity(attrs string) *entity.Entity {
	return &entity.Entity{
		Attributes: jsontext.Value(attrs),
		Schema:     &entity.EntitySchema{Schema: jsontext.Value(factTestSchema)},
	}
}

func TestFactAttrs_PaidTargetIsMissing(t *testing.T) {
	for _, level := range []string{"paid", "members"} {
		e := factEntity(`{"price":"12","access":{"level":"` + level + `"}}`)
		if got, ok := factAttrs(e); ok {
			t.Errorf("%s target resolved: %v", level, got)
		}
	}
	if _, ok := factAttrs(factEntity(`{"price":"12"}`)); !ok {
		t.Error("public target must resolve")
	}
}

func TestFactAttrs_OnlyScalarLeaves(t *testing.T) {
	got, ok := factAttrs(factEntity(`{"price":"12","hours":{"friday":"9","secret":"x"},"content":"<p>body</p>","other":"y"}`))
	if !ok {
		t.Fatal("not resolved")
	}
	if got["content"] != nil || got["other"] != nil {
		t.Errorf("non-leaf path exposed: %v", got)
	}
	h, _ := got["hours"].(map[string]any)
	if got["price"] != "12" || h["friday"] != "9" || h["secret"] != nil {
		t.Errorf("leaves wrong: %v", got)
	}
}
