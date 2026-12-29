package admin

import (
	"regexp"
	"strings"
	"testing"
)

// Plugin page script strings (#792): the frame host lists every id pluginframe.js reads.

var pluginFrameDataHMT = regexp.MustCompile(`data-hm-pluginframe[^>]*data-hm-t="([^"]*)"`)

var pluginFrameScriptIDs = []string{
	"admin.js.run_reach", "admin.js.run_reach_none", "admin.js.run_start_with", "admin.js.run_start", "admin.js.run_start_title",
	"admin.js.run_start_ok", "admin.js.run_started", "admin.js.camera_denied", "admin.js.camera_unavailable",
	"admin.js.bridge_signed_out", "admin.js.bridge_expired", "admin.js.bridge_failed",
}

func TestPluginFrameScriptStrings(t *testing.T) {
	t.Parallel()

	g, _, _, _ := newRunsRig(t)
	for _, path := range []string{"/admin/plugins/hello/app", "/admin/plugins/hello/runs"} {
		if body := g.do("GET", path, "owner-token", nil, nil).Body.String(); !strings.Contains(body, "data-hm-pluginframe") || strings.Contains(body, "data-hm-t=") {
			t.Errorf("english %s:\n%s", path, firstLines(body, 12))
		}
	}
	pseudoDefault(t, g)
	for _, path := range []string{"/admin/plugins/hello/app", "/admin/plugins/hello/runs"} {
		wantScriptStrings(t, scriptStrings(t, g.do("GET", path, "owner-token", nil, nil).Body.String(), pluginFrameDataHMT), pluginFrameScriptIDs...)
	}
}

var pluginPanelDataHMT = regexp.MustCompile(`id="plugin-panel-body"[^>]*data-hm-t="([^"]*)"`)

func TestPluginPanelScriptStrings(t *testing.T) {
	t.Parallel()

	g, pk, _ := newPackageRig(t)
	pk.registry = RegistryView{Host: "registry.example", Entries: []RegistryEntry{
		{Kind: "plugin", Name: "hello", Title: "Hello", Version: "1.1.0"},
		{Kind: "theme", Name: "hanshi", Title: "Hanshi", Version: "1.0.0"},
	}}
	paths := []string{"/admin/plugins/browse", "/admin/theme/browse"}
	for _, path := range paths {
		if body := g.do("GET", path, "owner-token", nil, nil).Body.String(); !strings.Contains(body, `id="plugin-panel-body"`) || strings.Contains(body, "data-hm-t=") {
			t.Errorf("english %s:\n%s", path, firstLines(body, 12))
		}
	}
	pseudoDefault(t, g)
	for _, path := range paths {
		wantScriptStrings(t, scriptStrings(t, g.do("GET", path, "owner-token", nil, nil).Body.String(), pluginPanelDataHMT), "admin.js.loading_dots")
	}
}
