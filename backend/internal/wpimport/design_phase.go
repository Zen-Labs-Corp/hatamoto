package wpimport

import (
	"context"
	"net/url"
	"strings"
	"time"

	"hatamoto.dev/core/internal/designprofile"
	"hatamoto.dev/core/internal/siteconfig"
)

const (
	designLiveTimeout = 10 * time.Second
	designHomeMax     = 2 << 20
	designSheetMax    = 1 << 20
	designNotesMax    = 12
)

// importDesign works out the look of the old site and stores it on the result. Global
// styles win over what the markup and stylesheets say, and those win over the defaults
// of a known theme. Nothing here is fatal: whatever could not be read becomes a note.
func (r *Runner) importDesign(ctx context.Context) error {
	res := &DesignResult{}
	notes := func(n ...string) {
		for _, s := range n {
			if len(res.Notes) < designNotesMax {
				res.Notes = append(res.Notes, s)
			}
		}
	}
	in := r.dump.Design
	var p designprofile.Profile
	var src []string
	// A classic theme answers the global styles route with the core defaults of
	// WordPress, not with its own look, so only a block theme is trusted here.
	if in != nil && in.BlockTheme && len(in.GlobalStyles) > 0 {
		gp, n, err := ProfileFromGlobalStyles(in.GlobalStyles, in.UserStyles)
		if err != nil {
			notes("the theme's global styles could not be read")
		} else {
			p = gp
			src = append(src, "global-styles")
		}
		notes(n...)
	}
	if in != nil && in.ElementorKit != "" {
		kp, n, err := ProfileFromElementorKit(in.ElementorKit)
		if err != nil {
			notes("the Elementor kit could not be read")
		} else {
			p.Fill(kp)
			src = append(src, "elementor")
		}
		notes(n...)
	}

	var pg StaticPage
	var css []string
	if !r.opts.NoDesignLive {
		var n []string
		pg, css, n = r.readDesignLive(ctx)
		notes(n...)
	}
	if in != nil {
		pg.ThemeSlug = firstNonEmpty(in.ThemeSlug, pg.ThemeSlug)
		if in.ThemeTemplate != "" && in.ThemeTemplate != in.ThemeSlug {
			pg.ThemeTemplate = in.ThemeTemplate
		}
	}
	if len(r.dump.DiviParts) > 0 {
		pg.diviNote = "" // the file has them: importDiviParts says what became of each
	}
	sp, n := ProfileFromStatic(pg, css)
	if sp.Colors != (designprofile.Colors{}) || sp.Header != "" || len(css) > 0 {
		src = append(src, "static")
	}
	var presetNote string
	for _, s := range n {
		if strings.HasPrefix(s, designPresetNote) {
			presetNote = s
		} else {
			notes(s)
		}
	}
	p.Fill(sp)
	if presetNote != "" {
		src = append(src, "preset")
		notes(presetNote)
	}
	if in != nil && in.ThemeName != "" {
		p.Theme = capRunes(stripControls(in.ThemeName), fontNameMax)
	}
	p.SiteType = r.siteType()

	bare := p
	bare.Theme, bare.ThemeSlug, bare.SiteType = "", "", ""
	if bare.Empty() {
		return ctx.Err()
	}
	res.Profile, res.Source = p, strings.Join(src, "+")
	_, approx := designprofile.Map(p)
	notes(approx...)
	r.importLogoIcon(ctx, res, in, pg)
	r.res.Design = res
	return ctx.Err()
}

// siteType is "blog" when the source has at least as many published posts as pages.
func (r *Runner) siteType() string {
	posts, pages := 0, 0
	for _, it := range r.dump.Items {
		if it.Status != wpPublish {
			continue
		}
		switch it.Type {
		case "post":
			posts++
		case "page":
			pages++
		}
	}
	if posts > 0 && posts >= pages {
		return "blog"
	}
	return "business"
}

// readDesignLive reads the homepage and up to four of its same-origin stylesheets with
// a dedicated small-budget client. AllowPrivate comes from the run's options only.
func (r *Runner) readDesignLive(ctx context.Context) (StaticPage, []string, []string) {
	c, err := NewClient(ClientOptions{URL: r.client.Base.String(), AllowPrivate: r.opts.AllowPrivate,
		MaxRetries: 1, Timeout: designLiveTimeout, MaxTotalBytes: 8 << 20})
	if err != nil {
		return StaticPage{}, nil, []string{"the old site's look was not read: " + err.Error()}
	}
	var notes []string
	fetch := func(u string, max int64) ([]byte, *url.URL) {
		pu, err := url.Parse(u)
		if err != nil || !sameOrigin(pu, c.Base) {
			return nil, nil
		}
		body, _, final, err := c.doFinal(ctx, u, max)
		if err != nil {
			notes = append(notes, "could not read a page of the old site for its look")
			return nil, nil
		}
		if !sameOrigin(final, c.Base) {
			notes = append(notes, "a page of the old site moved to another site and was skipped")
			return nil, nil
		}
		return body, final
	}
	body, final := fetch(c.Base.String()+"/", designHomeMax)
	if body == nil {
		return StaticPage{}, nil, notes
	}
	pg := ParseHomepage(body, final)
	var css []string
	for _, sheet := range pg.Stylesheets {
		b, _ := fetch(sheet, designSheetMax)
		css = append(css, string(b))
	}
	return pg, css, notes
}

// importLogoIcon copies the logo and site icon into the core site settings, only on an
// empty site and only where no value is set yet (the old site's file never replaces one).
func (r *Runner) importLogoIcon(ctx context.Context, res *DesignResult, in *DesignInput, pg StaticPage) {
	logo, icon := pg.LogoURL, pg.IconURL
	var logoMime, iconMime string
	if in != nil {
		logo, logoMime = firstNonEmpty(in.LogoURL, logo), in.LogoMime
		icon, iconMime = firstNonEmpty(in.IconURL, icon), in.IconMime
	}
	res.Logo = r.copyBrandImage(ctx, res, "logo", logo, logoMime, func(c *siteconfig.Config) string { return c.LogoURL },
		func(u string) siteconfig.UpdateInput { return siteconfig.UpdateInput{LogoURL: &u} })
	res.Icon = r.copyBrandImage(ctx, res, "icon", icon, iconMime, func(c *siteconfig.Config) string { return c.FaviconURL },
		func(u string) siteconfig.UpdateInput { return siteconfig.UpdateInput{FaviconURL: &u} })
}

// brandSetting is the setting key and admin name of the logo or the site icon.
func brandSetting(what string) (key, name string) {
	if what == "icon" {
		return "site.icon", "Favicon (Settings > General)"
	}
	return settingLogo, "Logo (Settings > General)"
}

// copyBrandImage returns the status of one image: "imported", "kept" or "not found".
func (r *Runner) copyBrandImage(ctx context.Context, res *DesignResult, what, raw, mime string,
	current func(*siteconfig.Config) string, update func(string) siteconfig.UpdateInput) string {
	if raw == "" {
		return "not found"
	}
	if r.opts.SkipMedia {
		res.Notes = append(res.Notes, "files are not imported: the "+what+" was not copied")
		return "not found"
	}
	if r.state.Mode == ModeExisting {
		return "kept"
	}
	if cfg, err := r.d.Site.Get(ctx); err != nil || current(cfg) != "" {
		return "kept"
	}
	key, name := brandSetting(what)
	if was, ok := r.settingPrints[key]; ok && was != settingPrint("") {
		// Set by an earlier run and removed here since: not put back.
		r.res.KeptSettings = append(r.res.KeptSettings, KeptSetting{Name: name, Here: settingShown(""), WordPress: settingShown(raw)})
		return "kept"
	}
	m, _, _, err := r.download(ctx, raw, mime, what)
	if err != nil || m.PublicURL == nil {
		res.Notes = append(res.Notes, "the "+what+" could not be copied")
		return "not found"
	}
	if _, err := r.d.Site.Update(ctx, update(*m.PublicURL)); err != nil {
		res.Notes = append(res.Notes, "the "+what+" could not be saved")
		return "not found"
	}
	r.settingSet(ctx, key, *m.PublicURL)
	return "imported"
}
