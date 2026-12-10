package entity

import (
	"strings"
	"testing"
)

func TestEmbedProviders_Defaults(t *testing.T) {
	names := []string{"YouTube", "Vimeo", "Spotify", "Apple Podcasts", "SoundCloud", "Bluesky", "X", "Datawrapper", "Apple Music", "Bandcamp album", "Bandcamp track"}
	got := DefaultEmbedProviders()
	if len(got) != len(names) {
		t.Fatalf("got %d providers, want %d", len(got), len(names))
	}
	for i, p := range got {
		if p.Name != names[i] {
			t.Errorf("provider %d = %q, want %q", i, p.Name, names[i])
		}
		if !p.Enabled {
			t.Errorf("%s is not enabled", p.Name)
		}
		if errs := ValidateEmbedProvider(p); len(errs) != 0 {
			t.Errorf("%s invalid: %v", p.Name, errs)
		}
		if playerPattern(p.Player) == "" {
			t.Errorf("%s has no player pattern", p.Name)
		}
	}
}

func TestEmbedProviders_RuleSafety(t *testing.T) {
	for _, player := range []string{
		"http://x.example/a/{id}",
		"https://{host}.example/x",
		"https://x.example/",
		"https://x.example",
		"https://u@x.example/a",
		"https://x.example:8443/a",
		"https://*.example/a",
		"https://x.example/a/{id",
		"https://localhost/a",
	} {
		p := EmbedProvider{Name: "T", Link: "https://x.example/{id}", Player: player, Enabled: true}
		if ValidateEmbedProvider(p)["player"] == "" {
			t.Errorf("player %q was accepted", player)
		}
		if playerPattern(player) != "" {
			t.Errorf("player %q has a pattern", player)
		}
	}
	// Name bounds, link rules and the shared-placeholder rule.
	ok := EmbedProvider{Name: "T", Link: "https://x.example/{id}", Player: "https://p.x.example/e/{id}"}
	if errs := ValidateEmbedProvider(ok); len(errs) != 0 {
		t.Fatalf("valid rule refused: %v", errs)
	}
	for field, mut := range map[string]func(*EmbedProvider){
		"name": func(p *EmbedProvider) { p.Name = "  " },
		"link": func(p *EmbedProvider) { p.Link = "https://x.example/" },
	} {
		p := ok
		mut(&p)
		if ValidateEmbedProvider(p)[field] == "" {
			t.Errorf("%s problem not reported", field)
		}
	}
	p := ok
	p.Link = "ftp://x.example/{id}"
	if ValidateEmbedProvider(p)["link"] == "" {
		t.Error("ftp link accepted")
	}
}

// swapEmbedProviders installs ps for one test and restores the previous list.
func swapEmbedProviders(t *testing.T, ps []EmbedProvider) {
	t.Helper()
	prev := EmbedProviders()
	t.Cleanup(func() { SetEmbedProviders(prev) })
	SetEmbedProviders(ps)
}

func TestEmbedSettings_DisabledProviderStripped(t *testing.T) {
	ps := DefaultEmbedProviders()
	for i := range ps {
		if ps[i].Name == "Vimeo" {
			ps[i].Enabled = false
		}
	}
	swapEmbedProviders(t, ps)
	out := SanitizeRichText(`<iframe src="https://player.vimeo.com/video/123"></iframe><iframe src="https://www.youtube-nocookie.com/embed/abcdefghijk"></iframe>`)
	if strings.Contains(out, "vimeo") || !strings.Contains(out, "youtube-nocookie.com/embed/abcdefghijk") {
		t.Errorf("got %s", out)
	}
}

func TestEmbedProviders_NonListedHostStripped(t *testing.T) {
	out := SanitizeRichText(`<iframe src="https://evil.example/embed/x"></iframe>`)
	if strings.Contains(out, "evil.example") {
		t.Errorf("got %s", out)
	}
}

func TestEmbedProviders_Swap(t *testing.T) {
	const src = "https://charts.example.org/c/abc123"
	in := `<iframe src="` + src + `"></iframe>`
	swapEmbedProviders(t, DefaultEmbedProviders())
	if strings.Contains(SanitizeRichText(in), "charts.example.org") || IframeSrcAllowed(src) {
		t.Fatal("custom host allowed before the swap")
	}
	SetEmbedProviders(append(DefaultEmbedProviders(), EmbedProvider{Name: "Charts", Link: "https://charts.example.org/{id}", Player: "https://charts.example.org/c/{id}", Enabled: true}))
	if !strings.Contains(SanitizeRichText(in), src) || !IframeSrcAllowed(src) {
		t.Error("custom host dropped after the swap")
	}
	SetEmbedProviders(nil)
	if IframeSrcAllowed("https://www.youtube-nocookie.com/embed/abc") || strings.Contains(SanitizeRichText(in), "iframe") {
		t.Error("an empty list must strip every iframe")
	}
}

func TestEmbedProviders_LegacyYouTubeAlias(t *testing.T) {
	swapEmbedProviders(t, DefaultEmbedProviders())
	in := `<iframe src="https://www.youtube.com/embed/abcdefghijk"></iframe>`
	if out := SanitizeRichText(in); !strings.Contains(out, "https://www.youtube.com/embed/abcdefghijk") {
		t.Errorf("got %s", out)
	}
	if IframeSrcAllowed("https://www.youtube.com/watch?v=abcdefghijk") {
		t.Error("watch page must not be an iframe source")
	}
}

func TestEmbedProviders_TemplateLengthCap(t *testing.T) {
	prev := EmbedProviders()
	t.Cleanup(func() { SetEmbedProviders(prev) })

	long := "https://big.example.org/" + strings.Repeat("a", MaxEmbedTemplate)
	p := EmbedProvider{Name: "Big", Link: long, Player: long, Enabled: true}
	errs := ValidateEmbedProvider(p)
	if errs["player"] == "" || errs["link"] == "" {
		t.Errorf("an over-long template must be refused, got %v", errs)
	}
	ok := "https://big.example.org/" + strings.Repeat("a", MaxEmbedTemplate-len("https://big.example.org/"))
	if errs := ValidateEmbedProvider(EmbedProvider{Name: "Edge", Link: ok, Player: ok, Enabled: true}); len(errs) != 0 {
		t.Errorf("a template at the cap must pass, got %v", errs)
	}

	// A stored list that skipped validation neither panics nor opens the host.
	SetEmbedProviders([]EmbedProvider{p, DefaultEmbedProviders()[1]})
	if IframeSrcAllowed(long) {
		t.Error("an over-long player template was allowed")
	}
	if !IframeSrcAllowed("https://player.vimeo.com/video/123") {
		t.Error("the valid provider next to it was lost")
	}
}

func TestDefaultSanitiserKeepsMusicPlayers(t *testing.T) {
	for _, src := range []string{
		"https://bandcamp.com/EmbeddedPlayer/album=123/size=large/transparent=true/",
		"https://embed.music.apple.com/us/album/some-album/1708308989",
	} {
		out := SanitizeRichText(`<iframe src="` + src + `"></iframe>`)
		if !strings.Contains(out, src) {
			t.Errorf("%s dropped: %s", src, out)
		}
	}
}
