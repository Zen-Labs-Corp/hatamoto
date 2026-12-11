package pluginhost

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"hatamoto.dev/core/internal/hooks"
	"hatamoto.dev/sdk"
)

// accessCheckTimeout bounds one access.check call as a whole, including the
// wait for a free instance and a cold start, whatever the provider's own
// hook_timeouts_ms says: the request context has no deadline and the call runs
// while a page renders.
const accessCheckTimeout = time.Second

// sessionCookie is the manifest name of the cookie that carries the visitor's
// session with the access provider (the browser name is hmp_<plugin>_s).
const sessionCookie = "s"

// AccessProviderInfo identifies the site's access provider.
type AccessProviderInfo struct {
	Plugin   string   // manifest name, e.g. "members"
	Cookies  []string // declared manifest cookie names, e.g. ["s","ref"]
	Session  string   // browser name of the session cookie, hmp_<plugin>_s; "" when the provider declares no "s"
	GateType string   // section type of the gate, "<plugin>_gate"
	SDK      string   // manifest sdk range, e.g. "^0.32"

	SharesIdentity bool // the provider's manifest shares_identity
}

// AccessProvider returns the site's access provider: the one loaded plugin that
// sets access_provider and has the access.check filter registered. With none, or
// with two or more loaded (install refuses a second, but a development
// directory or an older store can still produce one), there is no provider and
// every entry stays at its teaser; the second case is logged once.
func (r *Runtime) AccessProvider() (AccessProviderInfo, bool) {
	r.mu.Lock()
	var flagged []Status
	for _, s := range r.statuses {
		if s.Loaded && s.Manifest.AccessProvider {
			flagged = append(flagged, s)
		}
	}
	r.mu.Unlock()
	switch {
	case len(flagged) == 0:
		return AccessProviderInfo{}, false
	case len(flagged) > 1:
		if r.accessDupLogged.CompareAndSwap(false, true) {
			names := make([]string, len(flagged))
			for i, s := range flagged {
				names[i] = s.Name
			}
			r.log.Error("access: more than one plugin is an access provider; none is used and gated entries show their teaser", "plugins", names)
		}
		return AccessProviderInfo{}, false
	}
	st := flagged[0]
	if !slices.Contains(st.Hooks, sdk.AccessCheck.Name) {
		return AccessProviderInfo{}, false
	}
	info := AccessProviderInfo{Plugin: st.Name, Cookies: slices.Clone(st.Manifest.Cookies), GateType: st.Name + "_gate", SDK: st.Manifest.SDK, SharesIdentity: st.Manifest.SharesIdentity}
	if slices.Contains(info.Cookies, sessionCookie) {
		info.Session = PluginCookieName(st.Name, sessionCookie)
	}
	return info, true
}

// accessCheckFilter is the access.check adapter for the provider. The plugin
// sees the payload with Granted false and no Level, and only the cookies it
// declared; only Granted and a well-known Level are taken from its answer, so
// nothing else it returns reaches the host. An error is returned as is: the
// caller (AccessChecker) treats it as not granted.
func (r *Runtime) accessCheckFilter(m sdk.Manifest, generic func(context.Context, any) (any, error)) func(context.Context, any) (any, error) {
	return func(ctx context.Context, v any) (any, error) {
		in, ok := v.(sdk.AccessCheckValue)
		if !ok {
			return v, fmt.Errorf("access.check: payload %T", v)
		}
		send := in
		send.Cookies = map[string]string{}
		for _, name := range m.Cookies {
			if val, ok := in.Cookies[name]; ok {
				send.Cookies[name] = val
			}
		}
		send.Granted, send.Level = false, ""
		res, err := generic(ctx, send)
		if err != nil {
			return v, err
		}
		got, ok := res.(sdk.AccessCheckValue)
		if !ok {
			return v, fmt.Errorf("access.check: %s returned %T", m.Name, res)
		}
		in.Granted = got.Granted
		in.Level = ""
		switch got.Level {
		case sdk.AccessPublic, sdk.AccessMembers, sdk.AccessPaid, sdk.AccessTiers:
			in.Level = got.Level
		}
		return in, nil
	}
}

// AccessChecker asks the access provider whether a visitor may read a gated
// entry. It fails closed: anything but a well-formed grant is false.
type AccessChecker struct {
	rt  *Runtime
	h   *hooks.Engine
	log *slog.Logger
}

// NewAccessChecker returns a checker over the runtime and the hook engine its
// plugins are registered on. A nil log discards.
func NewAccessChecker(rt *Runtime, h *hooks.Engine, log *slog.Logger) *AccessChecker {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &AccessChecker{rt: rt, h: h, log: log}
}

// Granted reports whether the provider grants the visitor access to ent at the
// required level. cookies are the request's cookies by browser name; only the
// provider's declared ones (hmp_<provider>_<name>) are passed, by manifest
// name. It is false without exactly one provider with exactly one access.check
// filter, for a requirement that cannot be checked, and on any error, trap,
// timeout, busy plugin, open breaker, malformed answer or finished context.
func (c *AccessChecker) Granted(ctx context.Context, cookies map[string]string, ent sdk.EntityRef, req sdk.AccessRequirement) bool {
	return c.ask(ctx, cookies, req, func(prov AccessProviderInfo) bool { return true },
		func(send map[string]string) sdk.AccessCheckValue {
			return sdk.AccessCheckValue{Cookies: send, Entity: ent, Required: req}
		})
}

// ask is the check shared by Granted and GrantedMedia. admit sees the provider
// and may refuse before any call; build makes the value to send.
func (c *AccessChecker) ask(ctx context.Context, cookies map[string]string, req sdk.AccessRequirement, admit func(AccessProviderInfo) bool, build func(send map[string]string) sdk.AccessCheckValue) (granted bool) {
	if c == nil || c.rt == nil || c.h == nil || ctx.Err() != nil {
		return false
	}
	switch req.Level {
	case sdk.AccessMembers, sdk.AccessPaid:
	case sdk.AccessTiers:
		if len(req.Tiers) == 0 {
			return false
		}
	default:
		return false
	}
	prov, ok := c.rt.AccessProvider()
	if !ok || prov.Session == "" || c.h.FilterCount(sdk.AccessCheck.Name) != 1 || !admit(prov) {
		return false
	}
	send := map[string]string{}
	for _, name := range prov.Cookies {
		if val, ok := cookies[PluginCookieName(prov.Plugin, name)]; ok {
			send[name] = val
		}
	}
	defer func() {
		if p := recover(); p != nil {
			c.log.Error("access: access.check panicked", "plugin", prov.Plugin, "panic", p)
			granted = false
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, accessCheckTimeout)
	defer cancel()
	out, err := c.h.ApplyClosed(ctx, sdk.AccessCheck.Name, build(send))
	if err != nil || ctx.Err() != nil {
		return false
	}
	res, ok := out.(sdk.AccessCheckValue)
	return ok && res.Granted
}
