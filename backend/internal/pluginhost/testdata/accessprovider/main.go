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

//go:wasmexport filter_builder_data
func filterBuilderData() int32 { return guest.Run(sdk.BuilderData.Export()) }
