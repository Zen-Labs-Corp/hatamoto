package wpimport

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/safefetch"
)

// RESTOptions configures a REST source.
type RESTOptions struct {
	ClientOptions
	// MaxItems caps posts, pages and custom post types together (0: 50000).
	MaxItems int
	// MaxCollection caps each of terms, users, media and menu items (0: DefaultMaxCollection).
	MaxCollection int
	// MaxDuration bounds the whole read (0: 4 hours).
	MaxDuration time.Duration
	// Concurrency bounds the per-item requests (SEO data); 0 means 4.
	Concurrency int
	// Progress receives short status lines.
	Progress func(string)
}

// RESTSource reads a site through its WordPress REST API.
type RESTSource struct {
	c    *Client
	opts RESTOptions
	// listed are the post types and taxonomies the REST API names, shown or
	// skipped; a sitemap of any other type is one REST hides (hiddenTypes).
	listed map[string]bool
	// sitemaps maps each sub-sitemap of the old sitemap that was read to the
	// addresses it lists.
	sitemaps map[string][]string
}

// NewRESTSource builds the source; nothing is fetched yet.
func NewRESTSource(o RESTOptions) (*RESTSource, error) {
	c, err := NewClient(o.ClientOptions)
	if err != nil {
		return nil, err
	}
	if o.MaxItems <= 0 {
		o.MaxItems = 50000
	}
	if o.MaxCollection <= 0 {
		o.MaxCollection = DefaultMaxCollection
	}
	if o.MaxDuration <= 0 {
		o.MaxDuration = 4 * time.Hour
	}
	if o.Concurrency <= 0 {
		o.Concurrency = 4
	}
	if o.Progress == nil {
		o.Progress = func(string) {}
	}
	return &RESTSource{c: c, opts: o}, nil
}

// Client exposes the HTTP client (media downloads and the audit reuse it).
func (s *RESTSource) Client() *Client { return s.c }

// Ref identifies the source in import runs.
func (s *RESTSource) Ref() string { return s.c.Base.String() }

// coreNamespaces are REST namespaces that belong to WordPress itself.
var coreNamespaces = map[string]bool{
	"oembed/1.0": true, "wp/v2": true, "wp/v3": true, "wp-site-health/v1": true, "wp-block-editor/v1": true,
	"wp-abilities/v1": true, "wp-abilities/v2": true,
}

// skipTypes are post types that are not site content.
func skipType(name string) bool {
	if strings.HasPrefix(name, "wp_") || strings.HasPrefix(name, "acf-") || strings.HasPrefix(name, "e-") {
		return true
	}
	switch name {
	case "attachment", "nav_menu_item", "revision", "custom_css", "customize_changeset", "oembed_cache",
		"user_request", "elementor_library", "wpcf7_contact_form", "wpforms", "shop_order", "shop_coupon":
		return true
	}
	return formPluginType[name] != "" || diviInternalType[name]
}

// formPluginType are the post types in which form plugins keep their forms,
// settings and entries, with what one record is. They are no pages: imported
// as content they became public pages of form settings ("Email Notification"
// with the notification's JSON) or of people's entries, and the scan offered
// them as content types.
var formPluginType = map[string]string{
	"everest_form": "Everest Forms form", "forminator_forms": "Forminator form",
	"metform-form": "MetForm form", "metform-entry": "MetForm entry", "mc4wp-form": "MC4WP form",
	"nf_sub": "Ninja Forms entry", "frm_form_actions": "Formidable form action", "frm_styles": "Formidable style",
	"kadence_form": "Kadence Blocks form",
	"um_form":      "Ultimate Member form", "um_directory": "Ultimate Member directory", "popup_theme": "Popup Maker theme",
	"pum_cta": "Popup Maker call to action", "sp_eap_template": "Easy Accordion template",
}

func skipTaxonomy(name string) bool {
	switch name {
	case "nav_menu", "link_category", "post_format", "wp_theme", "wp_template_part_area", "wp_pattern_category", "language", "post_translations", "term_language", "term_translations",
		// WooCommerce's own bookkeeping, never public: a product's kind
		// (simple, variable), its catalogue visibility and its shipping class.
		// From an export file they became public archives such as /product_type/simple/.
		"product_type", "product_visibility", "product_shipping_class":
		return true
	}
	return false
}

type rendered struct {
	Rendered string `json:"rendered"`
	Raw      string `json:"raw"`
}

type restPost struct {
	ID            int         `json:"id"`
	DateGMT       string      `json:"date_gmt"`
	ModifiedGMT   string      `json:"modified_gmt"`
	Slug          string      `json:"slug"`
	Status        string      `json:"status"`
	Type          string      `json:"type"`
	Link          string      `json:"link"`
	Password      string      `json:"password"`
	Title         rendered    `json:"title"`
	Content       restContent `json:"content"`
	Excerpt       rendered    `json:"excerpt"`
	Author        int         `json:"author"`
	FeaturedMedia int         `json:"featured_media"`
	Parent        int         `json:"parent"`
	MenuOrder     int         `json:"menu_order"`
	CommentStatus string      `json:"comment_status"`
	Lang          string      `json:"lang"`
	Sticky        bool        `json:"sticky"`
	Yoast         *yoastHead  `json:"yoast_head_json"`
}

type restContent struct {
	Rendered  string `json:"rendered"`
	Raw       string `json:"raw"`
	Protected bool   `json:"protected"`
}

type yoastHead struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Canonical   string `json:"canonical"`
	Robots      struct {
		Index  string `json:"index"`
		Follow string `json:"follow"`
	} `json:"robots"`
	OGImage []struct {
		URL string `json:"url"`
	} `json:"og_image"`
	OGTitle       string `json:"og_title"`
	OGDescription string `json:"og_description"`
	// Yoast sends the X (Twitter) values only when the owner set them, or
	// when they differ from the social ones.
	TwitterTitle       string `json:"twitter_title"`
	TwitterDescription string `json:"twitter_description"`
	TwitterImage       string `json:"twitter_image"`
}

func wpTime(s string) time.Time {
	for _, layout := range []string{"2006-01-02T15:04:05", time.RFC3339} {
		if t, err := time.ParseInLocation(layout, s, time.UTC); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

// wpNumber is a number WordPress may send as a number or as a string. The REST index
// returns the raw gmt_offset option, which is a string ("0", "5.5") on a site with a
// manual UTC offset. An empty, null or unreadable value is 0: a missing timezone hint
// must not stop an import.
type wpNumber float64

func (n *wpNumber) UnmarshalJSON(b []byte) error {
	s := strings.Trim(strings.TrimSpace(string(b)), `"`)
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || f != f || f < -24 || f > 24 { // NaN, Inf and nonsense: no UTC offset is that large
		f = 0
	}
	*n = wpNumber(f)
	return nil
}

// mediaFields is what the importer reads of an attachment.
const mediaFields = "id,date_gmt,source_url,mime_type,alt_text,title,caption,link,media_details"

// mediaOneByOne reads a media page the site failed to serve item by item. A
// plugin can make WordPress fail on one attachment's media_details (seen on SVG
// and Word files): that item is read without it, so it comes over without its
// size variants, and the rest of the page is kept whole.
func (s *RESTSource) mediaOneByOne(d *Dump) PageFallback {
	return func(ctx context.Context, q url.Values) ([]jsontext.Value, http.Header, error) {
		q.Set("_fields", "id")
		var ids []struct {
			ID int `json:"id"`
		}
		hdr, err := s.c.JSON(ctx, "/wp/v2/media", q, &ids)
		if err != nil {
			return nil, nil, err
		}
		var out []jsontext.Value
		for _, it := range ids {
			route := "/wp/v2/media/" + strconv.Itoa(it.ID)
			var raw jsontext.Value
			if _, err := s.c.JSON(ctx, route, url.Values{"_fields": {mediaFields}}, &raw); err == nil {
				out = append(out, raw)
				continue
			}
			if _, err := s.c.JSON(ctx, route, url.Values{"_fields": {strings.TrimSuffix(mediaFields, ",media_details")}}, &raw); err != nil {
				d.Warnings = append(d.Warnings, fmt.Sprintf("media %d skipped: WordPress fails to describe it: %v", it.ID, err))
				continue
			}
			d.Warnings = append(d.Warnings, fmt.Sprintf("media %d: WordPress fails on its size details, imported without size variants", it.ID))
			out = append(out, raw)
		}
		return out, hdr, nil
	}
}

// blockedSourceError explains a site the address guard refused. The wizard
// never reads private addresses; the command line can.
func blockedSourceError(host string, err error) error {
	return fmt.Errorf("%s is on a private or reserved network address, and the import does not read from those (%w). "+
		"If this is a copy of the site on your own network, run the import on the server with "+
		"hatamoto import wordpress --allow-private-hosts (see the WordPress import reference)", host, err)
}

// refusedError explains a 401 or 403 from the REST API, which a security
// plugin (Disable REST API, All-In-One Security, Solid Security and the like)
// or a host rule answers for content WordPress itself would show. It is nil
// for any other error. authed tells whether the scan sent an application
// password. WordPress's own message is quoted, since plugins name themselves
// in it.
func refusedError(err error, authed bool) error {
	var he *HTTPError
	if !errors.As(err, &he) || (he.Status != http.StatusUnauthorized && he.Status != http.StatusForbidden) {
		return nil
	}
	if he.Status == http.StatusUnauthorized && !strings.HasPrefix(strings.TrimSpace(he.Body), "{") {
		// WordPress and its plugins answer the REST API in JSON; a web page
		// comes from the web server, which asks for a password of its own.
		return fmt.Errorf("WordPress could not be read: the old site asks for a password in front of the whole site (HTTP %d). "+
			"This is the password a host or a staging copy asks every visitor for, not your WordPress password. "+
			"Switch it off while you import, and on again afterwards. An export file does not help here: the pictures are fetched from the site too", he.Status)
	}
	said := ""
	var body struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	_ = jsonx.Unmarshal([]byte(he.Body), &body, remoteOpts)
	switch body.Code {
	case "incorrect_password", "invalid_username", "invalid_email", "application_passwords_disabled", "application_passwords_disabled_for_user":
		return nil // the sign-in itself failed: checkAuth's message covers it
	}
	if strings.TrimSpace(body.Message) != "" {
		said = fmt.Sprintf(" WordPress said: %q.", strings.TrimSuffix(truncateRunes(stripTags(body.Message), 200), "."))
	}
	export := " Or import an export file instead (in WordPress: Tools > Export > All content)."
	if !authed {
		return fmt.Errorf("WordPress refused to show its content to the import (HTTP %d): a security plugin or a host setting lets only signed-in users read the REST API.%s "+
			"Fill in your WordPress username and an application password, and scan again.%s", he.Status, said, export)
	}
	return fmt.Errorf("WordPress refused the import even with your application password (HTTP %d): a security plugin blocks the REST API, for example "+
		"the \"Disallow unauthorized REST requests\" option of All-In-One Security.%s Switch that setting off while you import, and on again afterwards.%s", he.Status, said, export)
}

// checkAuth asks WordPress who the application password belongs to before
// anything is read with it. WordPress ignores a password it does not accept and
// answers as for a visitor, so without this check the scan fails later on a
// route that needs it, with an error that names neither cause. offered tells
// whether the site lists application passwords in its REST index. Only a 401
// or 403 is an error here; any other failure is left to the reads that follow.
func (s *RESTSource) checkAuth(ctx context.Context, offered bool) error {
	var me struct {
		ID wpID `json:"id"`
	}
	_, err := s.c.JSON(ctx, "/wp/v2/users/me", nil, &me)
	var he *HTTPError
	if !errors.As(err, &he) || (he.Status != http.StatusUnauthorized && he.Status != http.StatusForbidden) {
		return nil
	}
	msg := fmt.Sprintf("WordPress did not accept the username and application password (HTTP %d). Check both: "+
		"the username you sign in to WordPress with, and the password WordPress showed once when you made it.", he.Status)
	if offered {
		msg += " If both are right, the host may drop the password on its way to WordPress (some hosts strip the Authorization header)."
	} else {
		msg += " This site does not offer application passwords: WordPress offers them only over HTTPS, " +
			"and a security plugin or a host setting can switch them off."
	}
	return errors.New(msg + " To import only the published content, scan again with the username and password left empty.")
}

// Load reads the whole site.
func (s *RESTSource) Load(ctx context.Context) (*Dump, error) {
	ctx, cancel := context.WithTimeout(ctx, s.opts.MaxDuration)
	defer cancel()
	d := &Dump{}
	say := s.opts.Progress
	var idx struct {
		Name       string   `json:"name"`
		Desc       string   `json:"description"`
		URL        string   `json:"url"`
		Home       string   `json:"home"`
		Timezone   string   `json:"timezone_string"`
		GMTOffset  wpNumber `json:"gmt_offset"`
		Namespaces []string `json:"namespaces"`
		// Auth lists the ways to sign in: {"application-passwords": {...}}
		// when WordPress offers them, [] when it offers none.
		Auth any `json:"authentication"`
	}
	if _, err := s.c.JSON(ctx, "/", nil, &idx); err != nil {
		if errors.Is(err, safefetch.ErrBlocked) {
			return nil, blockedSourceError(s.c.Host(), err)
		}
		// Plain permalinks: the REST API answers on ?rest_route=.
		s.c.routeParam = true
		if _, err2 := s.c.JSON(ctx, "/", nil, &idx); err2 != nil {
			if rerr := refusedError(err, s.c.Authed()); rerr != nil {
				return nil, rerr
			}
			return nil, fmt.Errorf("the site does not answer on its WordPress REST API (%v): is the URL right and the REST API enabled?", err)
		}
	}
	if s.c.Authed() {
		auth, _ := idx.Auth.(map[string]any)
		_, offered := auth["application-passwords"]
		if err := s.checkAuth(ctx, offered); err != nil {
			return nil, err
		}
	}
	home := strings.TrimRight(firstNonEmpty(idx.Home, idx.URL, s.c.Base.String()), "/")
	d.Site = Site{URL: home, Title: html.UnescapeString(idx.Name), Tagline: html.UnescapeString(idx.Desc), Timezone: siteTimezone(idx.Timezone, idx.GMTOffset)}
	d.Site.HomePath = homePathOf(home)
	d.Detect.Namespaces = idx.Namespaces
	say(fmt.Sprintf("connected to %s (%s)", d.Site.URL, d.Site.Title))

	if s.c.Authed() {
		var st struct {
			Title       string `json:"title"`
			Description string `json:"description"`
			Language    string `json:"language"`
			Timezone    string `json:"timezone"`
			ShowOnFront string `json:"show_on_front"`
			PageOnFront int    `json:"page_on_front"`
			PageForPost int    `json:"page_for_posts"`
			SiteLogo    wpID   `json:"site_logo"`
			SiteIcon    wpID   `json:"site_icon"`
		}
		if _, err := s.c.JSON(ctx, "/wp/v2/settings", nil, &st); err != nil {
			d.Warnings = append(d.Warnings, "could not read settings with the application password: "+err.Error())
		} else {
			d.Site.Language = strings.ReplaceAll(st.Language, "_", "-")
			d.Site.ShowOnFront, d.Site.FrontPageID, d.Site.PostsPageID = st.ShowOnFront, st.PageOnFront, st.PageForPost
			if st.Timezone != "" {
				d.Site.Timezone = st.Timezone
			}
			d.Design = s.design(ctx, int(st.SiteLogo), int(st.SiteIcon), func(w string) { d.Warnings = append(d.Warnings, w) })
		}
		s.loadForms(ctx, d, idx.Namespaces)
		if hasNamespacePrefix(idx.Namespaces, "redirection/") {
			s.loadRedirection(ctx, d)
		}
	} else {
		d.NoAppPassword = true
		d.Warnings = append(d.Warnings, "no application password: drafts, private posts, menus and settings are not read")
	}
	if d.Site.ShowOnFront == "" {
		var fp struct {
			ShowOnFront string `json:"show_on_front"`
			PageOnFront int    `json:"page_on_front"`
			PageForPost int    `json:"page_for_posts"`
		}
		_, _ = s.c.JSON(ctx, "/", nil, &fp) // newer WordPress lists them in the index
		d.Site.ShowOnFront, d.Site.FrontPageID, d.Site.PostsPageID = fp.ShowOnFront, fp.PageOnFront, fp.PageForPost
	}

	// Multilingual: ask Polylang for its languages and read every one, tagging each item.
	for _, ns := range idx.Namespaces {
		switch {
		case strings.HasPrefix(ns, "pll/"):
			d.Detect.Multilingual = appendUnique(d.Detect.Multilingual, "Polylang")
		case strings.HasPrefix(ns, "wpml/"):
			d.Detect.Multilingual = appendUnique(d.Detect.Multilingual, "WPML")
		}
	}
	langs := []string{""} // one unfiltered pass unless Polylang lists its languages
	if hasString(d.Detect.Multilingual, "Polylang") {
		var list []struct {
			Slug    string `json:"slug"`
			Default bool   `json:"is_default"`
		}
		if _, err := s.c.JSON(ctx, "/pll/v1/languages", nil, &list); err == nil && len(list) > 0 {
			langs = langs[:0]
			for _, l := range list {
				langs = append(langs, l.Slug)
				if l.Default {
					d.Detect.DefaultLang = l.Slug
				}
			}
		} else {
			d.Warnings = append(d.Warnings, "Polylang found but its languages could not be read: items are imported without a language tag")
		}
	}

	// Content types.
	var types map[string]struct {
		Name         string `json:"name"`
		Slug         string `json:"slug"`
		RESTBase     string `json:"rest_base"`
		RESTNS       string `json:"rest_namespace"`
		Hierarchical bool   `json:"hierarchical"`
		HasArchive   any    `json:"has_archive"`
	}
	// ns is the route's namespace: a plugin may serve its type under its own.
	type typeRef struct{ slug, base, ns string }
	var pts []typeRef
	customCSSListed := false
	if _, err := s.c.JSON(ctx, "/wp/v2/types", nil, &types); err != nil {
		d.Warnings = append(d.Warnings, "could not list content types, importing posts and pages only: "+err.Error())
		pts = []typeRef{{"post", "posts", wpV2}, {"page", "pages", wpV2}}
	} else {
		names := make([]string, 0, len(types))
		for n := range types {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			t := types[n]
			s.list(n)
			has, archiveSlug := restHasArchive(t.HasArchive)
			if n == "custom_css" && t.RESTBase != "" {
				customCSSListed = true
				d.CustomCSS = s.customCSS(ctx, t.RESTBase)
			}
			if skipType(n) || t.RESTBase == "" {
				continue
			}
			pts = append(pts, typeRef{n, t.RESTBase, firstNonEmpty(strings.Trim(t.RESTNS, "/"), wpV2)})
			if n != "post" && n != "page" {
				d.Detect.CustomTypes = append(d.Detect.CustomTypes, CustomType{Slug: n, Name: t.Name, RESTBase: t.RESTBase, Hierarchical: t.Hierarchical, HasArchive: has, ArchiveSlug: archiveSlug})
			}
		}
	}

	s.typesWithoutPages(ctx, d)

	if d.CustomCSS == "" && !customCSSListed {
		d.CustomCSSNote = "not available through the REST API; import a WXR export to bring it across"
	}

	// Taxonomies and terms.
	var taxes map[string]struct {
		Slug     string `json:"slug"`
		RESTBase string `json:"rest_base"`
	}
	taxBase := map[string]string{} // taxonomy -> rest base
	if _, err := s.c.JSON(ctx, "/wp/v2/taxonomies", nil, &taxes); err != nil {
		taxBase = map[string]string{"category": "categories", "post_tag": "tags"}
		d.Warnings = append(d.Warnings, "could not list taxonomies, importing categories and tags only: "+err.Error())
	} else {
		for n, t := range taxes {
			s.list(n)
			if !skipTaxonomy(n) && t.RESTBase != "" {
				taxBase[n] = t.RESTBase
			}
		}
	}
	type termKey struct{ tax, slug string }
	termByID := map[string]map[int]termKey{} // taxonomy -> id -> key
	taxNames := make([]string, 0, len(taxBase))
	for n := range taxBase {
		taxNames = append(taxNames, n)
	}
	sort.Strings(taxNames)
	for _, tax := range taxNames {
		termByID[tax] = map[int]termKey{}
		type rt struct {
			ID          int    `json:"id"`
			Slug        string `json:"slug"`
			Name        string `json:"name"`
			Description string `json:"description"`
			Parent      int    `json:"parent"`
			Link        string `json:"link"`
		}
		var all []rt
		err := s.c.Paged(ctx, "/wp/v2/"+taxBase[tax], url.Values{"hide_empty": {"false"}}, s.opts.MaxCollection, func(raw jsontext.Value) error {
			var t rt
			if err := jsonx.Unmarshal(raw, &t, remoteOpts); err != nil {
				return err
			}
			all = append(all, t)
			termByID[tax][t.ID] = termKey{tax, t.Slug}
			return nil
		})
		if err != nil {
			d.Warnings = append(d.Warnings, fmt.Sprintf("could not read %s terms: %v", tax, err))
			continue
		}
		for _, t := range all {
			parent := ""
			if t.Parent != 0 {
				parent = termByID[tax][t.Parent].slug
			}
			d.Terms = append(d.Terms, Term{Taxonomy: tax, Slug: t.Slug, Name: html.UnescapeString(t.Name), Description: html.UnescapeString(t.Description), ParentSlug: parent, Link: t.Link, ID: strconv.Itoa(t.ID)})
		}
	}
	say(fmt.Sprintf("read %d terms", len(d.Terms)))

	// Authors.
	userSlug := map[int]string{}
	err := s.c.Paged(ctx, "/wp/v2/users", nil, s.opts.MaxCollection, func(raw jsontext.Value) error {
		var u struct {
			ID          int               `json:"id"`
			Name        string            `json:"name"`
			Slug        string            `json:"slug"`
			Description string            `json:"description"`
			Link        string            `json:"link"`
			Avatars     map[string]string `json:"avatar_urls"`
		}
		if err := jsonx.Unmarshal(raw, &u, remoteOpts); err != nil {
			return err
		}
		userSlug[u.ID] = u.Slug
		d.Authors = append(d.Authors, Author{Key: u.Slug, Name: html.UnescapeString(u.Name), Slug: u.Slug, Bio: u.Description, Link: u.Link, AvatarURL: ownAvatar(u.Avatars, d.Site.URL)})
		return nil
	})
	if err != nil {
		d.Warnings = append(d.Warnings, "could not read authors: "+err.Error())
	}
	say(fmt.Sprintf("read %d authors", len(d.Authors)))

	// Media library.
	mq := url.Values{"_fields": {mediaFields}}
	err = s.c.PagedFallback(ctx, "/wp/v2/media", mq, s.opts.MaxCollection, s.mediaOneByOne(d), func(raw jsontext.Value) error {
		var m struct {
			ID      int      `json:"id"`
			DateGMT string   `json:"date_gmt"`
			Src     string   `json:"source_url"`
			Mime    string   `json:"mime_type"`
			Alt     string   `json:"alt_text"`
			Title   rendered `json:"title"`
			Caption rendered `json:"caption"`
			Link    string   `json:"link"`
			Details struct {
				Sizes map[string]struct {
					URL string `json:"source_url"`
				} `json:"sizes"`
			} `json:"media_details"`
		}
		if err := jsonx.Unmarshal(raw, &m, remoteOpts); err != nil {
			return err
		}
		med := Media{ID: strconv.Itoa(m.ID), URL: m.Src, Mime: m.Mime, Alt: m.Alt, Title: html.UnescapeString(m.Title.Rendered),
			Caption: stripTags(m.Caption.Rendered), Date: wpTime(m.DateGMT), Link: m.Link}
		for _, sz := range m.Details.Sizes {
			if sz.URL != "" && sz.URL != m.Src {
				med.Sizes = append(med.Sizes, sz.URL)
			}
		}
		sort.Strings(med.Sizes)
		d.Media = append(d.Media, med)
		return nil
	})
	if err != nil {
		d.Warnings = append(d.Warnings, "could not read the media library: "+err.Error())
	}
	say(fmt.Sprintf("read %d media files", len(d.Media)))

	// Items.
	q := url.Values{}
	if s.c.Authed() {
		q.Set("context", "edit")
		q.Set("status", "publish,future,draft,pending,private")
	}
	seen := 0
	// Polylang ignores the lang parameter for post types it does not translate,
	// so those come back in full on every language pass: keep the first copy.
	got := map[string]bool{}
	acfItems := 0 // items whose REST answer carries ACF values
	for _, lang := range langs {
		if lang != "" {
			q.Set("lang", lang)
		}
		for _, pt := range pts {
			route := "/" + pt.ns + "/" + pt.base
			add := func(raw jsontext.Value) error {
				var p restPost
				if err := jsonx.Unmarshal(raw, &p, remoteOpts); err != nil {
					return err
				}
				key := pt.slug + "/" + strconv.Itoa(p.ID)
				if got[key] {
					return nil
				}
				got[key] = true
				var extra map[string]jsontext.Value
				_ = jsonx.Unmarshal(raw, &extra, remoteOpts)
				if hasACFValues(extra["acf"]) {
					acfItems++
				}
				seen++
				it := Item{
					ID: strconv.Itoa(p.ID), Type: pt.slug, Status: p.Status, Slug: p.Slug,
					Title: html.UnescapeString(p.Title.Rendered), Content: p.Content.Rendered, Raw: p.Content.Raw,
					Excerpt: restExcerpt(p.Excerpt, s.c.Authed()), Link: p.Link,
					Date: wpTime(p.DateGMT), Modified: wpTime(p.ModifiedGMT),
					Protected: p.Content.Protected || p.Password != "",
					Lang:      p.Lang, // empty (untranslated type): the site default, not the pass language
					Sticky:    p.Sticky,
				}
				if it.Protected && p.Content.Raw != "" {
					it.Content = p.Content.Raw // the rendered body of a protected post is the password form
				}
				it.Content, it.AdminNotices = cutAdminNotices(it.Content)
				if p.Parent != 0 {
					it.ParentID = strconv.Itoa(p.Parent)
				}
				it.MenuOrder = p.MenuOrder
				it.CommentsClosed = p.CommentStatus == "closed"
				if p.FeaturedMedia != 0 {
					it.FeaturedMedia = strconv.Itoa(p.FeaturedMedia)
				}
				if p.Author != 0 {
					it.AuthorKey = userSlug[p.Author]
					if it.AuthorKey == "" {
						it.AuthorKey = s.fetchAuthor(ctx, d, userSlug, p.Author)
					}
				}
				for tax, base := range taxBase {
					ids := intList(extra[base])
					for _, id := range ids {
						if k, ok := termByID[tax][id]; ok {
							it.Terms = append(it.Terms, TermRef{tax, k.slug})
						}
					}
				}
				sort.Slice(it.Terms, func(i, j int) bool {
					a, b := it.Terms[i], it.Terms[j]
					return a.Taxonomy+"/"+a.Slug < b.Taxonomy+"/"+b.Slug
				})
				if p.Yoast != nil && p.Yoast.Title != "" {
					it.SEO = seoFromYoast(p.Yoast)
				}
				d.Items = append(d.Items, it)
				return nil
			}
			err := s.c.Paged(ctx, route, q, s.opts.MaxItems-seen, add)
			if err == nil && pt.slug == eventType {
				s.loadEvents(ctx, d, pt.base, q, add)
			}
			if err != nil {
				if ctx.Err() == nil && pluginTypeUnreadable(pt.slug, pt.ns, err) {
					d.Warnings = append(d.Warnings, fmt.Sprintf("The content type %q could not be read and is left out: %s. It belongs to a plugin; the rest of the site is not affected.", pt.slug, shortError(err)))
					continue
				}
				if rerr := refusedError(err, s.c.Authed()); rerr != nil {
					return nil, rerr
				}
				return nil, fmt.Errorf("reading %s: %w", pt.slug, err)
			}
			say(fmt.Sprintf("read %s (%d items so far)", pt.slug, len(d.Items)))
		}
	}

	if n := langFromLinks(d, langs); n > 0 {
		say(fmt.Sprintf("Polylang sent no item languages: %d items tagged from their addresses", n))
	}
	s.leftBehind(ctx, d, acfItems)
	markShop(d, s.shopPageIDs(ctx, d))
	s.elementorPostCSS(ctx, d)
	s.notePatterns(ctx, d)
	s.widgetsLeft(ctx, d)
	s.loadSEO(ctx, d)
	readPalette(ctx, s.c, d)
	s.loadMenus(ctx, d)
	if s.c.Authed() {
		s.loadNavigation(ctx, d)
	}
	d.OldURLs = s.sitemapURLs(ctx, d)
	say(fmt.Sprintf("old sitemap lists %d URLs", len(d.OldURLs)))
	s.hiddenTypes(d)
	noteSticky(d)
	d.LeftOutURLs = formPluginURLs(s.sitemaps)
	s.eventArchive(ctx, d)
	placeEvents(d)
	leaveOutByDefault(d)
	d.Site.Permalink = inferStructure(d.Items, d.Terms)
	d.Site.Permalink = underHome(d.Site.Permalink, d.Site.HomePath)
	return d, nil
}

// notePatterns lists the synced patterns the items use, as a WXR import does.
// WordPress renders each pattern into the body, so its content comes across,
// but as a copy in every item: the raw body (edit context) still holds the
// reference, and the pattern's title comes from /wp/v2/blocks. Without the
// application password there is no raw body and nothing to say.
func (s *RESTSource) notePatterns(ctx context.Context, d *Dump) {
	if !s.c.Authed() {
		return
	}
	used := map[string]int{}
	for _, it := range d.Items {
		if it.Status == wpTrash {
			continue
		}
		for _, id := range patternRefs(it.Raw) {
			used[id]++
		}
	}
	if len(used) == 0 {
		return
	}
	ids := sortedKeys(used)
	titles := map[string]string{}
	var blocks []struct {
		ID    int      `json:"id"`
		Title rendered `json:"title"`
	}
	q := url.Values{"context": {"edit"}, "include": {strings.Join(ids, ",")}, "per_page": {"100"}, "_fields": {"id,title"}}
	if _, err := s.c.JSON(ctx, "/wp/v2/blocks", q, &blocks); err == nil {
		for _, b := range blocks {
			titles[strconv.Itoa(b.ID)] = firstNonEmpty(html.UnescapeString(b.Title.Raw), stripTags(b.Title.Rendered))
		}
	}
	for _, id := range ids {
		d.Warnings = append(d.Warnings, patternCopiedWarning(firstNonEmpty(titles[id], "#"+id), used[id]))
	}
}

func seoFromYoast(y *yoastHead) SEO {
	out := SEO{Title: html.UnescapeString(y.Title), Description: html.UnescapeString(y.Description), Canonical: y.Canonical,
		NoIndex: strings.Contains(strings.ToLower(y.Robots.Index), "noindex"), NoFollow: strings.Contains(strings.ToLower(y.Robots.Follow), "nofollow"), Source: "yoast"}
	if len(y.OGImage) > 0 {
		out.OGImage = y.OGImage[0].URL
	}
	out.OGTitle = html.UnescapeString(y.OGTitle)
	out.OGDescription = ownSocialDescription(html.UnescapeString(y.OGDescription), out.Description)
	out.XTitle = apartFrom(html.UnescapeString(y.TwitterTitle), out.OGTitle)
	out.XDescription = apartFrom(html.UnescapeString(y.TwitterDescription), html.UnescapeString(y.OGDescription))
	out.XImage = apartFrom(y.TwitterImage, out.OGImage)
	return out
}

// loadSEO fills Item.SEO. Yoast data is read per item (a collection request
// can return the same head for every item on some installs), other SEO
// plugins are read from the page's own <head>, which every plugin writes.
func (s *RESTSource) loadSEO(ctx context.Context, d *Dump) {
	plugin := ""
	for _, ns := range d.Detect.Namespaces {
		switch {
		case strings.HasPrefix(ns, "yoast/"):
			plugin = "yoast"
		case strings.HasPrefix(ns, "rankmath/") && plugin == "":
			plugin = "rankmath"
		case strings.HasPrefix(ns, "seopress/") && plugin == "":
			plugin = "seopress"
		case strings.HasPrefix(ns, "aioseo/") && plugin == "":
			plugin = "aioseo"
		case strings.HasPrefix(ns, "tsf/") && plugin == "":
			plugin = "tsf"
		case ns == "slim-seo" && plugin == "":
			// Slim SEO's route has no version; its redirection module
			// ("slim-seo-redirection") is a separate namespace.
			plugin = "slimseo"
		}
	}
	if plugin == "" {
		// The SEO Framework registers no REST routes, and a security plugin
		// can hide the others' routes: the home page's own comment names it.
		plugin = s.headSEOPlugin(ctx)
	}
	d.Detect.SEOPlugin = plugin
	if plugin == "" {
		return
	}
	bases := map[string]string{}
	for _, ct := range d.Detect.CustomTypes {
		bases[ct.Slug] = ct.RESTBase
	}
	bases["post"], bases["page"] = "posts", "pages"
	sem := make(chan struct{}, s.opts.Concurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex
	failed, closed := 0, 0
	for i := range d.Items {
		it := &d.Items[i]
		if it.Status == wpTrash {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			var seo SEO
			var err error
			if plugin == "yoast" {
				seo, err = s.yoastItem(ctx, bases[it.Type], it.ID)
			} else if it.Status == wpPublish {
				seo, err = s.headSEO(ctx, it.Link, plugin)
			}
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				failed++
				if he, ok := errors.AsType[*HTTPError](err); ok && he.Status == http.StatusServiceUnavailable {
					closed++
				}
				return
			}
			if seo.Title != "" || seo.Description != "" || seo.NoIndex || seo.NoFollow {
				it.SEO = seo
			}
		}()
	}
	wg.Wait()
	if plugin != "yoast" {
		if w := dropHoldingPageSEO(d); w != "" {
			d.Warnings = append(d.Warnings, w)
		}
	}
	markRenderedTitles(d)
	if closed > 0 {
		d.Warnings = append(d.Warnings, fmt.Sprintf("SEO data could not be read for %d items: the site answered 503, as a maintenance mode does. "+
			"Switch it off in WordPress and scan again to bring their titles and descriptions over.", closed))
		failed -= closed
	}
	s.loadTermSEO(ctx, d, plugin)
	if failed > 0 {
		d.Warnings = append(d.Warnings, fmt.Sprintf("SEO data could not be read for %d items", failed))
	}
	s.opts.Progress(fmt.Sprintf("read %s SEO data", plugin))
}

func (s *RESTSource) yoastItem(ctx context.Context, base, id string) (SEO, error) {
	var out struct {
		Y *yoastHead `json:"yoast_head_json"`
	}
	q := url.Values{"_fields": {"id,yoast_head_json"}}
	if s.c.Authed() {
		q.Set("context", "edit")
	}
	if _, err := s.c.JSON(ctx, "/wp/v2/"+base+"/"+id, q, &out); err != nil {
		return SEO{}, err
	}
	if out.Y == nil {
		return SEO{}, nil
	}
	return seoFromYoast(out.Y), nil
}

var (
	titleRe     = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`) })
	metaTagRe   = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`(?is)<meta\s+[^>]*>`) })
	linkTagRe   = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`(?is)<link\s+[^>]*>`) })
	attrPairRe  = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`(?is)([a-zA-Z:_-]+)\s*=\s*(?:"([^"]*)"|'([^']*)')`) })
	canonicalRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`(?i)rel=["']canonical["']`) })
)

func attrsOf(tag string) map[string]string {
	m := map[string]string{}
	for _, p := range attrPairRe().FindAllStringSubmatch(tag, -1) {
		v := p[2]
		if v == "" {
			v = p[3]
		}
		m[strings.ToLower(p[1])] = html.UnescapeString(v)
	}
	return m
}

// ParseHead extracts the SEO fields from a page's HTML head.
func ParseHead(page, source string) SEO {
	if i := strings.Index(strings.ToLower(page), "</head>"); i > 0 {
		page = page[:i]
	}
	out := SEO{Source: source}
	if m := titleRe().FindStringSubmatch(page); m != nil {
		out.Title = strings.TrimSpace(html.UnescapeString(m[1]))
	}
	// The X (Twitter) tags, and og:description to tell them from: plugins print
	// the social values there unless the owner set X ones apart.
	x := map[string]string{}
	ogDescription := ""
	for _, tag := range metaTagRe().FindAllString(page, -1) {
		a := attrsOf(tag)
		if k := strings.ToLower(firstNonEmpty(a["name"], a["property"])); strings.HasPrefix(k, "twitter:") && x[k] == "" {
			x[k] = strings.TrimSpace(a["content"])
		}
		if a["property"] == "og:description" && ogDescription == "" {
			ogDescription = a["content"]
		}
		switch strings.ToLower(a["name"]) {
		case "description":
			out.Description = a["content"]
		case "robots":
			// A page can carry more than one robots tag (a second SEO plugin
			// left active, or the theme's own): the strictest counts, as it
			// does for search engines.
			out.NoIndex = out.NoIndex || strings.Contains(strings.ToLower(a["content"]), "noindex")
			out.NoFollow = out.NoFollow || strings.Contains(strings.ToLower(a["content"]), "nofollow")
		}
		if a["property"] == "og:image" && out.OGImage == "" {
			out.OGImage = a["content"]
		}
		if a["property"] == "og:title" && out.OGTitle == "" {
			out.OGTitle = strings.TrimSpace(a["content"])
		}
	}
	for _, tag := range linkTagRe().FindAllString(page, -1) {
		if canonicalRe().MatchString(tag) {
			out.Canonical = attrsOf(tag)["href"]
		}
	}
	out.OGDescription = ownSocialDescription(ogDescription, out.Description)
	out.XTitle = apartFrom(x["twitter:title"], out.OGTitle)
	out.XDescription = apartFrom(x["twitter:description"], ogDescription)
	out.XImage = apartFrom(x["twitter:image"], out.OGImage)
	return out
}

func (s *RESTSource) headSEO(ctx context.Context, link, source string) (SEO, error) {
	body, _, err := s.c.Do(ctx, link, 4<<20)
	if err != nil {
		return SEO{}, err
	}
	return ParseHead(string(body), source), nil
}

func (s *RESTSource) fetchAuthor(ctx context.Context, d *Dump, userSlug map[int]string, id int) string {
	var u struct {
		Name        string `json:"name"`
		Slug        string `json:"slug"`
		Description string `json:"description"`
		Link        string `json:"link"`
	}
	if _, err := s.c.JSON(ctx, "/wp/v2/users/"+strconv.Itoa(id), nil, &u); err != nil || u.Slug == "" {
		return ""
	}
	userSlug[id] = u.Slug
	d.Authors = append(d.Authors, Author{Key: u.Slug, Name: html.UnescapeString(u.Name), Slug: u.Slug, Bio: u.Description, Link: u.Link})
	return u.Slug
}

func (s *RESTSource) loadMenus(ctx context.Context, d *Dump) {
	if !s.c.Authed() {
		return
	}
	var menus []struct {
		ID   int      `json:"id"`
		Name string   `json:"name"`
		Slug string   `json:"slug"`
		Locs []string `json:"locations"`
	}
	if _, err := s.c.JSON(ctx, "/wp/v2/menus", url.Values{"per_page": {"100"}}, &menus); err != nil {
		d.Warnings = append(d.Warnings, "could not read menus: "+err.Error())
		return
	}
	for _, m := range menus {
		menu := Menu{ID: strconv.Itoa(m.ID), Name: html.UnescapeString(m.Name), Slug: m.Slug}
		menu.Locations = m.Locs
		err := s.c.Paged(ctx, "/wp/v2/menu-items", url.Values{"menus": {strconv.Itoa(m.ID)}, "orderby": {"menu_order"}, "order": {"asc"}}, s.opts.MaxCollection, func(raw jsontext.Value) error {
			var it struct {
				ID       int            `json:"id"`
				Title    rendered       `json:"title"`
				URL      string         `json:"url"`
				Parent   int            `json:"parent"`
				Order    int            `json:"menu_order"`
				Type     string         `json:"type"`
				Object   string         `json:"object"`
				ObjectID int            `json:"object_id"`
				Target   string         `json:"target"`
				Meta     jsontext.Value `json:"meta"`
			}
			if err := jsonx.Unmarshal(raw, &it, remoteOpts); err != nil {
				return err
			}
			mi := MenuItem{ID: strconv.Itoa(it.ID), Title: html.UnescapeString(it.Title.Rendered), URL: it.URL, Type: it.Type, Object: it.Object,
				ObjectID: strconv.Itoa(it.ObjectID), NewTab: it.Target == "_blank", Order: it.Order}
			mi.Layout, mi.Mega, mi.MegaUnread = megaMenuItem(menuItemMeta(it.Meta))
			if it.Parent != 0 {
				mi.ParentID = strconv.Itoa(it.Parent)
			}
			menu.Items = append(menu.Items, mi)
			return nil
		})
		if err != nil {
			d.Warnings = append(d.Warnings, fmt.Sprintf("could not read the items of menu %q: %v", m.Name, err))
			continue
		}
		d.Menus = append(d.Menus, menu)
	}
}

// loadNavigation reads the menus of a block theme: its wp_navigation posts
// (raw blocks, edit context) and the Navigation block of its header template
// part, which says which of them the header shows.
func (s *RESTSource) loadNavigation(ctx context.Context, d *Dump) {
	var posts []navPost
	q := url.Values{"context": {"edit"}, "status": {"publish"}}
	err := s.c.Paged(ctx, "/wp/v2/navigation", q, s.opts.MaxCollection, func(raw jsontext.Value) error {
		var p struct {
			ID          int         `json:"id"`
			Slug        string      `json:"slug"`
			Status      string      `json:"status"`
			DateGMT     string      `json:"date_gmt"`
			ModifiedGMT string      `json:"modified_gmt"`
			Title       rendered    `json:"title"`
			Content     restContent `json:"content"`
		}
		if err := jsonx.Unmarshal(raw, &p, remoteOpts); err != nil {
			return err
		}
		if p.Status == wpPublish {
			posts = append(posts, navPost{ID: strconv.Itoa(p.ID), Slug: p.Slug, Title: firstNonEmpty(html.UnescapeString(p.Title.Raw), stripTags(p.Title.Rendered)),
				Body: p.Content.Raw, Date: wpTime(p.DateGMT), Modified: wpTime(p.ModifiedGMT)})
		}
		return nil
	})
	if err != nil && !restUnavailable(err) {
		d.Warnings = append(d.Warnings, "could not read the block theme menus: "+err.Error())
	}
	theme, name := themeUnknown, ""
	if d.Design != nil && d.Design.ThemeSlug != "" {
		theme, name = themeClassic, d.Design.ThemeName
		if d.Design.BlockTheme {
			theme = themeBlock
		}
	}
	var hdr headerNav
	if theme == themeBlock && len(posts) > 0 {
		hdr = s.headerNavigation(ctx)
	}
	placeNavigationMenus(d, theme, name, posts, hdr)
}

// headerNavigation reads the Navigation block of the active block theme's
// header: the part called "header" (the one the default themes' templates
// use), else the first header-area part that has a Navigation block.
func (s *RESTSource) headerNavigation(ctx context.Context) headerNav {
	var parts []struct {
		Slug    string      `json:"slug"`
		Area    string      `json:"area"`
		Content restContent `json:"content"`
	}
	if _, err := s.c.JSON(ctx, "/wp/v2/template-parts", url.Values{"context": {"edit"}, "area": {"header"}, "per_page": {"100"}}, &parts); err != nil {
		return headerNav{}
	}
	sort.SliceStable(parts, func(i, j int) bool { return parts[i].Slug == "header" && parts[j].Slug != "header" })
	for _, p := range parts {
		if p.Area != "" && p.Area != "header" {
			continue
		}
		if h := headerNavigation(p.Content.Raw); h.Found {
			return h
		}
	}
	return headerNav{}
}

// menuItemMeta returns the mega-menu plugin meta a REST menu item exposes, in the
// serialised form the item readers take. WordPress shows only meta a plugin
// registered with show_in_rest, and serves it as a JSON value: an object for a
// stored array. So an unregistered item sends [] or no key (no claim), and a
// registered setting arrives as an object of scalars, which is re-serialised
// here. A string is passed through as it is; anything else (a list, nested
// values) is ignored, so no claim is made for a shape this does not know.
func menuItemMeta(raw jsontext.Value) map[string]string {
	var all map[string]jsontext.Value
	if len(raw) == 0 || raw[0] != '{' || jsonx.Unmarshal(raw, &all, remoteOpts) != nil {
		return nil
	}
	out := map[string]string{}
	for _, k := range []string{metaMMM, metaUberA, metaUberB, metaUberT, metaQuad} {
		r, ok := all[k]
		if !ok {
			continue
		}
		var v string
		if jsonx.Unmarshal(r, &v, remoteOpts) == nil {
			out[k] = v
		} else if v, ok := serialiseScalarObject(r); ok {
			out[k] = v
		}
	}
	return out
}

// serialiseScalarObject turns a JSON object of strings, numbers and booleans into
// a serialised PHP array of strings; ok is false for any other value.
func serialiseScalarObject(raw jsontext.Value) (string, bool) {
	var obj map[string]jsontext.Value
	if len(raw) == 0 || raw[0] != '{' || jsonx.Unmarshal(raw, &obj, remoteOpts) != nil {
		return "", false
	}
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var sb strings.Builder
	sb.WriteString("a:" + strconv.Itoa(len(keys)) + ":{")
	for _, k := range keys {
		var val any
		if jsonx.Unmarshal(obj[k], &val, remoteOpts) != nil {
			return "", false
		}
		text, ok := phpScalar(val)
		if !ok {
			return "", false
		}
		sb.WriteString("s:" + strconv.Itoa(len(k)) + ":\"" + k + "\";s:" + strconv.Itoa(len(text)) + ":\"" + text + "\";")
	}
	sb.WriteString("}")
	return sb.String(), true
}

// sitemapURLs lists the URLs of the old site's sitemap (an SEO plugin's, the
// WordPress core one, or the one robots.txt names).
func (s *RESTSource) sitemapURLs(ctx context.Context, d *Dump) []string {
	// The sitemap and robots.txt belong to the site address (WordPress's home).
	// It differs from the address typed in when WordPress has its own directory
	// (home https://example.com, WordPress in https://example.com/wp), so it is
	// tried first when it is on the same host.
	bases := []string{strings.TrimRight(s.c.Base.String(), "/")}
	if home := strings.TrimRight(d.Site.URL, "/"); home != bases[0] && sameHost(home, bases[0]) {
		bases = append([]string{home}, bases...)
	}
	var candidates []string
	for _, base := range bases {
		if body, _, err := s.c.Do(ctx, base+"/robots.txt", 1<<20); err == nil {
			for _, line := range strings.Split(string(body), "\n") {
				if rest, ok := cutPrefixFold(strings.TrimSpace(line), "sitemap:"); ok {
					candidates = append(candidates, strings.TrimSpace(rest))
				}
			}
		}
	}
	for _, base := range bases {
		// ?sitemap=index is the WordPress sitemap on plain permalinks.
		for _, c := range []string{"/sitemap_index.xml", "/wp-sitemap.xml", "/sitemap.xml", "/?sitemap=index"} {
			candidates = append(candidates, base+c)
		}
	}
	for _, u := range candidates {
		b := &sitemapBudget{maps: 200, urls: 200000, read: map[string][]string{}}
		urls, err := s.readSitemap(ctx, u, 0, b)
		if err == nil && len(urls) > 0 {
			s.sitemaps = b.read
			return urls
		}
	}
	d.Warnings = append(d.Warnings, "no sitemap found: the URL audit uses the links of the imported items")
	return publishedLinks(d.Items)
}

// sameHost reports whether two http(s) addresses name the same host; the
// sitemap is only read from the host the owner gave.
func sameHost(a, b string) bool {
	ua, err1 := url.Parse(a)
	ub, err2 := url.Parse(b)
	return err1 == nil && err2 == nil && (ua.Scheme == "http" || ua.Scheme == "https") &&
		ua.Host != "" && strings.EqualFold(ua.Host, ub.Host)
}

// publishedLinks are the old addresses of the published items, for the URL
// audit when the old site has no sitemap.
func publishedLinks(items []Item) []string {
	var out []string
	for _, it := range items {
		if it.Status == wpPublish && it.Link != "" {
			out = append(out, it.Link)
		}
	}
	return out
}

type sitemapBudget struct {
	maps, urls int
	// read maps each sitemap of addresses (not an index) to its addresses.
	read map[string][]string
}

func cutPrefixFold(s, prefix string) (string, bool) {
	if len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix) {
		return s[len(prefix):], true
	}
	return s, false
}

// readSitemap reads a sitemap or sitemap index, following indexes.
func (s *RESTSource) readSitemap(ctx context.Context, u string, depth int, b *sitemapBudget) ([]string, error) {
	if depth > 3 || b.maps <= 0 || b.urls <= 0 {
		return nil, nil
	}
	b.maps--
	body, _, err := s.c.Do(ctx, u, 50<<20)
	if err != nil {
		return nil, err
	}
	kind, locs, err := ParseSitemap(body, b.urls)
	if err != nil {
		return nil, err
	}
	b.urls -= len(locs)
	if kind != "index" && b.read != nil {
		b.read[u] = locs
	}
	if kind == "index" {
		var all []string
		for _, l := range locs {
			sub, err := s.readSitemap(ctx, l, depth+1, b)
			if err != nil {
				var he *HTTPError
				if errors.As(err, &he) && he.Status == http.StatusNotFound {
					continue
				}
				return nil, err
			}
			all = append(all, sub...)
		}
		return all, nil
	}
	return locs, nil
}

// ParseSitemap returns "index" or "urlset" and the <loc> of each entry, reading
// the XML as a stream and stopping at limit entries. A limit of zero or less
// reads no entries (it is a budget that is used up, never "unlimited").
func ParseSitemap(data []byte, limit int) (kind string, locs []string, err error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	if limit <= 0 {
		return "", nil, nil
	}
	var stack []string
	for {
		tok, err := dec.Token()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return kind, locs, nil
			}
			return kind, locs, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			// Only <loc> directly under <url> or <sitemap>: image extensions
			// carry their own <image:loc> inside <image:image>.
			parent := ""
			if len(stack) > 0 {
				parent = stack[len(stack)-1]
			}
			switch {
			case t.Name.Local == "sitemapindex":
				kind = "index"
			case t.Name.Local == "urlset":
				kind = "urlset"
			case t.Name.Local == "loc" && (parent == "url" || parent == "sitemap"):
				var v string
				if err := dec.DecodeElement(&v, &t); err != nil {
					return kind, locs, err
				}
				locs = append(locs, strings.TrimSpace(v))
				if len(locs) >= limit {
					return kind, locs, nil
				}
				continue
			}
			if len(stack) >= 16 {
				return kind, locs, fmt.Errorf("sitemap nests more than 16 levels deep")
			}
			stack = append(stack, t.Name.Local)
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
}

func ownAvatar(avatars map[string]string, site string) string {
	best, bestN := "", -1
	for k, v := range avatars {
		n, _ := strconv.Atoi(k)
		if strings.HasPrefix(v, site) && n > bestN {
			best, bestN = v, n
		}
	}
	return best
}

func intList(raw jsontext.Value) []int {
	var out []int
	_ = jsonx.Unmarshal(raw, &out, remoteOpts)
	return out
}

var tagRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`(?s)<[^>]*>`) })

// restExcerpt is the excerpt the owner wrote. With the application password the
// items are read in the edit context, whose raw excerpt is empty when none was
// written; the rendered one is then WordPress's own teaser cut from the body
// ("We still [&hellip;]"), which became the page's lede and meta description.
// Without the password only the rendered excerpt is there.
func restExcerpt(e rendered, edit bool) string {
	if edit {
		return stripTags(e.Raw)
	}
	return stripTags(e.Rendered)
}

func stripTags(s string) string {
	return strings.TrimSpace(html.UnescapeString(tagRe().ReplaceAllString(s, "")))
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

// hasNamespacePrefix tells whether the REST index lists a namespace that
// starts with prefix.
func hasNamespacePrefix(namespaces []string, prefix string) bool {
	for _, ns := range namespaces {
		if strings.HasPrefix(ns, prefix) {
			return true
		}
	}
	return false
}

// redirectionPage is one page of the Redirection plugin's REST listing.
type redirectionPage struct {
	Items []any              `json:"items"`
	Total jsonNumberOrString `json:"total"`
}

// loadRedirection reads the Redirection plugin's rules and groups over REST
// (they need the application password of an administrator), so the import
// keeps them without an export file. Pages start at 0 and hold at most 200.
// A failure is a warning: the owner can still add the plugin's export file.
func (s *RESTSource) loadRedirection(ctx context.Context, d *Dump) {
	const perPage = 200
	read := func(route string, limit int) ([]any, error) {
		var all []any
		for page := 0; ; page++ {
			var p redirectionPage
			q := url.Values{"per_page": {strconv.Itoa(perPage)}, "page": {strconv.Itoa(page)}}
			if _, err := s.c.JSON(ctx, route, q, &p); err != nil {
				return nil, err
			}
			all = append(all, p.Items...)
			total, _ := strconv.Atoi(string(p.Total))
			if len(p.Items) < perPage || len(all) >= total || len(all) >= limit {
				return all, nil
			}
		}
	}
	warn := func(err error) {
		d.Warnings = append(d.Warnings, "could not read the Redirection plugin's rules with the application password ("+err.Error()+"): add its export file on the Options step")
	}
	items, err := read("/redirection/v1/redirect", 2*MaxRedirectRules)
	if err != nil {
		warn(err)
		return
	}
	groups, err := read("/redirection/v1/group", 1000)
	if err != nil {
		warn(err)
		return
	}
	d.SiteRedirects = RedirectsFromRedirectionREST(items, groups)
	s.opts.Progress(fmt.Sprintf("read %d Redirection rules", len(items)))
}

func appendUnique(list []string, v string) []string {
	if hasString(list, v) {
		return list
	}
	return append(list, v)
}

func hasString(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

// inferStructure finds the permalink structure the published posts share.
// A first pass reads every segment but the slug as fixed text or a date or id
// token. When that leaves posts disagreeing, a second pass also reads a
// segment run that is one of the post's categories as %category%, and a
// segment that is its author as %author%: with /%category%/%postname%/ the
// first pass sees /news/%postname%/ for one post and /tips/%postname%/ for
// another, and would take the commoner one as a fixed prefix for all of them.
func inferStructure(items []Item, terms []Term) string {
	literal, literalN, n := voteStructure(items, nil)
	if literalN == n {
		return literal // every post agrees, even a site that files all of them under one category
	}
	paths := categoryPaths(terms)
	byTerms, byTermsN, _ := voteStructure(items, paths)
	if byTermsN > literalN {
		return byTerms
	}
	return literal
}

// voteStructure infers the structure of up to 50 published posts and returns
// the commonest, how many posts gave it, and how many posts were read.
// catPaths maps a category slug to its path of slugs from the root; nil reads
// no %category% or %author% segment.
func voteStructure(items []Item, catPaths map[string][]string) (best string, bestN, n int) {
	counts := map[string]int{}
	for _, it := range items {
		if it.Type != "post" || it.Status != wpPublish || it.Link == "" {
			continue
		}
		var cats [][]string
		author := ""
		if catPaths != nil {
			for _, t := range it.Terms {
				if p := catPaths[t.Slug]; t.Taxonomy == "category" && len(p) > 0 {
					cats = append(cats, p)
				}
			}
			author = it.AuthorKey
		}
		if s := inferPermalink(it.Link, it.Slug, it.ID, it.Date, cats, author); s != "" {
			counts[s]++
		}
		if n++; n >= 50 {
			break
		}
	}
	for s, c := range counts {
		if c > bestN || (c == bestN && s < best) {
			best, bestN = s, c
		}
	}
	return best, bestN, n
}

// categoryPaths maps each category slug to the slugs from its root category
// down to it, decoded and lower-cased as they appear in a permalink.
func categoryPaths(terms []Term) map[string][]string {
	parent := map[string]string{}
	for _, t := range terms {
		if t.Taxonomy == "category" {
			parent[t.Slug] = t.ParentSlug
		}
	}
	out := map[string][]string{}
	for slug := range parent {
		var path []string
		for s, depth := slug, 0; s != "" && depth < 16; s, depth = parent[s], depth+1 {
			path = append([]string{strings.ToLower(decodeSlug(s))}, path...)
		}
		out[slug] = path
	}
	return out
}

// wpID is an attachment id that WordPress sends as a number or a string; unset is 0.
type wpID int

func (n *wpID) UnmarshalJSON(b []byte) error {
	f, err := strconv.ParseFloat(strings.Trim(strings.TrimSpace(string(b)), `"`), 64)
	if err != nil || f < 0 || f > 1<<31 {
		f = 0
	}
	*n = wpID(f)
	return nil
}

// designBodyMax caps one global styles response.
const designBodyMax = 1 << 20

// design reads the active theme, its global styles and the site logo and icon. It
// needs the application password, so callers use it only when authenticated. A route
// that is not there (401, 403, 404) is normal and silent; other failures are warnings
// only for block themes, which are the ones that must have global styles.
func (s *RESTSource) design(ctx context.Context, logoID, iconID int, warn func(string)) *DesignInput {
	in := &DesignInput{}
	var themes []struct {
		Stylesheet string `json:"stylesheet"`
		Template   string `json:"template"`
		Name       any    `json:"name"`
		// is_block_theme is missing before WordPress 6.3. No other field tells a block
		// theme from a classic one that ships a theme.json (both report block-templates
		// support), so an absent field counts as classic and the static read is used.
		BlockTheme *bool `json:"is_block_theme"`
	}
	if _, err := s.c.JSON(ctx, "/wp/v2/themes", url.Values{"status": {"active"}}, &themes); err == nil && len(themes) > 0 {
		t := themes[0]
		in.ThemeSlug, in.ThemeTemplate = strings.ToLower(t.Stylesheet), strings.ToLower(t.Template)
		in.BlockTheme = t.BlockTheme != nil && *t.BlockTheme
		switch n := t.Name.(type) {
		case string:
			in.ThemeName = html.UnescapeString(n)
		case map[string]any:
			name, _ := n["raw"].(string)
			if name == "" {
				name, _ = n["rendered"].(string)
			}
			in.ThemeName = html.UnescapeString(name)
		}
	}
	if in.ThemeSlug != "" && !strings.ContainsAny(in.ThemeSlug, "/?#\\ ") {
		body, links, err := s.designStyles(ctx, "/wp/v2/global-styles/themes/"+in.ThemeSlug, nil)
		switch {
		case err == nil:
			in.GlobalStyles = body
			if id := userStylesID(links); id != "" {
				if user, _, err := s.designStyles(ctx, "/wp/v2/global-styles/"+id, url.Values{"context": {"edit"}}); err == nil {
					in.UserStyles = user
				}
			}
		case !restUnavailable(err) && in.BlockTheme:
			warn("design: could not read the theme's global styles: " + err.Error())
		}
	}
	in.LogoURL, in.LogoMime = s.designMedia(ctx, logoID)
	in.IconURL, in.IconMime = s.designMedia(ctx, iconID)
	if in.ThemeSlug == "" && in.LogoURL == "" && in.IconURL == "" {
		return nil
	}
	return in
}

// restUnavailable reports whether err says the route is absent or not allowed.
func restUnavailable(err error) bool {
	var he *HTTPError
	return errors.As(err, &he) && (he.Status == http.StatusUnauthorized || he.Status == http.StatusForbidden || he.Status == http.StatusNotFound)
}

// designStyles reads one global styles body (capped) and the _links of the response.
func (s *RESTSource) designStyles(ctx context.Context, route string, q url.Values) ([]byte, map[string]any, error) {
	body, _, err := s.c.Do(ctx, s.c.restURL(route, q), designBodyMax)
	if err != nil {
		return nil, nil, err
	}
	var env struct {
		Links map[string]any `json:"_links"`
	}
	_ = jsonx.Unmarshal(body, &env, remoteOpts)
	return body, env.Links, nil
}

// userStylesID finds the id of the owner's global styles in the _links of the theme's.
func userStylesID(links map[string]any) string {
	for _, key := range []string{"wp:user-global-styles", "https://api.w.org/user-global-styles"} {
		list, _ := links[key].([]any)
		for _, l := range list {
			href, _ := dig(l, "href").(string)
			if i := strings.LastIndexByte(strings.TrimRight(href, "/"), '/'); i >= 0 {
				id := strings.TrimRight(href, "/")[i+1:]
				if n, err := strconv.Atoi(id); err == nil && n > 0 {
					return id
				}
			}
		}
	}
	return ""
}

// designMedia resolves an attachment id to its URL and type; empty when there is none.
func (s *RESTSource) designMedia(ctx context.Context, id int) (src, mime string) {
	if id <= 0 {
		return "", ""
	}
	var m struct {
		Src  string `json:"source_url"`
		Mime string `json:"mime_type"`
	}
	q := url.Values{"_fields": {"source_url,mime_type"}}
	if _, err := s.c.JSON(ctx, "/wp/v2/media/"+strconv.Itoa(id), q, &m); err != nil {
		return "", ""
	}
	return m.Src, m.Mime
}

// langFromLinks tags the items Polylang sent without a language. Polylang
// (the free plugin) lists its languages over REST but sends no language with
// an item and ignores ?lang=, so every language came back untagged and was
// published as the site language. Polylang puts a language other than the
// default in the address, as the first directory (/fr/a-propos/) or as
// ?lang=fr; any other item stays untagged, which is the site language. It
// returns the number of items it tagged, 0 when the site has fewer than two
// languages or an item already carries one.
func langFromLinks(d *Dump, langs []string) int {
	known := map[string]bool{}
	for _, l := range langs {
		if l != "" {
			known[strings.ToLower(l)] = true
		}
	}
	if len(known) < 2 {
		return 0
	}
	for _, it := range d.Items {
		if it.Lang != "" {
			return 0 // the site sends languages: nothing to infer
		}
	}
	home := strings.TrimRight(pathOf(d.Site.URL), "/")
	def := strings.ToLower(d.Detect.DefaultLang)
	n := 0
	for i := range d.Items {
		it := &d.Items[i]
		u, err := url.Parse(it.Link)
		if err != nil || it.Link == "" {
			continue
		}
		lang := strings.ToLower(u.Query().Get("lang"))
		if !known[lang] {
			lang = ""
			if segs := splitPath(strings.TrimPrefix(u.Path, home)); len(segs) > 0 && known[strings.ToLower(segs[0])] {
				lang = strings.ToLower(segs[0])
			}
		}
		if lang != "" && lang != def {
			it.Lang = lang // an item left untagged is in the site language
			n++
		}
	}
	return n
}

// hasACFValues reports whether an item's "acf" field (Advanced Custom Fields
// adds it when a field group is shown in the REST API) holds any value. ACF
// sends [] for an item without fields.
func hasACFValues(raw jsontext.Value) bool {
	var m map[string]jsontext.Value
	if len(raw) == 0 || raw[0] != '{' || jsonx.Unmarshal(raw, &m, remoteOpts) != nil {
		return false
	}
	for _, v := range m {
		if s := strings.TrimSpace(string(v)); s != "null" && s != `""` && s != "[]" && s != "false" {
			return true
		}
	}
	return false
}

// leftBehind adds a scan warning for content of the old site that an import
// from its address does not bring across, but an export file does: comments,
// and Advanced Custom Fields values. The owner otherwise learns of it only by
// missing them after the move.
func (s *RESTSource) leftBehind(ctx context.Context, d *Dump, acfItems int) {
	var none []struct{}
	if hdr, err := s.c.JSON(ctx, "/wp/v2/comments", url.Values{"per_page": {"1"}, "_fields": {"id"}}, &none); err == nil {
		if n, _ := strconv.Atoi(hdr.Get("X-WP-Total")); n > 0 {
			what, them := plural(n, "published comment is", "published comments are"), "them"
			if n == 1 {
				them = "it"
			}
			d.Warnings = append(d.Warnings, fmt.Sprintf("%s not read over the site's address: to keep %s, import an export file instead (in WordPress: Tools > Export > All content)", what, them))
		}
	}
	acf := acfItems > 0
	if !acf && s.c.Authed() {
		var plugins []struct {
			Plugin string `json:"plugin"`
			Status string `json:"status"`
		}
		if _, err := s.c.JSON(ctx, "/wp/v2/plugins", url.Values{"_fields": {"plugin,status"}}, &plugins); err == nil {
			for _, p := range plugins {
				name := strings.SplitN(p.Plugin, "/", 2)[0]
				if p.Status == "active" && (name == "advanced-custom-fields" || name == "advanced-custom-fields-pro" || name == "secure-custom-fields") {
					acf = true
				}
			}
		}
	}
	switch {
	case acfItems > 0:
		have := fmt.Sprintf("%d items have", acfItems)
		if acfItems == 1 {
			have = "1 item has"
		}
		d.Warnings = append(d.Warnings, "Advanced Custom Fields: "+have+" custom field values, which are not read over the site's address: to keep them, import an export file instead (in WordPress: Tools > Export > All content)")
	case acf:
		d.Warnings = append(d.Warnings, "Advanced Custom Fields is active: custom field values are not read over the site's address: to keep them, import an export file instead (in WordPress: Tools > Export > All content)")
	}
}

// restHasArchive reads a REST has_archive: true, or a string naming the
// archive's slug. Anything else means no archive.
func restHasArchive(v any) (bool, string) {
	switch x := v.(type) {
	case bool:
		return x, ""
	case string:
		if s := strings.Trim(strings.TrimSpace(x), "/"); s != "" && !strings.Contains(s, "//") {
			return true, s
		}
	}
	return false, ""
}
