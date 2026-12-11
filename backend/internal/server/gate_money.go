package server

import (
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
)

// gateContent maps a sanitised gate answer to the gate section's content keys:
// plans, signed_in, viewer_plan, checkout_action and signup_action (the last
// three only when set). Money is given in minor units and as decimal strings.
func gateContent(g sdk.AccessGateValue) map[string]any {
	out := map[string]any{}
	if len(g.Plans) > 0 {
		plans := make([]any, 0, len(g.Plans))
		for _, p := range g.Plans {
			plans = append(plans, gatePlan(p))
		}
		out["plans"] = plans
	}
	if g.SignedIn {
		out["signed_in"] = true
	}
	for k, v := range map[string]string{
		"viewer_plan":     g.ViewerPlan,
		"checkout_action": g.CheckoutAction,
		"signup_action":   g.SignupAction,
	} {
		if v != "" {
			out[k] = v
		}
	}
	return out
}

func gatePlan(p sdk.GatePlan) map[string]any {
	m := map[string]any{
		"id":          p.ID,
		"name":        p.Name,
		"free":        p.Free,
		"trial_days":  p.TrialDays,
		"recommended": p.Recommended,
	}
	if p.Summary != "" {
		m["summary"] = p.Summary
	}
	features := make([]any, 0, len(p.Features))
	for _, f := range p.Features {
		features = append(features, f)
	}
	m["features"] = features
	if p.Free {
		return m
	}
	m["currency"] = p.Currency
	if p.Monthly != nil {
		m["monthly"] = *p.Monthly
		m["monthly_major"] = majorString(*p.Monthly, p.Currency)
	}
	if p.Yearly != nil {
		y := *p.Yearly
		m["yearly"] = y
		m["yearly_major"] = majorString(y, p.Currency)
		m["yearly_per_month_major"] = majorString(y/12, p.Currency)
		if p.Monthly != nil && *p.Monthly > 0 {
			if free := (12**p.Monthly - y) / *p.Monthly; free >= 1 {
				m["yearly_months_free"] = int(free)
			}
		}
	}
	return m
}

// minorDigits is the ISO 4217 minor unit of a currency.
func minorDigits(cur string) int {
	switch strings.ToUpper(cur) {
	case "BIF", "CLP", "DJF", "GNF", "ISK", "JPY", "KMF", "KRW", "PYG", "RWF", "UGX", "UYI", "VND", "VUV", "XAF", "XOF", "XPF":
		return 0
	case "CLF", "UYW":
		return 4
	case "BHD", "IQD", "JOD", "KWD", "LYD", "OMR", "TND":
		return 3
	}
	return 2
}

// majorString formats minor units as a decimal string: 9000 EUR is "90",
// 750 EUR is "7.50", 500 JPY is "500", 1234 KWD is "1.234".
func majorString(minor int64, cur string) string {
	d := minorDigits(cur)
	neg := minor < 0
	u := uint64(minor)
	if neg {
		u = -u
	}
	s := strconv.FormatUint(u, 10)
	if d > 0 {
		if len(s) <= d {
			s = strings.Repeat("0", d-len(s)+1) + s
		}
		whole, frac := s[:len(s)-d], s[len(s)-d:]
		if frac == strings.Repeat("0", d) {
			s = whole
		} else {
			s = whole + "." + frac
		}
	}
	if neg {
		s = "-" + s
	}
	return s
}
