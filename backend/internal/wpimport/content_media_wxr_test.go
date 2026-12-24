package wpimport

import (
	"strings"
	"testing"
)

// A classic page as an export file of WordPress 7.2 holds it: the shortcodes
// the Add Media button wrote, not the players.
const classicMediaRaw = `Take a short tour of the workshop before you visit.

[video width="1280" height="720" webm="http://old.example.test/wp-content/uploads/2026/12/workshop-tour.webm"][/video]

<h3>Hear the shop bell</h3>
We ring it when your bike is ready.

[audio ogg="http://old.example.test/wp-content/uploads/2026/12/shop-bell.ogg"][/audio]

[playlist ids="7,8,99"]

[playlist type="video" ids="6"]

[audio]

<strong>Opening hours:</strong> Tuesday to Saturday.`

// From an export file the classic media shortcodes come across as they do from
// the site's address: a player that plays its file, a "Play the video" link,
// a player per playlist track. On main they were removed with their files.
func TestConvertClassicMediaShortcodesFromExport(t *testing.T) {
	lib := MediaByID([]Media{
		{ID: "6", URL: "http://old.example.test/wp-content/uploads/2026/12/workshop-tour.webm", Title: "workshop-tour"},
		{ID: "7", URL: "http://old.example.test/wp-content/uploads/2026/12/shop-bell.ogg", Title: "Shop bell"},
		{ID: "8", URL: "http://old.example.test/wp-content/uploads/2026/12/horn.mp3", Title: "Horn </script> test"},
	})
	c := Convert(classicMediaRaw, true, WithMedia(lib))
	const up = "http://old.example.test/wp-content/uploads/2026/12/"
	wantInOrderMedia(t, c.HTML,
		`<p><a href="`+up+`workshop-tour.webm">Play the video (workshop-tour.webm)</a></p>`,
		`<h3>Hear the shop bell</h3>`,
		`<audio controls="" preload="none" src="`+up+`shop-bell.ogg"></audio>`,
		`<div class="wp-playlist"><figure><audio controls="" preload="none" src="`+up+`shop-bell.ogg"></audio><figcaption>Shop bell</figcaption></figure>`,
		`<figure><audio controls="" preload="none" src="`+up+`horn.mp3"></audio><figcaption>Horn &lt;/script&gt; test</figcaption></figure></div>`,
		`<div class="wp-playlist"><p><a href="`+up+`workshop-tour.webm">workshop-tour (workshop-tour.webm)</a></p></div>`,
		`<strong>Opening hours:</strong>`)
	if strings.Contains(c.HTML, "<video") || strings.Contains(c.HTML, "<script") || strings.Contains(c.HTML, "[") {
		t.Errorf("player markup or a shortcode left:\n%s", c.HTML)
	}
	if got := strings.Join(c.ShortcodesConverted, ","); got != "audio,playlist,video" {
		t.Errorf("ShortcodesConverted = %q", got)
	}
	// The bare [audio] names no file: removed and reported as before.
	if got := strings.Join(c.Shortcodes, ","); got != "audio" {
		t.Errorf("Shortcodes = %q", got)
	}
	if got := strings.Join(c.MediaLinked, ","); got != "workshop-tour.webm,workshop-tour.webm" {
		t.Errorf("MediaLinked = %q", got)
	}

	d := &Dump{RawBodies: true, Media: []Media{lib["6"], lib["7"], lib["8"]},
		Items: []Item{{ID: "63", Type: "page", Status: "publish", Title: "Workshop tour", Content: classicMediaRaw}}}
	rep := Scan(d, "test")
	if len(rep.LowFidelity) != 1 || !strings.Contains(rep.LowFidelity[0].Reason, "video player replaced by a link to the file: workshop-tour.webm") {
		t.Errorf("scan notes = %+v", rep.LowFidelity)
	}
}

func wantInOrderMedia(t *testing.T, s string, parts ...string) {
	t.Helper()
	at := 0
	for _, p := range parts {
		i := strings.Index(s[at:], p)
		if i < 0 {
			t.Errorf("missing (or out of order) %q in:\n%s", p, s)
			return
		}
		at += i + len(p)
	}
}
