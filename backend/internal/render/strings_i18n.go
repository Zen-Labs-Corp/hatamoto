package render

import "hatamoto.dev/core/internal/i18n"

// Public core strings of the gallery lightbox, the form island and the default
// theme's hm.js, declared for the catalog (hatamoto i18n extract). The lightbox,
// the form island and hm.js read these through data-* attributes on their own
// script tag, and keep the English text as their fallback.
var (
	idGalleryImageOf  = i18n.M("core.gallery.image_of", "Image {n} of {m}")
	idGalleryViewer   = i18n.M("core.gallery.viewer", "Image viewer")
	idGalleryClose    = i18n.M("core.gallery.close", "Close")
	idGalleryPrevious = i18n.M("core.gallery.previous", "Previous")
	idGalleryNext     = i18n.M("core.gallery.next", "Next")
	idFormSent        = i18n.M("core.form.sent", "Thank you, your message has been sent.")
)

// Read by the default theme's partials/scripts.html (trData).
var (
	_ = i18n.M("core.form.not_accepted", "Your message could not be accepted.")
	_ = i18n.M("core.form.captcha_retry", "The spam check could not be completed. Please try again.")
	_ = i18n.M("core.theme.mode_light", "Switch to light mode")
)
