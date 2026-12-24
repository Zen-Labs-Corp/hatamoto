package wpimport

import (
	"html"
	"regexp"
	"strings"
	"sync"

	"hatamoto.dev/core/internal/jsonx"
)

// An export file holds the classic editor's [audio], [video] and [playlist]
// as the shortcodes the Add Media button wrote; WordPress draws the players
// when it shows the page. The conversion removed them, so on an import from
// an export file a page lost its sound clip, its video and its playlist
// ("shortcodes removed: audio, video"). mediaShortcodes writes each as the
// player markup WordPress draws, which the converter already turns into what
// a page here keeps (content_media.go): an audio player with its file, a
// "Play the video" link for a video, a player per track for a playlist. So
// both import routes give the same result.

var mediaSCRe = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`\[(audio|video|playlist)((?:\s[^\[\]]*)?)\](?:([^\[]*)\[/(?:audio|video|playlist)\])?`)
})

// The source attributes of [audio] and [video], in the order WordPress tries them.
var (
	audioSources = []string{"src", "mp3", "m4a", "ogg", "wav", "wma"}
	videoSources = []string{"src", "mp4", "m4v", "webm", "ogv", "wmv", "flv"}
)

// mediaShortcodes replaces the [audio], [video] and [playlist] shortcodes of
// a raw body with WordPress's player markup. One whose file is not named (an
// [audio] that plays the post's first attached file, a [playlist] without ids
// or with none of its ids in the file) is left for the shortcode pass, which
// removes and reports it.
func mediaShortcodes(s string, o *convertOpts, res *Converted) string {
	return mediaSCRe().ReplaceAllStringFunc(s, func(m string) string {
		p := mediaSCRe().FindStringSubmatch(m)
		name, a := p[1], vcAttrs(p[2])
		out := ""
		switch name {
		case "audio":
			if src := firstAttr(a, audioSources); src != "" {
				out = `<audio class="wp-audio-shortcode" controls="controls"><source src="` + html.EscapeString(src) + `" /></audio>`
			}
		case "video":
			if src := firstAttr(a, videoSources); src != "" {
				out = `<div class="wp-video"><video class="wp-video-shortcode" controls="controls"><source src="` + html.EscapeString(src) + `" /></video></div>`
			}
		case "playlist":
			out = playlistMarkup(a, o)
		}
		if out == "" {
			return m
		}
		res.ShortcodesConverted = append(res.ShortcodesConverted, name)
		return "\n\n" + out + "\n\n"
	})
}

// firstAttr is the first of keys that a has a value for, unescaped.
func firstAttr(a map[string]string, keys []string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(html.UnescapeString(a[k])); v != "" {
			return v
		}
	}
	return ""
}

// playlistMarkup is WordPress's playlist markup for the files a [playlist]
// names by id, each under its title; "" when none of them is in the file.
func playlistMarkup(a map[string]string, o *convertOpts) string {
	type track struct {
		Src   string `json:"src"`
		Title string `json:"title"`
	}
	list := struct {
		Type   string  `json:"type"`
		Tracks []track `json:"tracks"`
	}{Type: "audio"}
	if strings.EqualFold(strings.TrimSpace(a["type"]), "video") {
		list.Type = "video"
	}
	for _, id := range strings.Split(firstNonEmpty(a["ids"], a["include"]), ",") {
		if m, ok := o.media[strings.TrimSpace(id)]; ok && m.URL != "" {
			list.Tracks = append(list.Tracks, track{Src: m.URL, Title: m.Title})
		}
	}
	if len(list.Tracks) == 0 {
		return ""
	}
	b, err := jsonx.Marshal(list)
	if err != nil {
		return ""
	}
	// Inside a script element only "</" could end it early.
	js := strings.ReplaceAll(string(b), "</", `<\/`)
	return `<div class="wp-playlist"><script type="application/json" class="wp-playlist-script">` + js + `</script></div>`
}
