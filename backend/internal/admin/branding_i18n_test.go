package admin

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

// brandingRig is the owner rig with the saved brand goodBrand; pseudo puts the
// site's admin language on the pseudo pack.
func brandingRig(t *testing.T, pseudo bool) *perfRig {
	t.Helper()
	p := newPerfRig(t, nil)
	if pseudo {
		pseudoDefault(t, p.rig)
	}
	p.a.deps.Site.(*fakeSite).cfg.AdminBrand = goodBrand
	return p
}

func TestBrandingPageFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	english := brandingRig(t, false).do("GET", brandingURL, "owner-token", nil, nil).Body.String()
	ratios := regexp.MustCompile(`Light theme: ([\d.]+):1 on white\. Dark theme uses (#[0-9a-f]{6}): ([\d.]+):1 on the dark background\.`).FindStringSubmatch(english)
	if ratios == nil {
		t.Fatalf("English page has no ratio line:\n%s", firstLines(english, 5))
	}
	wantRaw(t, english, `<p class="hm-muted" id="accent-ratios">`, ratios[0], `</p>`)
	wantRaw(t, english, `<div class="hm-stack" role="img" aria-label="Preview of the sign-in page">`)

	body := brandingRig(t, true).do("GET", brandingURL, "owner-token", nil, nil).Body.String()
	w := func(parts ...string) { wantRaw(t, body, parts...) }
	w(`<title>`, i18ntest.Pseudo("Branding"), ` · `)
	w(`id="branding-card-title">`, escaped("Admin identity"), `</h2><p class="hm-muted">`,
		escaped("Shown on the sign-in page and in the admin. The public site and the emails keep the site name and logo from General."), `</p>`)
	w(`for="name">`, escaped("Admin name"), `</label>`)
	w(`id="name-help">`, escaped("Empty uses the site name."), `</p>`)
	w(`for="logo">`, escaped("Logo"), `</label>`)
	w(`data-hm-media-picker="logo" hidden="hidden"><span>`, escaped("Choose from library"), `</span>`)
	w(`id="logo-help">`, escaped("PNG, JPEG or WebP from the media library. Empty shows the Hatamoto seal."), `</p>`)
	w(`id="remove_logo" name="remove_logo" value="1"><span>`, escaped("Remove the logo"), `</span>`)
	w(`for="accent">`, escaped("Accent colour"), `</label>`)
	w(`id="accent-help">`, escaped("A hex colour like #1f4e9a, used for links, focus rings and the sign-in button. It must be dark enough to read (4.5:1) on both the white admin background and the tinted highlight; the dark theme gets a lighter shade of it. Empty keeps the default."), `</p>`)
	w(`<p class="hm-muted" id="accent-ratios">`, escaped("Light theme: {light}:1 on white. Dark theme uses {hex}: {dark}:1 on the dark background.",
		i18n.A("light", ratios[1]), i18n.A("hex", ratios[2]), i18n.A("dark", ratios[3])), `</p>`)
	w(`for="managed_text">`, escaped("Managed by text"), `</label>`)
	w(`id="managed_text-help">`, escaped("A short line under the sign-in form and in the admin footer, for example Managed by Example Studio."), `</p>`)
	w(`for="managed_url">`, escaped("Managed by link"), `</label>`)
	w(`id="managed_url-help">`, escaped("Optional. Makes the text a link (https:// or http://)."), `</p>`)
	w(`<span>`, escaped("Save"), `</span></button></footer></section>`)
	w(`id="branding-preview-title">`, escaped("Sign-in preview"), `</h2><p class="hm-muted">`, escaped("The saved branding as people see it when they sign in. Save to update it."), `</p>`)
	w(`<div class="hm-stack" role="img" aria-label="`, escaped("Preview of the sign-in page"), `">`)
	w(`disabled="disabled"><span>`, escaped("Sign in"), `</span></button>`)
	w(`id="branding-reset-title">`, escaped("Reset to default"), `</h2><p class="hm-muted">`, escaped("Clears the admin name, logo, accent colour and managed-by line."), `</p>`)
	w(`<button type="submit" class="hm-btn hm-btn--secondary"><span>`, escaped("Reset to default"), `</span>`)
}

func TestBrandingRepliesFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	maxLine := func(n int) string {
		return escaped("Use at most {max} characters, without line breaks.", i18n.A("max", strconv.Itoa(n)))
	}
	allBad := func() url.Values {
		f := brandForm(goodBrand)
		f.Set("name", strings.Repeat("a", 61))
		f.Set("logo", "/media/a.svg")
		f.Set("accent", "#f5e642")
		f.Set("managed_text", strings.Repeat("m", 81))
		f.Set("managed_url", "https://x.example/"+strings.Repeat("p", 290))
		return f
	}
	tooLightForm := brandForm(goodBrand)
	tooLightForm.Set("accent", "#f5e642")

	english := brandingRig(t, false).do("POST", brandingURL, "owner-token", tooLightForm, nil).Body.String()
	m := regexp.MustCompile(`this measures ([\d.]+):1 and ([\d.]+):1\.`).FindStringSubmatch(english)
	if m == nil {
		t.Fatalf("English 422 has no ratios:\n%s", firstLines(english, 5))
	}
	wantRaw(t, english, `<p class="hm-field__error" id="accent-error">That colour is too light to read. `)

	t.Run("422", func(t *testing.T) {
		t.Parallel()
		p := brandingRig(t, true)
		rec := p.do("POST", brandingURL, "owner-token", allBad(), nil)
		if rec.Code != 422 {
			t.Fatalf("status %d", rec.Code)
		}
		body := rec.Body.String()
		tooLight := escaped("That colour is too light to read. Needs 4.5:1 on both the admin background and the tinted highlight, this measures {surface}:1 and {tinted}:1. Try a darker shade.",
			i18n.A("surface", m[1]), i18n.A("tinted", m[2]))
		for _, f := range []struct{ href, id, label, msg string }{
			{"name", "name", "Admin name", maxLine(60)},
			{"logo", "logo", "Logo", escaped("Choose a PNG, JPEG or WebP image from the media library.")},
			{"accent", "accent", "Accent colour", tooLight},
			{"managed-text", "managed_text", "Managed by text", maxLine(80)},
			{"managed-url", "managed_url", "Managed by link", escaped("Use at most {max} characters.", i18n.A("max", "300"))},
		} {
			wantRaw(t, body, `id="`, f.id, `-error">`, f.msg, `</p>`)
			wantRaw(t, body, `<li><a href="#`, f.href, `">`, escaped(f.label), `: `, f.msg, `</a></li>`)
		}
		if p.a.deps.Site.(*fakeSite).brandWrites != 0 {
			t.Error("a refused save stored the brand")
		}
	})

	t.Run("422 accent and link", func(t *testing.T) {
		t.Parallel()
		p := brandingRig(t, true)
		f := brandForm(goodBrand)
		f.Set("accent", "blue")
		f.Set("managed_url", "ftp://x")
		body := p.do("POST", brandingURL, "owner-token", f, nil).Body.String()
		wantRaw(t, body, `id="accent-error">`, escaped("Enter a colour like #1f4e9a."), `</p>`)
		wantRaw(t, body, `id="managed_url-error">`, escaped("Enter a web address starting with https:// or http://."), `</p>`)

		f = brandForm(goodBrand)
		f.Set("managed_text", "")
		body = p.do("POST", brandingURL, "owner-token", f, nil).Body.String()
		wantRaw(t, body, `<li><a href="#managed-text">`, escaped("Managed by text"), `: `, escaped("Add the text the link should show."), `</a></li>`)
	})

	t.Run("400", func(t *testing.T) {
		t.Parallel()
		p := brandingRig(t, true)
		req := httptest.NewRequest("POST", brandingURL, strings.NewReader(`{"accent":"#123456"}`))
		req.AddCookie(&http.Cookie{Name: "hatamoto_session", Value: "owner-token"})
		p.addFetchMeta(req, "owner-token", nil)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		p.h.ServeHTTP(rec, req)
		if rec.Code != 400 {
			t.Fatalf("status %d", rec.Code)
		}
		wantRaw(t, rec.Body.String(), `<p class="hm-empty__code">400</p><h1 class="hm-empty__title">`, P("Bad request"), `</h1><p class="hm-muted">`, escaped("The form could not be read. Nothing was saved."), `</p>`)
	})

	t.Run("flashes", func(t *testing.T) {
		t.Parallel()
		p := brandingRig(t, true)
		rec := p.do("POST", brandingURL, "owner-token", brandForm(goodBrand), nil)
		if got := flashOfRedirect(t, p.a, rec); rec.Code != 303 || got != P("Branding saved.") {
			t.Errorf("save: %d %q", rec.Code, got)
		}
		rec = p.do("POST", brandingURL+"/reset", "owner-token", url.Values{}, nil)
		if got := flashOfRedirect(t, p.a, rec); rec.Code != 303 || got != P("Branding reset to the default.") {
			t.Errorf("reset: %d %q", rec.Code, got)
		}
	})

	t.Run("validateBranding", func(t *testing.T) {
		t.Parallel()
		tokens := readAdminTokens(t)
		if _, errs := validateBranding(allBad(), tokens, adminEnglish()); len(errs) != 5 || errs[0].Message != "Use at most 60 characters, without line breaks." {
			t.Errorf("English errors = %+v", errs)
		}
		_, errs := validateBranding(allBad(), tokens, pseudoL(t))
		if len(errs) != 5 || errs[0].Message != i18n.Format(P("Use at most {max} characters, without line breaks."), i18n.A("max", "60")) || errs[0].Label != P("Admin name") {
			t.Errorf("pseudo errors = %+v", errs)
		}
	})
}
