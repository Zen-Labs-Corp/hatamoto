package pluginhost

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/sdk"
)

func i64(v int64) *int64 { return &v }

// gateFree and gatePaid are valid plans a case mutates.
func gateFree() sdk.GatePlan { return sdk.GatePlan{ID: "free", Name: "Free", Free: true} }
func gatePaid() sdk.GatePlan {
	return sdk.GatePlan{ID: "pro", Name: "Pro", Currency: "eur", Monthly: i64(900), Yearly: i64(9000), TrialDays: 14}
}

func gateWith(mut func(g *sdk.AccessGateValue)) sdk.AccessGateValue {
	g := sdk.AccessGateValue{Plans: []sdk.GatePlan{gateFree(), gatePaid()}, CheckoutAction: "/p/club/checkout"}
	if mut != nil {
		mut(&g)
	}
	return g
}

func TestSanitizeGate(t *testing.T) {
	t.Parallel()
	plan := func(mut func(p *sdk.GatePlan)) func(g *sdk.AccessGateValue) {
		return func(g *sdk.AccessGateValue) { mut(&g.Plans[1]) }
	}
	manyPlans := func(n int) func(g *sdk.AccessGateValue) {
		return func(g *sdk.AccessGateValue) {
			g.Plans = nil
			for i := 0; i < n; i++ {
				g.Plans = append(g.Plans, sdk.GatePlan{ID: "p" + string(rune('a'+i)), Name: "P", Free: true})
			}
		}
	}
	action := func(a string) func(g *sdk.AccessGateValue) {
		return func(g *sdk.AccessGateValue) { g.CheckoutAction = a }
	}
	cases := []struct {
		name string
		mut  func(g *sdk.AccessGateValue)
		ok   bool
	}{
		{"valid", nil, true},
		{"no plans", func(g *sdk.AccessGateValue) { g.Plans = nil }, false},
		{"max plans", manyPlans(sdk.MaxGatePlans), true},
		{"too many plans", manyPlans(sdk.MaxGatePlans + 1), false},
		{"bad id", plan(func(p *sdk.GatePlan) { p.ID = "Pro" }), false},
		{"duplicate id", plan(func(p *sdk.GatePlan) { p.ID = "free" }), false},
		{"blank name", plan(func(p *sdk.GatePlan) { p.Name = "  " }), false},
		{"long name", plan(func(p *sdk.GatePlan) { p.Name = strings.Repeat("a", sdk.MaxGatePlanNameBytes+1) }), false},
		{"invalid utf8 name", plan(func(p *sdk.GatePlan) { p.Name = "a\xffb" }), false},
		{"control in name", plan(func(p *sdk.GatePlan) { p.Name = "a\nb" }), false},
		{"long summary", plan(func(p *sdk.GatePlan) { p.Summary = strings.Repeat("a", sdk.MaxGateSummaryBytes+1) }), false},
		{"control in summary", plan(func(p *sdk.GatePlan) { p.Summary = "a\tb" }), false},
		{"empty summary", plan(func(p *sdk.GatePlan) { p.Summary = "" }), true},
		{"too many features", plan(func(p *sdk.GatePlan) { p.Features = make([]string, sdk.MaxGatePlanFeatures+1) }), false},
		{"empty feature", plan(func(p *sdk.GatePlan) { p.Features = []string{" "} }), false},
		{"long feature", plan(func(p *sdk.GatePlan) { p.Features = []string{strings.Repeat("a", sdk.MaxGateFeatureBytes+1)} }), false},
		{"control in feature", plan(func(p *sdk.GatePlan) { p.Features = []string{"a\x00"} }), false},
		{"free with price", func(g *sdk.AccessGateValue) { g.Plans[0].Monthly = i64(1) }, false},
		{"free with yearly", func(g *sdk.AccessGateValue) { g.Plans[0].Yearly = i64(1) }, false},
		{"free with currency", func(g *sdk.AccessGateValue) { g.Plans[0].Currency = "EUR" }, false},
		{"free with trial", func(g *sdk.AccessGateValue) { g.Plans[0].TrialDays = 1 }, false},
		{"paid without price", plan(func(p *sdk.GatePlan) { p.Monthly, p.Yearly = nil, nil }), false},
		{"paid yearly only", plan(func(p *sdk.GatePlan) { p.Monthly = nil }), true},
		{"negative price", plan(func(p *sdk.GatePlan) { p.Monthly = i64(-1) }), false},
		{"price over limit", plan(func(p *sdk.GatePlan) { p.Yearly = i64(sdk.MaxGatePrice + 1) }), false},
		{"price at limit", plan(func(p *sdk.GatePlan) { p.Yearly = i64(sdk.MaxGatePrice) }), true},
		{"bad currency", plan(func(p *sdk.GatePlan) { p.Currency = "EURO" }), false},
		{"no currency", plan(func(p *sdk.GatePlan) { p.Currency = "" }), false},
		{"negative trial", plan(func(p *sdk.GatePlan) { p.TrialDays = -1 }), false},
		{"trial over limit", plan(func(p *sdk.GatePlan) { p.TrialDays = sdk.MaxGateTrialDays + 1 }), false},
		{"two recommended", func(g *sdk.AccessGateValue) { g.Plans[0].Recommended, g.Plans[1].Recommended = true, true }, false},
		{"one recommended", plan(func(p *sdk.GatePlan) { p.Recommended = true }), true},
		{"unknown viewer plan is cleared", func(g *sdk.AccessGateValue) { g.ViewerPlan = "ghost" }, true},
		{"action empty", action(""), true},
		{"action absolute url", action("https://evil.example/x"), false},
		{"action scheme-relative", action("//evil.example/p/club/x"), false},
		{"action other plugin", action("/p/other/checkout"), false},
		{"action prefix only", action("/p/club"), false},
		{"action sibling prefix", action("/p/club2/checkout"), false},
		{"action dot dot", action("/p/club/../admin"), false},
		{"action space", action("/p/club/a b"), false},
		{"action control", action("/p/club/a\nb"), false},
		{"action backslash", action("/p/club/a\\b"), false},
		{"action fragment", action("/p/club/a#x"), false},
		{"action too long", action("/p/club/" + strings.Repeat("a", sdk.MaxGateActionBytes)), false},
		{"action query", action("/p/club/checkout?from=x"), true},
		{"signup action bad", func(g *sdk.AccessGateValue) { g.SignupAction = "/admin" }, false},
		{"signup action good", func(g *sdk.AccessGateValue) { g.SignupAction = "/p/club/signup" }, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			out, ok := sanitizeGate("club", gateWith(tc.mut))
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v (%+v)", ok, tc.ok, out)
			}
			if !ok && len(out.Plans) != 0 {
				t.Fatalf("refused answer carries plans: %+v", out)
			}
		})
	}
}

func TestGateText_RefusesFormatAndSeparators(t *testing.T) {
	t.Parallel()
	for _, r := range []rune{'\u202a', '\u202e', '\u2066', '\u2069', '\u200b', '\u200e', '\u200f', '\u061c', '\ufeff', '\u2028', '\u2029', '\u0007',
		'\u2060', '\u2062', '\u2064', '\u206a', '\u206f', '\ufff9', '\ufffb', '\u180e'} {
		if gateText("Pro"+string(r)+"x", 80, false) {
			t.Errorf("U+%04X accepted", r)
		}
	}
	if !gateText("Pro é 日本", 80, false) {
		t.Error("plain text refused")
	}
}

// ZWNJ, ZWJ, soft hyphen and tag characters are ordinary text in some scripts.
func TestGateText_AllowsJoinersAndSoftHyphen(t *testing.T) {
	t.Parallel()
	for name, s := range map[string]string{
		"zwnj":   "می\u200cخواهم",
		"zwj":    "👨\u200d💻 Dev access",
		"shy":    "co\u00adoperate",
		"tagged": "🏴\U000e0067\U000e0062\U000e0073\U000e0063\U000e0074\U000e007f",
	} {
		if !gateText(s, 80, false) {
			t.Errorf("%s refused: %q", name, s)
		}
	}
}

func TestSanitizeGate_Result(t *testing.T) {
	t.Parallel()
	in := gateWith(func(g *sdk.AccessGateValue) {
		g.Cookies = map[string]string{"s": "x"}
		g.Entity = sdk.EntityRef{ID: "e1"}
		g.Required = sdk.AccessRequirement{Level: sdk.AccessPaid}
		g.ViewerPlan, g.SignedIn = "pro", true
		g.Plans[1].Features = []string{"a"}
	})
	out, ok := sanitizeGate("club", in)
	if !ok {
		t.Fatal("refused")
	}
	if out.Cookies != nil || out.Entity != (sdk.EntityRef{}) || out.Required.Level != "" || out.Required.Tiers != nil {
		t.Fatalf("in-fields leaked: %+v", out)
	}
	if out.Plans[1].Currency != "EUR" || out.ViewerPlan != "pro" || !out.SignedIn {
		t.Fatalf("out = %+v", out)
	}
	*in.Plans[1].Monthly = 1
	in.Plans[1].Features[0] = "changed"
	if *out.Plans[1].Monthly != 900 || out.Plans[1].Features[0] != "a" {
		t.Fatalf("result aliases the plugin's data: %+v", out.Plans[1])
	}
}

func TestGateShape(t *testing.T) {
	t.Parallel()
	max := sdk.AccessGateValue{Cookies: map[string]string{"a": strings.Repeat("v", 100), "b": "x"}}
	for i := 0; i < sdk.MaxGatePlans; i++ {
		p := sdk.GatePlan{ID: "p", Name: strings.Repeat("n", sdk.MaxGatePlanNameBytes), Summary: strings.Repeat("s", sdk.MaxGateSummaryBytes),
			Currency: "EUR", Monthly: i64(sdk.MaxGatePrice), Yearly: i64(sdk.MaxGatePrice), TrialDays: sdk.MaxGateTrialDays, Recommended: true}
		for j := 0; j < sdk.MaxGatePlanFeatures; j++ {
			p.Features = append(p.Features, strings.Repeat("f", sdk.MaxGateFeatureBytes))
		}
		max.Plans = append(max.Plans, p)
	}
	raw, err := jsonx.MarshalPinned(max)
	if err != nil {
		t.Fatal(err)
	}
	if err := gateShape.check(raw); err != nil {
		t.Fatalf("maximal answer refused: %v", err)
	}
	over := max
	over.Plans = []sdk.GatePlan{{ID: "p", Name: "P", Features: make([]string, 17)}}
	if raw, _ = jsonx.MarshalPinned(over); gateShape.check(raw) == nil {
		t.Fatal("17 features accepted")
	}
	over.Plans = make([]sdk.GatePlan, 17)
	if raw, _ = jsonx.MarshalPinned(over); gateShape.check(raw) == nil {
		t.Fatal("17 plans accepted")
	}
}
