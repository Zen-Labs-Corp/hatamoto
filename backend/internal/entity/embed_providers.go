package entity

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// EmbedProvider is one rule of Settings > Embeds: a pasted link pattern and
// the iframe address it turns into.
type EmbedProvider struct {
	Name    string `json:"name"`
	Link    string `json:"link"`   // pasted address pattern, e.g. https://vimeo.com/{id}
	Player  string `json:"player"` // iframe address template, e.g. https://player.vimeo.com/video/{id}
	Enabled bool   `json:"enabled"`
}

// MaxEmbedProviders bounds the stored list.
const MaxEmbedProviders = 50

// MaxEmbedTemplate bounds the length of a link or player template, so the
// allowlist pattern built from them stays small.
const MaxEmbedTemplate = 300

// placeholderRE is a named slot in a link or player template. Slots are only
// valid in the path and query, never in the host.
var placeholderRE = regexp.MustCompile(`\{[a-z]{1,20}\}`)

// placeholderClass is what a slot matches in the sanitiser: one run of URL
// characters, so a slot can never span a "/", "?" or "&".
const placeholderClass = `[A-Za-z0-9._~:@%-]+`

// embedHostAliases keeps iframes stored before providers existed valid: the
// YouTube player host also admits its other hosts under /embed/.
var embedHostAliases = map[string][]string{
	"www.youtube-nocookie.com": {"www.youtube.com", "youtube.com", "youtube-nocookie.com"},
}

// DefaultEmbedProviders is the list of a stock install.
func DefaultEmbedProviders() []EmbedProvider {
	return []EmbedProvider{
		{"YouTube", "https://www.youtube.com/watch?v={id}", "https://www.youtube-nocookie.com/embed/{id}", true},
		{"Vimeo", "https://vimeo.com/{id}", "https://player.vimeo.com/video/{id}", true},
		{"Spotify", "https://open.spotify.com/{kind}/{id}", "https://open.spotify.com/embed/{kind}/{id}", true},
		{"Apple Podcasts", "https://podcasts.apple.com/{country}/podcast/{show}/{id}", "https://embed.podcasts.apple.com/{country}/podcast/{show}/{id}", true},
		{"SoundCloud", "https://soundcloud.com/{user}/{track}", "https://w.soundcloud.com/player/?url=https%3A%2F%2Fsoundcloud.com%2F{user}%2F{track}", true},
		// The embed service accepts a DID only, not a handle (checked against
		// embed.bsky.app), so the rule is keyed on {did}.
		{"Bluesky", "https://bsky.app/profile/{did}/post/{id}", "https://embed.bsky.app/embed/{did}/app.bsky.feed.post/{id}", true},
		{"X", "https://x.com/{user}/status/{id}", "https://platform.twitter.com/embed/Tweet.html?id={id}", true},
		{"Datawrapper", "https://datawrapper.dwcdn.net/{id}/", "https://datawrapper.dwcdn.net/{id}/", true},
		{"Apple Music", "https://music.apple.com/{country}/album/{name}/{id}", "https://embed.music.apple.com/{country}/album/{name}/{id}", true},
		// Bandcamp page links carry no numeric id, so the link is the player address itself.
		// The player ends at the id: pasted iframes keep their own options (size, colours),
		// which the sanitiser's prefix match allows.
		{"Bandcamp album", "https://bandcamp.com/EmbeddedPlayer/album={id}", "https://bandcamp.com/EmbeddedPlayer/album={id}/", true},
		{"Bandcamp track", "https://bandcamp.com/EmbeddedPlayer/track={id}", "https://bandcamp.com/EmbeddedPlayer/track={id}/", true},
	}
}

// ValidateEmbedProvider returns field -> message ("name", "link", "player"),
// empty when the rule is safe to store.
func ValidateEmbedProvider(p EmbedProvider) map[string]string {
	errs := map[string]string{}
	if n := utf8.RuneCountInString(strings.TrimSpace(p.Name)); n < 1 || n > 60 {
		errs["name"] = "Enter a name of 1 to 60 characters."
	}
	if msg := checkPlayer(p.Player); msg != "" {
		errs["player"] = msg
	}
	if msg := checkLink(p.Link, p.Player); msg != "" {
		errs["link"] = msg
	}
	return errs
}

// checkTemplate parses a link or player template and returns its URL, or a
// message. It applies the rules both share: a literal host, no userinfo or
// port, no wildcard, and braces only as whole placeholders in path or query.
func checkTemplate(raw string, schemes ...string) (*url.URL, string) {
	if len(raw) > MaxEmbedTemplate {
		return nil, "The address is too long (at most 300 characters)."
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil, "Enter a full web address, for example https://example.com/embed/{id}."
	}
	if !slices.Contains(schemes, u.Scheme) {
		return nil, "The address must start with " + strings.Join(schemes, " or ") + "://."
	}
	if u.User != nil || u.Port() != "" {
		return nil, "The address must not contain a user name or a port."
	}
	host := strings.ToLower(u.Host)
	if strings.Contains(host, "{") || strings.Contains(host, "}") {
		return nil, "The host name must be written out. Placeholders work only in the path and query."
	}
	if !embedHostRE().MatchString(host) {
		return nil, "Enter a valid host name such as player.example.com."
	}
	if strings.Contains(raw, "*") {
		return nil, "Wildcards are not allowed."
	}
	if rest := placeholderRE.ReplaceAllString(raw, ""); strings.ContainsAny(rest, "{}") {
		return nil, "Write each placeholder as a lower-case word in braces, such as {id}."
	}
	return u, ""
}

func checkPlayer(player string) string {
	u, msg := checkTemplate(strings.TrimSpace(player), "https")
	if msg != "" {
		return msg
	}
	if u.Path == "" || u.Path == "/" {
		return "The player address needs a path after the host name."
	}
	return ""
}

func checkLink(link, player string) string {
	if _, msg := checkTemplate(strings.TrimSpace(link), "https", "http"); msg != "" {
		return msg
	}
	for _, ph := range placeholderRE.FindAllString(player, -1) {
		if !strings.Contains(link, ph) {
			return "The link must contain " + ph + ", because the player address uses it."
		}
	}
	return ""
}

// playerPattern returns the player template as a regexp source without the
// "^https://" prefix, each placeholder replaced by placeholderClass, or ""
// when the template is not valid.
func playerPattern(player string) string {
	player = strings.TrimSpace(player)
	if checkPlayer(player) != "" {
		return ""
	}
	rest := strings.TrimPrefix(player, "https://")
	var b strings.Builder
	last := 0
	for _, m := range placeholderRE.FindAllStringIndex(rest, -1) {
		b.WriteString(regexp.QuoteMeta(rest[last:m[0]]))
		b.WriteString(placeholderClass)
		last = m[1]
	}
	b.WriteString(regexp.QuoteMeta(rest[last:]))
	return b.String()
}
