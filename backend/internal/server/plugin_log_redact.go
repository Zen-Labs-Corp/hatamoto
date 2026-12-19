package server

import (
	"strings"

	"hatamoto.dev/core/internal/pluginhost"
)

// redactPluginRoute replaces a plugin route path (/p/<plugin>/..., or under the
// admin mount /api/v1/p/) by the route pattern it matches, wildcard values
// hidden; raw or as the mux cleans it. Other paths are returned unchanged.
func (s *Server) redactPluginRoute(p string) string {
	rt := s.plugins
	if rt == nil {
		return p
	}
	for _, cand := range []string{muxCleanPath(p), p} {
		for _, m := range []struct {
			mount string
			reg   *pluginhost.RouteRegistry
		}{
			{"/p/", rt.PublicRoutes()}, {"/api/v1/p/", rt.AdminRoutes()},
		} {
			rest, ok := strings.CutPrefix(cand, m.mount)
			if !ok {
				continue
			}
			plugin, sub, ok := strings.Cut(rest, "/")
			if !ok || plugin == "" {
				continue
			}
			if red, ok := m.reg.RedactPath(plugin, sub); ok {
				return m.mount + plugin + red
			}
		}
	}
	return p
}
