package wpimport

import (
	"strconv"
	"strings"
	"testing"
)

// Spectra 2.20 blocks as the block editor of WordPress 7.2 saved them: the FAQ
// items, the image gallery, the map and the post list are comments with their
// settings and no HTML; the button keeps its HTML.
var spectraRawBody = `<!-- wp:paragraph -->
<p>What a day in the workshop looks like.</p>
<!-- /wp:paragraph -->

<!-- wp:uagb/image-gallery {"block_id":"e9c283f5","classMigrate":true,"readyToRender":true,"mediaGallery":[{"id":40,"url":"http://old.example.test/wp-content/uploads/2026/12/gallery-chain.jpg","alt":"A clean chain","caption":"Chain day","sizes":{"full":{"url":"http://old.example.test/wp-content/uploads/2026/12/gallery-chain.jpg"}}},{"id":39,"url":"http://old.example.test/wp-content/uploads/2026/12/gallery-brakes.jpg","alt":"New brake pads","caption":""}],"mediaIDs":[40,39]} /-->

<!-- wp:uagb/faq {"block_id":"fa39bf63","layout":"grid"} -->
<div class="wp-block-uagb-faq uagb-faq__outer-wrap uagb-block-fa39bf63 uagb-faq-layout-grid" data-faqtoggle="true" role="tablist"><!-- wp:uagb/faq-child {"block_id":"2e32d2e6","question":"` + wpAttr("Do you fix <strong>carbon</strong> frames?") + `","answer":"` + wpAttr(`We check them. See <a href="http://old.example.test/contact/">contact</a>.`) + `"} /-->

<!-- wp:uagb/faq-child {"block_id":"0ac4e80d","question":"Do I need to book?","answer":"Not for punctures."} /--></div>
<!-- /wp:uagb/faq -->

<!-- wp:uagb/google-map {"block_id":"f3e125eb","address":"40 Harbour Street"} /-->

<!-- wp:uagb/buttons {"block_id":"e85fed4e"} -->
<div class="wp-block-uagb-buttons uagb-buttons__outer-wrap"><div class="uagb-buttons__wrap uagb-buttons-layout-wrap "><!-- wp:uagb/buttons-child {"block_id":"7b1f245f","label":"Book a service","link":"http://old.example.test/contact/"} -->
<div class="wp-block-uagb-buttons-child uagb-buttons__outer-wrap wp-block-button"><div class="uagb-button__wrapper"><a class="uagb-buttons-repeater wp-block-button__link" href="http://old.example.test/contact/"><div class="uagb-button__link">Book a service</div></a></div></div>
<!-- /wp:uagb/buttons-child --></div></div>
<!-- /wp:uagb/buttons -->

<!-- wp:uagb/post-grid {"btnBorderStyle":"none","block_id":"96e0ff94","postsToShow":2} /-->

<!-- wp:uagb/icon {"block_id":"aa11"} /-->`

// wpAttr escapes text for a string of block attributes as WordPress writes
// them (serialize_block_attributes): <, >, & and the double quote as \u
// escapes.
func wpAttr(s string) string {
	u := func(r rune) string { return "\x5cu00" + strings.ToLower(strconv.FormatInt(int64(r), 16)) }
	return strings.NewReplacer("<", u('<'), ">", u('>'), "&", u('&'), `"`, u('"')).Replace(s)
}

// From an export file the FAQ keeps every question and answer and the gallery
// its pictures, rebuilt from their settings; the map and the post list are
// named, and the page is listed for review. On main the FAQ, the gallery, the
// map and the list were gone and nothing said so.
func TestConvertRebuildsSpectraBlocksFromExport(t *testing.T) {
	c := Convert(spectraRawBody, true)
	for _, want := range []string{
		`<span class="uagb-question">Do you fix <strong>carbon</strong> frames?</span>`,
		`<div class="uagb-faq-content"><p>We check them. See <a href="http://old.example.test/contact/">contact</a>.</p></div>`,
		`<span class="uagb-question">Do I need to book?</span>`, `<p>Not for punctures.</p>`,
		`<figure class="wp-block-gallery has-nested-images columns-3 is-cropped"><figure class="wp-block-image"><img src="http://old.example.test/wp-content/uploads/2026/12/gallery-chain.jpg" alt="A clean chain"/><figcaption class="wp-element-caption">Chain day</figcaption></figure>`,
		`<img src="http://old.example.test/wp-content/uploads/2026/12/gallery-brakes.jpg" alt="New brake pads"/>`,
		`<div class="uagb-button__link">Book a service</div>`,
	} {
		if !strings.Contains(c.HTML, want) {
			t.Errorf("missing %s in:\n%s", want, c.HTML)
		}
	}
	if n := strings.Count(c.HTML, "Book a service"); n != 1 {
		t.Errorf("button with HTML rebuilt again: %d copies", n)
	}
	if got := countedList(c.Rebuilt); got != "Spectra FAQ item x2, Spectra image gallery" {
		t.Errorf("Rebuilt = %q", got)
	}
	if got := countedList(c.NotRebuilt); got != "Spectra Google map of 40 Harbour Street, Spectra post grid" {
		t.Errorf("NotRebuilt = %q", got)
	}

	d := &Dump{RawBodies: true, Items: []Item{{ID: "110", Type: "page", Status: "publish", Title: "Workshop days", Content: spectraRawBody}}}
	rep := Scan(d, "test")
	if len(rep.LowFidelity) != 1 {
		t.Fatalf("scan notes = %+v", rep.LowFidelity)
	}
	for _, want := range []string{"missing from the export file, add again by hand: Spectra Google map of 40 Harbour Street, Spectra post grid",
		"rebuilt from their saved settings, check the look: Spectra FAQ item x2, Spectra image gallery"} {
		if !strings.Contains(rep.LowFidelity[0].Reason, want) {
			t.Errorf("scan reason %q lacks %q", rep.LowFidelity[0].Reason, want)
		}
	}
}

// A button saved without HTML (older Spectra) is rebuilt from its label and link.
func TestConvertRebuildsVoidSpectraButton(t *testing.T) {
	c := Convert(`<!-- wp:uagb/buttons-child {"label":"Call us","link":"tel:0355500199"} /-->`, true)
	if !strings.Contains(c.HTML, `<a class="wp-block-button__link wp-element-button" href="tel:0355500199">Call us</a>`) {
		t.Errorf("button not rebuilt: %s", c.HTML)
	}
}
