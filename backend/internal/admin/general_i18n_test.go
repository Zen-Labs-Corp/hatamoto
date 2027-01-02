package admin

import (
	"context"
	"errors"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/siteconfig"
)

const (
	generalURL       = "/admin/settings/general"
	localesMismatch  = "x-default locale is hidden"
	identNoteEnglish = "The name, address and language of your site. Brand colours live in Theme › {link}."
)

// generalRig is the owner rig on the General page with a homepage picker that knows a
// published and a draft page and a locales check that always refuses; pseudo puts
// the site's admin language on the pseudo pack.
func generalRig(t *testing.T, pseudo bool) (p *perfRig, site *homeSite, live, draft, gone uuid.UUID) {
	t.Helper()
	p = newPerfRig(t, nil)
	if pseudo {
		pseudoDefault(t, p.rig)
	}
	live, draft, gone = uuid.New(), uuid.New(), uuid.New()
	site = &homeSite{fakeSite: p.a.deps.Site.(*fakeSite)}
	p.a.deps.Site = site
	p.a.deps.Growth.Pickers = statusPickers{fakePickers{entities: []PickOption{{Value: live.String(), Label: "Live", Slug: "live"}}},
		map[uuid.UUID]string{live: "published", draft: "draft"}}
	p.a.deps.ValidateLocales = func(context.Context, string, []siteconfig.LocaleEntry, bool, string) ([]siteconfig.LocaleEntry, string, error) {
		return nil, "", errors.New(localesMismatch)
	}
	return p, site, live, draft, gone
}

// identNote is the Identity description: the sentence escaped, its {link} our anchor to Colours.
func identNote(english string) string {
	return strings.Replace(escaped(english), "{link}", `<a href="/admin/theme/colours">`+escaped("Colours and fonts")+`</a>`, 1)
}

func TestGeneralPageFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	t.Run("english", func(t *testing.T) {
		t.Parallel()
		p, _, _, _, _ := generalRig(t, false)
		body := p.do("GET", generalURL, "owner-token", nil, nil).Body.String()
		wantRaw(t, body, `<nav class="hm-tabs" aria-label="On this page">`)
		wantRaw(t, body, `Brand colours live in Theme › <a href="/admin/theme/colours">Colours and fonts</a>.</p>`)
		wantRaw(t, body, `<p class="hm-field__help" id="favicon-help">The small icon in browser tabs and bookmarks. Use a square PNG, SVG or ICO, ideally 512 by 512 pixels. Empty uses the theme&#39;s icon.</p>`)
		wantRaw(t, body, `<p class="hm-setrow__name">Status</p>`)
	})

	t.Run("pseudo", func(t *testing.T) {
		t.Parallel()
		p, _, _, _, _ := generalRig(t, true)
		body := p.do("GET", generalURL, "owner-token", nil, nil).Body.String()
		w := func(parts ...string) { wantRaw(t, body, parts...) }
		// In-page tabs and the Identity card.
		w(`<nav class="hm-tabs" aria-label="`, escaped("On this page"), `">`)
		w(`href="#identity" aria-current="page">`, escaped("Identity"), `</a>`)
		w(`href="#homepage-section">`, escaped("Homepage"), `</a>`)
		w(`id="identity-card-title">`, escaped("Identity"), `</h2><p class="hm-muted">`, identNote(identNoteEnglish), `</p>`)
		if n := strings.Count(body, `<a href="/admin/theme/colours">`); n != 1 {
			t.Errorf("%d links to Colours in the page, want the one in the note", n)
		}
		w(`for="name">`, escaped("Site name"), ` <span class="hm-field__req">`)
		w(`for="tagline">`, escaped("Tagline"), `</label>`)
		w(`for="url">`, escaped("Site address"), `</label>`)
		w(`id="url-help">`, escaped("The public address, like https://example.com. Used in links, emails, the sitemap and what search engines are told. Change it when you move to your real domain."), `</p>`)
		w(`for="domain">`, escaped("Custom domain"), `</label>`)
		w(`id="domain-help">`, escaped("A note for yourself, like www.example.com. It does not connect a domain: point DNS at the server and set the Site address above."), `</p>`)
		w(`for="language">`, escaped("Language"), `</label>`)
		w(`for="timezone">`, escaped("Time zone"), `</label>`)
		w(`for="logo">`, escaped("Logo"), `</label>`)
		w(`id="logo-help">`, escaped("Shown in the site header and in search results. Choose an image from the media library, or enter a web address."), `</p>`)
		w(`for="favicon">`, escaped("Favicon"), `</label>`)
		w(`id="favicon-help">`, escaped("The small icon in browser tabs and bookmarks. Use a square PNG, SVG or ICO, ideally 512 by 512 pixels. Empty uses the theme's icon."), `</p>`)
		if n := strings.Count(body, `data-hm-media-picker=`); n != 2 {
			t.Fatalf("%d media pickers", n)
		}
		w(`data-hm-media-picker="logo" hidden="hidden"><span>`, escaped("Choose from library"), `</span>`)
		w(`data-hm-media-picker="favicon" hidden="hidden"><span>`, escaped("Choose from library"), `</span>`)
		w(`<span>`, escaped("Save identity"), `</span></button>`)
		// Homepage.
		w(`id="homepage-card-title">`, escaped("Homepage"), `</h2><p class="hm-muted">`, escaped("Choose which page is shown at the root of your site."), `</p>`)
		w(`for="homepage">`, escaped("Homepage"), ` <span class="hm-field__req">`)
		w(`<span>`, escaped("Save homepage"), `</span></button>`)
		// URLs.
		w(`id="urls-card-title">`, escaped("URLs"), `</h2><p class="hm-muted">`, escaped("Choose the one address form every page uses. Canonical, sitemap, og:url, hreflang, menus, llms.txt and static export follow it."), `</p>`)
		w(`<legend class="hm-field__label">`, escaped("Trailing slash"), `</legend>`)
		w(`<span class="hm-radiocard__title">`, escaped("No slash"), ` <span class="hm-badge hm-badge--neutral"><span class="hm-badge__dot" aria-hidden="true"></span>`, escaped("Default"), `</span></span><span class="hm-muted">`, escaped("/about. Both /about and /about/ keep working, as before."), `</span>`)
		w(`<span class="hm-radiocard__title">`, escaped("Slash"), `</span><span class="hm-muted">`, escaped("/about/. The address without the slash answers with a 301 to it, query string kept."), `</span>`)
		w(`<span>`, escaped("Forward old WordPress addresses"), `</span></label>`)
		w(`id="legacy-wp-redirects-help">`, escaped("For a site moved from WordPress. Old feeds, page numbers and dated addresses (/feed/, /page/2/, /2025/03/a-post/) answer with a 301 to the matching page here. Leave it off on a site that never ran WordPress."), `</p>`)
		w(`<span>`, escaped("Save URLs"), `</span></button>`)
		// Email.
		w(`id="email-card-title">`, escaped("Email"), `</h2><p class="hm-muted">`, escaped("Password resets, invitations and form notifications."), `</p>`)
		w(`for="notify">`, escaped("Notification email"), `</label>`)
		w(`id="notify-help">`, escaped("Where form messages and alerts go."), `</p>`)
		w(`<p class="hm-setrow__name">`, escaped("Status"), `</p>`)
		w(`</span>`, escaped("Email is set up"), `</span></p>`)
		w(`<span>`, escaped("Manage email"), `</span></a>`)
		w(`<span>`, escaped("Save notification email"), `</span></button>`)
	})

	t.Run("no mail", func(t *testing.T) {
		t.Parallel()
		g := newOwnerRig(t, false)
		pseudoDefault(t, g.rig)
		body := g.do("GET", generalURL, "owner-token", nil, nil).Body.String()
		wantRaw(t, body, `</span>`, escaped("Email is not set up"), `</span></p>`)
		wantRaw(t, body, `<div class="hm-callout__body">`, escaped("Without email, password resets use the command line and invitations show you a link to send yourself."))
	})

	t.Run("pinned address", func(t *testing.T) {
		t.Parallel()
		p, site, _, _, _ := generalRig(t, true)
		p.a.deps.PinnedBaseURL = func() string { return "https://site.example.net" }
		site.cfg.PublicBaseURL = "https://www.example.com"
		body := p.do("GET", generalURL, "owner-token", nil, nil).Body.String()
		wantRaw(t, body, `id="url-help">`, escaped("Set by the server environment (PUBLIC_BASE_URL: {address}).", i18n.A("address", "https://site.example.net")),
			" ", escaped("Your saved address is kept but not used."), `</p>`)

		site.cfg.PublicBaseURL = "https://site.example.net/"
		body = p.do("GET", generalURL, "owner-token", nil, nil).Body.String()
		wantRaw(t, body, `id="url-help">`, escaped("Set by the server environment (PUBLIC_BASE_URL: {address}).", i18n.A("address", "https://site.example.net")), `</p>`)
	})
}

func TestGeneralRepliesFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	tooLong := func(n int) string { return escaped("Use at most {max} characters", i18n.A("max", strconv.Itoa(n))) }
	badIdentity := url.Values{"name": {""}, "url": {"ftp://x"}, "logo": {"javascript:x"}, "favicon": {"a b"}, "tagline": {strings.Repeat("t", 201)},
		"domain": {"bad domain"}, "language": {"zz-!!"}, "timezone": {"Nowhere/X"}}
	goodIdentity := url.Values{"name": {"Acme"}, "url": {"https://acme.example"}, "language": {"en"}, "timezone": {"Europe/Paris"}}

	t.Run("identity 422", func(t *testing.T) {
		t.Parallel()
		p, _, _, _, _ := generalRig(t, true)
		rec := p.do("POST", generalURL+"/identity", "owner-token", badIdentity, nil)
		if rec.Code != 422 {
			t.Fatalf("status %d", rec.Code)
		}
		body := rec.Body.String()
		w := func(parts ...string) { wantRaw(t, body, parts...) }
		errLogo := escaped("Enter a web address or a path starting with /")
		for _, f := range []struct{ id, label, msg string }{
			{"name", "Site name", escaped("Enter a site name")},
			{"url", "Site address", escaped("Enter the address as https://example.com (no path)")},
			{"language", "Language", escaped("Choose a language")},
			{"timezone", "Time zone", escaped("Choose a time zone")},
			{"logo", "Logo", errLogo},
			{"favicon", "Favicon", errLogo},
			{"tagline", "Tagline", tooLong(200)},
			{"domain", "Custom domain", escaped("Enter a domain like www.example.com")},
		} {
			w(`id="`, f.id, `-error">`, f.msg, `</p>`)
			w(`<li><a href="#`, f.id, `">`, escaped(f.label), `: `, f.msg, `</a></li>`)
		}
		w(`id="identity-card-title">`, escaped("Identity"), `</h2>`)

		long := url.Values{"name": {strings.Repeat("n", 121)}, "url": {"https://a.example"}, "language": {"en"}, "timezone": {"Europe/Paris"}}
		wantRaw(t, p.do("POST", generalURL+"/identity", "owner-token", long, nil).Body.String(), `id="name-error">`, tooLong(120), `</p>`)
	})

	t.Run("identity locales mismatch", func(t *testing.T) {
		t.Parallel()
		p, site, _, _, _ := generalRig(t, true)
		site.cfg.Locales = []siteconfig.LocaleEntry{{Tag: "en"}, {Tag: "fr", Segment: "fr"}}
		body := p.do("POST", generalURL+"/identity", "owner-token", goodIdentity, nil).Body.String()
		wantRaw(t, body, `id="language-error">`,
			escaped("This language does not fit your locales: {reason}. Manage them in Settings {sep} Locales.", i18n.A("reason", localesMismatch), i18n.A("sep", ">")), `</p>`)
	})

	t.Run("flashes", func(t *testing.T) {
		t.Parallel()
		p, _, live, _, _ := generalRig(t, true)
		for _, c := range []struct {
			path string
			form url.Values
			want string
		}{
			{"/identity", goodIdentity, "Site settings saved."},
			{"/email", url.Values{"notify": {"a@example.com"}}, "Notification email saved."},
			{"/homepage", url.Values{"homepage": {live.String()}, "homepage_prev": {"Live"}, "homepage_q": {"Live"}}, "Homepage saved."},
			{"/urls", url.Values{"trailing_slash": {"on"}}, "URL settings saved."},
		} {
			rec := p.do("POST", generalURL+c.path, "owner-token", c.form, nil)
			if rec.Code != 303 {
				t.Fatalf("%s: %d", c.path, rec.Code)
			}
			if got := flashOfRedirect(t, p.a, rec); got != P(c.want) {
				t.Errorf("%s flash = %q, want %q", c.path, got, P(c.want))
			}
		}
	})

	t.Run("email 422", func(t *testing.T) {
		t.Parallel()
		p, _, _, _, _ := generalRig(t, true)
		body := p.do("POST", generalURL+"/email", "owner-token", url.Values{"notify": {"nope"}}, nil).Body.String()
		msg := escaped("Enter a valid email address")
		wantRaw(t, body, `id="notify-error">`, msg, `</p>`)
		wantRaw(t, body, `<li><a href="#notify">`, escaped("Notification email"), `: `, msg, `</a></li>`)
	})

	t.Run("homepage 422", func(t *testing.T) {
		t.Parallel()
		p, site, _, draft, gone := generalRig(t, true)
		post := func(form url.Values) string {
			rec := p.do("POST", generalURL+"/homepage", "owner-token", form, nil)
			if rec.Code != 422 || site.saved != nil {
				t.Fatalf("status %d, saved %v", rec.Code, site.saved)
			}
			return rec.Body.String()
		}
		wantRaw(t, post(url.Values{}), `id="homepage-error">`, escaped("Choose the page that should be your homepage"), `</p>`)
		pick := func(id uuid.UUID) url.Values {
			return url.Values{"homepage": {id.String()}, "homepage_prev": {"x"}, "homepage_q": {"x"}}
		}
		wantRaw(t, post(pick(gone)), `id="homepage-error">`, escaped("That page no longer exists. Choose another one."), `</p>`)
		wantRaw(t, post(pick(draft)), `id="homepage-error">`,
			escaped("Publish that page first: visitors cannot see a {status} page.", i18n.A("status", P("draft"))), `</p>`)
	})

	t.Run("urls 422", func(t *testing.T) {
		t.Parallel()
		p, _, _, _, _ := generalRig(t, true)
		body := p.do("POST", generalURL+"/urls", "owner-token", url.Values{"trailing_slash": {"x"}}, nil).Body.String()
		wantRaw(t, body, `id="trailing-slash-error">`, escaped("Choose No slash or Slash."), `</p>`)
	})

	t.Run("english", func(t *testing.T) {
		t.Parallel()
		p, site, live, draft, _ := generalRig(t, false)
		wantRaw(t, p.do("POST", generalURL+"/identity", "owner-token", badIdentity, nil).Body.String(),
			`id="tagline-error">Use at most 200 characters</p>`)
		site.cfg.Locales = []siteconfig.LocaleEntry{{Tag: "en"}, {Tag: "fr", Segment: "fr"}}
		wantRaw(t, p.do("POST", generalURL+"/identity", "owner-token", goodIdentity, nil).Body.String(),
			`id="language-error">This language does not fit your locales: x-default locale is hidden. Manage them in Settings &gt; Locales.</p>`)
		wantRaw(t, p.do("POST", generalURL+"/homepage", "owner-token", url.Values{"homepage": {draft.String()}, "homepage_prev": {"x"}, "homepage_q": {"x"}}, nil).Body.String(),
			`Publish that page first: visitors cannot see a draft page.</p>`)
		wantRaw(t, p.do("POST", generalURL+"/urls", "owner-token", url.Values{"trailing_slash": {"x"}}, nil).Body.String(),
			`id="trailing-slash-error">Choose No slash or Slash.</p>`)
		site.cfg.Locales = nil
		rec := p.do("POST", generalURL+"/homepage", "owner-token", url.Values{"homepage": {live.String()}, "homepage_prev": {"Live"}, "homepage_q": {"Live"}}, nil)
		if got := flashOfRedirect(t, p.a, rec); got != "Homepage saved." {
			t.Errorf("flash = %q", got)
		}
	})
}

func TestSiteFormValidateEnglishAndPseudo(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo

	bad := siteForm{Name: "", URL: "ftp://x", Language: "zz-!!", Timezone: "Nowhere/X"}
	f := bad
	want := map[string]string{"name": "Enter a site name", "url": "Enter the address as https://example.com (no path)",
		"language": "Choose a language", "timezone": "Choose a time zone"}
	if got := f.validate(); !reflect.DeepEqual(got, want) {
		t.Errorf("validate() = %v, want %v", got, want)
	}
	f = bad
	got := f.validateIn(pseudoL(t))
	if len(got) != len(want) {
		t.Errorf("validateIn = %v", got)
	}
	for k, en := range want {
		if got[k] != P(en) {
			t.Errorf("validateIn[%s] = %q, want %q", k, got[k], P(en))
		}
	}

	long := siteForm{Name: strings.Repeat("n", 121), URL: "https://a.example", Language: "en", Timezone: "UTC"}
	if got := long.validate()["name"]; got != "Use at most 120 characters" {
		t.Errorf("validate() name = %q", got)
	}
	long.Name = strings.Repeat("n", 121)
	if got, want := long.validateIn(pseudoL(t))["name"], i18n.Format(P("Use at most {max} characters"), i18n.A("max", "120")); got != want {
		t.Errorf("validateIn name = %q, want %q", got, want)
	}
}
