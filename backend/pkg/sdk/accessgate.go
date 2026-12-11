package sdk

import "fmt"

// Limits of an access.gate answer (SDK 0.33.0). The host drops the whole
// answer when one is broken.
const (
	MaxGatePlans               = 8
	MaxGatePlanFeatures        = 12
	MaxGatePlanNameBytes       = 80
	MaxGateSummaryBytes        = 160
	MaxGateFeatureBytes        = 160
	MaxGateTrialDays           = 365
	MaxGateActionBytes         = 512
	MaxGatePrice         int64 = 100_000_000 // minor units
)

// AccessGateValue is the value of the access.gate filter (SDK 0.33) the access
// provider answers for a visitor who is not granted a gated entry. In:
// Cookies (declared names only; may be empty for an anonymous visitor),
// Entity, Required. Out: Plans, ViewerPlan, SignedIn, CheckoutAction,
// SignupAction. The host sanitises the answer and drops it whole on any broken rule.
type AccessGateValue struct {
	Cookies        map[string]string `json:"cookies"`
	Entity         EntityRef         `json:"entity"`
	Required       AccessRequirement `json:"required"`
	Plans          []GatePlan        `json:"plans,omitempty"`
	ViewerPlan     string            `json:"viewer_plan,omitempty"`
	SignedIn       bool              `json:"signed_in,omitempty"`
	CheckoutAction string            `json:"checkout_action,omitempty"`
	SignupAction   string            `json:"signup_action,omitempty"`
}

// GatePlan is one plan the gate offers. Prices are integer minor units of
// Currency (ISO 4217, 3 letters); nil = not offered at that interval. A Free
// plan has no prices, no currency and no trial.
type GatePlan struct {
	ID          string   `json:"id"` // tier slug rule
	Name        string   `json:"name"`
	Summary     string   `json:"summary,omitempty"`
	Free        bool     `json:"free,omitempty"`
	Currency    string   `json:"currency,omitempty"`
	Monthly     *int64   `json:"monthly,omitempty"`
	Yearly      *int64   `json:"yearly,omitempty"`
	TrialDays   int      `json:"trial_days,omitempty"`
	Features    []string `json:"features,omitempty"`
	Recommended bool     `json:"recommended,omitempty"`
}

// validateAccessGate refuses limits.hook_timeouts_ms["access.gate"] in a
// manifest whose sdk range admits 0.32.0, which has no such hook.
func (m Manifest) validateAccessGate() error {
	if _, ok := m.Limits.HookTimeoutsMS[AccessGate.Name]; !ok {
		return nil
	}
	if ok, _ := Satisfies("0.32.0", m.SDK); ok {
		return fmt.Errorf("sdk: plugin %q: limits.hook_timeouts_ms[%q] needs SDK 0.33: declare \"sdk\": \"^0.33\"", m.Name, AccessGate.Name)
	}
	return nil
}
