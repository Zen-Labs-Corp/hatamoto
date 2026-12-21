package wpimport

import (
	"cmp"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"hatamoto.dev/core/internal/media"
)

// An export file holds a classic [gallery] as the shortcode the owner's Add
// Media button wrote, and the pictures only as the attachment items of the
// file. The conversion removed the shortcode, so the gallery and its pictures
// were lost ("shortcodes removed: gallery"). WordPress builds the gallery when
// it shows the page; galleries rebuilds it the same way from the attachments:
//   - ids="40,39,41" (or the older include=) in that order;
//   - otherwise the images attached to the post (id= names another post),
//     ordered by menu order, then id, less exclude=; orderby and order are
//     followed for ID, title and date.
// Only images are shown, as WordPress does. Each picture links to its file:
// link="none" leaves the link out, and the default, the attachment page, also
// goes to the file, where WordPress 6.4 and later sends that page.

var galleryRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`\[gallery((?:\s[^\[\]]*)?)\]`) })

// WithPost names the WordPress post a body belongs to: a [gallery] without
// ids shows the images attached to it.
func WithPost(id string) ConvertOption {
	return func(o *convertOpts) { o.post = id }
}

// galleries replaces each [gallery] of a raw body with a block gallery of its
// pictures. A gallery none of whose pictures is in the file stays for the
// shortcode pass, which removes and reports it.
func galleries(s string, o *convertOpts, res *Converted) string {
	return galleryRe().ReplaceAllStringFunc(s, func(m string) string {
		a := vcAttrs(galleryRe().FindStringSubmatch(m)[1])
		pics, missing := galleryPictures(a, o)
		for _, id := range missing {
			res.GalleryMissing = appendUnique(res.GalleryMissing, id)
		}
		if len(pics) == 0 {
			return m
		}
		cols := 3
		if n, err := strconv.Atoi(strings.TrimSpace(a["columns"])); err == nil && n >= 1 && n <= 9 {
			cols = n
		}
		var b strings.Builder
		b.WriteString(`<figure class="wp-block-gallery has-nested-images columns-` + strconv.Itoa(cols) + ` is-cropped">`)
		for _, p := range pics {
			link := p.URL
			if strings.EqualFold(strings.TrimSpace(a["link"]), "none") {
				link = ""
			}
			b.WriteString(imageHTML(p.URL, p.Alt, link, false, p.Caption, "", ""))
		}
		b.WriteString("</figure>")
		res.ShortcodesConverted = append(res.ShortcodesConverted, "gallery")
		// On its own: autop leaves a block alone only at the start of a chunk.
		return "\n\n" + b.String() + "\n\n"
	})
}

// galleryPictures is the images of one gallery in WordPress's order, and the
// ids it names that the file does not hold.
func galleryPictures(a map[string]string, o *convertOpts) (pics []Media, missing []string) {
	ids := idList(firstNonEmpty(a["ids"], a["include"]))
	if len(ids) > 0 {
		for _, id := range ids {
			m, ok := o.media[id]
			switch {
			case !ok:
				missing = append(missing, id)
			case isImageFile(m.URL):
				pics = append(pics, m)
			}
		}
		return sortGallery(pics, a, true), missing
	}
	parent := firstNonEmpty(strings.TrimSpace(a["id"]), o.post)
	if parent == "" {
		return nil, nil
	}
	skip := map[string]bool{}
	for _, id := range idList(a["exclude"]) {
		skip[id] = true
	}
	for _, m := range o.media {
		if m.Parent == parent && !skip[m.ID] && isImageFile(m.URL) {
			pics = append(pics, m)
		}
	}
	// The library is a map: put the pictures in WordPress's default order
	// first, so an order the gallery leaves open ("rand") is a stable one.
	slices.SortFunc(pics, menuOrder)
	return sortGallery(pics, a, false), nil
}

// sortGallery orders the pictures as WordPress does: the ids as listed
// (post__in) when they were given, else menu order then id; an orderby of ID,
// title or date, and order DESC, are followed. A random order stays as it is.
func sortGallery(pics []Media, a map[string]string, listed bool) []Media {
	by := strings.ToLower(strings.TrimSpace(a["orderby"]))
	switch by {
	case "id":
		slices.SortStableFunc(pics, func(x, y Media) int { return cmp.Compare(mediaNum(x.ID), mediaNum(y.ID)) })
	case "title":
		slices.SortStableFunc(pics, func(x, y Media) int { return cmp.Compare(x.Title, y.Title) })
	case "date":
		slices.SortStableFunc(pics, func(x, y Media) int { return x.Date.Compare(y.Date) })
	case "rand", "post__in":
	case "":
		if !listed {
			slices.SortStableFunc(pics, menuOrder)
		}
	default: // "menu_order ID", WordPress's own default
		slices.SortStableFunc(pics, menuOrder)
	}
	listedOrder := by == "post__in" || by == "rand" || listed && by == ""
	if strings.EqualFold(strings.TrimSpace(a["order"]), "desc") && !listedOrder {
		slices.Reverse(pics)
	}
	return pics
}

// menuOrder is WordPress's default order of attachments: menu order, then id.
func menuOrder(x, y Media) int {
	return cmp.Or(cmp.Compare(x.MenuOrder, y.MenuOrder), cmp.Compare(mediaNum(x.ID), mediaNum(y.ID)))
}

func mediaNum(id string) int { n, _ := strconv.Atoi(id); return n }

// idList splits "40, 39,41" into ids, leaving out anything that is not a number.
func idList(s string) []string {
	var out []string
	for _, f := range strings.Split(s, ",") {
		if f = strings.TrimSpace(f); f != "" {
			if _, err := strconv.Atoi(f); err == nil {
				out = append(out, f)
			}
		}
	}
	return out
}

// isImageFile reports whether a file's name is that of an image the media
// library takes. An export file carries no mime type for its attachments.
func isImageFile(u string) bool {
	if i := strings.IndexAny(u, "?#"); i >= 0 {
		u = u[:i]
	}
	return strings.HasPrefix(media.MIMEForExtension(path.Ext(u)), "image/")
}
