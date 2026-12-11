package server

import (
	"reflect"
	"testing"

	"hatamoto.dev/sdk"
)

func TestGateMoney_MajorString(t *testing.T) {
	for _, c := range []struct {
		minor int64
		cur   string
		want  string
	}{
		{9000, "EUR", "90"}, {750, "EUR", "7.50"}, {500, "JPY", "500"},
		{1234, "KWD", "1.234"}, {0, "EUR", "0"}, {0, "JPY", "0"}, {5, "EUR", "0.05"},
	} {
		if got := majorString(c.minor, c.cur); got != c.want {
			t.Errorf("majorString(%d,%s)=%q want %q", c.minor, c.cur, got, c.want)
		}
	}
	for cur, want := range map[string]int{"JPY": 0, "KWD": 3, "EUR": 2, "usd": 2, "CLF": 4, "UYW": 4} {
		if got := minorDigits(cur); got != want {
			t.Errorf("minorDigits(%s)=%d want %d", cur, got, want)
		}
	}
}

func gatePaid(monthly, yearly *int64) sdk.AccessGateValue {
	return sdk.AccessGateValue{Plans: []sdk.GatePlan{{ID: "pro", Name: "Pro", Currency: "EUR", Monthly: monthly, Yearly: yearly, Features: []string{"a"}}}}
}

func planOf(t *testing.T, g sdk.AccessGateValue) map[string]any {
	t.Helper()
	return gateContent(g)["plans"].([]any)[0].(map[string]any)
}

func TestGateMoney_MonthsFreeNeverZero(t *testing.T) {
	i := func(v int64) *int64 { return &v }
	// 12*900-10000 = 800, less than one month: the key must be absent, not 0.
	if p := planOf(t, gatePaid(i(900), i(10000))); p["yearly_months_free"] != nil {
		t.Errorf("got %v", p["yearly_months_free"])
	}
	if got := majorString(12345, "CLF"); got != "1.2345" {
		t.Errorf("CLF = %q", got)
	}
}

func TestGateMoney_YearlyDerived(t *testing.T) {
	i := func(v int64) *int64 { return &v }
	p := planOf(t, gatePaid(i(900), i(9000)))
	if p["yearly_per_month_major"] != "7.50" || p["yearly_months_free"] != 2 {
		t.Errorf("got %v", p)
	}
	if p := planOf(t, gatePaid(nil, i(25000))); p["yearly_per_month_major"] != "20.83" {
		t.Errorf("got %v", p)
	} else if _, has := p["yearly_months_free"]; has {
		t.Errorf("months_free without monthly: %v", p)
	}
	if p := planOf(t, gatePaid(i(500), i(6000))); p["yearly_months_free"] != nil {
		t.Errorf("yearly == 12*monthly: %v", p)
	}
	if p := planOf(t, gatePaid(i(500), i(7000))); p["yearly_months_free"] != nil {
		t.Errorf("yearly > 12*monthly: %v", p)
	}
}

func TestGateMoney_PlanShapes(t *testing.T) {
	free := planOf(t, sdk.AccessGateValue{Plans: []sdk.GatePlan{{ID: "free", Name: "Free", Free: true}}})
	for _, k := range []string{"currency", "monthly", "yearly", "monthly_major", "summary"} {
		if _, has := free[k]; has {
			t.Errorf("free plan has %s", k)
		}
	}
	m, y := int64(900), int64(9000)
	p := planOf(t, gatePaid(&m, &y))
	if p["monthly"] != int64(900) || p["yearly"] != int64(9000) || p["monthly_major"] != "9" || p["currency"] != "EUR" {
		t.Errorf("paid: %v", p)
	}
	if !reflect.DeepEqual(p["features"], []any{"a"}) {
		t.Errorf("features: %#v", p["features"])
	}
	out := gateContent(sdk.AccessGateValue{
		Entity: sdk.EntityRef{ID: "x"}, Required: sdk.AccessRequirement{Level: "tiers", Tiers: []string{"a"}},
		SignedIn: true, ViewerPlan: "free", CheckoutAction: "/c", SignupAction: "/s",
	})
	for _, k := range []string{"entity_id", "level", "tiers"} {
		if _, has := out[k]; has {
			t.Errorf("gateContent emits %s", k)
		}
	}
	if out["signed_in"] != true || out["viewer_plan"] != "free" || out["checkout_action"] != "/c" || out["signup_action"] != "/s" {
		t.Errorf("out: %v", out)
	}
}
