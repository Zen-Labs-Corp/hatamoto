package server

import (
	"context"
	"log/slog"
	"maps"
	"net/http"
	"strings"
	"time"

	"golang.org/x/sync/singleflight"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/pluginhost"
	"hatamoto.dev/core/internal/render"
	"hatamoto.dev/sdk"
)

// entryAccessTimeout bounds one grant decision. The checker has its own limit;
// this one also covers a checker that does not watch its context.
const entryAccessTimeout = time.Second

// accessChecker asks the access provider whether a visitor may read an entry.
type accessChecker interface {
	Granted(ctx context.Context, cookies map[string]string, ent sdk.EntityRef, req sdk.AccessRequirement) bool
}

// gateAsker asks the access provider for the gate data of a visitor who is not
// granted. pluginhost.AccessChecker implements it.
type gateAsker interface {
	Gate(ctx context.Context, cookies map[string]string, ent sdk.EntityRef, req sdk.AccessRequirement) (sdk.AccessGateValue, bool)
}

// entryAccess decides, per rendered page, whether the visitor gets the full
// body of a gated entry or its teaser. The zero value and nil are inert.
type entryAccess struct {
	check    accessChecker
	gate     gateAsker // nil: no gate data, the plain gate
	provider func() (pluginhost.AccessProviderInfo, bool)
	anon     gateCache          // gate answers for visitors without provider cookies
	flight   singleflight.Group // one provider call per anonymous key at a time
}

// gateReply is one provider answer.
type gateReply struct {
	value sdk.AccessGateValue
	ok    bool
}

// newEntryAccess wires the decision to the plugin runtime's access provider.
func newEntryAccess(check accessChecker, rt *pluginhost.Runtime) *entryAccess {
	a := &entryAccess{check: check, provider: func() (pluginhost.AccessProviderInfo, bool) {
		if rt == nil {
			return pluginhost.AccessProviderInfo{}, false
		}
		return rt.AccessProvider()
	}}
	if g, ok := check.(gateAsker); ok {
		a.gate = g
	}
	return a
}

// sessionCookie reports whether the request carries the provider's session
// cookie. Only that cookie makes a response specific to the visitor: every other
// provider cookie (such as a referral marker) leaves the page shared-cacheable.
// Nil-safe; a request without any Cookie header costs nothing.
func (a *entryAccess) sessionCookie(r *http.Request) bool {
	if a == nil || a.provider == nil || r.Header.Get("Cookie") == "" {
		return false
	}
	info, ok := a.provider()
	if !ok || info.Session == "" {
		return false
	}
	c, err := r.Cookie(info.Session)
	return err == nil && c.Value != ""
}

// apply withholds the body of a gated entry from a visitor who is not granted
// it, after the view is built and before it renders. attrs are the entity's
// stored attributes. Granted is decided only for a request that carries the
// session cookie, once per page; any doubt serves the teaser.
func (a *entryAccess) apply(ctx context.Context, r *http.Request, v *render.PageView, attrs []byte, session bool) {
	acc := entity.AccessOf(attrs)
	if !acc.Gated() {
		return
	}
	var info pluginhost.AccessProviderInfo
	var ok bool
	if a != nil && a.provider != nil {
		info, ok = a.provider()
	}
	granted := false
	if ok && session && acc.Checkable() && a.check != nil {
		cctx, cancel := context.WithTimeout(ctx, entryAccessTimeout)
		granted = a.check.Granted(cctx, providerCookies(r, info), entityRef(v), sdk.AccessRequirement{Level: string(acc.Level), Tiers: acc.Tiers})
		granted = granted && cctx.Err() == nil
		cancel()
	}
	view := &render.EntryAccessView{Gated: true, Granted: granted}
	if ok {
		view.GateType = info.GateType
		view.GateContent = map[string]any{"entity_id": v.EntityID, "level": string(acc.Level)}
		if acc.Level == entity.LevelTiers {
			view.GateContent["tiers"] = append([]string(nil), acc.Tiers...)
		}
	}
	if ok && !granted {
		view.GateContent["remainder_minutes"] = remainderMinutes(attrs)
		if acc.Checkable() && a.gate != nil {
			req := sdk.AccessRequirement{Level: string(acc.Level), Tiers: acc.Tiers}
			cookies := providerCookies(r, info)
			anon := !declaredCookie(cookies, info)
			if anon {
				cookies = map[string]string{} // what the provider sees cannot vary per visitor
			}
			ref := entityRef(v)
			key := gateCacheKey(info.Plugin, ref, req)
			g, got, cached := sdk.AccessGateValue{}, false, false
			if anon {
				g, got, cached = a.anon.get(key)
			}
			if !cached {
				ask := func(ctx context.Context) gateReply {
					gctx, cancel := context.WithTimeout(ctx, entryAccessTimeout)
					defer cancel()
					g, got := a.gate.Gate(gctx, cookies, ref, req)
					got = got && gctx.Err() == nil
					if anon && ctx.Err() == nil {
						a.anon.put(key, g, got)
					}
					return gateReply{g, got}
				}
				var rep gateReply
				if anon {
					// Concurrent misses share one provider call. It is detached from the
					// caller that started it, so that caller leaving does not fail the
					// others; each caller stops waiting when its own request ends.
					ch := a.flight.DoChan(key, func() (res any, _ error) {
						// DoChan re-panics a panic in fn on a goroutine nothing can recover,
						// which would exit the process: fail open to the plain gate instead.
						// Nothing is cached, so the next view asks the provider again.
						defer func() {
							if p := recover(); p != nil {
								slog.Error("access: gate call panicked", "plugin", info.Plugin, "panic", p)
								res = gateReply{}
							}
						}()
						return ask(context.WithoutCancel(ctx)), nil
					})
					select {
					case res := <-ch:
						rep = res.Val.(gateReply)
					case <-ctx.Done():
					}
				} else {
					rep = ask(ctx)
				}
				g, got = rep.value, rep.ok
			}
			if got {
				maps.Copy(view.GateContent, gateContent(g))
			}
		}
	}
	v.EntryAccess = view
	if granted {
		return
	}
	var teaser map[string]any
	_ = jsonx.Unmarshal(entity.TeaserAttributes(attrs), &teaser, jsonx.Stored)
	if teaser == nil {
		teaser = map[string]any{}
	}
	attrsView := maps.Clone(v.Attrs)
	if attrsView == nil {
		attrsView = map[string]any{}
	}
	attrsView["content"] = teaser["content"]
	for _, k := range []string{"body", "page_doc", "page_sections"} {
		delete(attrsView, k)
	}
	v.Attrs = attrsView
	if v.Entity != nil {
		e := *v.Entity
		e.Attributes = attrsView
		v.Entity = &e
	}
	v.Sections, v.Doc = nil, nil
}

// declaredCookie reports whether the provider's declared cookies (its manifest
// names, which include the session) hold a non-empty value. Only such a cookie
// reaches the provider, so without one the visitor is anonymous to it and its
// answer is shared; a junk hmp_<plugin>_* cookie it did not declare changes nothing.
func declaredCookie(cookies map[string]string, info pluginhost.AccessProviderInfo) bool {
	for _, n := range info.Cookies {
		if cookies[pluginhost.PluginCookieName(info.Plugin, n)] != "" {
			return true
		}
	}
	return cookies[info.Session] != "" && info.Session != ""
}

// providerCookies are the request's cookies that belong to the provider, by
// browser name.
func providerCookies(r *http.Request, info pluginhost.AccessProviderInfo) map[string]string {
	prefix := pluginhost.PluginCookieName(info.Plugin, "")
	out := map[string]string{}
	for _, c := range r.Cookies() {
		if strings.HasPrefix(c.Name, prefix) {
			out[c.Name] = c.Value
		}
	}
	return out
}

func entityRef(v *render.PageView) sdk.EntityRef {
	ref := sdk.EntityRef{ID: v.EntityID, SchemaSlug: v.SchemaSlug, Locale: v.Locale, Name: v.Page.Name}
	if v.Entity != nil {
		ref.Slug = v.Entity.Slug
	}
	return ref
}

// remainderMinutes is the reading time, in whole minutes, of the stored
// content after the cut (the whole content when there is no cut); 0 when the
// body is not in `content`. Only the int leaves this function.
func remainderMinutes(attrs []byte) int {
	var a struct {
		Content string `json:"content"`
	}
	if jsonx.Unmarshal(attrs, &a, jsonx.Stored) != nil {
		return 0
	}
	_, after, cut := entity.SplitAtCut(a.Content)
	if !cut {
		after = a.Content
	}
	return render.ReadingMinutes(render.WordCount(after))
}
