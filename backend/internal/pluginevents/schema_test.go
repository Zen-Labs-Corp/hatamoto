package pluginevents

import (
	"strings"
	"testing"
)

const orderSchema = `{
  "type": "object",
  "required": ["id"],
  "properties": {
    "id": {"type": "string", "maxLength": 8},
    "status": {"enum": ["new", "paid"]},
    "total": {"type": "integer"},
    "email": {"type": "string", "x-personal": true},
    "buyer": {"type": "object", "properties": {
      "name": {"type": "string", "x-personal": true},
      "tier": {"type": "string"}}},
    "lines": {"type": "array", "items": {"type": "object", "properties": {
      "sku": {"type": "string"},
      "note": {"type": "string", "x-personal": true}}}}
  }
}`

func TestValidate(t *testing.T) {
	sch, err := Compile([]byte(orderSchema))
	if err != nil {
		t.Fatal(err)
	}
	ok := []string{
		`{"id":"a1"}`,
		`{"id":"a1","status":"paid","total":12,"email":"x@example.com"}`,
	}
	for _, p := range ok {
		if err := Validate(sch, []byte(p)); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	bad := map[string]string{
		`{}`:                          "id",
		`{"id":5}`:                    "/id",
		`{"id":"toolongvalue"}`:       "/id",
		`{"id":"a","status":"gone"}`:  "/status",
		`{"id":"a","total":"many"}`:   "/total",
		`[]`:                          "",
		`not json`:                    "JSON",
		`{"id":"a","email":["list"]}`: "/email",
	}
	for p, want := range bad {
		err := Validate(sch, []byte(p))
		if err == nil {
			t.Errorf("%s: want an error", p)
			continue
		}
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%s: error %q lacks %q", p, err, want)
		}
		if strings.Contains(err.Error(), "file:") {
			t.Errorf("%s: error leaks a file path: %q", p, err)
		}
	}
}

func TestCompileRejectsBadSchema(t *testing.T) {
	for _, s := range []string{`{`, `{"type":"nope"}`} {
		if _, err := Compile([]byte(s)); err == nil {
			t.Errorf("%s: want an error", s)
		} else if strings.Contains(err.Error(), "file:") {
			t.Errorf("%s: error leaks a file path: %q", s, err)
		}
	}
}

func TestStripPersonal(t *testing.T) {
	payload := `{"id":"a1","email":"x@example.com","total":9007199254740993,
	  "buyer":{"name":"Ada","tier":"gold"},
	  "lines":[{"sku":"s1","note":"hi"},{"sku":"s2"}]}`
	pub, changed, err := StripPersonal([]byte(orderSchema), []byte(payload))
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	want := `{"buyer":{"tier":"gold"},"id":"a1","lines":[{"sku":"s1"},{"sku":"s2"}],"total":9007199254740993}`
	if string(pub) != want {
		t.Errorf("public\n got %s\nwant %s", pub, want)
	}
	// Stable: the same input gives the same bytes.
	again, _, _ := StripPersonal([]byte(orderSchema), []byte(payload))
	if string(again) != string(pub) {
		t.Errorf("unstable output: %s vs %s", again, pub)
	}
}

func TestStripPersonalNothingPersonal(t *testing.T) {
	pub, changed, err := StripPersonal([]byte(orderSchema), []byte(`{"id":"a1","buyer":{"tier":"gold"},"lines":[{"sku":"s"}]}`))
	if err != nil || changed || pub != nil {
		t.Fatalf("pub=%s changed=%v err=%v", pub, changed, err)
	}
	// A schema without any x-personal flag never changes anything.
	pub, changed, err = StripPersonal([]byte(`{"type":"object","properties":{"a":{"type":"string"}}}`), []byte(`{"a":"x"}`))
	if err != nil || changed || pub != nil {
		t.Fatalf("pub=%s changed=%v err=%v", pub, changed, err)
	}
}

func TestStripPersonalBadInput(t *testing.T) {
	if _, _, err := StripPersonal([]byte(`{`), []byte(`{}`)); err == nil {
		t.Error("bad schema must error")
	}
	if _, _, err := StripPersonal([]byte(orderSchema), []byte(`{"email":`)); err == nil {
		t.Error("bad payload must error")
	}
}

func TestStripPersonalItemsAndRoot(t *testing.T) {
	cases := []struct{ name, schema, payload, want string }{
		{"array of personal scalars",
			`{"type":"object","properties":{"id":{"type":"string"},"recipients":{"type":"array","items":{"type":"string","x-personal":true}}}}`,
			`{"id":"a","recipients":["a@example.com","b@example.com"]}`,
			`{"id":"a","recipients":[]}`},
		{"array of personal objects",
			`{"type":"object","properties":{"people":{"type":"array","items":{"type":"object","x-personal":true,"properties":{"n":{"type":"string"}}}}}}`,
			`{"people":[{"n":"Ada"}]}`,
			`{"people":[]}`},
		{"personal root",
			`{"type":"object","x-personal":true,"properties":{"n":{"type":"string"}}}`,
			`{"n":"Ada"}`,
			`{}`},
	}
	for _, c := range cases {
		pub, changed, err := StripPersonal([]byte(c.schema), []byte(c.payload))
		if err != nil || !changed || string(pub) != c.want {
			t.Errorf("%s: pub=%s changed=%v err=%v, want %s", c.name, pub, changed, err, c.want)
		}
	}
}
