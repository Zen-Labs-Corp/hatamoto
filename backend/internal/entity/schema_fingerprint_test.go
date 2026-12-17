package entity

import (
	"encoding/json/jsontext"
	"regexp"
	"testing"
)

func TestSchemaHash(t *testing.T) {
	base := `{"type":"object","properties":{"venue":{"type":"string","title":"Venue","default":"x"},"seats":{"type":"integer"}},"required":["venue"],"x-hm-order":["venue","seats"]}`
	same := map[string]string{
		"reordered": `{"type":"object","properties":{"seats":{"type":"integer"},"venue":{"type":"string","title":"Venue","default":"x"}},"required":["venue"],"x-hm-order":["seats","venue"]}`,
		"default":   `{"type":"object","properties":{"venue":{"type":"string","title":"Venue","default":"y"},"seats":{"type":"integer"}},"required":["venue"]}`,
		"title":     `{"type":"object","properties":{"venue":{"type":"string","title":"Place","description":"d"},"seats":{"type":"integer"}},"required":["venue"]}`,
		"settings":  `{"type":"object","properties":{"venue":{"type":"string"},"seats":{"type":"integer"}},"required":["venue"],"x-hm-settings":{"a":1}}`,
	}
	diff := map[string]string{
		"renamed":  `{"properties":{"place":{"type":"string"},"seats":{"type":"integer"}},"required":["place"]}`,
		"retyped":  `{"properties":{"venue":{"type":"string"},"seats":{"type":"string"}},"required":["venue"]}`,
		"format":   `{"properties":{"venue":{"type":"string","format":"uri"},"seats":{"type":"integer"}},"required":["venue"]}`,
		"required": `{"properties":{"venue":{"type":"string"},"seats":{"type":"integer"}},"required":["venue","seats"]}`,
		"enum":     `{"properties":{"venue":{"type":"string","enum":["a"]},"seats":{"type":"integer"}},"required":["venue"]}`,
		"removed":  `{"properties":{"venue":{"type":"string"}},"required":["venue"]}`,
	}
	want := mustHash(t, base)
	for name, s := range same {
		if got := mustHash(t, s); got != want {
			t.Errorf("%s: hash changed", name)
		}
	}
	for name, s := range diff {
		if got := mustHash(t, s); got == want {
			t.Errorf("%s: hash did not change", name)
		}
	}
}

func TestSchemaHashFieldKinds(t *testing.T) {
	cases := []struct{ name, a, b string }{
		{"tags to reference", `{"properties":{"f":{"type":"array","items":{"type":"string"}}}}`, `{"properties":{"f":{"type":"array","items":{"type":"string"},"x-entity-schema":"event"}}}`},
		{"reference target", `{"properties":{"f":{"type":"array","items":{"type":"string"},"x-entity-schema":"event"}}}`, `{"properties":{"f":{"type":"array","items":{"type":"string"},"x-entity-schema":"person"}}}`},
		{"text to html", `{"properties":{"f":{"type":"string"}}}`, `{"properties":{"f":{"type":"string","x-hm-field":"html"}}}`},
		{"url to image", `{"properties":{"f":{"type":"string","format":"uri"}}}`, `{"properties":{"f":{"type":"string","format":"uri","x-media":true}}}`},
	}
	for _, c := range cases {
		if mustHash(t, c.a) == mustHash(t, c.b) {
			t.Errorf("%s: hash did not change", c.name)
		}
	}
}

func TestConfirmTokenCoversBothSides(t *testing.T) {
	a := jsontext.Value(`{"properties":{"a":{"type":"string"}}}`)
	b := jsontext.Value(`{"properties":{"a":{"type":"string"},"b":{"type":"string"}}}`)
	c := jsontext.Value(`{"properties":{"c":{"type":"string"}}}`)
	ac, _ := ConfirmToken(a, c)
	bc, _ := ConfirmToken(b, c)
	ab, _ := ConfirmToken(a, b)
	if ac == bc || ac == ab {
		t.Fatal("token ignores one side")
	}
}

func TestSchemaHashEnumOrderAndNumbers(t *testing.T) {
	a := mustHash(t, `{"properties":{"n":{"enum":[1,2]}}}`)
	b := mustHash(t, `{"properties":{"n":{"enum":[2,1.0]}}}`)
	if a != b {
		t.Fatal("enum order or number spelling changed the hash")
	}
}

func TestSchemaFingerprintFormat(t *testing.T) {
	fp, err := SchemaFingerprint("event", jsontext.Value(`{"properties":{"a":{"type":"string"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[a-z0-9-]+@[0-9a-f]{4}$`).MatchString(fp) {
		t.Fatalf("fingerprint %q", fp)
	}
}

func TestSchemaShapeInvalid(t *testing.T) {
	if _, err := SchemaShape(jsontext.Value(`{"properties":`)); err == nil {
		t.Fatal("want error")
	}
}

func TestSchemaShapeTypeArray(t *testing.T) {
	s, err := SchemaShape(jsontext.Value(`{"properties":{"a":{"type":["null","string"]},"b":{"type":"array","items":{"type":"string"}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if s[0].Type != "null|string" || s[1].Items != "string" {
		t.Fatalf("%+v", s)
	}
}

func mustHash(t *testing.T, s string) string {
	t.Helper()
	h, err := SchemaHash(jsontext.Value(s))
	if err != nil {
		t.Fatal(err)
	}
	return h
}
