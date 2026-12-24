package wpimport

import (
	"bufio"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// WXR limits.
const (
	DefaultWXRMaxBytes = 512 << 20
	DefaultMaxItems    = 50000
	// MaxWXRDepth is how deep elements may nest. A real export is five or six
	// levels deep; encoding/xml keeps every open element on a stack with no
	// limit of its own, so a crafted file would otherwise cost memory far
	// beyond its size.
	MaxWXRDepth = 64
	// DefaultMaxWXRElements bounds the total number of elements read.
	DefaultMaxWXRElements = 20_000_000
)

// ErrTooComplex is returned when an export nests too deeply or has too many elements.
var ErrTooComplex = errors.New("export is too deeply nested or has too many elements")

// ErrTooLarge is returned when an upload goes over the size cap.
var ErrTooLarge = errors.New("export file is over the size limit")

// WXROptions configures ParseWXR.
type WXROptions struct {
	MaxBytes int64 // 0: DefaultWXRMaxBytes
	MaxItems int   // 0: DefaultMaxItems
	// MaxElements caps the elements of the whole file (0: DefaultMaxWXRElements).
	MaxElements int
}

// wxrDecoder is an xml.Decoder that fails on deep nesting and on too many
// elements. Every token of the file passes through Token or decode.
type wxrDecoder struct {
	*xml.Decoder
	depth, elems, maxElems int
}

func (d *wxrDecoder) Token() (xml.Token, error) {
	tok, err := d.Decoder.Token()
	if err != nil {
		return tok, err
	}
	switch tok.(type) {
	case xml.StartElement:
		d.depth++
		d.elems++
		if d.depth > MaxWXRDepth {
			return nil, fmt.Errorf("%w: elements nest more than %d levels deep", ErrTooComplex, MaxWXRDepth)
		}
		if d.elems > d.maxElems {
			return nil, fmt.Errorf("%w: more than %d elements", ErrTooComplex, d.maxElems)
		}
	case xml.EndElement:
		d.depth--
	}
	return tok, nil
}

// decode reads the character data of start (already returned by Token) into
// *v, skipping child elements, like DecodeElement into a string. It reads
// through Token so nesting inside the element is bounded too: DecodeElement
// skips children without any depth limit.
func (d *wxrDecoder) decode(v *string, start xml.StartElement) error {
	var b strings.Builder
	level := 1
	for level > 0 {
		tok, err := d.Token()
		if err != nil {
			return err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			level++
		case xml.CharData:
			if level == 1 {
				b.Write(t)
			}
		case xml.EndElement:
			level--
		}
	}
	*v = b.String()
	return nil
}

// capReader fails with ErrTooLarge instead of truncating silently.
type capReader struct {
	r io.Reader
	n int64
}

func (c *capReader) Read(p []byte) (int, error) {
	if c.n <= 0 {
		return 0, ErrTooLarge
	}
	if int64(len(p)) > c.n {
		p = p[:c.n]
	}
	n, err := c.r.Read(p)
	c.n -= int64(n)
	return n, err
}

// xmlCharFilter drops the control characters XML 1.0 does not allow (every
// byte below 0x20 but tab, newline and carriage return). WordPress exports
// them as they were typed or pasted (a vertical tab from a word processor),
// and the XML decoder stops at the first one even when it is not strict. The
// bytes are single-byte UTF-8 and never part of a longer character, so they
// are removed byte by byte.
type xmlCharFilter struct{ r io.Reader }

func (f *xmlCharFilter) Read(p []byte) (int, error) {
	for {
		n, err := f.r.Read(p)
		k := 0
		for _, b := range p[:n] {
			if b >= 0x20 || b == '\t' || b == '\n' || b == '\r' {
				p[k] = b
				k++
			}
		}
		if k > 0 || err != nil || n == 0 {
			return k, err
		}
	}
}

// wxrError is the error of a WXR that cannot be read; item names the item it
// stopped in, when there is one, so the owner knows which post to fix.
func wxrError(err error, o WXROptions, item string) error {
	if errors.Is(err, ErrTooComplex) {
		return err
	}
	if errors.Is(err, ErrTooLarge) {
		return fmt.Errorf("%w (%d MB): split the export or raise the limit", ErrTooLarge, o.MaxBytes>>20)
	}
	if se, ok := errors.AsType[*xml.SyntaxError](err); ok && strings.Contains(se.Msg, "unexpected EOF") {
		if item != "" {
			item = " in the middle of " + item
		}
		return fmt.Errorf("the export file is cut short: it ends%s (line %d). The download or upload was interrupted: export and download it again", item, se.Line)
	}
	if item != "" {
		return fmt.Errorf("not a WordPress export (WXR): %s: %w", item, err)
	}
	return fmt.Errorf("not a WordPress export (WXR): %w", err)
}

// itemLabel names the n-th item of a WXR by what was read of it so far.
func itemLabel(n int, it wxrItem) string {
	s := fmt.Sprintf("item %d", n)
	if t := it.fields["title"]; t != "" {
		s += fmt.Sprintf(" %q", t)
	}
	if id := it.fields["post_id"]; id != "" {
		s += " (post id " + id + ")"
	}
	return s
}

type wxrItem struct {
	fields map[string]string
	terms  []TermRef
	names  []string // the names of terms, in the same order
	meta   map[string]string
	nav    string // nav_menu slug
	// comments are the flat wp:comment children; comment_author_url is dropped in buildFromWXR.
	comments []map[string]string
	oldSlugs []string // _wp_old_slug, one row per rename
}

// ParseWXR reads a WordPress export as a stream and returns the Dump. The file
// is never held as a whole, but the parsed items are kept until the Dump is
// built, so memory grows with the size of the content (at most MaxBytes).
func ParseWXR(r io.Reader, o WXROptions) (*Dump, error) {
	if o.MaxBytes <= 0 {
		o.MaxBytes = DefaultWXRMaxBytes
	}
	if o.MaxItems <= 0 {
		o.MaxItems = DefaultMaxItems
	}
	if o.MaxElements <= 0 {
		o.MaxElements = DefaultMaxWXRElements
	}
	br := bufio.NewReader(r)
	if head, _ := br.Peek(4); bytes.HasPrefix(head, []byte("PK\x03\x04")) || bytes.HasPrefix(head, []byte{0x1f, 0x8b}) {
		return nil, errors.New("this is a compressed file (ZIP or GZIP): unpack it first and choose the .xml file inside")
	}
	dec := &wxrDecoder{Decoder: xml.NewDecoder(&xmlCharFilter{r: &capReader{r: br, n: o.MaxBytes}}), maxElems: o.MaxElements}
	dec.Strict = false
	d := &Dump{RawBodies: true}
	var lang, home string
	termByID := map[string]TermRef{}
	var navNames = map[string]string{}
	var raw []wxrItem
	sawChannel, sawExport := false, false // sawExport: an element of WordPress's export format, which a feed has none of
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, wxrError(err, o, "")
		}
		st, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		sawExport = sawExport || st.Name.Space == "wp" || strings.Contains(st.Name.Space, "wordpress.org/export/")
		switch st.Name.Local {
		case "channel":
			sawChannel = true
		case "title":
			if d.Site.Title == "" {
				var v string
				_ = dec.decode(&v, st)
				d.Site.Title = html.UnescapeString(strings.TrimSpace(v))
			}
		case "description":
			if d.Site.Tagline == "" {
				var v string
				_ = dec.decode(&v, st)
				d.Site.Tagline = html.UnescapeString(strings.TrimSpace(v))
			}
		case "language":
			_ = dec.decode(&lang, st)
		case "base_site_url":
			var v string
			_ = dec.decode(&v, st)
			d.Site.URL = strings.TrimRight(strings.TrimSpace(v), "/")
		case "base_blog_url":
			_ = dec.decode(&home, st)
		case "author":
			f, err := flat(dec, st)
			if err != nil {
				return nil, err
			}
			if f["author_login"] != "" {
				d.Authors = append(d.Authors, Author{Key: f["author_login"], Slug: f["author_login"],
					Name: firstNonEmpty(f["author_display_name"], strings.TrimSpace(f["author_first_name"]+" "+f["author_last_name"]), f["author_login"])})
			}
		case "category", "tag", "term":
			f, err := flat(dec, st)
			if err != nil {
				return nil, err
			}
			t := wxrTerm(st.Name.Local, f)
			t.ID = f["term_id"]
			if t.Slug == "" {
				continue
			}
			if t.Taxonomy == "nav_menu" {
				navNames[t.Slug] = t.Name
				continue
			}
			if id := f["term_id"]; id != "" {
				termByID[id] = TermRef{t.Taxonomy, t.Slug}
			}
			if skipTaxonomy(t.Taxonomy) {
				// WordPress's own bookkeeping (wp_theme on block themes) and
				// Polylang's languages and translation groups: not content, and
				// the REST source never lists them. Items skip them the same way.
				continue
			}
			d.Terms = append(d.Terms, t)
		case "item":
			if len(raw) >= o.MaxItems {
				return nil, fmt.Errorf("export has more than %d items: split it or raise the limit", o.MaxItems)
			}
			it, err := readItem(dec, st)
			if err != nil {
				return nil, wxrError(err, o, itemLabel(len(raw)+1, it))
			}
			raw = append(raw, it)
		}
	}
	if !sawChannel {
		return nil, errors.New("not a WordPress export (WXR): no <channel> found")
	}
	if !sawExport && !slices.ContainsFunc(raw, func(it wxrItem) bool { return it.fields["post_type"] != "" }) {
		return nil, errors.New("this is an RSS feed, not a WordPress export: a feed holds only the newest posts. Make the export file in WordPress under Tools > Export")
	}
	d.Site.Language = lang
	// wp:base_blog_url is the exported site's address. wp:base_site_url is the
	// same on a single site, and the network's address on a multisite subsite:
	// links, media and the old sitemap belong to the subsite.
	if b := strings.TrimRight(strings.TrimSpace(home), "/"); b != "" && !strings.EqualFold(b, d.Site.URL) {
		d.Site.NetworkURL, d.Site.URL = d.Site.URL, b
	}
	// The links, posts page and type addresses start with the site address
	// (wp:base_blog_url).
	d.Site.HomePath = homePathOf(firstNonEmpty(strings.TrimSpace(home), d.Site.URL))
	buildFromWXR(d, raw, termByID, navNames)
	inferFrontPage(d, home)
	return d, nil
}

// inferFrontPage sets the static front page of a WXR export. A WXR carries no
// options (show_on_front, page_on_front), but WordPress gives the page shown on
// the front its home URL as permalink, so the one published page whose <link> is
// the home URL (wp:base_blog_url) is the front page. Nothing is set when no page,
// or more than one, links there, or when a REST source already said.
func inferFrontPage(d *Dump, home string) {
	if d.Site.ShowOnFront != "" {
		return
	}
	home = strings.TrimRight(strings.TrimSpace(home), "/")
	if home == "" {
		home = d.Site.URL
	}
	if home == "" {
		return
	}
	front := 0
	for _, it := range d.Items {
		if it.Type != "page" || it.Status != wpPublish || strings.TrimRight(it.Link, "/") != home {
			continue
		}
		id, err := strconv.Atoi(it.ID)
		if err != nil || front != 0 {
			return
		}
		front = id
	}
	if front != 0 {
		d.Site.ShowOnFront, d.Site.FrontPageID = "page", front
	}
}

func wxrTerm(kind string, f map[string]string) Term {
	switch kind {
	case "category":
		return Term{Taxonomy: "category", Slug: f["category_nicename"], Name: html.UnescapeString(f["cat_name"]), Description: f["category_description"], ParentSlug: f["category_parent"]}
	case "tag":
		return Term{Taxonomy: "post_tag", Slug: f["tag_slug"], Name: html.UnescapeString(f["tag_name"]), Description: f["tag_description"]}
	}
	return Term{Taxonomy: f["term_taxonomy"], Slug: f["term_slug"], Name: html.UnescapeString(f["term_name"]), Description: f["term_description"], ParentSlug: f["term_parent"]}
}

// flat reads the simple child elements of start into a map keyed by local name.
func flat(dec *wxrDecoder, start xml.StartElement) (map[string]string, error) {
	out := map[string]string{}
	depth := 1
	var cur string
	var buf strings.Builder
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if depth == 2 {
				cur = t.Name.Local
				buf.Reset()
			}
		case xml.CharData:
			if depth == 2 {
				buf.Write(t)
			}
		case xml.EndElement:
			if depth == 2 && cur != "" {
				out[cur] = strings.TrimSpace(buf.String())
				cur = ""
			}
			depth--
		}
	}
	return out, nil
}

func readItem(dec *wxrDecoder, start xml.StartElement) (wxrItem, error) {
	it := wxrItem{fields: map[string]string{}, meta: map[string]string{}}
	for {
		tok, err := dec.Token()
		if err != nil {
			return it, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "category":
				var domain, nice string
				for _, a := range t.Attr {
					switch a.Name.Local {
					case "domain":
						domain = a.Value
					case "nicename":
						nice = a.Value
					}
				}
				var name string
				if err := dec.decode(&name, t); err != nil {
					return it, err
				}
				switch domain {
				case "nav_menu":
					it.nav = nice
				case "":
				default:
					it.terms = append(it.terms, TermRef{domain, nice})
					it.names = append(it.names, name)
				}
			case "postmeta":
				f, err := flat(dec, t)
				if err != nil {
					return it, err
				}
				if k := f["meta_key"]; k != "" {
					it.meta[k] = f["meta_value"]
					if k == "_wp_old_slug" { // one row per rename
						it.oldSlugs = append(it.oldSlugs, f["meta_value"])
					}
				}
			case "comment":
				f, err := flat(dec, t)
				if err != nil {
					return it, err
				}
				it.comments = append(it.comments, f)
			case "encoded":
				var v string
				if err := dec.decode(&v, t); err != nil {
					return it, err
				}
				if strings.Contains(t.Name.Space, "excerpt") {
					it.fields["excerpt"] = v
				} else {
					it.fields["content"] = v
				}
			default:
				var v string
				if err := dec.decode(&v, t); err != nil {
					return it, err
				}
				if _, dup := it.fields[t.Name.Local]; !dup {
					it.fields[t.Name.Local] = strings.TrimSpace(v)
				}
			}
		case xml.EndElement:
			if t.Name.Local == "item" {
				return it, nil
			}
		}
	}
}

func parseWXRTime(s string) time.Time {
	if s == "" || strings.HasPrefix(s, "0000") {
		return time.Time{}
	}
	t, err := time.ParseInLocation("2006-01-02 15:04:05", s, time.UTC)
	if err != nil {
		return time.Time{}
	}
	return t
}

// commentsFromWXR converts the raw wp:comment maps. comment_author_url is read
// only to set HadURL; its value is never kept. comment_agent and
// comment_user_id are not copied.
func commentsFromWXR(raw []map[string]string, postDate time.Time) []Comment {
	out := make([]Comment, 0, len(raw))
	for _, f := range raw {
		date := parseWXRTime(f["comment_date_gmt"])
		if date.IsZero() {
			date = parseWXRTime(f["comment_date"])
		}
		if date.IsZero() {
			date = postDate
		}
		out = append(out, Comment{
			ID: f["comment_id"], ParentID: f["comment_parent"],
			AuthorName: html.UnescapeString(f["comment_author"]), AuthorEmail: f["comment_author_email"], IP: f["comment_author_IP"],
			Date: date.UTC(), Content: f["comment_content"], Approved: f["comment_approved"], Type: f["comment_type"],
			HadURL: f["comment_author_url"] != "",
		})
	}
	return out
}

func buildFromWXR(d *Dump, raw []wxrItem, termByID map[string]TermRef, navNames map[string]string) {
	library := elTemplates{} // Elementor's saved templates
	terms := newItemTerms(d.Terms)
	menus := map[string]*Menu{}
	var menuOrder []string
	seen := map[string]bool{}
	patterns := map[string]wxrPattern{}
	polylangItems := false
	cssModified, stylesModified := "", ""
	formData := map[string]int{}
	diviLayouts := map[string]int{} // published Divi Theme Builder layouts, by type
	var acfGroups, acfFields []wxrItem
	var navs []navPost
	var hdr headerNav
	hdrSlug := ""
	for _, w := range raw {
		f := w.fields
		typ, status := f["post_type"], f["status"]
		id := f["post_id"]
		switch {
		case status == "auto-draft" || status == wpTrash:
			d.CommentsDropped += len(w.comments)
			continue
		case typ == "attachment":
			url := f["attachment_url"]
			d.CommentsDropped += len(w.comments)
			if url == "" {
				continue
			}
			m := Media{ID: id, URL: url, Title: html.UnescapeString(f["title"]), Alt: w.meta["_wp_attachment_image_alt"],
				Caption: stripTags(f["excerpt"]), Date: parseWXRTime(f["post_date_gmt"]), Link: f["link"]}
			if p := f["post_parent"]; p != "0" {
				m.Parent = p
			}
			fmt.Sscanf(f["menu_order"], "%d", &m.MenuOrder)
			d.Media = append(d.Media, m)
			continue
		case typ == "nav_menu_item":
			m := menus[w.nav]
			if m == nil {
				m = &Menu{ID: w.nav, Slug: w.nav, Name: firstNonEmpty(navNames[w.nav], w.nav)}
				menus[w.nav] = m
				menuOrder = append(menuOrder, w.nav)
			}
			mi := MenuItem{ID: id, Title: html.UnescapeString(f["title"]), URL: w.meta["_menu_item_url"], Type: w.meta["_menu_item_type"],
				Object: w.meta["_menu_item_object"], ObjectID: w.meta["_menu_item_object_id"], NewTab: w.meta["_menu_item_target"] == "_blank"}
			mi.Layout, mi.Mega, mi.MegaUnread = megaMenuItem(w.meta)
			if p := w.meta["_menu_item_menu_item_parent"]; p != "" && p != "0" {
				mi.ParentID = p
			}
			fmt.Sscanf(f["menu_order"], "%d", &mi.Order)
			if t := parseWXRTime(f["post_modified_gmt"]); t.After(m.Modified) {
				m.Modified = t
			}
			if mi.Type == "taxonomy" {
				if ref, ok := termByID[mi.ObjectID]; ok {
					mi.ObjectID = ref.Taxonomy + ":" + ref.Slug
				}
			}
			m.Items = append(m.Items, mi)
			d.CommentsDropped += len(w.comments)
			continue
		case typ == "custom_css":
			// One item per theme; the newest published one is the live CSS.
			if m := f["post_modified_gmt"]; status == wpPublish && m >= cssModified {
				cssModified, d.CustomCSS = m, f["content"]
			}
			d.CommentsDropped += len(w.comments)
			continue
		case typ == "acf-field-group" || typ == "acf-field":
			if status != "acf-disabled" {
				if typ == "acf-field" {
					acfFields = append(acfFields, w)
				} else {
					acfGroups = append(acfGroups, w)
				}
			}
			d.CommentsDropped += len(w.comments)
			continue
		case typ == "wpcf7_contact_form":
			d.CF7 = append(d.CF7, cf7FromWXR(w))
			d.CommentsDropped += len(w.comments)
			continue
		case typ == PluginWPForms:
			if sf, err := wpformsFromJSON([]byte(f["content"]), ViaWXR); err == nil {
				if sf.ID == "" {
					sf.ID = id
				}
				d.Forms = append(d.Forms, sf)
			} else {
				d.Warnings = append(d.Warnings, "A WPForms form in the export could not be read: "+err.Error())
			}
			d.CommentsDropped += len(w.comments)
			continue
		case typ == "wp_block":
			// A synced pattern (reusable block): pages hold only a reference to it.
			patterns[id] = wxrPattern{title: html.UnescapeString(f["title"]), content: f["content"],
				live: status == wpPublish && f["post_password"] == ""}
			d.CommentsDropped += len(w.comments)
			continue
		case typ == "elementor_library" && w.meta["_elementor_template_type"] == "kit":
			if d.Design == nil {
				d.Design = &DesignInput{}
			}
			if d.Design.ElementorKit == "" && len(w.meta["_elementor_page_settings"]) <= elementorKitMax {
				d.Design.ElementorKit = w.meta["_elementor_page_settings"]
			}
			d.CommentsDropped += len(w.comments)
			continue
		case typ == "elementor_library":
			if status == wpPublish && f["post_password"] == "" && len(w.meta[elementorDataKey]) <= maxElementorDataBytes {
				library[id] = w.meta[elementorDataKey]
			}
			d.CommentsDropped += len(w.comments)
			continue
		case typ == "wp_navigation":
			if status == wpPublish && f["post_password"] == "" {
				navs = append(navs, navPost{ID: id, Slug: f["post_name"], Title: html.UnescapeString(f["title"]), Body: f["content"],
					Date: parseWXRTime(f["post_date_gmt"]), Modified: parseWXRTime(f["post_modified_gmt"])})
			}
			continue
		case typ == "wp_template_part":
			// A header the owner changed in the Site Editor: its Navigation block
			// says which navigation the header shows. The part named "header" wins.
			if status == wpPublish && slices.Contains(w.terms, TermRef{"wp_template_part_area", "header"}) && (hdrSlug != "header" || f["post_name"] == "header") {
				if h := headerNavigation(f["content"]); h.Found && (!hdr.Found || f["post_name"] == "header") {
					hdr, hdrSlug = h, f["post_name"]
				}
			}
			continue
		case typ == "wp_global_styles":
			// Colours the owner added in the Site Editor; the newest item wins.
			if m := f["post_modified_gmt"]; status == wpPublish && m >= stylesModified {
				if p := paletteFromStyles([]byte(f["content"])); !p.empty() {
					stylesModified, d.Palette = m, p
				}
			}
			continue
		case typ == "" || skipType(typ):
			if formPluginType[typ] != "" && (status == wpPublish || status == wpPrivate) {
				formData[typ]++
			}
			if diviThemeLayout[typ] != "" && status == wpPublish && strings.TrimSpace(f["content"]) != "" {
				if diviPartSlot[typ] != "" {
					d.DiviParts = append(d.DiviParts, Item{ID: id, Type: typ, Title: html.UnescapeString(f["title"]), Content: f["content"]})
				} else {
					diviLayouts[typ]++
				}
			}
			d.CommentsDropped += len(w.comments)
			continue
		}
		if seen[id] {
			d.CommentsDropped += len(w.comments)
			continue
		}
		seen[id] = true
		polylang := ""
		for _, t := range w.terms {
			if t.Taxonomy == "language" {
				polylang = t.Slug
				polylangItems = true
			}
		}
		it := Item{
			ID: id, Type: typ, Status: status, Slug: f["post_name"], Title: html.UnescapeString(f["title"]),
			Content: f["content"], Raw: f["content"], Excerpt: f["excerpt"], Link: f["link"],
			Date: parseWXRTime(f["post_date_gmt"]), Modified: parseWXRTime(f["post_modified_gmt"]),
			AuthorKey: f["creator"], Protected: f["post_password"] != "", Meta: map[string]string{},
			Lang: itemLang(w.meta, polylang), Sticky: typ == "post" && f["is_sticky"] == "1",
		}
		if p := f["post_parent"]; p != "" && p != "0" {
			it.ParentID = p
		}
		fmt.Sscanf(f["menu_order"], "%d", &it.MenuOrder)
		if th := w.meta["_thumbnail_id"]; th != "" {
			it.FeaturedMedia = th
		}
		for i, t := range w.terms {
			if t.Taxonomy != "language" && !skipTaxonomy(t.Taxonomy) {
				it.Terms = append(it.Terms, t)
				terms.add(t, w.names[i])
			}
		}
		for k, v := range w.meta {
			if !strings.HasPrefix(k, "_oembed") && keepMeta(w.meta, k, v) {
				it.Meta[k] = v
			}
		}
		it.SEO = seoFromMeta(w.meta, d.Site, it)
		it.OldSlugs = w.oldSlugs
		it.Comments = commentsFromWXR(w.comments, it.Date)
		it.CommentsClosed = f["comment_status"] == "closed"
		d.Items = append(d.Items, it)
		if typ != "post" && typ != "page" && !hasCustomType(d.Detect.CustomTypes, typ) {
			d.Detect.CustomTypes = append(d.Detect.CustomTypes, CustomType{Slug: typ, Name: typ, ArchiveGuess: true})
		}
	}
	if w := fillElementorTemplates(d.Items, library); w != "" {
		d.Warnings = append(d.Warnings, w)
	}
	d.ACF = buildACFGroups(acfGroups, acfFields)
	if w := diviLayoutWarning(diviLayouts); w != "" {
		d.Warnings = append(d.Warnings, w)
	}
	if len(d.ACF) == 0 {
		media := map[string]bool{}
		for _, m := range d.Media {
			media[m.ID] = true
		}
		if d.ACF = inferACFGroups(d.Items, media); len(d.ACF) > 0 {
			d.Warnings = append(d.Warnings, "ACF field types guessed: no field group definitions in the export")
		}
	}
	for _, k := range menuOrder {
		sort.SliceStable(menus[k].Items, func(i, j int) bool { return menus[k].Items[i].Order < menus[k].Items[j].Order })
		d.Menus = append(d.Menus, *menus[k])
	}
	if polylangItems && d.Detect.DefaultLang == "" {
		// A WXR export has no language list; the site language is the default.
		d.Detect.DefaultLang = strings.ToLower(strings.SplitN(d.Site.Language, "-", 2)[0])
	}
	if n := formData["nf_sub"] + formData["metform-entry"]; n > 0 {
		d.Warnings = append(d.Warnings, fmt.Sprintf("%s in the file left out: entries are not pages", plural(n, "form entry", "form entries")))
	}
	expandSyncedPatterns(d, patterns)
	wxrEvents(d)
	dropUnroutedTypes(d)
	markShop(d, nil)
	noteSticky(d)
	detectFromMeta(d)
	d.OldURLs = append(d.OldURLs, publishedLinks(d.Items)...)
	placeEvents(d)
	leaveOutByDefault(d)
	if len(terms.added) > 0 {
		d.Terms = append(d.Terms, terms.added...)
		d.Warnings = append(d.Warnings, terms.warning())
	}
	d.Site.Permalink = inferStructure(d.Items, d.Terms)
	d.Site.Permalink = underHome(d.Site.Permalink, d.Site.HomePath)
	setTermLinks(d)
	if d.Site.URL == "" {
		for _, it := range d.Items {
			if u := originOf(it.Link); u != "" {
				d.Site.URL = u
				break
			}
		}
	}
	// An export file does not say which theme is active.
	placeNavigationMenus(d, themeUnknown, "", navs, hdr)
}

// dropUnroutedTypes leaves out the custom post types WordPress gives no URL of
// their own. A WXR file does not say whether a type is public, but it carries
// each item's permalink: on a site with pretty permalinks, a type that is not
// publicly routed links its items as ?post_type=popup&p=12 or ?uncodeblock=footer
// (popups, builder templates, theme parts). Imported, they became public pages
// and sitemap entries the old site never had. A type is kept when one of its
// published items has a path of its own, and every type is kept on a site with
// plain permalinks, where pages and posts link with a query too.
func dropUnroutedTypes(d *Dump) {
	pretty := false
	for _, it := range d.Items {
		if (it.Type == "page" || it.Type == "post") && it.Status == wpPublish && routedLink(it.Link) {
			pretty = true
			break
		}
	}
	if !pretty {
		return
	}
	count, routed, example := map[string]int{}, map[string]bool{}, map[string]string{}
	for _, it := range d.Items {
		if it.Type == "post" || it.Type == "page" || it.Status != wpPublish {
			continue
		}
		count[it.Type]++
		if routedLink(it.Link) {
			routed[it.Type] = true
		} else if example[it.Type] == "" {
			example[it.Type] = it.Link
		}
	}
	drop := map[string]bool{}
	for _, t := range sortedKeys(count) {
		if !routed[t] {
			drop[t] = true
			d.Warnings = append(d.Warnings, fmt.Sprintf("%d %s items not imported: WordPress gives the type no URL of its own (%s)", count[t], t, example[t]))
		}
	}
	if len(drop) == 0 {
		return
	}
	items := d.Items[:0]
	for _, it := range d.Items {
		if !drop[it.Type] {
			items = append(items, it)
		}
	}
	d.Items = items
	types := d.Detect.CustomTypes[:0]
	for _, ct := range d.Detect.CustomTypes {
		if !drop[ct.Slug] {
			types = append(types, ct)
		}
	}
	d.Detect.CustomTypes = types
}

// routedLink reports whether a permalink is a path of its own (not the home
// page, no query string).
func routedLink(link string) bool {
	u, err := url.Parse(link)
	return err == nil && u.Host != "" && u.RawQuery == "" && strings.Trim(u.Path, "/") != ""
}

func hasCustomType(list []CustomType, slug string) bool {
	for _, c := range list {
		if c.Slug == slug {
			return true
		}
	}
	return false
}

func originOf(link string) string {
	i := strings.Index(link, "://")
	if i < 0 {
		return ""
	}
	rest := link[i+3:]
	if j := strings.IndexAny(rest, "/?#"); j >= 0 {
		rest = rest[:j]
	}
	return link[:i+3] + rest
}

// detectFromMeta finds the SEO plugin and builders from post meta keys.
func detectFromMeta(d *Dump) {
	keys := map[string]bool{}
	for _, it := range d.Items {
		for k := range it.Meta {
			keys[k] = true
		}
	}
	has := func(prefix string) bool {
		for k := range keys {
			if strings.HasPrefix(k, prefix) {
				return true
			}
		}
		return false
	}
	switch {
	case has("_yoast_wpseo_"):
		d.Detect.SEOPlugin = "yoast"
	case has("rank_math_"):
		d.Detect.SEOPlugin = "rankmath"
	case has("_seopress_"):
		d.Detect.SEOPlugin = "seopress"
	case has("_aioseo_"):
		d.Detect.SEOPlugin = "aioseo"
		d.Warnings = append(d.Warnings, aioseoFileNote)
	case has("slim_seo"):
		d.Detect.SEOPlugin = "slimseo"
	case has("_genesis_"), has("_tsf_"):
		d.Detect.SEOPlugin = "tsf"
	}
	if d.Detect.SEOPlugin != "" && d.RawBodies && slices.ContainsFunc(d.Terms, func(t Term) bool { return t.Taxonomy != "nav_menu" }) {
		d.Warnings = append(d.Warnings, "an import from an export file does not bring the search titles, descriptions and noindex settings of categories and tags: "+
			"look them up in your SEO plugin and enter them again on each category and tag here")
	}
	if has("_elementor_") {
		d.Detect.PageBuilders = appendUnique(d.Detect.PageBuilders, "Elementor")
	}
	if has("_et_pb_") {
		d.Detect.PageBuilders = appendUnique(d.Detect.PageBuilders, "Divi")
	}
	if has("_wpb_vc_") {
		d.Detect.PageBuilders = appendUnique(d.Detect.PageBuilders, "WPBakery")
	}
	if has("_wpml_") || has("_icl_") {
		d.Detect.Multilingual = appendUnique(d.Detect.Multilingual, "WPML")
	}
	for _, t := range d.Terms {
		if t.Taxonomy == "language" {
			d.Detect.Multilingual = appendUnique(d.Detect.Multilingual, "Polylang")
		}
	}
}

var (
	varRe    = regexp.MustCompile(`%{1,2}[a-z_]+%{1,2}`)
	spaceRe  = regexp.MustCompile(`\s{2,}`)
	phpStrRe = regexp.MustCompile(`noindex`)
	// phpNofollowRe finds "nofollow" in Rank Math's serialized robots list.
	phpNofollowRe = regexp.MustCompile(`nofollow`)
)

// expandTemplate resolves the variables of an SEO title or description
// template (Yoast %%title%%, Rank Math and SEOPress %title%); unknown ones are
// removed.
func expandTemplate(tpl string, site Site, it Item) string {
	vals := map[string]string{
		"title": it.Title, "post_title": it.Title, "page_title": it.Title,
		"sitename": site.Title, "sitetitle": site.Title, "site_title": site.Title,
		"sitedesc": site.Tagline, "tagline": site.Tagline, "site_tagline": site.Tagline,
		"sep": "-", "separator": "-", "excerpt": it.Excerpt,
	}
	out := varRe.ReplaceAllStringFunc(tpl, func(m string) string {
		name := strings.Trim(m, "%")
		if name == "sep" || name == "separator" {
			return " - "
		}
		return vals[name]
	})
	out = spaceRe.ReplaceAllString(strings.TrimSpace(out), " ")
	return html.UnescapeString(strings.TrimSpace(out))
}

// seoFromMeta maps the post meta of Yoast, Rank Math, SEOPress, All in One
// SEO and The SEO Framework to SEO fields.
func seoFromMeta(meta map[string]string, site Site, it Item) SEO {
	var s SEO
	switch {
	case meta["_yoast_wpseo_title"] != "" || meta["_yoast_wpseo_metadesc"] != "" || meta["_yoast_wpseo_canonical"] != "" || meta["_yoast_wpseo_meta-robots-noindex"] != "" || meta["_yoast_wpseo_meta-robots-nofollow"] != "":
		s = SEO{Source: "yoast", Title: meta["_yoast_wpseo_title"], Description: meta["_yoast_wpseo_metadesc"], Canonical: meta["_yoast_wpseo_canonical"],
			NoIndex: meta["_yoast_wpseo_meta-robots-noindex"] == "1", NoFollow: meta["_yoast_wpseo_meta-robots-nofollow"] == "1", OGImage: meta["_yoast_wpseo_opengraph-image"]}
	case meta["rank_math_title"] != "" || meta["rank_math_description"] != "" || meta["rank_math_robots"] != "" || meta["rank_math_canonical_url"] != "":
		s = SEO{Source: "rankmath", Title: meta["rank_math_title"], Description: meta["rank_math_description"], Canonical: meta["rank_math_canonical_url"],
			NoIndex: phpStrRe.MatchString(meta["rank_math_robots"]), NoFollow: phpNofollowRe.MatchString(meta["rank_math_robots"]), OGImage: meta["rank_math_facebook_image"]}
	case meta["_seopress_titles_title"] != "" || meta["_seopress_titles_desc"] != "" || meta["_seopress_robots_index"] != "" || meta["_seopress_robots_follow"] != "" || meta["_seopress_robots_canonical"] != "":
		s = SEO{Source: "seopress", Title: meta["_seopress_titles_title"], Description: meta["_seopress_titles_desc"], Canonical: meta["_seopress_robots_canonical"],
			NoIndex: meta["_seopress_robots_index"] == "yes", NoFollow: meta["_seopress_robots_follow"] == "yes", OGImage: meta["_seopress_social_fb_img"]}
	case meta["_aioseo_title"] != "" || meta["_aioseo_description"] != "":
		s = SEO{Source: "aioseo", Title: meta["_aioseo_title"], Description: meta["_aioseo_description"]}
	case meta["slim_seo"] != "":
		s = slimSEOFromMeta(meta["slim_seo"])
	default:
		// The SEO Framework, or no SEO plugin values (the zero SEO). TSF titles
		// take no variables, so nothing below applies to them.
		return seoFromTSFMeta(meta)
	}
	rawTitle := s.Title
	switch s.Source {
	case "aioseo":
		s.Title, s.Description = aioseoTemplate(s.Title), aioseoTemplate(s.Description)
	case "slimseo":
		s.Title, s.Description = slimSEOTemplate(s.Title), slimSEOTemplate(s.Description)
		rawTitle = s.Title
	}
	s.Title = expandTemplate(s.Title, site, it)
	// An AIOSEO #tag is not expanded here, so such a title is not the final text.
	s.TitleExact = s.Title != "" && !titleHasSiteToken(rawTitle) && !(s.Source == "aioseo" && aioseoTagRe.MatchString(rawTitle))
	s.Description = expandTemplate(s.Description, site, it)
	// The social title and description are their own post meta, set only when
	// the owner typed them; All in One SEO keeps its own in a table of its own.
	ogKeys := map[string][2]string{
		"yoast":    {"_yoast_wpseo_opengraph-title", "_yoast_wpseo_opengraph-description"},
		"rankmath": {"rank_math_facebook_title", "rank_math_facebook_description"},
		"seopress": {"_seopress_social_fb_title", "_seopress_social_fb_desc"},
	}
	if k, ok := ogKeys[s.Source]; ok {
		s.OGTitle = expandTemplate(meta[k[0]], site, it)
		s.OGDescription = expandTemplate(meta[k[1]], site, it)
	}
	// The X (Twitter) title, description and image are post meta too. Rank
	// Math uses them only with "Use Data from Facebook Tab" off.
	xKeys := map[string][3]string{
		"yoast":    {"_yoast_wpseo_twitter-title", "_yoast_wpseo_twitter-description", "_yoast_wpseo_twitter-image"},
		"rankmath": {"rank_math_twitter_title", "rank_math_twitter_description", "rank_math_twitter_image"},
		"seopress": {"_seopress_social_twitter_title", "_seopress_social_twitter_desc", "_seopress_social_twitter_img"},
	}
	if k, ok := xKeys[s.Source]; ok && (s.Source != "rankmath" || meta["rank_math_twitter_use_facebook"] == "off") {
		s.XTitle = apartFrom(expandTemplate(meta[k[0]], site, it), s.OGTitle)
		s.XDescription = apartFrom(expandTemplate(meta[k[1]], site, it), s.OGDescription)
		s.XImage = apartFrom(meta[k[2]], s.OGImage)
	}
	return s
}
