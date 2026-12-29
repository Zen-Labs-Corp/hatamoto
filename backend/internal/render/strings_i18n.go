package render

import "hatamoto.dev/core/internal/i18n"

// Public core strings of the gallery lightbox, the form island, the form
// widget, the video, PDF, menu, breadcrumb and pager labels, the contact
// labels, the 404 title and the default theme's hm.js,
// declared for the catalog (hatamoto i18n extract). The lightbox,
// the form island and hm.js read these through data-* attributes on their own
// script tag, and keep the English text as their fallback.
var (
	idGalleryImageOf  = i18n.M("core.gallery.image_of", "Image {n} of {m}")
	idGalleryViewer   = i18n.M("core.gallery.viewer", "Image viewer")
	idGalleryClose    = i18n.M("core.gallery.close", "Close")
	idGalleryPrevious = i18n.M("core.gallery.previous", "Previous")
	idGalleryNext     = i18n.M("core.gallery.next", "Next")
	idFormSent        = i18n.M("core.form.sent", "Thank you, your message has been sent.")

	idFormSend         = i18n.M("core.form.send", "Send")
	idFormFailed       = i18n.M("core.form.failed", "Sorry, your message could not be sent. Please check the form and try again.")
	idFormHoneypot     = i18n.M("core.form.honeypot", "Leave this empty")
	idFormSelect       = i18n.M("core.form.select", "Select…")
	idFormRequiredMark = i18n.M("core.form.required_mark", "required")

	idContactCall     = i18n.M("core.contact.call", "Call us")
	idContactSMS      = i18n.M("core.contact.sms", "Send a text")
	idContactEmail    = i18n.M("core.contact.email", "Send an email")
	idContactWhatsApp = i18n.M("core.contact.whatsapp", "Chat on WhatsApp")

	idPageNotFound = i18n.M("core.page.not_found", "Page not found")
)

var (
	idVideoTitle       = i18n.M("core.video.title", "Video")
	idVideoPlay        = i18n.M("core.video.play", "Play video: {title}")
	idPDFDownload      = i18n.M("core.pdf.download", "Download PDF")
	idPDFDownloadNamed = i18n.M("core.pdf.download_named", "Download PDF: {title}")
	idPDFDocument      = i18n.M("core.pdf.document", "PDF document")
	idPDFCantSee       = i18n.M("core.pdf.cant_see", "Can't see it?")
	idMenuLabel        = i18n.M("core.menu.label", "Menu")
	idBreadcrumbsLabel = i18n.M("core.breadcrumbs.label", "Breadcrumb")
	idPagerLabel       = i18n.M("core.pager.label", "Pagination")
	idPagerPrevious    = i18n.M("core.pager.previous", "Previous")
	idPagerNext        = i18n.M("core.pager.next", "Next")
	idPagerPage        = i18n.M("core.pager.page", "Page {n}")
	idPagerCurrent     = i18n.M("core.pager.current", "Page {n}, current page")
)

// Read by the default theme's partials/scripts.html (trData).
var (
	_ = i18n.M("core.form.not_accepted", "Your message could not be accepted.")
	_ = i18n.M("core.form.captcha_retry", "The spam check could not be completed. Please try again.")
	_ = i18n.M("core.theme.mode_light", "Switch to light mode")
)
