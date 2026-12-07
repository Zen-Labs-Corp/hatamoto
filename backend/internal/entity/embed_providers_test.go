package entity

import "testing"

func TestEmbedProviders_Defaults(t *testing.T) {
	names := []string{"YouTube", "Vimeo", "Spotify", "Apple Podcasts", "SoundCloud", "Bluesky", "X", "Datawrapper"}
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
