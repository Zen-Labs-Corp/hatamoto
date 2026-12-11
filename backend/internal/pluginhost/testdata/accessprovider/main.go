//go:build wasip1

// Command accessprovider is the test plugin of access.check: its behaviour is
// picked by the plugin config key "mode". It also answers the builder.data
// source access_options.
package main

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/extism/go-pdk"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func main() {}

// declared are the cookie names the manifest declares.
var declared = []string{"s", "ref"}

func init() {
	guest.OnFilter(sdk.AccessCheck, func(v sdk.AccessCheckValue) (sdk.AccessCheckValue, error) {
		mode, _ := guest.Config("mode")
		switch mode {
		case "grant-by-cookie":
			v.Granted = v.Cookies["s"] == "ok"
		case "grant-media":
			v.Granted = v.Media != nil && v.Media.ID != "" && v.Entity.ID == "" && v.Cookies["s"] == "ok"
		case "grant-all":
			v.Granted = true
		case "echo-cookies": // granted only when every cookie received is a declared one
			v.Granted = len(v.Cookies) > 0
			for name := range v.Cookies {
				if !slices.Contains(declared, name) {
					v.Granted = false
				}
			}
		case "error":
			return v, errors.New("boom")
		case "trap":
			panic("trap")
		case "sleep":
			for end := time.Now().Add(2 * time.Second); time.Now().Before(end); {
			}
			v.Granted = true
		case "refuse":
		}
		return v, nil
	})
	guest.OnFilter(sdk.AccessVisitor, func(v sdk.AccessVisitorValue) (sdk.AccessVisitorValue, error) {
		mode, _ := guest.Config("visitor")
		switch mode {
		case "gold":
			if v.Cookies["s"] == "ok" {
				v.Level, v.Tiers, v.Subject, v.Email = sdk.AccessMembers, []string{"gold"}, "u-1", "a@example.com"
			}
		case "paid":
			v.Level, v.Tiers = sdk.AccessPaid, []string{"gold"}
		case "tiers-level":
			v.Level, v.Tiers = sdk.AccessTiers, []string{"gold"}
		case "unknown-level":
			v.Level, v.Tiers = "vip", []string{"gold"}
		case "bad-tiers":
			v.Level, v.Tiers = sdk.AccessMembers, []string{"Gold", "members", "gold", "gold"}
		case "bad-email":
			v.Level, v.Subject, v.Email = sdk.AccessMembers, "u-1", "not an email"
		case "echo-cookies": // members only when every cookie received is a declared one
			if len(v.Cookies) > 0 {
				v.Level = sdk.AccessMembers
			}
			for name := range v.Cookies {
				if !slices.Contains(declared, name) {
					v.Level = ""
				}
			}
		case "error":
			return v, errors.New("boom")
		case "trap":
			panic("trap")
		case "sleep":
			for end := time.Now().Add(2 * time.Second); time.Now().Before(end); {
			}
			v.Level = sdk.AccessMembers
		}
		return v, nil
	})
	guest.OnFilter(sdk.AccessGate, func(v sdk.AccessGateValue) (sdk.AccessGateValue, error) {
		mode, _ := guest.Config("gate")
		switch mode {
		case "echo-cookies": // plans only when every cookie received is a declared one
			for name := range v.Cookies {
				if !slices.Contains(declared, name) {
					return v, nil
				}
			}
			gatePlans(&v)
		case "plans":
			gatePlans(&v)
		case "bad-action":
			gatePlans(&v)
			v.CheckoutAction = "https://evil.example/x"
		case "too-many":
			for i := 0; i < sdk.MaxGatePlans+1; i++ {
				v.Plans = append(v.Plans, sdk.GatePlan{ID: "p" + string(rune('a'+i)), Name: "Plan", Free: true})
			}
		case "error":
			return v, errors.New("boom")
		case "trap":
			panic("trap")
		case "sleep":
			for end := time.Now().Add(2 * time.Second); time.Now().Before(end); {
			}
			gatePlans(&v)
		}
		return v, nil
	})
	guest.OnFilter(sdk.BuilderData, func(r sdk.BuilderDataRequest) (sdk.BuilderDataRequest, error) {
		for _, q := range r.Requests {
			if !strings.HasSuffix(q.Source, ".access_options") {
				continue
			}
			item := func(title string, attrs map[string]string) sdk.BuilderDataItem {
				return sdk.BuilderDataItem{Title: title, Attrs: attrs}
			}
			r.Results = append(r.Results, sdk.BuilderDataResult{ID: q.ID, Items: []sdk.BuilderDataItem{
				item("Members", map[string]string{"level": "members"}),
				item("Paid", map[string]string{"level": "paid"}),
				item("Pro", map[string]string{"level": "tiers", "tier": "pro"}),
				item("Founding", map[string]string{"level": "tiers", "tier": "founding"}),
			}})
		}
		return r, nil
	})
}

// gatePlans fills the out-fields of a full gate answer; a visitor whose "s"
// cookie is "free" is signed in on the free plan.
func gatePlans(v *sdk.AccessGateValue) {
	monthly, yearly, founding := int64(900), int64(9000), int64(25000)
	v.Plans = []sdk.GatePlan{
		{ID: "free", Name: "Free", Free: true, Features: []string{"Weekly letter"}},
		{ID: "pro", Name: "Pro", Currency: "eur", Monthly: &monthly, Yearly: &yearly, TrialDays: 14, Recommended: true,
			Features: []string{"Every article", "Archive"}},
		{ID: "founding", Name: "Founding", Currency: "EUR", Yearly: &founding},
	}
	v.CheckoutAction = "/p/club/checkout"
	v.SignupAction = "/p/club/signup"
	if v.Cookies["s"] == "free" {
		v.ViewerPlan, v.SignedIn = "free", true
	}
}

// filterAccessCheck answers a few modes with raw output the typed handler
// cannot produce; every other mode goes through guest.Run.
//
//go:wasmexport filter_access_check
func filterAccessCheck() int32 {
	mode, _ := guest.Config("mode")
	switch mode {
	case "malformed":
		pdk.OutputString(`{"granted":"yes"}`)
		return 0
	case "huge":
		pdk.OutputString(`{"granted":true,"level":"` + strings.Repeat("x", 2<<20) + `"}`)
		return 0
	case "empty":
		return 0
	}
	return guest.Run(sdk.AccessCheck.Export())
}

// filterAccessVisitor answers two visitor modes with raw output the typed
// handler cannot produce; every other mode goes through guest.Run.
//
//go:wasmexport filter_access_visitor
func filterAccessVisitor() int32 {
	mode, _ := guest.Config("visitor")
	switch mode {
	case "malformed":
		pdk.OutputString(`{"level":5}`)
		return 0
	case "huge":
		pdk.OutputString(`{"level":"` + strings.Repeat("x", 2<<20) + `"}`)
		return 0
	}
	return guest.Run(sdk.AccessVisitor.Export())
}

//go:wasmexport filter_access_gate
func filterAccessGate() int32 { return guest.Run(sdk.AccessGate.Export()) }

//go:wasmexport filter_builder_data
func filterBuilderData() int32 { return guest.Run(sdk.BuilderData.Export()) }
