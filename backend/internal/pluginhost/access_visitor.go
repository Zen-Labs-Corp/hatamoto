package pluginhost

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"sync"
	"sync/atomic"

	"hatamoto.dev/sdk"
)

// visitorSDK is the lowest SDK a provider must admit to be asked access.visitor.
const visitorSDK = "0.32.0"

// tierSlug is the tier slug rule of the entity access requirement.
var tierSlug = regexp.MustCompile(`^[a-z]([a-z0-9]|-[a-z0-9]){0,39}$`)

type visitorScopeKey struct{}

// visitorScope marks the one context where access.visitor answers: the named
// plugin's own public route or render.page call. It carries the request's
// cookie lookup and records that the plugin asked, because from then on the
// response depends on the visitor's cookies.
type visitorScope struct {
	plugin string
	cookie func(browserName string) (string, bool)
	used   atomic.Bool

	// The provider's answer is asked once per scope: the visitor is fixed for
	// the request, so N calls cost one provider call. It is the provider's
	// raw answer; the caller's own subject is derived from it on every call.
	once     sync.Once
	answer   sdk.AccessVisitorValue
	provider string
	shares   bool
}

// ask returns the memoised provider answer, calling ask on the first use.
func (s *visitorScope) ask(ask func() (sdk.AccessVisitorValue, string, bool)) (sdk.AccessVisitorValue, string, bool) {
	s.once.Do(func() { s.answer, s.provider, s.shares = ask() })
	return s.answer, s.provider, s.shares
}

// withVisitorScope returns ctx marked for plugin; cookie looks a request
// cookie up by its browser name.
func withVisitorScope(ctx context.Context, plugin string, cookie func(string) (string, bool)) (context.Context, *visitorScope) {
	s := &visitorScope{plugin: plugin, cookie: cookie}
	return context.WithValue(ctx, visitorScopeKey{}, s), s
}

// visitorScopeFrom returns the scope in ctx, nil when there is none.
func visitorScopeFrom(ctx context.Context) *visitorScope {
	s, _ := ctx.Value(visitorScopeKey{}).(*visitorScope)
	return s
}

// withoutVisitorScope returns ctx with no scope: access.visitor is phase_denied
// under it.
func withoutVisitorScope(ctx context.Context) context.Context {
	return context.WithValue(ctx, visitorScopeKey{}, (*visitorScope)(nil))
}

// Used reports whether access.visitor was called in the scope. Nil-safe.
func (s *visitorScope) Used() bool { return s != nil && s.used.Load() }

// publicVisitor is the answer for every doubt.
func publicVisitor() sdk.AccessVisitorValue {
	return sdk.AccessVisitorValue{Level: sdk.AccessPublic, Tiers: []string{}}
}

// accessVisitorFilter is the access.visitor adapter for the provider. The
// plugin sees only the cookies it declared and no out-fields; its answer is
// sanitized, and subject and email are dropped unless the manifest sets
// shares_identity. An error is returned as is: askVisitor treats it as public.
func (r *Runtime) accessVisitorFilter(m sdk.Manifest, generic func(context.Context, any) (any, error)) func(context.Context, any) (any, error) {
	return func(ctx context.Context, v any) (any, error) {
		in, ok := v.(sdk.AccessVisitorValue)
		if !ok {
			return v, fmt.Errorf("access.visitor: payload %T", v)
		}
		send := sdk.AccessVisitorValue{Cookies: map[string]string{}}
		for _, name := range m.Cookies {
			if val, ok := in.Cookies[name]; ok {
				send.Cookies[name] = val
			}
		}
		res, err := generic(ctx, send)
		if err != nil {
			return v, err
		}
		got, ok := res.(sdk.AccessVisitorValue)
		if !ok {
			return v, fmt.Errorf("access.visitor: %s returned %T", m.Name, res)
		}
		out := sanitizeVisitor(got)
		out.Cookies = nil
		if m.SharesIdentity && out.Level != sdk.AccessPublic {
			out.Subject, out.Email = got.Subject, got.Email
		}
		return out, nil
	}
}

// sanitizeVisitor keeps level and tiers of a provider answer that the host can
// trust: level public, members or paid (anything else is public); tiers valid
// slugs, deduped, never a level name, at most MaxVisitorTiers (more: the whole
// answer is public); no tiers for public. Subject and Email are cleared.
func sanitizeVisitor(v sdk.AccessVisitorValue) sdk.AccessVisitorValue {
	switch v.Level {
	case sdk.AccessMembers, sdk.AccessPaid:
	default:
		return publicVisitor()
	}
	tiers := []string{}
	for _, t := range v.Tiers {
		if !tierSlug.MatchString(t) || slices.Contains([]string{sdk.AccessPublic, sdk.AccessMembers, sdk.AccessPaid, sdk.AccessTiers}, t) || slices.Contains(tiers, t) {
			continue
		}
		tiers = append(tiers, t)
	}
	if len(tiers) > sdk.MaxVisitorTiers {
		return publicVisitor()
	}
	return sdk.AccessVisitorValue{Level: v.Level, Tiers: tiers}
}

// askVisitor asks the access provider about the visitor of caller's request.
// Every doubt is {public, []}: no provider, the caller is the provider (no
// re-entry into its own pool), a provider whose range does not admit 0.32.0,
// no session cookie, an error, trap, timeout or malformed answer. shares
// reports, with the provider's name, whether the provider's manifest allows identity to be used.
func (r *Runtime) askVisitor(ctx context.Context, caller string, cookie func(string) (string, bool)) (v sdk.AccessVisitorValue, provider string, shares bool) {
	v = publicVisitor()
	if r == nil || r.engine == nil || cookie == nil || ctx.Err() != nil {
		return v, "", false
	}
	prov, ok := r.AccessProvider()
	if !ok || prov.Session == "" || caller == prov.Plugin {
		return v, "", false
	}
	if ok, err := sdk.Satisfies(visitorSDK, prov.SDK); err != nil || !ok {
		return v, "", false
	}
	if r.engine.FilterCount(sdk.AccessVisitor.Name) != 1 {
		return v, "", false
	}
	if s, ok := cookie(prov.Session); !ok || s == "" {
		return v, "", false
	}
	send := map[string]string{}
	for _, name := range prov.Cookies {
		if val, ok := cookie(PluginCookieName(prov.Plugin, name)); ok {
			send[name] = val
		}
	}
	defer func() {
		if p := recover(); p != nil {
			r.log.Error("access: access.visitor panicked", "plugin", prov.Plugin, "panic", p)
			v, provider, shares = publicVisitor(), "", false
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, accessCheckTimeout)
	defer cancel()
	out, err := r.engine.ApplyClosed(ctx, sdk.AccessVisitor.Name, sdk.AccessVisitorValue{Cookies: send})
	if err != nil || ctx.Err() != nil {
		return publicVisitor(), "", false
	}
	res, ok := out.(sdk.AccessVisitorValue)
	if !ok {
		return publicVisitor(), "", false
	}
	// The adapter already sanitized; do it again so a hooks-level wrapper can
	// never hand the plugin anything unchecked.
	clean := sanitizeVisitor(res)
	if clean.Level != sdk.AccessPublic {
		clean.Subject, clean.Email = res.Subject, res.Email
	}
	return clean, prov.Plugin, prov.SharesIdentity
}
