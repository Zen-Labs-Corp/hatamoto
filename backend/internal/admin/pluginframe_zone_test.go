package admin

import (
	"strings"
	"testing"
)

func TestPluginFramePagesCarryTheSiteZone(t *testing.T) {
	t.Parallel()

	g, _, _, _ := newRunsRig(t)
	g.a.deps.Site.(*fakeSite).cfg.Timezone = "Europe/Berlin"
	for _, path := range []string{"/admin/plugins/hello/app", "/admin/plugins/hello/runs"} {
		if body := g.do("GET", path, "owner-token", nil, nil).Body.String(); !strings.Contains(body, `data-zone="Europe/Berlin"`) {
			t.Errorf("%s lacks data-zone:\n%s", path, firstLines(body, 12))
		}
	}
}

func TestPluginFrameHandsTheZoneToThePage(t *testing.T) {
	t.Parallel()

	frame := string(readFileT(t, "../../web/admin/js/pluginframe.js"))
	for _, want := range []string{`holder.dataset.zone`, `timeZone: zone`} {
		if !strings.Contains(frame, want) {
			t.Errorf("pluginframe.js lost %q", want)
		}
	}
	sdk := string(readFileT(t, "../../web/admin/js/pluginsdk.js"))
	for _, want := range []string{`window.hatamoto.timeZone = timeZone`, `camera: m.camera === true, timeZone })`} {
		if !strings.Contains(sdk, want) {
			t.Errorf("pluginsdk.js lost %q", want)
		}
	}
}
