package platformimport

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
)

func TestAccessAttr(t *testing.T) {
	many := make([]string, 33)
	for i := range many {
		many[i] = "Tier " + strings.Repeat("a", i%5) + string(rune('a'+i%26)) + string(rune('a'+i/26))
	}
	cases := []struct {
		name     string
		in       Access
		want     string
		set      bool
		warn     bool
		wantWarn string
	}{
		{name: "public", in: Access{Level: "public"}},
		{name: "empty", in: Access{}},
		{name: "members", in: Access{Level: "members"}, want: `{"level":"members"}`, set: true},
		{name: "paid", in: Access{Level: "paid"}, want: `{"level":"paid"}`, set: true},
		{name: "tiers sorted deduped", in: Access{Level: "tiers", Tiers: []string{"Supporter", "Inner Circle", "supporter"}},
			want: `{"level":"tiers","tiers":["inner-circle","supporter"]}`, set: true},
		{name: "one bad tier dropped", in: Access{Level: "tiers", Tiers: []string{"2024 Founders", "Supporter"}},
			want: `{"level":"tiers","tiers":["supporter"]}`, set: true, warn: true},
		{name: "only bad tier falls back to paid", in: Access{Level: "tiers", Tiers: []string{"2024 Founders"}},
			want: `{"level":"paid"}`, set: true, warn: true},
		{name: "no tiers falls back to paid", in: Access{Level: "tiers"}, want: `{"level":"paid"}`, set: true, warn: true},
		{name: "33 tiers cut to 32", in: Access{Level: "tiers", Tiers: many}, set: true, warn: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v, set, warn := AccessAttr(c.in)
			if set != c.set {
				t.Fatalf("set = %v, want %v", set, c.set)
			}
			if (warn != "") != c.warn {
				t.Fatalf("warn = %q, want warning %v", warn, c.warn)
			}
			if !set {
				if v != nil {
					t.Fatalf("public value = %v", v)
				}
				return
			}
			raw, err := jsonx.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			if err := entity.ValidateAccess(raw); err != nil {
				t.Fatalf("%s: %v", raw, err)
			}
			if c.want != "" && string(raw) != c.want {
				t.Fatalf("got %s, want %s", raw, c.want)
			}
			if c.name == "33 tiers cut to 32" && len(v["tiers"].([]string)) != entity.MaxAccessTiers {
				t.Fatalf("tiers = %d", len(v["tiers"].([]string)))
			}
		})
	}
}

func TestAccessAttrLongTierSlug(t *testing.T) {
	v, set, _ := AccessAttr(Access{Level: "tiers", Tiers: []string{strings.Repeat("abcd efgh ", 6)}})
	if !set {
		t.Fatal("not set")
	}
	slug := v["tiers"].([]string)[0]
	if len(slug) > 40 || strings.HasSuffix(slug, "-") {
		t.Fatalf("slug %q", slug)
	}
}

func TestZipAudience(t *testing.T) {
	for in, want := range map[string]string{"everyone": "public", "": "public", "only_free": "members", "only_paid": "paid", "founding": "paid", "ONLY_PAID": "paid"} {
		a, ok := zipAudience(in)
		if !ok || a.Level != want {
			t.Fatalf("%s -> %v %v", in, a, ok)
		}
	}
	if a, ok := zipAudience("vip"); ok || a.Level != "paid" {
		t.Fatalf("unknown -> %v %v", a, ok)
	}
}

func TestNormPathAndValid(t *testing.T) {
	for in, want := range map[string]string{"/a/b/": "/a/b", "": "", "/": "/", "a": "/a", "/a": "/a"} {
		if got := normPath(in); got != want {
			t.Fatalf("normPath(%q) = %q, want %q", in, got, want)
		}
	}
	if !Valid("feed") || !Valid("ghost") || !Valid("substack") || Valid("wordpress") || Valid("") {
		t.Fatal("Valid")
	}
	if keyOf("ghost", "post", "7") != "ghost:post:7" {
		t.Fatal("keyOf")
	}
}
