package server

import (
	"strings"

	"hatamoto.dev/core/internal/pluginhost"
)

// redactPluginRoute replaces a plugin route path (/p/<plugin>/..., or under the
// admin mount /api/v1/p/) by the route pattern it matches, wildcard values
// hidden; raw or as the mux cleans it. A plugin path no route matches (trailing
// slash, disabled plugin, wrong mount) is logged as <mount><plugin>/<unmatched>,
// never raw. Other paths are returned unchanged.
func (s *Server) redactPluginRoute(p string) string {
	rt := s.plugins
	unmatched := ""
	for _, cand := range []string{muxCleanPath(p), p} {
		for _, m := range []struct {
			mount string
			reg   *pluginhost.RouteRegistry
		}{
			{"/p/", routes(rt, true)}, {"/api/v1/p/", routes(rt, false)},
		} {
			rest, ok := strings.CutPrefix(cand, m.mount)
			if !ok {
				continue
			}
			plugin, sub, ok := strings.Cut(rest, "/")
			if !ok || plugin == "" || sub == "" {
				continue
			}
			if rt != nil {
				if red, ok := m.reg.RedactPath(plugin, sub); ok {
					return m.mount + plugin + red
				}
			}
			if unmatched == "" {
				unmatched = m.mount + plugin + "/<unmatched>"
			}
		}
	}
	if unmatched != "" {
		return unmatched
	}
	return p
}

// routes returns the runtime's public or admin registry; nil for a nil runtime.
func routes(rt *pluginhost.Runtime, public bool) *pluginhost.RouteRegistry {
	switch {
	case rt == nil:
		return nil
	case public:
		return rt.PublicRoutes()
	}
	return rt.AdminRoutes()
}
