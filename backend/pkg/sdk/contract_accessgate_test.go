package sdk

import (
	jsonv2 "encoding/json/v2"
	"slices"
	"strings"
	"testing"
)

// TestContractAccessGateNames pins the name, export and JSON keys of the
// access.gate contract.
func TestContractAccessGateNames(t *testing.T) {
	if AccessGate.Name != "access.gate" || AccessGate.Export() != "filter_access_gate" {
		t.Errorf("filter = %q, %q", AccessGate.Name, AccessGate.Export())
	}
	if !slices.Contains(FilterNames, AccessGate.Name) {
		t.Error("access.gate is not in FilterNames")
	}
	monthly, yearly := int64(900), int64(9000)
	v := AccessGateValue{
		Cookies: map[string]string{"s": "1"},
		Plans: []GatePlan{{
			ID: "gold", Name: "Gold", Summary: "all", Free: true, Currency: "USD",
			Monthly: &monthly, Yearly: &yearly, TrialDays: 7, Features: []string{"a"}, Recommended: true,
		}},
		ViewerPlan: "free", SignedIn: true, CheckoutAction: "/p/x/checkout", SignupAction: "/p/x/signup",
	}
	b, err := jsonv2.Marshal(v, jsonv2.Deterministic(true))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"cookies":{"s":"1"},"entity":{` // prefix only; entity and required carry their own tags
	if !strings.HasPrefix(string(b), want) {
		t.Errorf("value = %s", b)
	}
	for _, frag := range []string{
		`"plans":[{"id":"gold","name":"Gold","summary":"all","free":true,"currency":"USD","monthly":900,"yearly":9000,"trial_days":7,"features":["a"],"recommended":true}]`,
		`"viewer_plan":"free","signed_in":true,"checkout_action":"/p/x/checkout","signup_action":"/p/x/signup"}`,
	} {
		if !strings.Contains(string(b), frag) {
			t.Errorf("value lacks %s in %s", frag, b)
		}
	}
}

func TestContractAccessGateManifest(t *testing.T) {
	mk := func(rng string) Manifest {
		return Manifest{
			Name: "pager", Version: "0.1.0", SDK: rng, AccessProvider: true,
			Limits: Limits{HookTimeoutsMS: map[string]uint64{"access.gate": 1000}},
		}
	}
	err := mk("^0.32").Validate()
	if err == nil || !strings.Contains(err.Error(), "^0.33") {
		t.Errorf("^0.32 with access.gate timeout: err = %v", err)
	}
	if err := mk("^0.33").Validate(); err != nil {
		t.Errorf("^0.33 with access.gate timeout: %v", err)
	}
}
