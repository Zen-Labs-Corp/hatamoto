package wpimport

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/entity"
)

// The players WordPress renders for the classic editor's [audio], [video] and
// [playlist] shortcodes, and a classic [embed], as a site's address returns them.
const (
	wpAudio    = `<audio class="wp-audio-shortcode" id="audio-91-1" preload="none" style="width: 100%;" controls="controls"><source type="audio/ogg" src="http://old.example.test/wp-content/uploads/2026/12/shop-bell.ogg?_=1" /><a href="http://old.example.test/wp-content/uploads/2026/12/shop-bell.ogg">http://old.example.test/wp-content/uploads/2026/12/shop-bell.ogg</a></audio>`
	wpVideo    = `<div style="width: 1280px;" class="wp-video"><video class="wp-video-shortcode" id="video-91-1" width="1280" height="720" preload="metadata" controls="controls"><source type="video/webm" src="http://old.example.test/wp-content/uploads/2026/12/workshop-tour.webm?_=1" /><a href="http://old.example.test/wp-content/uploads/2026/12/workshop-tour.webm">http://old.example.test/wp-content/uploads/2026/12/workshop-tour.webm</a></video></div>`
	wpPlaylist = `<div class="wp-playlist wp-audio-playlist wp-playlist-light">
	<div class="wp-playlist-current-item"></div>
	<audio controls="controls" preload="none" width="1268"></audio>
	<div class="wp-playlist-next"></div><div class="wp-playlist-prev"></div>
	<noscript><ol><li><a href='http://old.example.test/wp-content/uploads/2026/12/shop-bell.ogg'>shop-bell</a></li></ol></noscript>
	<script type="application/json" class="wp-playlist-script">{"type":"audio","tracklist":true,"tracks":[{"src":"http:\/\/old.example.test\/wp-content\/uploads\/2026\/12\/shop-bell.ogg","type":"audio\/ogg","title":"Shop bell","caption":""},{"src":"http:\/\/old.example.test\/wp-content\/uploads\/2026\/12\/horn.mp3","type":"audio\/mpeg","title":"","caption":""}]}</script>
</div>`
	wpClassicEmbed = `<p><iframe title="Workshop video" width="640" height="360" src="https://www.youtube.com/embed/aqz-KE-bpKQ?feature=oembed" frameborder="0" allowfullscreen></iframe></p>`
)

// The audio player keeps its file: the sanitiser keeps <audio src> but no
// <source>, so it stored a player with nothing to play.
func TestConvertAudioPlayerKeepsItsFile(t *testing.T) {
	got := Convert(wpAudio, false).HTML
	want := `<audio controls="" preload="none" src="http://old.example.test/wp-content/uploads/2026/12/shop-bell.ogg"></audio>`
	if got != want {
		t.Fatalf("audio:\n got %s\nwant %s", got, want)
	}
	if out := entity.SanitizeRichText(got); !strings.Contains(out, `src="http://old.example.test/wp-content/uploads/2026/12/shop-bell.ogg"`) {
		t.Errorf("the sanitiser drops the file: %s", out)
	}
}

// The video player, which the sanitiser cannot keep, becomes a link to its file
// named after it, and the page is listed for review. Before, the link's text was
// the old file address.
func TestConvertVideoPlayerBecomesALink(t *testing.T) {
	c := Convert(`<p>Take a tour.</p>`+wpVideo, false)
	want := `<p>Take a tour.</p><p><a href="http://old.example.test/wp-content/uploads/2026/12/workshop-tour.webm">Play the video (workshop-tour.webm)</a></p>`
	if c.HTML != want {
		t.Fatalf("video:\n got %s\nwant %s", c.HTML, want)
	}
	if len(c.MediaLinked) != 1 || c.MediaLinked[0] != "workshop-tour.webm" {
		t.Errorf("MediaLinked = %v", c.MediaLinked)
	}
	// The block editor's video block too.
	c = Convert(`<figure class="wp-block-video"><video controls src="http://old.example.test/wp-content/uploads/a.mp4"></video><figcaption>Our bench</figcaption></figure>`, false)
	if !strings.Contains(c.HTML, `<a href="http://old.example.test/wp-content/uploads/a.mp4">Play the video (a.mp4)</a>`) || strings.Contains(c.HTML, "<video") || !strings.Contains(c.HTML, "Our bench") {
		t.Errorf("video block: %s", c.HTML)
	}
	// A page builder's background loop is not a player: it is left to the sanitiser.
	c = Convert(`<div class="elementor-background-video-container"><video class="elementor-background-video-hosted" autoplay muted loop src="http://old.example.test/wp-content/uploads/bg.mp4"></video></div>`, false)
	if strings.Contains(c.HTML, "Play the video") || len(c.MediaLinked) != 0 {
		t.Errorf("background video became a link: %s", c.HTML)
	}
}

// A playlist (drawn by WordPress's own script, which is not kept) becomes a
// player per track, under its title.
func TestConvertPlaylistBecomesPlayers(t *testing.T) {
	got := Convert(wpPlaylist, false).HTML
	for _, want := range []string{
		`<figure><audio controls="" preload="none" src="http://old.example.test/wp-content/uploads/2026/12/shop-bell.ogg"></audio><figcaption>Shop bell</figcaption></figure>`,
		`<figure><audio controls="" preload="none" src="http://old.example.test/wp-content/uploads/2026/12/horn.mp3"></audio><figcaption>horn.mp3</figcaption></figure>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("playlist lacks %s:\n%s", want, got)
		}
	}
	if strings.Contains(got, "wp-playlist-current-item") || strings.Contains(got, "<script") {
		t.Errorf("the empty player is still there: %s", got)
	}
}

// A classic [embed] arrives as an iframe of fixed size in a paragraph. It now
// sits in the block editor's embed wrapper, which fits it to the column; at
// 640 pixels it pushed a phone page sideways. An iframe that is already in a
// block embed is not wrapped twice.
func TestConvertClassicEmbedIsResponsive(t *testing.T) {
	got := Convert(wpClassicEmbed, false).HTML
	if !strings.HasPrefix(got, `<figure class="wp-block-embed is-type-video"><div class="wp-block-embed__wrapper"><iframe src="https://www.youtube.com/embed/aqz-KE-bpKQ"`) || strings.Contains(got, "<p>") {
		t.Errorf("classic embed:\n%s", got)
	}
	block := `<figure class="wp-block-embed is-type-video is-provider-youtube"><div class="wp-block-embed__wrapper"><iframe src="https://www.youtube.com/embed/aqz-KE-bpKQ?feature=oembed" width="640" height="360"></iframe></div></figure>`
	if got := Convert(block, false).HTML; strings.Count(got, "wp-block-embed__wrapper") != 1 {
		t.Errorf("block embed wrapped twice:\n%s", got)
	}
	// Next to other text the iframe alone moves into the wrapper.
	if got := Convert(`<div>Watch: <iframe src="https://www.youtube.com/embed/aqz-KE-bpKQ"></iframe></div>`, false).HTML; !strings.Contains(got, "Watch:") || !strings.Contains(got, `<div class="wp-block-embed__wrapper"><iframe`) {
		t.Errorf("iframe beside text:\n%s", got)
	}
}
