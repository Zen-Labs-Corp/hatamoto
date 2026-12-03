package render

import (
	"strings"
	"testing"
)

func TestBridgeLayoutDirIsColumnUnlessFlexRowOrGrid(t *testing.T) {
	src := bridgeSource(t)
	for _, want := range []string{"/grid$/.test(cs.display)", "/flex$/.test(cs.display) && cs.flexDirection.indexOf('row') === 0"} {
		if !strings.Contains(src, want) {
			t.Errorf("layout dir must check %q (a display:block container is a column)", want)
		}
	}
}
