package admin

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/admin/a11y"
)

var pickerHeaders = map[string]string{"HX-Request": "true", "HX-Target": "hm-media-picker-body"}

func TestMediaPickerDocumentTypeListsOnlyPDFs(t *testing.T) {
	t.Parallel()
	c := newContentRig(t)
	for i := 0; i < pickerPerPage; i++ { // enough PDFs for a second page
		m := c.media.add(300+i, "report-"+string(rune('a'+i))+".pdf", "application/pdf", "")
		m.Variants = nil // a stored PDF has no preview
	}

	body := c.do("GET", "/admin/media/picker?type=document", "owner-token", nil, pickerHeaders).Body.String()
	has(t, body, "report-a.pdf", `data-hm-pick="/media/x/file-300.png"`, "Search documents", `name="type" value="document"`,
		"application/pdf", "PDF, up to 10 MB each.", "type=document", "PDF")
	lacks(t, body, "team.png", "logo.png", "Search images", "image/png")
	if !strings.Contains(body, "/media/picker?page=2&amp;type=document") {
		t.Errorf("paging link lost the type:\n%s", body)
	}
	if issues := a11y.Check(body, a11y.Options{}); len(issues) > 0 {
		t.Errorf("document picker a11y: %v", issues)
	}

	body = c.do("GET", "/admin/media/picker?type=document&q=nothing-like-it", "owner-token", nil, pickerHeaders).Body.String()
	has(t, body, "No documents match")
}

func TestMediaPickerDefaultTypeIsImagesAndUntyped(t *testing.T) {
	t.Parallel()
	c := newContentRig(t)
	for _, u := range []string{"/admin/media/picker", "/admin/media/picker?type=image", "/admin/media/picker?type=bogus"} {
		body := c.do("GET", u, "owner-token", nil, pickerHeaders).Body.String()
		has(t, body, "team.png", "Search images")
		lacks(t, body, "brochure.pdf", "type=document", `name="type"`)
	}
}

func TestMediaPickerUploadKeepsDocumentType(t *testing.T) {
	t.Parallel()
	c := newContentRig(t)
	body := c.do("GET", "/admin/media/picker?type=document", "owner-token", nil, pickerHeaders).Body.String()
	has(t, body, `hx-post="/admin/media/upload?picker=1&amp;type=document"`)
}

func TestMediaPickerAudioListsOnlyAudio(t *testing.T) {
	t.Parallel()
	c := newContentRig(t)
	c.media.add(400, "episode.mp3", "audio/mpeg", "")
	c.media.add(401, "voice.m4a", "video/mp4", "")
	c.media.add(402, "clip.mp4", "video/mp4", "")

	body := c.do("GET", "/admin/media/picker?type=audio", "owner-token", nil, pickerHeaders).Body.String()
	has(t, body, "episode.mp3", "voice.m4a", "Search audio", `name="type" value="audio"`,
		`data-hm-pick-size="2048"`, `data-hm-pick-mime="audio/mpeg"`, `data-hm-pick-name="episode.mp3"`,
		"audio/mpeg,audio/mp4,audio/ogg,audio/wav", "MP3, M4A, OGG or WAV, up to 300 MB each.", `/media/upload?picker=1&amp;type=audio`)
	lacks(t, body, "team.png", "brochure.pdf", "clip.mp4", "Search images")
	if issues := a11y.Check(body, a11y.Options{}); len(issues) > 0 {
		t.Errorf("audio picker a11y: %v", issues)
	}

	body = c.do("GET", "/admin/media/picker?type=audio&q=nothing-like-it", "owner-token", nil, pickerHeaders).Body.String()
	has(t, body, "No audio files match")
}

func TestMediaPickerImageTypeListsAVIFSkipsHEIF(t *testing.T) {
	t.Parallel()
	c := newContentRig(t)
	c.media.add(500, "IMG_0412.heic", "image/heic", "")
	c.media.add(501, "scan.heif", "image/heif", "")
	c.media.add(502, "old.avif", "image/avif", "")

	body := c.do("GET", "/admin/media/picker?type=image", "owner-token", nil, pickerHeaders).Body.String()
	has(t, body, "team.png", "old.avif")
	lacks(t, body, "IMG_0412.heic", "scan.heif")
}

func TestMediaDropzonesAcceptAVIF(t *testing.T) {
	t.Parallel()
	c := newContentRig(t)

	picker := c.do("GET", "/admin/media/picker?type=image", "owner-token", nil, pickerHeaders).Body.String()
	has(t, picker, "image/avif,.avif", "WebP, AVIF or SVG, up to")

	library := c.do("GET", "/admin/media", "owner-token", nil, nil).Body.String()
	has(t, library, "image/avif,.avif", "WebP, AVIF, HEIC, SVG, PDF")
}
