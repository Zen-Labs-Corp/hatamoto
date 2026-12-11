package pluginhost

import (
	"context"
	"encoding/json/jsontext"
	"net/mail"
	"unicode"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// fnAccessVisitor answers the visitor's level and tiers (access.read) and,
// with access.identity and a provider that shares identity, a per-plugin
// subject and the verified email. It answers only on the caller's own public
// route or render.page call; anywhere else it is phase_denied. Every failure
// of the provider is {"level":"public","tiers":[]}.
func fnAccessVisitor(ctx context.Context, a *API, e *callEnv, raw jsontext.Value) (any, error) {
	if _, err := decodeArgs[struct{}](raw); err != nil {
		return nil, err
	}
	sc := visitorScopeFrom(ctx)
	if sc == nil || sc.plugin != e.plugin {
		return nil, herr(sdk.ErrPhaseDenied, "access.visitor is only available on the plugin's own public route or in render.page")
	}
	sc.used.Store(true) // the response now depends on the visitor's cookies, whatever the answer
	res := sdk.AccessVisitorResult{Level: sdk.AccessPublic, Tiers: []string{}}
	if a.visitor == nil {
		return res, nil
	}
	v, provider, shares := sc.ask(func() (sdk.AccessVisitorValue, string, bool) {
		// The provider runs inside the memo's once.Do: a nested access.visitor
		// that still saw the scope would wait on that once forever.
		return a.visitor(withoutVisitorScope(ctx), e.plugin, sc.cookie)
	})
	res.Level, res.Tiers = v.Level, append([]string{}, v.Tiers...)
	if shares && a.visitorSubject != nil && a.grants != nil && a.grants.Has(e.plugin, sdk.PermAccessIdentity) {
		if s := validSubject(v.Subject); s != "" {
			if sub := a.visitorSubject(provider, e.plugin, s); sub != "" {
				res.Subject, res.Email = sub, validEmail(v.Email)
			}
		}
	}
	return res, nil
}

// validSubject returns s when it is 1..MaxVisitorSubjectBytes bytes of valid
// UTF-8 without control characters, else "".
func validSubject(s string) string {
	if s == "" || len(s) > sdk.MaxVisitorSubjectBytes || !utf8.ValidString(s) {
		return ""
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return ""
		}
	}
	return s
}

// validEmail returns s when it is one bare address of at most
// MaxVisitorEmailBytes bytes, else "".
func validEmail(s string) string {
	if len(s) > sdk.MaxVisitorEmailBytes {
		return ""
	}
	a, err := mail.ParseAddress(s)
	if err != nil || a.Name != "" || a.Address != s {
		return ""
	}
	return s
}
