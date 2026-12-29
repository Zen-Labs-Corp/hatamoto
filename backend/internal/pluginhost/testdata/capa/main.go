//go:build wasip1

// Command capa is the test plugin of the capability layer: its exports call
// whatever host function the test asks for and report the typed result.
package main

import (
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"strings"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func main() {}

// The options the plugin wire is written and read with; this plugin only
// needs the part that changes bytes here.
var (
	marshalOpts = jsonv2.JoinOptions(
		jsonv2.Deterministic(true),
		jsontext.EscapeForHTML(true),
		jsontext.EscapeForJS(true),
		jsonv2.FormatNilSliceAsNull(true),
		jsonv2.FormatNilMapAsNull(true),
	)
	unmarshalOpts = jsonv2.JoinOptions(
		jsonv2.MatchCaseInsensitiveNames(true),
		jsontext.AllowDuplicateNames(true),
		jsontext.AllowInvalidUTF8(true),
	)
)

func marshal(v any) ([]byte, error)    { return jsonv2.Marshal(v, marshalOpts) }
func unmarshal(in []byte, v any) error { return jsonv2.Unmarshal(in, v, unmarshalOpts) }

// outcome is what call_host returns: the host's result or its typed error.
type outcome struct {
	Result jsontext.Value `json:"result,omitzero"`
	Code   string         `json:"code,omitempty"`
	Cap    string         `json:"capability,omitempty"`
	Msg    string         `json:"message,omitempty"`
}

func callHost(fn string, args any) outcome {
	var res jsontext.Value
	if err := guest.Call(fn, args, &res); err != nil {
		if he, ok := err.(*sdk.HostError); ok {
			return outcome{Code: he.Code, Cap: he.Capability, Msg: he.Message}
		}
		return outcome{Code: "guest", Msg: err.Error()}
	}
	return outcome{Result: res}
}

func init() {
	// call_host: input {"fn": ..., "args": ...}; output an outcome.
	guest.OnHTTP(func(req sdk.HTTPRequest) (sdk.HTTPResponse, error) {
		switch {
		case req.Path == "/echo":
			b, _ := marshal(req)
			return sdk.HTTPResponse{Status: 201, Headers: map[string]string{"Content-Type": "application/json", "Set-Cookie": "x=1", "X-Evil": "1"}, Body: string(b)}, nil
		case req.Path == "/ck": // reports the cookies it was given and sets those named in ?set=
			b, _ := marshal(req.Cookies)
			res := sdk.HTTPResponse{Body: string(b)}
			for _, n := range req.Query["set"] {
				res.SetCookies = append(res.SetCookies, sdk.SetCookie{Name: n, Value: "v-" + n, MaxAge: 60})
			}
			return res, nil
		case req.Path == "/keys" || req.Path == "/keys-admin":
			b, _ := marshal(map[string]string{"addr_key": req.AddrKey, "net_key": req.NetKey})
			return sdk.HTTPResponse{Body: string(b)}, nil
		case req.Path == "/redirect":
			return sdk.HTTPResponse{Status: 302, Headers: map[string]string{"Location": req.Query["to"][0]}}, nil
		case req.Path == "/cache":
			return sdk.HTTPResponse{Headers: map[string]string{"Cache-Control": "public, s-maxage=600", "Content-Type": "text/html"}, Body: "<b>x</b>"}, nil
		case req.Path == "/visitor": // reports what access.visitor returned
			b, _ := marshal(callHost(sdk.FnAccessVisitor, map[string]any{}))
			res := sdk.HTTPResponse{Body: string(b)}
			if len(req.Query["cache"]) > 0 && req.Query["cache"][0] == "public" {
				res.Headers = map[string]string{"Cache-Control": "public, s-maxage=600"}
			}
			return res, nil
		case req.Path == "/site": // reports what site.info returned
			b, _ := marshal(callHost(sdk.FnSiteInfo, map[string]any{}))
			return sdk.HTTPResponse{Body: string(b)}, nil
		case req.Path == "/open":
			return sdk.HTTPResponse{Body: "open"}, nil
		case strings.HasPrefix(req.Path, "/admin/"): // a plugin that routes by hand on the path
			return sdk.HTTPResponse{Body: "ADMIN-ONLY"}, nil
		case strings.HasPrefix(req.Path, "/items/"):
			return sdk.HTTPResponse{Body: "items:" + req.Path}, nil
		case strings.HasPrefix(req.Path, "/who/"):
			return sdk.HTTPResponse{Body: strings.TrimPrefix(req.Path, "/who/")}, nil
		}
		return sdk.HTTPResponse{Status: 404, Body: "nope"}, nil
	})

	guest.OnCron("tick", func(ev sdk.CronEvent) error {
		site, _ := marshal(callHost(sdk.FnSiteInfo, map[string]any{})) // reported in the error below
		if err := guest.Call(sdk.FnKVSet, map[string]any{"key": "cron:" + ev.Name, "value": ev.ScheduledAt}, nil); err != nil {
			return fmt.Errorf("site %s: %w", site, err)
		}
		return nil
	})

	guest.OnFunc("shout", func(args []jsontext.Value) (string, error) {
		var s string
		if len(args) > 0 {
			_ = unmarshal(args[0], &s)
		}
		return strings.ToUpper(s) + "<b>", nil
	})

	guest.OnAction(sdk.FormSubmitted, func(ev sdk.FormSubmittedEvent) error {
		return guest.Call(sdk.FnKVSet, map[string]any{"key": "form:" + ev.FormSlug, "value": ev.Fields}, nil)
	})

	guest.OnAction(sdk.FormSubmissionPurged, func(ev sdk.FormSubmissionPurgedEvent) error {
		return guest.Call(sdk.FnKVSet, map[string]any{"key": "purged:" + ev.FormSlug, "value": ev.SubmissionIDs}, nil)
	})

	// form.submit.before: refuse a submission whose "email" field is "spam@x.test".
	guest.OnFilter(sdk.FormSubmitBefore, func(ev sdk.FormSubmitBeforeEvent) (sdk.FormSubmitBeforeEvent, error) {
		if ev.Fields["email"] == "spam@x.test" {
			return ev, guest.Reject("no spam here")
		}
		return ev, nil
	})

	// render.page: hide the block "secret" unless the cookie "unlock" is "1";
	// always ask for the cookie "visited". Config "evil" sets an undeclared cookie.
	guest.OnFilter(sdk.RenderPage, func(p sdk.PageContext) (sdk.PageContext, error) {
		if p.BasePath != "" { // fallback view: claims only <prefix>ada
			switch strings.TrimPrefix(p.Path, p.BasePath) {
			case "ada":
				p.PathFound, p.Title = true, "Ada Lovelace"
				p.Blocks = []sdk.Block{{ID: "profile", Type: "content", Title: "Ada", Content: map[string]any{"headline": "Profile of Ada", "body": "<p>ada</p>"}}}
			case "err":
				return p, errors.New("fallback failed")
			case "slow":
				for n := 0; n >= 0; n++ { // stopped by the hook timeout
					_ = n
				}
			case "badtitle":
				p.PathFound, p.Title = true, "two\nlines"
			case "longtitle":
				p.PathFound, p.Title = true, strings.Repeat("x", 201)
			}
			p.SetCookies = append(p.SetCookies, sdk.SetCookie{Name: "visited", Value: "1", MaxAge: 3600}) // must be dropped when unclaimed
			return p, nil
		}
		if strings.HasSuffix(p.Path, "/forged") { // a non-owner tries to claim and reports what it saw
			p.PathFound, p.Title = true, "forged"
			p.Blocks = append(p.Blocks, sdk.Block{ID: "seen", Type: "content", Title: "base:" + p.BasePath})
			return p, nil
		}
		if p.Path == "/echo-cookies" { // reports every cookie the host passed in
			p.Blocks = nil
			for name, v := range p.Cookies {
				p.Blocks = append(p.Blocks, sdk.Block{ID: "ck:" + name, Type: "content", Title: v, Content: map[string]any{"headline": "ck:" + name + "=" + v, "body": "<p>" + v + "</p>"}})
			}
			return p, nil
		}
		if p.Path == "/echo-query" { // reports every query entry the host passed in
			p.Blocks = nil
			for k, v := range p.Query {
				p.Blocks = append(p.Blocks, sdk.Block{ID: "q:" + k, Type: "content", Title: v, Content: map[string]any{"headline": "q:" + k + "=" + v, "body": "<p>q</p>"}})
			}
			return p, nil
		}
		if p.Path == "/site" { // reports what site.info returned
			b, _ := marshal(callHost(sdk.FnSiteInfo, map[string]any{}))
			p.Blocks = []sdk.Block{{ID: "site", Type: "content", Title: string(b), Content: map[string]any{"headline": string(b), "body": "<p>s</p>"}}}
			return p, nil
		}
		if p.Path == "/visitor" { // reports what access.visitor returned
			b, _ := marshal(callHost(sdk.FnAccessVisitor, map[string]any{}))
			p.Blocks = []sdk.Block{{ID: "visitor", Type: "content", Title: string(b), Content: map[string]any{"headline": string(b), "body": "<p>v</p>"}}}
			return p, nil
		}
		if p.Path == "/echo-keys" { // reports the visitor keys the host passed in
			p.Blocks = []sdk.Block{{ID: "keys", Type: "content", Title: p.AddrKey + "|" + p.NetKey, Content: map[string]any{"headline": p.AddrKey + "|" + p.NetKey, "body": "<p>" + p.AddrKey + "</p>"}}}
			return p, nil
		}
		if p.Path == "/echo-key" { // reports the commenter key and tries to overwrite it
			k := p.CommenterKey
			p.CommenterKey = "forged"
			p.Blocks = []sdk.Block{{ID: "key", Type: "content", Title: k}}
			return p, nil
		}
		if p.Cookies["unlock"] != "1" {
			p.Hide = append(p.Hide, "secret")
		}
		name := "visited"
		if v, _ := guest.Config("evil"); v == "1" {
			name = "evil"
		}
		p.SetCookies = append(p.SetCookies, sdk.SetCookie{Name: name, Value: "1", MaxAge: 3600})
		return p, nil
	})

	// entity.before_save: renames the draft so a test can see the hook ran.
	guest.OnFilter(sdk.EntityBeforeSave, func(d sdk.EntityDraft) (sdk.EntityDraft, error) {
		if d.Name == "site?" { // reports what site.info returned
			var si sdk.SiteInfo
			if err := guest.Call(sdk.FnSiteInfo, struct{}{}, &si); err != nil {
				return d, err
			}
			d.Name = "site:" + si.Title
			return d, nil
		}
		d.Name = "filtered"
		return d, nil
	})
}

//go:wasmexport http_handle
func httpHandle() int32 { return guest.Run(guest.HTTPExport) }

//go:wasmexport on_cron_tick
func onCronTick() int32 { return guest.Run(guest.CronExport("tick")) }

//go:wasmexport func_shout
func funcShout() int32 { return guest.Run(guest.FuncExport("shout")) }

//go:wasmexport on_form_submitted
func onFormSubmitted() int32 { return guest.Run(sdk.FormSubmitted.Export()) }

//go:wasmexport on_form_submission_purged
func onFormSubmissionPurged() int32 { return guest.Run(sdk.FormSubmissionPurged.Export()) }

//go:wasmexport filter_form_submit_before
func filterFormSubmitBefore() int32 { return guest.Run(sdk.FormSubmitBefore.Export()) }

//go:wasmexport filter_render_page
func filterRenderPage() int32 { return guest.Run(sdk.RenderPage.Export()) }

//go:wasmexport filter_entity_before_save
func filterEntityBeforeSave() int32 { return guest.Run(sdk.EntityBeforeSave.Export()) }

// call_host_fail is call_host that then fails: the hook's host call happened,
// but the call itself returns an error.
//
//go:wasmexport call_host_fail
func callHostFailExport() int32 {
	callHostExport()
	return 1
}

// call_host: input is a CallRequest; output an outcome.
//
//go:wasmexport call_host
func callHostExport() int32 {
	var req sdk.CallRequest
	in := guest.Input()
	if err := unmarshal(in, &req); err != nil {
		return 1
	}
	var args any
	if len(req.Args) > 0 {
		_ = unmarshal(req.Args, &args)
	}
	guest.OutputJSON(callHost(req.Fn, args))
	return 0
}
