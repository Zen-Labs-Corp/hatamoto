package themecsp

import (
	"encoding/json/jsontext"
	"reflect"
	"strings"
	"testing"
)

// longHost returns a valid-looking name of n characters.
func longHost(n int) string {
	var labels []string
	for n > 63 {
		labels = append(labels, strings.Repeat("a", 62))
		n -= 63
	}
	return strings.Join(append(labels, strings.Repeat("b", n)), ".")
}

func TestOrigin(t *testing.T) {
	ok := map[string]string{
		"fonts.gstatic.com":         "https://fonts.gstatic.com",
		"https://fonts.gstatic.com": "https://fonts.gstatic.com",
		"Fonts.Googleapis.COM":      "https://fonts.googleapis.com",
		"HTTPS://Example.com":       "https://example.com",
		longHost(253):               "https://" + longHost(253),
	}
	for in, want := range ok {
		if got, err := Origin(in); err != nil || got != want {
			t.Errorf("Origin(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{
		"http://x.example.com", "https://x.example.com/a", "x.example.com:443", "x.example.com?q",
		"x.example.com#f", "1.2.3.4", "[::1]", "*.example.com", "*", "localhost", "'self'", "https:",
		"data:", "", "ftp://x.example.com", "https://", "x.example.com/",
		"a.example.com; script-src *", "a.example.com b.example.com", "a.example.com\n", "\na.example.com",
		"'unsafe-eval'", "a.example.com.", longHost(254), strings.Repeat("a", 64) + ".example.com",
	} {
		if got, err := Origin(in); err == nil {
			t.Errorf("Origin(%q) = %q, want error", in, got)
		}
	}
}

func TestParse(t *testing.T) {
	h, err := Parse(jsontext.Value(`{"strictScripts":true,"fontHosts":["fonts.gstatic.com"],"styleHosts":["https://fonts.googleapis.com"]}`))
	if err != nil {
		t.Fatal(err)
	}
	want := Hosts{Font: []string{"https://fonts.gstatic.com"}, Style: []string{"https://fonts.googleapis.com"}}
	if !reflect.DeepEqual(h, want) {
		t.Errorf("Parse = %+v, want %+v", h, want)
	}
	for _, raw := range []string{``, `null`, `{}`, `{"strictScripts":true}`, `{"fontHosts":null}`, `{"fontHosts":[]}`} {
		if h, err := Parse(jsontext.Value(raw)); err != nil || len(h.Font)+len(h.Style) != 0 {
			t.Errorf("Parse(%q) = %+v, %v; want zero, nil", raw, h, err)
		}
	}
	nine := `["a1.example.com","a2.example.com","a3.example.com","a4.example.com","a5.example.com","a6.example.com","a7.example.com","a8.example.com","a9.example.com"]`
	for _, key := range []string{"fontHosts", "styleHosts"} {
		for name, list := range map[string]string{
			"scheme":     `["http://x.example.com"]`,
			"path":       `["https://x.example.com/a"]`,
			"port":       `["x.example.com:443"]`,
			"ip":         `["1.2.3.4"]`,
			"wildcard":   `["*.example.com"]`,
			"star":       `["*"]`,
			"nine":       nine,
			"non-string": `[1]`,
			"not a list": `"x"`,
			"duplicate":  `["x.example.com","https://X.example.com"]`,
			"semicolon":  `["a.example.com; script-src *"]`,
			"space":      `["a.example.com b.example.com"]`,
			"newline":    `["a.example.com\\n"]`,
			"too long":   `["` + longHost(254) + `"]`,
		} {
			_, err := Parse(jsontext.Value(`{"` + key + `":` + list + `}`))
			if err == nil || !strings.Contains(err.Error(), "csp."+key) {
				t.Errorf("%s %s: err = %v, want one naming csp.%s", key, name, err, key)
			}
		}
	}
	if _, err := Parse(jsontext.Value(`5`)); err == nil || !strings.Contains(err.Error(), `"csp"`) {
		t.Errorf("Parse(5) err = %v", err)
	}
}

func TestLenient(t *testing.T) {
	h := Lenient(
		jsontext.Value(`[1,"fonts.gstatic.com","*.example.com","http://a.example.com","FONTS.gstatic.com","b.example.com"]`),
		jsontext.Value(`"x"`),
	)
	want := Hosts{Font: []string{"https://fonts.gstatic.com", "https://b.example.com"}}
	if !reflect.DeepEqual(h, want) {
		t.Errorf("Lenient = %+v, want %+v", h, want)
	}
	if h := Lenient(nil, jsontext.Value(`null`)); h.Font != nil || h.Style != nil {
		t.Errorf("Lenient(nil, null) = %+v", h)
	}
	if h := Lenient(jsontext.Value(`["`+longHost(254)+`","a.example.com; x","b.example.com\\n"]`), nil); h.Font != nil {
		t.Errorf("Lenient kept refused hosts: %+v", h)
	}
	var b strings.Builder
	b.WriteString("[")
	for i := range 12 {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`"h` + string(rune('a'+i)) + `.example.com"`)
	}
	b.WriteString("]")
	if got := Lenient(jsontext.Value(b.String()), nil); len(got.Font) != MaxHosts {
		t.Errorf("Lenient kept %d hosts, want %d", len(got.Font), MaxHosts)
	}
}
