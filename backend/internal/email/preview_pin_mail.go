package email

import (
	"context"
	"fmt"
	"strings"
)

// maxPinExcerpt caps the visitor's comment shown in the mail, in runes.
const maxPinExcerpt = 200

// PreviewPinsData fills preview_pins.html. URL is the admin comments page of
// the preview site (no token in it). Page and Excerpt are visitor-typed or
// visitor-controlled and are cleaned before use.
type PreviewPinsData struct {
	SiteName    string
	PreviewName string
	Count       int
	Page        string
	Excerpt     string
	URL         string
}

// previewPinsView is what the template shows.
type previewPinsView struct {
	Heading, Lead, Excerpt, URL, Button string
}

// SendPreviewPins tells the creator of a preview site that visitors pinned
// comments on it. It is a no-op when the service is unconfigured, like every
// send. The visitor's address is never part of the mail.
func (s *Service) SendPreviewPins(ctx context.Context, to string, d PreviewPinsData) error {
	site, preview := notifyText(d.SiteName), notifyText(d.PreviewName)
	page := strings.TrimSpace(notifyText(d.Page))
	excerpt := strings.TrimSpace(notifyText(d.Excerpt))
	if r := []rune(excerpt); len(r) > maxPinExcerpt {
		excerpt = strings.TrimSpace(string(r[:maxPinExcerpt])) + "…"
	}
	v := previewPinsView{Excerpt: excerpt, URL: d.URL, Button: "Open the comments"}
	var subject string
	if d.Count > 1 {
		subject = fmt.Sprintf("%d new comments on %s", d.Count, preview)
		v.Heading = fmt.Sprintf("%d new comments on your preview", d.Count)
		v.Lead = fmt.Sprintf("Visitors pinned %d new comments on the preview %s of %s.", d.Count, preview, site)
	} else {
		subject = "New comment on " + preview
		v.Heading = "New comment on your preview"
		v.Lead = fmt.Sprintf("A visitor pinned a new comment on the preview %s of %s.", preview, site)
	}
	if page != "" {
		v.Lead += " First page: " + page + "."
	}
	html, err := s.render("preview_pins.html", v)
	if err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString(v.Lead + "\n")
	if excerpt != "" {
		fmt.Fprintf(&b, "\n%s\n", excerpt)
	}
	fmt.Fprintf(&b, "\n%s\n", d.URL)
	return s.sendAuth(ctx, KindPreviewPins, to, site, headerOr(subject, "New comments on your preview"), html, b.String())
}
