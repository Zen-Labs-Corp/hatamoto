package wpimport

import (
	"net/url"
	"path"
	"regexp"
	"strings"
	"sync"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"hatamoto.dev/core/internal/jsonx"
)

// The players of WordPress's [audio], [video] and [playlist] shortcodes, as a
// site's address returns them rendered. The rich-text sanitiser keeps <audio>
// with a src but no <source>, and no <video> or script, so without this an
// audio player was stored with nothing to play, a video player became a link
// whose text was the old file address, and a playlist an empty player.

// wpCacheBuster is the ?_=N WordPress adds to the file of a media player.
var wpCacheBuster = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^_=\d+$`) })

// mediaSrc is the file of a WordPress media player: its src, else its first
// <source>, else its fallback link; the ?_=N cache buster is dropped.
func mediaSrc(n *xhtml.Node) string {
	src := attr(n, "src")
	for ch := n.FirstChild; ch != nil && src == ""; ch = ch.NextSibling {
		if ch.Type == xhtml.ElementNode && ch.DataAtom == atom.Source {
			src = attr(ch, "src")
		}
	}
	if src == "" {
		if a := findAtom(n, atom.A); a != nil {
			src = attr(a, "href")
		}
	}
	src = strings.TrimSpace(src)
	if u, err := url.Parse(src); err == nil && wpCacheBuster().MatchString(u.RawQuery) {
		u.RawQuery = ""
		src = u.String()
	}
	return src
}

// audioPlayer is the player the sanitiser keeps: controls, nothing preloaded.
func audioPlayer(src string) *xhtml.Node {
	return &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Audio, Data: "audio", Attr: []xhtml.Attribute{
		{Key: "controls", Val: ""}, {Key: "preload", Val: "none"}, {Key: "src", Val: src},
	}}
}

// fileLink is a paragraph with a link to src that reads "<label> (<file name>)".
func fileLink(src, label string) *xhtml.Node {
	name := path.Base(src)
	if u, err := url.Parse(src); err == nil {
		name = path.Base(u.Path)
	}
	a := &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.A, Data: "a", Attr: []xhtml.Attribute{{Key: "href", Val: src}}}
	a.AppendChild(&xhtml.Node{Type: xhtml.TextNode, Data: label + " (" + name + ")"})
	p := &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.P, Data: "p"}
	p.AppendChild(a)
	return p
}

func (c *converter) replaceWith(old, with *xhtml.Node) {
	if c.replace == nil {
		c.replace = map[*xhtml.Node]*xhtml.Node{}
	}
	c.replace[old] = with
}

// audio makes a WordPress audio player one the sanitiser keeps playable.
func (c *converter) audio(n *xhtml.Node) {
	src := mediaSrc(n)
	if src == "" {
		c.drop = append(c.drop, n)
		return
	}
	c.replaceWith(n, audioPlayer(src))
}

// video replaces a WordPress video player (the [video] shortcode's, or the
// video block's), which the sanitiser cannot keep, with a link to its file and
// lists the page for review. The wp-video wrapper around it goes too. Other
// videos, such as a page builder's muted background loop, are left to the
// sanitiser.
func (c *converter) video(n *xhtml.Node) bool {
	p := n.Parent
	block := p != nil && p.DataAtom == atom.Figure && hasClass(p, "wp-block-video")
	if !hasClass(n, "wp-video-shortcode") && !block {
		return false
	}
	src := mediaSrc(n)
	old := n
	if p != nil && p.DataAtom == atom.Div && hasClass(p, "wp-video") {
		old = p
	}
	if src == "" {
		c.drop = append(c.drop, old)
		return true
	}
	c.replaceWith(old, fileLink(src, "Play the video"))
	c.res.MediaLinked = append(c.res.MediaLinked, path.Base(strings.SplitN(src, "?", 2)[0]))
	return true
}

// playlist turns a WordPress playlist (a script with its tracks, drawn by
// WordPress's own script) into one player per audio track, or a link per
// video track, each under its title.
func (c *converter) playlist(n *xhtml.Node) {
	var list struct {
		Type   string `json:"type"`
		Tracks []struct {
			Src   string `json:"src"`
			Title string `json:"title"`
		} `json:"tracks"`
	}
	if s := findAtom(n, atom.Script); s != nil && s.FirstChild != nil {
		_ = jsonx.Unmarshal([]byte(s.FirstChild.Data), &list, jsonx.StoredLoose)
	}
	box := &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Div, Data: "div", Attr: []xhtml.Attribute{{Key: "class", Val: "wp-playlist"}}}
	for _, t := range list.Tracks {
		src := strings.TrimSpace(t.Src)
		if src == "" {
			continue
		}
		title := strings.TrimSpace(t.Title)
		if title == "" {
			title = path.Base(src)
		}
		if list.Type == "video" {
			box.AppendChild(fileLink(src, title))
			c.res.MediaLinked = append(c.res.MediaLinked, path.Base(src))
			continue
		}
		fig := &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Figure, Data: "figure"}
		fig.AppendChild(audioPlayer(src))
		cap := &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Figcaption, Data: "figcaption"}
		cap.AppendChild(&xhtml.Node{Type: xhtml.TextNode, Data: title})
		fig.AppendChild(cap)
		box.AppendChild(fig)
	}
	if box.FirstChild == nil {
		c.drop = append(c.drop, n)
		return
	}
	c.replaceWith(n, box)
}

// responsiveEmbed puts an iframe that WordPress rendered outside a block
// embed (a classic [embed] or a bare video address) into the wp-block-embed
// wrapper the block editor uses, whose styles fit it to the column; a fixed
// 560 pixel player pushed a phone page sideways. A paragraph or plain
// wrapper that holds only the iframe is replaced with it.
func (c *converter) responsiveEmbed(n *xhtml.Node) {
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Type == xhtml.ElementNode && (hasClass(p, "wp-block-embed") || hasClass(p, "wp-block-embed__wrapper")) {
			return
		}
	}
	old := n
	if p := n.Parent; p != nil && (p.DataAtom == atom.P || p.DataAtom == atom.Div && !hasClass(p, "wp-block")) && onlyChild(p, n) {
		old = p
	}
	fig := &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Figure, Data: "figure", Attr: []xhtml.Attribute{{Key: "class", Val: "wp-block-embed is-type-video"}}}
	wrap := &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Div, Data: "div", Attr: []xhtml.Attribute{{Key: "class", Val: "wp-block-embed__wrapper"}}}
	wrap.AppendChild(&xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Iframe, Data: "iframe", Attr: append([]xhtml.Attribute(nil), n.Attr...)})
	fig.AppendChild(wrap)
	c.replaceWith(old, fig)
}

// onlyChild reports whether n is p's only child apart from blank text.
func onlyChild(p, n *xhtml.Node) bool {
	for ch := p.FirstChild; ch != nil; ch = ch.NextSibling {
		if ch != n && !(ch.Type == xhtml.TextNode && strings.TrimSpace(ch.Data) == "") {
			return false
		}
	}
	return true
}
