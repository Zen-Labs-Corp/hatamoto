package admin

import (
	"strings"
	"testing"
)

func TestPluginFrameForwardReadsTheAnswerThroughBridgeAnswer(t *testing.T) {
	t.Parallel()

	js := string(readFileT(t, "../../web/admin/js/pluginframe.js"))
	if strings.Contains(js, "return res.json()") {
		t.Error("forward must not parse the bridge answer blindly: an HTML 403 page is not JSON")
	}
	if !strings.Contains(js, "bridgeAnswer(") {
		t.Error("forward must read the answer with bridgeAnswer")
	}
}
