package sdk

import (
	"encoding/json/jsontext"
	"fmt"
	"strings"
	"testing"
)

const pingSchema = `{"type":"object","properties":{"id":{"type":"string","maxLength":40},"email":{"type":"string","x-personal":true},"tags":{"type":"array","items":{"type":"string","enum":["a","b"]}}},"required":["id"]}`

func eventsManifest(sdk string, emits []EventDecl, subs ...string) Manifest {
	return Manifest{Name: "emitter", Version: "0.1.0", SDK: sdk, Emits: emits, Subscribes: subs}
}

func decl(name, schema string) EventDecl {
	return EventDecl{Name: name, Schema: jsontext.Value(schema)}
}

func TestEventsValidate(t *testing.T) {
	var many []EventDecl
	var manySubs []string
	for i := 0; i <= MaxEmits; i++ {
		many = append(many, decl(fmt.Sprintf("emitter.e%d", i), pingSchema))
		manySubs = append(manySubs, fmt.Sprintf("other.e%d", i))
	}
	big := `{"type":"object","properties":{"x":{"type":"string","enum":["` + strings.Repeat("a", MaxEventSchemaBytes) + `"]}}}`
	cases := []struct {
		name string
		m    Manifest
		want string // substring of the error, "" for valid
	}{
		{"no events on old range", eventsManifest("^0.34", nil), ""},
		{"valid", eventsManifest("^0.35", []EventDecl{decl("emitter.ping", pingSchema)}, "other.pong"), ""},
		{"emits on 0.34", eventsManifest("^0.34", []EventDecl{decl("emitter.ping", pingSchema)}), `declare "sdk": "^0.35"`},
		{"subscribes on open range", eventsManifest(">=0.27", nil, "other.pong"), `declare "sdk": "^0.35"`},
		{"foreign prefix", eventsManifest("^0.35", []EventDecl{decl("other.ping", pingSchema)}), "must start with"},
		{"malformed name", eventsManifest("^0.35", []EventDecl{decl("emitter", pingSchema)}), "want <plugin>.<event>"},
		{"upper event", eventsManifest("^0.35", []EventDecl{decl("emitter.Ping", pingSchema)}), "want <plugin>.<event>"},
		{"duplicate emit", eventsManifest("^0.35", []EventDecl{decl("emitter.ping", pingSchema), decl("emitter.ping", pingSchema)}), "twice"},
		{"too many emits", eventsManifest("^0.35", many), "at most"},
		{"schema too big", eventsManifest("^0.35", []EventDecl{decl("emitter.ping", big)}), "over"},
		{"schema missing", eventsManifest("^0.35", []EventDecl{{Name: "emitter.ping"}}), "required"},
		{"schema not object", eventsManifest("^0.35", []EventDecl{decl("emitter.ping", `[]`)}), "JSON object"},
		{"root not object type", eventsManifest("^0.35", []EventDecl{decl("emitter.ping", `{"type":"string"}`)}), "root"},
		{"keyword outside subset", eventsManifest("^0.35", []EventDecl{decl("emitter.ping", `{"type":"object","pattern":"x"}`)}), `"pattern" is not allowed`},
		{"nested keyword outside subset", eventsManifest("^0.35", []EventDecl{decl("emitter.ping", `{"type":"object","properties":{"a":{"type":"string","$ref":"#"}}}`)}), "$ref"},
		{"x-personal not bool", eventsManifest("^0.35", []EventDecl{decl("emitter.ping", `{"type":"object","properties":{"a":{"type":"string","x-personal":"yes"}}}`)}), "x-personal"},
		{"bad maxLength", eventsManifest("^0.35", []EventDecl{decl("emitter.ping", `{"type":"object","properties":{"a":{"type":"string","maxLength":-1}}}`)}), "maxLength"},
		{"personal without subscribes", Manifest{Name: "emitter", Version: "0.1.0", SDK: "^0.35", Permissions: []Permission{PermEventsPersonal}}, "needs a subscribes"},
		{"personal on 0.34", Manifest{Name: "emitter", Version: "0.1.0", SDK: "^0.34", Permissions: []Permission{PermEventsPersonal}}, `declare "sdk": "^0.35"`},
		{"personal with subscribes", Manifest{Name: "emitter", Version: "0.1.0", SDK: "^0.35", Permissions: []Permission{PermEventsPersonal}, Subscribes: []string{"other.pong"}}, ""},
		{"too many subscribes", eventsManifest("^0.35", nil, manySubs...), "at most"},
		{"duplicate subscribe", eventsManifest("^0.35", nil, "other.pong", "other.pong"), "twice"},
		{"self subscribe", eventsManifest("^0.35", nil, "emitter.pong"), "itself"},
		{"malformed subscribe", eventsManifest("^0.35", nil, "pong"), "want <plugin>.<event>"},
		{"export collision", eventsManifest("^0.35", nil, "ab-c.d", "ab.c_d"), "both map"},
	}
	for _, c := range cases {
		err := c.m.Validate()
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: Validate = %v", c.name, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: Validate = %v, want it to contain %q", c.name, err, c.want)
		}
	}
}

func TestValidEventName(t *testing.T) {
	for name, want := range map[string]bool{
		"emitter.ping": true, "my-plugin.a_b2": true,
		"": false, "emitter": false, "emitter.": false, ".ping": false,
		"emitter.ping.x": false, "emitter.2ping": false, "Emitter.ping": false,
		"emitter.p-ing": false, "emitter." + strings.Repeat("a", 41): false,
	} {
		if _, _, ok := ValidEventName(name); ok != want {
			t.Errorf("ValidEventName(%q) = %v, want %v", name, ok, want)
		}
	}
	if p, e, _ := ValidEventName("emitter.ping_x"); p != "emitter" || e != "ping_x" {
		t.Errorf("split = %q, %q", p, e)
	}
}
