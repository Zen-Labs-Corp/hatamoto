package entity

import (
	"encoding/json/jsontext"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestAccessConstantsMatchSDK(t *testing.T) {
	for _, c := range []struct {
		got  AccessLevel
		want string
	}{
		{LevelPublic, sdk.AccessPublic}, {LevelMembers, sdk.AccessMembers},
		{LevelPaid, sdk.AccessPaid}, {LevelTiers, sdk.AccessTiers},
	} {
		if string(c.got) != c.want {
			t.Errorf("%q != sdk %q", c.got, c.want)
		}
	}
	if CutClass != "hm-cut" || GatedClass != "hm-gated" {
		t.Error("class names changed")
	}
}

func TestAccessOf(t *testing.T) {
	cases := []struct {
		name, attrs string
		level       AccessLevel
		checkable   bool
	}{
		{"empty", ``, LevelPublic, false},
		{"no key", `{"content":"x"}`, LevelPublic, false},
		{"null", `{"access":null}`, LevelPublic, false},
		{"public string", `{"access":"public"}`, LevelPublic, false},
		{"public object", `{"access":{"level":"public"}}`, LevelPublic, false},
		{"members string", `{"access":"members"}`, LevelMembers, true},
		{"members object", `{"access":{"level":"members"}}`, LevelMembers, true},
		{"paid string", `{"access":"paid"}`, LevelPaid, true},
		{"paid object", `{"access":{"level":"paid"}}`, LevelPaid, true},
		{"tiers", `{"access":{"level":"tiers","tiers":["pro"]}}`, LevelTiers, true},
		{"tiers empty", `{"access":{"level":"tiers","tiers":[]}}`, LevelTiers, false},
		{"tiers missing", `{"access":{"level":"tiers"}}`, LevelTiers, false},
		{"number", `{"access":3}`, LevelUnknown, false},
		{"array", `{"access":["members"]}`, LevelUnknown, false},
		{"bool", `{"access":true}`, LevelUnknown, false},
		{"vip object", `{"access":{"level":"vip"}}`, LevelUnknown, false},
		{"vip string", `{"access":"vip"}`, LevelUnknown, false},
		{"no level", `{"access":{}}`, LevelUnknown, false},
		{"bad attrs", `[1]`, LevelUnknown, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := AccessOf(jsontext.Value(c.attrs))
			if a.Level != c.level {
				t.Fatalf("level = %q, want %q", a.Level, c.level)
			}
			if a.Gated() != (c.level != LevelPublic) {
				t.Errorf("Gated = %v", a.Gated())
			}
			if a.Checkable() != c.checkable {
				t.Errorf("Checkable = %v, want %v", a.Checkable(), c.checkable)
			}
		})
	}
}

func TestValidateAccess(t *testing.T) {
	slug41 := "a" + strings.Repeat("b", 40)
	slug40 := "a" + strings.Repeat("b", 39)
	many := make([]string, 0, MaxAccessTiers+1)
	for i := range MaxAccessTiers + 1 {
		many = append(many, `"t`+strings.Repeat("a", i)+`"`)
	}
	ok := []string{
		`{"level":"public"}`, `{"level":"members"}`, `{"level":"paid"}`,
		`{"level":"tiers","tiers":["pro","founding","pro-2"]}`,
		`{"level":"tiers","tiers":["` + slug40 + `"]}`,
	}
	for _, s := range ok {
		if err := ValidateAccess(jsontext.Value(s)); err != nil {
			t.Errorf("%s: %v", s, err)
		}
	}
	bad := []string{
		`{"level":"tiers","tiers":["Pro"]}`, `{"level":"tiers","tiers":["pro_2"]}`,
		`{"level":"tiers","tiers":["-pro"]}`, `{"level":"tiers","tiers":["pro-"]}`,
		`{"level":"tiers","tiers":["2pro"]}`, `{"level":"tiers","tiers":["` + slug41 + `"]}`,
		`{"level":"tiers","tiers":[]}`, `{"level":"tiers"}`,
		`{"level":"tiers","tiers":["pro","pro"]}`,
		`{"level":"members","tiers":["pro"]}`, `{"level":"vip"}`, `{"tiers":["pro"]}`,
		`"members"`, `null`, `3`, `{"level":"members","x":1}`,
		`{"level":"tiers","tiers":[` + strings.Join(many, ",") + `]}`,
	}
	for _, s := range bad {
		if err := ValidateAccess(jsontext.Value(s)); err == nil {
			t.Errorf("%s accepted", s)
		}
	}
}

func TestSplitAtCutAndCountCuts(t *testing.T) {
	cases := []struct {
		name, in, before, after string
		cut                     bool
		n                       int
	}{
		{"plain", `<p>a</p><hr class="hm-cut"><p>b</p>`, `<p>a</p>`, `<p>b</p>`, true, 1},
		{"self-closing", `<p>a</p><hr class="hm-cut"/><p>b</p>`, `<p>a</p>`, `<p>b</p>`, true, 1},
		{"spaced", `<p>a</p><hr class="hm-cut" /><p>b</p>`, `<p>a</p>`, `<p>b</p>`, true, 1},
		{"two", `a<hr class="hm-cut">b<hr class="hm-cut">c`, `a`, `b<hr class="hm-cut">c`, true, 2},
		{"none", `<p>a</p><hr>`, `<p>a</p><hr>`, ``, false, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b, a, cut := SplitAtCut(c.in)
			if b != c.before || a != c.after || cut != c.cut {
				t.Errorf("got (%q, %q, %v)", b, a, cut)
			}
			if n := CountCuts(c.in); n != c.n {
				t.Errorf("CountCuts = %d, want %d", n, c.n)
			}
		})
	}
}

func TestTeaserHTML(t *testing.T) {
	words := make([]string, 80)
	for i := range words {
		words[i] = "w"
	}
	long := "<p>" + strings.Join(words, " ") + "</p>"
	if got := TeaserHTML(map[string]any{"content": "<p>a</p><hr class=\"hm-cut\"><p>b</p>", "excerpt": "x"}); got != "<p>a</p>" {
		t.Errorf("cut: %q", got)
	}
	if got := TeaserHTML(map[string]any{"content": long, "excerpt": " Fish & <chips> "}); got != "<p>Fish &amp; &lt;chips&gt;</p>" {
		t.Errorf("excerpt: %q", got)
	}
	got := TeaserHTML(map[string]any{"content": long})
	if want := "<p>" + strings.Join(words[:TeaserWords], " ") + "</p>"; got != want {
		t.Errorf("fallback: %q", got)
	}
	if got := TeaserHTML(map[string]any{}); got != "" {
		t.Errorf("empty: %q", got)
	}
	// Without an excerpt, a teaser covering >= 80% of the body is omitted.
	for _, n := range []int{1, 30, 68} {
		if got := TeaserHTML(map[string]any{"content": "<p>" + strings.Join(words[:n], " ") + "</p>"}); got != "" {
			t.Errorf("%d words: %q, want no teaser", n, got)
		}
	}
	if got := TeaserHTML(map[string]any{"content": "<p>" + strings.Repeat("w ", 69) + "</p>"}); got != "<p>"+strings.Join(words[:TeaserWords], " ")+"</p>" {
		t.Errorf("69 words: %q, want the %d-word teaser", got, TeaserWords)
	}
	// An excerpt is the author's choice, even when it is as long as the body.
	if got := TeaserHTML(map[string]any{"content": "<p>short body</p>", "excerpt": "short body"}); got != "<p>short body</p>" {
		t.Errorf("short body with excerpt: %q", got)
	}
}

func TestTeaserAttributes(t *testing.T) {
	pub := jsontext.Value(`{ "content":"<p>open</p>", "body":"b" }`)
	if got := TeaserAttributes(pub); string(got) != string(pub) || &got[0] != &pub[0] {
		t.Errorf("public changed: %s", got)
	}
	gated := jsontext.Value(`{"access":"members","content":"<p>a</p><hr class=\"hm-cut\"><p>secret</p>","body":"s","page_doc":{"x":1},"page_sections":[1],"title":"T","n":1.50}`)
	before := string(gated)
	out := string(TeaserAttributes(gated))
	if string(gated) != before {
		t.Error("input mutated")
	}
	for _, bad := range []string{"secret", `"body"`, "page_doc", "page_sections"} {
		if strings.Contains(out, bad) {
			t.Errorf("%s leaked: %s", bad, out)
		}
	}
	for _, want := range []string{`"content":"<p>a</p>"`, `"title":"T"`, `"access":"members"`, `1.50`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s: %s", want, out)
		}
	}
	// Unknown access fails closed.
	if out := string(TeaserAttributes(jsontext.Value(`{"access":7,"body":"secret"}`))); strings.Contains(out, "secret") {
		t.Errorf("unknown access leaked: %s", out)
	}
}

func TestTeaserAttributesShortBodyHasNoTeaser(t *testing.T) {
	body := strings.TrimSpace(strings.Repeat("secretword ", 30))
	gated := jsontext.Value(`{"access":"members","title":"T","content":"<p>` + body + `</p>"}`)
	out := string(TeaserAttributes(gated))
	if strings.Contains(out, "secretword") {
		t.Errorf("body leaked: %s", out)
	}
	for _, want := range []string{`"content":""`, `"title":"T"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s: %s", want, out)
		}
	}
}

func TestTeaserOf(t *testing.T) {
	attrs := jsontext.Value(`{"access":"paid","content":"<p>one two</p>","body":"b"}`)
	e := &Entity{Name: "n", Attributes: attrs}
	c := TeaserOf(e)
	if c == e || string(e.Attributes) != string(attrs) {
		t.Fatal("original touched")
	}
	if strings.Contains(string(c.Attributes), `"body"`) || c.Name != "n" {
		t.Errorf("copy: %s", c.Attributes)
	}
}
