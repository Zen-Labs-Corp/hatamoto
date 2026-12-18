package wpimport

import (
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
)

// ruleRunner is a Runner with an old site, one imported page and one term.
func ruleRunner() (*Runner, uuid.UUID) {
	id := uuid.New()
	info := &entInfo{ent: &entity.Entity{ID: id, Locale: "en"}, newPath: "/blog/new-home"}
	return &Runner{
		hosts:     map[string]bool{"old.example.test": true, "www.old.example.test": true},
		infos:     map[string]*entInfo{"7": info},
		oldPaths:  map[string]*entInfo{"/old-home": info},
		termPaths: map[string]string{"/category/news": "/topics/news"},
	}, id
}

func TestRuleHashIsStableAndSensitive(t *testing.T) {
	a := ruleHash("/new", 301, true)
	if a != ruleHash("/new", 301, true) || len(a) != 16 {
		t.Fatalf("hash not stable or not 16 chars: %q", a)
	}
	for name, other := range map[string]string{
		"target": ruleHash("/other", 301, true),
		"code":   ruleHash("/new", 308, true),
		"active": ruleHash("/new", 301, false),
	} {
		if other == a {
			t.Errorf("changing %s did not change the hash", name)
		}
	}
}

func TestMapTargetFollowsImportedContent(t *testing.T) {
	r, _ := ruleRunner()
	for _, c := range []struct{ raw, want string }{
		{"https://old.example.test/old-home/", "/blog/new-home"},
		{"/old-home", "/blog/new-home"},
		{"/?p=7", "/blog/new-home"},
		{"/category/news", "/topics/news"},
		{"/unknown/page", "/unknown/page"},
		{"/unknown?x=1", "/unknown?x=1"},
		{"https://elsewhere.example.test/a", "https://elsewhere.example.test/a"},
	} {
		got, ok := r.mapTarget("en", c.raw)
		if !ok || got != c.want {
			t.Errorf("mapTarget(%q) = %q, %v; want %q", c.raw, got, ok, c.want)
		}
	}
	if _, ok := r.mapTarget("en", "not a path"); ok {
		t.Error("a target that is neither a path nor an address must not map")
	}
	// An entity in another language is not public, so its old path is kept.
	otherSite := "pt-BR"
	if got, _ := r.mapTarget(otherSite, "/old-home"); got != "/old-home" {
		t.Errorf("other-language entity mapped to %q", got)
	}
}

func TestRuleSourceStripsOldHostAndNormalises(t *testing.T) {
	r, _ := ruleRunner()
	for raw, want := range map[string]string{
		"https://www.old.example.test/About/": "/About",
		"/a//b/":                              "/a/b",
		"about":                               "/about",
		"":                                    "/",
	} {
		if got, ok := r.ruleSource(raw); !ok || got != want {
			t.Errorf("ruleSource(%q) = %q, %v; want %q", raw, got, ok, want)
		}
	}
	if _, ok := r.ruleSource("https://other.example.test/x"); ok {
		t.Error("a source on a foreign host must be refused")
	}
}

func TestHeldPathForcesPublishedPageToDraft(t *testing.T) {
	r, _ := ruleRunner()
	r.heldPaths = map[string]string{"/old-home": "/new"}
	page := &Item{ID: "7", Link: "https://old.example.test/old-home/"}
	for _, st := range []entity.EntityStatus{entity.StatusPublished, entity.StatusScheduled} {
		ii := entity.ImportItem{Status: st}
		r.holdForRule(page, &ii)
		if ii.Status != entity.StatusDraft || r.keptDrafts["7"] != "/old-home" {
			t.Errorf("%s page at a held path: status %q, kept %v", st, ii.Status, r.keptDrafts)
		}
	}
	r.keptDrafts = nil
	ii := entity.ImportItem{Status: entity.StatusPublished}
	r.holdForRule(&Item{ID: "8", Link: "https://old.example.test/free"}, &ii)
	if ii.Status != entity.StatusPublished || len(r.keptDrafts) != 0 {
		t.Errorf("page at a free path changed: %q %v", ii.Status, r.keptDrafts)
	}
	ii = entity.ImportItem{Status: entity.StatusDraft}
	r.holdForRule(page, &ii)
	if len(r.keptDrafts) != 0 {
		t.Errorf("a page that was a draft anyway is not reported as kept: %v", r.keptDrafts)
	}
}

func TestPrepareRedirectRulesWithoutStoreHoldsNothing(t *testing.T) {
	r, _ := ruleRunner()
	r.opts.RedirectsFile = &RedirectsFile{Rules: []RedirectRule{{Source: "/a", Target: "/b", Enabled: true}}}
	if err := r.prepareRedirectRules(t.Context()); err != nil || len(r.heldPaths) != 0 {
		t.Fatalf("err %v held %v", err, r.heldPaths)
	}
}

func TestMapTargetRefusesEncodedProtocolRelative(t *testing.T) {
	r, _ := ruleRunner()
	for _, raw := range []string{
		"/%2Fevil.example/x",
		"/%5Cevil.example",
		"/\u2215evil.example",
		"https://old.example.test/%2Fevil.example",
	} {
		if got, ok := r.mapTarget("en", raw); ok {
			t.Errorf("mapTarget(%q) = %q; want refused", raw, got)
		}
	}
}

// With the trailing slash on, a target the import maps to its own page or
// term is the public address, so the redirect answers with one 301, not two.
// A path the rule names that the import did not map stays as written.
func TestMapTargetUsesTheTrailingSlash(t *testing.T) {
	r, _ := ruleRunner()
	r.slash = true
	for _, c := range []struct{ raw, want string }{
		{"/old-home", "/blog/new-home/"},
		{"/?p=7", "/blog/new-home/"},
		{"/category/news/", "/topics/news/"},
		{"/unknown/page", "/unknown/page"},
		{"https://elsewhere.example.test/a", "https://elsewhere.example.test/a"},
	} {
		if got, ok := r.mapTarget("en", c.raw); !ok || got != c.want {
			t.Errorf("mapTarget(%q) = %q, %v; want %q", c.raw, got, ok, c.want)
		}
	}
	if got := r.publicPath("/file.pdf"); got != "/file.pdf" {
		t.Errorf("publicPath(/file.pdf) = %q", got)
	}
}
