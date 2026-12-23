package wpimport

import (
	"strings"
	"testing"
)

// Spectra 2.20's Google map as WordPress 7.2 renders it over REST: an <embed>,
// which the page text never keeps.
const spectraMapRendered = `<h2 class="wp-block-heading">Find us</h2>


			<div
			class="wp-block-uagb-google-map uagb-google-map__wrap uagb-block-f3e125eb     "
			style="" >
				<embed
					class="uagb-google-map__iframe"
					title="Google Map for "
					src="https://maps.google.com/maps?q=40%20Harbour%20Street&#038;z=12&#038;hl=en&#038;t=m&#038;output=embed&#038;iwloc=near"
					width="640"
					height="300"
					loading="lazy"
				></embed>
			</div>`

// A map or player in an <embed> or <object> is removed and reported, so the
// page is listed for review; on main it went without a word.
func TestConvertReportsEmbedAndObjectPlayers(t *testing.T) {
	c := Convert(spectraMapRendered+`<object data="https://player.example.test/show.swf"></object><embed src="https://www.youtube.com/watch?v=aqz-KE-bpKQ">`, false)
	if strings.Contains(c.HTML, "<embed") || strings.Contains(c.HTML, "<object") {
		t.Errorf("embed kept: %s", c.HTML)
	}
	want := []string{"embed https://maps.google.com/maps?q=40%20Harbour%20Street&z=12&hl=en&t=m&output=embed&iwloc=near", "object https://player.example.test/show.swf"}
	if strings.Join(c.Dropped, "|") != strings.Join(want, "|") {
		t.Errorf("Dropped = %q, want %q", c.Dropped, want)
	}
	if !strings.Contains(c.HTML, `<iframe src="https://www.youtube.com/embed/aqz-KE-bpKQ"`) || c.Embeds != 1 {
		t.Errorf("a YouTube <embed> should become the player (%d): %s", c.Embeds, c.HTML)
	}

	d := &Dump{Items: []Item{{ID: "109", Type: "page", Status: "publish", Title: "Workshop days", Content: spectraMapRendered}}}
	rep := Scan(d, "test")
	if len(rep.LowFidelity) != 1 || !strings.Contains(rep.LowFidelity[0].Reason, "embeds removed: embed https://maps.google.com/maps?q=40%20Harbour%20Street") {
		t.Errorf("scan notes = %+v", rep.LowFidelity)
	}
}
