package pluginhost

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// RedactPath returns the path "/"+rest of plugin as the route it matches
// declares it, each wildcard value replaced by <name> ({$} dropped), so a
// logged path never carries a value a plugin put in its URL. ok is false
// when no route of plugin matches the path with any declared method.
func (g *RouteRegistry) RedactPath(plugin, rest string) (string, bool) {
	pr := (*g.m.Load())[plugin]
	if pr == nil {
		return "", false
	}
	p := "/" + rest
	if cleanRoutePath(p) != p {
		return "", false
	}
	var methods []string
	for _, r := range pr.routes {
		m := r.Method
		if m == "" {
			m = http.MethodGet
		}
		if !slices.Contains(methods, m) {
			methods = append(methods, m)
		}
	}
	slices.Sort(methods)
	for _, m := range methods {
		_, pattern := pr.mux.Handler(&http.Request{Method: m, URL: &url.URL{Path: p}})
		// The mux also names a pattern for its redirects: only a declared route counts.
		route, ok := pr.routes[pattern]
		if !ok {
			continue
		}
		out := strings.ReplaceAll(wildcardRe.ReplaceAllString(route.Path, "<$1>"), "{$}", "")
		if strings.HasSuffix(route.Path, "/") { // subtree route
			n, want := strings.Count(p, "/"), strings.Count(route.Path, "/")
			switch {
			case n < want: // "/d" for "GET /d/": the mux redirect, not served
				continue
			case n > want || !strings.HasSuffix(p, "/"):
				out += "<rest>"
			}
		}
		return out, true
	}
	return "", false
}
