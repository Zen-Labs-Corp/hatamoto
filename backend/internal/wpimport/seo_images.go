package wpimport

import (
	"context"

	"hatamoto.dev/core/internal/seo"
	"hatamoto.dev/core/internal/siteconfig"
)

// seoImage is an SEO setting whose value is a file in the old site's media
// library: the default share image or the organization logo.
type seoImage struct {
	Key, Label string
	Raw        string // the old site's address of the file
}

// importSEOImages sets the SEO images from the files the media step imported
// (or copies them now when the library did not hold them). Like the other SEO
// settings, an empty site gets them, a site with content only lists them.
func (r *Runner) importSEOImages(ctx context.Context) {
	if len(r.seoImages) == 0 {
		return
	}
	res := r.res.SEO
	if res == nil {
		res = &SEOResult{Plugin: pluginKey(r.dump.Detect.SEOPlugin)}
		r.res.SEO = res
	}
	existing := r.state.Mode == ModeExisting
	for _, img := range r.seoImages {
		u := r.mediaURL(ctx, img.Raw)
		if u == "" {
			why := "the file could not be copied"
			if r.opts.SkipMedia {
				why = "files were not imported"
			}
			res.NotMapped = append(res.NotMapped, img.Label+": "+why+"; "+seoImageHint(img.Key))
			continue
		}
		switch img.Key {
		case "social.image":
			r.seoShareImage(ctx, res, img, u, existing)
		case "kg.logo":
			r.seoLogo(ctx, res, img, u, existing)
		}
	}
}

func seoImageHint(key string) string {
	if key == "kg.logo" {
		return "upload it in the site settings"
	}
	return "upload it in Settings > SEO"
}

// seoShareImage sets the default share image to the imported file u.
func (r *Runner) seoShareImage(ctx context.Context, res *SEOResult, img seoImage, u string, existing bool) {
	cur, err := r.d.SEO.Get(ctx)
	if err != nil {
		r.warn("SEO share image not imported: " + err.Error())
		return
	}
	if existing {
		if cur.Social.Image != u {
			res.Would = append(res.Would, SEORow{Key: img.Key, Label: img.Label, Current: cur.Social.Image, Value: u})
		}
		return
	}
	if !r.settingOpen(seoSettingKey(img.Key), img.Label+" (Settings > SEO)", cur.Social.Image, u) {
		return
	}
	next := cur.Clone()
	next.Social.Image = u
	for _, e := range next.Validate() {
		if e.Field == "social[image]" {
			res.NotMapped = append(res.NotMapped, img.Label+": "+e.Message)
			return
		}
	}
	if err := r.d.SEO.Merge(ctx, func(s *seo.Settings) { s.Social.Image = u }); err != nil {
		r.warn("SEO share image not imported: " + err.Error())
		return
	}
	r.settingSet(ctx, seoSettingKey(img.Key), u)
	res.Applied = append(res.Applied, SEORow{Key: img.Key, Label: img.Label, Value: u})
}

// seoLogo sets the site logo, which the organization graph prints, to the
// imported file u, only where the site has no logo yet.
func (r *Runner) seoLogo(ctx context.Context, res *SEOResult, img seoImage, u string, existing bool) {
	cur, err := r.d.Site.Get(ctx)
	if err != nil {
		r.warn("organization logo not imported: " + err.Error())
		return
	}
	if existing {
		if cur.LogoURL != u {
			res.Would = append(res.Would, SEORow{Key: img.Key, Label: img.Label, Current: cur.LogoURL, Value: u})
		}
		return
	}
	if !r.logoOpen(ctx, settingLogo, "Logo (Settings > General)", cur.LogoURL, u) {
		return
	}
	if _, err := r.d.Site.Update(ctx, siteconfig.UpdateInput{LogoURL: &u}); err != nil {
		res.NotMapped = append(res.NotMapped, img.Label+": "+err.Error())
		return
	}
	r.settingSet(ctx, settingLogo, u)
	res.Applied = append(res.Applied, SEORow{Key: img.Key, Label: img.Label, Value: u})
}
