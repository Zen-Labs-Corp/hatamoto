package pluginhost

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// gateSDK is the lowest SDK a provider must admit to be asked access.gate.
const gateSDK = "0.33.0"

// currencyCode is an ISO 4217 code after upper-casing.
var currencyCode = regexp.MustCompile(`^[A-Z]{3}$`)

// accessGateFilter is the access.gate adapter for the provider: the plugin sees
// only the cookies it declared, the entity and the requirement, never an
// out-field; only the sanitised out-fields come back.
func (r *Runtime) accessGateFilter(m sdk.Manifest, generic func(context.Context, any) (any, error)) func(context.Context, any) (any, error) {
	return func(ctx context.Context, v any) (any, error) {
		in, ok := v.(sdk.AccessGateValue)
		if !ok {
			return v, fmt.Errorf("access.gate: payload %T", v)
		}
		send := sdk.AccessGateValue{Cookies: map[string]string{}, Entity: in.Entity, Required: in.Required}
		for _, name := range m.Cookies {
			if val, ok := in.Cookies[name]; ok {
				send.Cookies[name] = val
			}
		}
		res, err := generic(ctx, send)
		if err != nil {
			return v, err
		}
		got, ok := res.(sdk.AccessGateValue)
		if !ok {
			return v, fmt.Errorf("access.gate: %s returned %T", m.Name, res)
		}
		clean, ok := sanitizeGate(m.Name, got)
		if !ok {
			return v, fmt.Errorf("access.gate: %s answer refused", m.Name)
		}
		return clean, nil
	}
}

// gateDangerous are the format and separator characters a display text may
// not carry: bidi controls and isolates, directional marks, the zero-width
// space, the word joiner and invisible operators, the deprecated shaping
// controls, the interlinear annotation marks, the Mongolian vowel separator,
// the byte-order mark and the line and paragraph separators. Other
// format characters (ZWNJ, ZWJ, soft hyphen, tag characters) are real text.
func gateDangerous(r rune) bool {
	switch {
	case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069,
		r >= 0x2060 && r <= 0x2064, r >= 0x206a && r <= 0x206f, r >= 0xfff9 && r <= 0xfffb:
		return true
	}
	switch r {
	case 0x200b, 0x200e, 0x200f, 0x061c, 0xfeff, 0x2028, 0x2029, 0x180e:
		return true
	}
	return false
}

// gateText reports whether s is a valid display text: UTF-8, no control
// character or gateDangerous character, at most max bytes, and non-empty after
// trimming unless allowEmpty.
func gateText(s string, max int, allowEmpty bool) bool {
	if len(s) > max || !utf8.ValidString(s) {
		return false
	}
	if strings.TrimSpace(s) == "" && !allowEmpty {
		return false
	}
	return !strings.ContainsFunc(s, func(r rune) bool {
		return unicode.IsControl(r) || gateDangerous(r)
	})
}

// gateAction reports whether a is empty or a site-relative path inside the
// provider's own route space (/p/<provider>/...).
func gateAction(provider, a string) bool {
	if a == "" {
		return true
	}
	if len(a) > sdk.MaxGateActionBytes || !utf8.ValidString(a) ||
		strings.ContainsFunc(a, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) || r == '\\' }) {
		return false
	}
	if !strings.HasPrefix(a, "/p/"+provider+"/") || strings.HasPrefix(a, "//") {
		return false
	}
	u, err := url.Parse(a)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil || u.Fragment != "" {
		return false
	}
	return !slices.Contains(strings.Split(u.Path, "/"), "..")
}

// gatePrice reports whether p is absent or a price within the limit.
func gatePrice(p *int64) bool { return p == nil || (*p >= 0 && *p <= sdk.MaxGatePrice) }

// sanitizeGate returns the out-fields of a provider answer the host trusts, or
// false: any broken rule drops the whole answer, except a viewer plan that is
// not listed, which is cleared.
func sanitizeGate(provider string, g sdk.AccessGateValue) (sdk.AccessGateValue, bool) {
	if len(g.Plans) < 1 || len(g.Plans) > sdk.MaxGatePlans {
		return sdk.AccessGateValue{}, false
	}
	plans := make([]sdk.GatePlan, 0, len(g.Plans))
	ids := map[string]bool{}
	recommended := 0
	for _, p := range g.Plans {
		if !tierSlug.MatchString(p.ID) || ids[p.ID] {
			return sdk.AccessGateValue{}, false
		}
		ids[p.ID] = true
		if !gateText(p.Name, sdk.MaxGatePlanNameBytes, false) || !gateText(p.Summary, sdk.MaxGateSummaryBytes, true) ||
			len(p.Features) > sdk.MaxGatePlanFeatures || p.TrialDays < 0 || p.TrialDays > sdk.MaxGateTrialDays {
			return sdk.AccessGateValue{}, false
		}
		for _, f := range p.Features {
			if !gateText(f, sdk.MaxGateFeatureBytes, false) {
				return sdk.AccessGateValue{}, false
			}
		}
		if p.Free {
			if p.Monthly != nil || p.Yearly != nil || p.Currency != "" || p.TrialDays != 0 {
				return sdk.AccessGateValue{}, false
			}
		} else {
			if (p.Monthly == nil && p.Yearly == nil) || !gatePrice(p.Monthly) || !gatePrice(p.Yearly) {
				return sdk.AccessGateValue{}, false
			}
			p.Currency = strings.ToUpper(p.Currency)
			if !currencyCode.MatchString(p.Currency) {
				return sdk.AccessGateValue{}, false
			}
		}
		if p.Recommended {
			recommended++
		}
		// Copy what the plugin owns: no aliasing of its slices or pointers.
		p.Features = slices.Clone(p.Features)
		if p.Monthly != nil {
			v := *p.Monthly
			p.Monthly = &v
		}
		if p.Yearly != nil {
			v := *p.Yearly
			p.Yearly = &v
		}
		plans = append(plans, p)
	}
	if recommended > 1 || !gateAction(provider, g.CheckoutAction) || !gateAction(provider, g.SignupAction) {
		return sdk.AccessGateValue{}, false
	}
	out := sdk.AccessGateValue{Plans: plans, ViewerPlan: g.ViewerPlan, SignedIn: g.SignedIn,
		CheckoutAction: g.CheckoutAction, SignupAction: g.SignupAction}
	if out.ViewerPlan != "" && !ids[out.ViewerPlan] {
		out.ViewerPlan = ""
	}
	return out, true
}

// Gate asks the provider for the gate data of a visitor who is not granted.
// No session cookie is needed. false on: no provider, range not admitting
// gateSDK, FilterCount(access.gate) != 1, requirement not checkable (same
// switch as ask), error, trap, timeout (accessCheckTimeout), wrong type,
// refused answer, finished context.
func (c *AccessChecker) Gate(ctx context.Context, cookies map[string]string, ent sdk.EntityRef, req sdk.AccessRequirement) (out sdk.AccessGateValue, ok bool) {
	if c == nil || c.rt == nil || c.h == nil || ctx.Err() != nil {
		return sdk.AccessGateValue{}, false
	}
	switch req.Level {
	case sdk.AccessMembers, sdk.AccessPaid:
	case sdk.AccessTiers:
		if len(req.Tiers) == 0 {
			return sdk.AccessGateValue{}, false
		}
	default:
		return sdk.AccessGateValue{}, false
	}
	prov, found := c.rt.AccessProvider()
	if !found {
		return sdk.AccessGateValue{}, false
	}
	if sat, err := sdk.Satisfies(gateSDK, prov.SDK); err != nil || !sat {
		return sdk.AccessGateValue{}, false
	}
	if c.h.FilterCount(sdk.AccessGate.Name) != 1 {
		return sdk.AccessGateValue{}, false
	}
	send := map[string]string{}
	for _, name := range prov.Cookies {
		if val, has := cookies[PluginCookieName(prov.Plugin, name)]; has {
			send[name] = val
		}
	}
	defer func() {
		if p := recover(); p != nil {
			c.log.Error("access: access.gate panicked", "plugin", prov.Plugin, "panic", p)
			out, ok = sdk.AccessGateValue{}, false
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, accessCheckTimeout)
	defer cancel()
	res, err := c.h.ApplyClosed(ctx, sdk.AccessGate.Name, sdk.AccessGateValue{Cookies: send, Entity: ent, Required: req})
	if err != nil || ctx.Err() != nil {
		return sdk.AccessGateValue{}, false
	}
	got, isGate := res.(sdk.AccessGateValue)
	if !isGate {
		return sdk.AccessGateValue{}, false
	}
	// The adapter already sanitised; do it again so a hooks-level wrapper can
	// never hand the caller anything unchecked.
	return sanitizeGate(prov.Plugin, got)
}
