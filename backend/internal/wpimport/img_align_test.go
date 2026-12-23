package wpimport

import (
	"strings"
	"testing"
)

// align="left|right|center" on an image of classic content becomes the
// WordPress alignment class: the site drops the attribute itself.
func TestConvertImageAlignAttribute(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{`<img src="/a.jpg" align="right" width="300">`, `<img src="/a.jpg" width="300" class="alignright"/>`},
		{`<img src="/a.jpg" align="LEFT" class="size-medium">`, `<img src="/a.jpg" class="size-medium alignleft"/>`},
		{`<img src="/a.jpg" align="center" class="aligncenter">`, `<img src="/a.jpg" class="aligncenter"/>`},
		{`<img src="/a.jpg" align="middle">`, `<img src="/a.jpg"/>`},
	} {
		got := Convert(c.in, true).HTML
		if !strings.Contains(got, c.want) {
			t.Errorf("Convert(%s) = %s, want %s", c.in, got, c.want)
		}
	}
}
