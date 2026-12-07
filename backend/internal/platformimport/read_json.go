package platformimport

import (
	"bytes"
	"encoding/json/jsontext"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/redirect"
	"hatamoto.dev/core/internal/taxonomy"
)

// siteURLPlaceholder stands for the site address in exported HTML and image fields.
const siteURLPlaceholder = "__GHOST_URL__"

// flexID reads an identifier that exports write as a string or a number.
type flexID string

func (f *flexID) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if bytes.Equal(b, []byte("null")) {
		*f = ""
		return nil
	}
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := jsonx.Unmarshal(b, &s); err != nil {
			return err
		}
		*f = flexID(s)
		return nil
	}
	*f = flexID(b)
	return nil
}

// The export has no field for an email address, so none can be read.
type jsonExport struct {
	DB []struct {
		Data jsonData `json:"data"`
	} `json:"db"`
}

type jsonData struct {
	Posts        []jsonPost `json:"posts"`
	Tags         []jsonTag  `json:"tags"`
	Users        []jsonUser `json:"users"`
	PostsTags    []jsonLink `json:"posts_tags"`
	PostsAuthors []jsonLink `json:"posts_authors"`
	Products     []struct {
		ID   flexID `json:"id"`
		Name string `json:"name"`
	} `json:"products"`
	PostsProducts []jsonLink `json:"posts_products"`
	Settings      []struct {
		Key   string         `json:"key"`
		Value jsontext.Value `json:"value"`
	} `json:"settings"`
}

type jsonLink struct {
	PostID    flexID `json:"post_id"`
	TagID     flexID `json:"tag_id"`
	AuthorID  flexID `json:"author_id"`
	ProductID flexID `json:"product_id"`
	SortOrder int    `json:"sort_order"`
}

type jsonPost struct {
	ID           flexID `json:"id"`
	Title        string `json:"title"`
	Slug         string `json:"slug"`
	HTML         string `json:"html"`
	Excerpt      string `json:"custom_excerpt"`
	FeatureImage string `json:"feature_image"`
	Type         string `json:"type"`
	Status       string `json:"status"`
	Visibility   string `json:"visibility"`
	PublishedAt  string `json:"published_at"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
	AuthorID     flexID `json:"author_id"`
}

type jsonTag struct {
	ID          flexID `json:"id"`
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Description string `json:"description"`
}

type jsonUser struct {
	ID           flexID `json:"id"`
	Name         string `json:"name"`
	Slug         string `json:"slug"`
	Bio          string `json:"bio"`
	ProfileImage string `json:"profile_image"`
}

type jsonRedirect struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// readJSON reads a content JSON export. redirects is the optional
// redirects.json that came with it (nil when there is none).
func readJSON(data, redirects []byte, name string) (*Export, error) {
	var in jsonExport
	if err := jsonx.Unmarshal(data, &in, jsonx.StoredLoose); err != nil || len(in.DB) == 0 {
		return nil, fmt.Errorf("%w: %s is not a content export", ErrUnknownFormat, name)
	}
	d := in.DB[0].Data
	lim := DefaultLimits()
	if len(d.Posts) > lim.Items || len(d.Tags) > lim.Items || len(d.Users) > lim.Items {
		return nil, fmt.Errorf("%w: more than %d posts, tags or authors", ErrUnsafeArchive, lim.Items)
	}
	exp := &Export{Source: SourceGhost, File: name}
	for _, s := range d.Settings {
		var v string
		if jsonx.Unmarshal(s.Value, &v, jsonx.StoredLoose) != nil {
			continue
		}
		switch s.Key {
		case "url":
			exp.SiteURL = strings.TrimRight(strings.TrimSpace(v), "/")
		case "title":
			exp.Title = capRunes(strings.TrimSpace(v), maxTitleRunes)
		}
	}
	switch {
	case exp.SiteURL != "":
		exp.Ref = exp.SiteURL
	case taxonomy.Slugify(exp.Title) != "":
		exp.Ref = taxonomy.Slugify(exp.Title)
	default:
		exp.Ref = "export"
	}
	fill := func(s string) string {
		if exp.SiteURL == "" {
			return s
		}
		return strings.ReplaceAll(s, siteURLPlaceholder, exp.SiteURL)
	}

	tags := map[flexID]jsonTag{}
	for _, t := range d.Tags {
		if strings.HasPrefix(t.Name, "#") {
			continue // internal tag
		}
		tags[t.ID] = t
		exp.Tags = append(exp.Tags, Tag{ID: string(t.ID), Name: capRunes(t.Name, maxTitleRunes), Slug: capRunes(t.Slug, maxSlugRunes),
			Description: t.Description, OldPath: normPath("/tag/" + t.Slug)})
	}
	for _, u := range d.Users {
		exp.Authors = append(exp.Authors, Author{ID: string(u.ID), Name: capRunes(u.Name, maxTitleRunes), Slug: capRunes(u.Slug, maxSlugRunes),
			Bio: u.Bio, Avatar: fill(u.ProfileImage), OldPath: normPath("/author/" + u.Slug)})
	}
	authorIDs := map[flexID]bool{}
	for _, u := range d.Users {
		authorIDs[u.ID] = true
	}
	productName := map[flexID]string{}
	for _, p := range d.Products {
		productName[p.ID] = p.Name
	}
	tagsOf := ordered(d.PostsTags, func(l jsonLink) (flexID, flexID) { return l.PostID, l.TagID })
	authorsOf := ordered(d.PostsAuthors, func(l jsonLink) (flexID, flexID) { return l.PostID, l.AuthorID })
	tiersOf := ordered(d.PostsProducts, func(l jsonLink) (flexID, flexID) { return l.PostID, l.ProductID })

	for _, jp := range d.Posts {
		exp.Posts = append(exp.Posts, jsonToPost(exp, jp, fill, tags, authorIDs, productName, tagsOf, authorsOf, tiersOf))
	}
	if len(d.Posts) == 0 {
		exp.Warnings = append(exp.Warnings, "the export holds no posts")
	}
	if err := readRedirects(exp, redirects); err != nil {
		return nil, err
	}
	exp.NotImported = append(exp.NotImported, Skipped{What: "comments", Count: 0, Note: "not in this export"})
	exp.NeedsAuthor = len(exp.Authors) == 0
	return exp, nil
}

// ordered groups links by post, in sort_order then file order.
func ordered(links []jsonLink, pair func(jsonLink) (post, other flexID)) map[flexID][]flexID {
	idx := make([]int, len(links))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool { return links[idx[a]].SortOrder < links[idx[b]].SortOrder })
	out := map[flexID][]flexID{}
	for _, i := range idx {
		p, o := pair(links[i])
		if p != "" && o != "" {
			out[p] = append(out[p], o)
		}
	}
	return out
}

func jsonToPost(exp *Export, jp jsonPost, fill func(string) string, tags map[flexID]jsonTag, authors map[flexID]bool,
	productName map[flexID]string, tagsOf, authorsOf, tiersOf map[flexID][]flexID) Post {
	p := Post{
		ID: string(jp.ID), Kind: KindPost, Title: capRunes(jp.Title, maxTitleRunes), Slug: capRunes(jp.Slug, maxSlugRunes),
		HTML: fill(jp.HTML), Excerpt: capRunes(strings.TrimSpace(jp.Excerpt), maxSubtitleRunes), FeatureImage: fill(jp.FeatureImage),
		Status: StatusDraft,
	}
	if jp.Type == "page" {
		p.Kind = KindPage
	}
	if p.Title == "" {
		p.Title = p.Slug
	}
	if p.Slug == "" {
		p.Slug = taxonomy.Slugify(p.Title)
	}
	p.CreatedAt, _ = parseTime(jp.CreatedAt)
	p.UpdatedAt, _ = parseTime(jp.UpdatedAt)
	published, hasDate := parseTime(jp.PublishedAt)
	switch jp.Status {
	case "published", "sent":
		if hasDate {
			p.Status, p.PublishedAt = StatusPublished, published
		} else {
			exp.Warnings = append(exp.Warnings, p.Title+": no publish date, imported as a draft")
		}
	case "scheduled":
		if hasDate {
			p.Status, p.PublishedAt = StatusScheduled, published
		}
	}
	switch jp.Visibility {
	case "members":
		p.Access = Access{Level: "members"}
	case "paid":
		p.Access = Access{Level: "paid"}
	case "tiers":
		p.Access = Access{Level: "tiers"}
		for _, pid := range tiersOf[jp.ID] {
			if n := productName[pid]; n != "" {
				p.Access.Tiers = append(p.Access.Tiers, n)
			}
		}
		if len(p.Access.Tiers) == 0 {
			p.Access = Access{Level: "paid"}
			exp.Warnings = append(exp.Warnings, p.Title+": visible to tiers but no tier is named in the export, imported as paid")
		}
	case "", "public":
		p.Access = Access{Level: "public"}
	default:
		p.Access = Access{Level: "paid"}
		exp.Warnings = append(exp.Warnings, fmt.Sprintf("%s: unknown visibility %q, imported as paid", p.Title, jp.Visibility))
	}
	if strings.TrimSpace(p.HTML) == "" {
		p.Status = StatusDraft
		exp.Warnings = append(exp.Warnings, p.Title+": no HTML in the export, imported as a draft")
	}
	for _, a := range authorsOf[jp.ID] {
		if authors[a] {
			p.AuthorIDs = append(p.AuthorIDs, string(a))
		}
	}
	if len(p.AuthorIDs) == 0 && authors[jp.AuthorID] {
		p.AuthorIDs = []string{string(jp.AuthorID)}
	}
	for _, t := range tagsOf[jp.ID] {
		if _, ok := tags[t]; ok {
			p.TagIDs = append(p.TagIDs, string(t))
		}
	}
	if p.Status == StatusPublished && p.Slug != "" {
		p.OldPaths = []string{normPath("/" + p.Slug)}
	}
	return p
}

// readRedirects adds the literal entries of redirects.json; patterns and
// redirects to another site are listed as not imported.
func readRedirects(exp *Export, data []byte) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	var list []jsonRedirect
	if err := jsonx.Unmarshal(data, &list, jsonx.StoredLoose); err != nil {
		return fmt.Errorf("%w: redirects.json is not a list of redirects", ErrUnknownFormat)
	}
	var patterns, foreign int
	for _, r := range list {
		from, ok := literalFrom(r.From)
		if !ok {
			patterns++
			continue
		}
		to, ok := localTarget(r.To, exp.SiteURL)
		if !ok || !redirect.SafeLocation(to, false) {
			foreign++
			continue
		}
		if from != "" && from != to {
			exp.Redirects = append(exp.Redirects, Redirect{From: from, To: to})
		}
	}
	if patterns > 0 {
		exp.NotImported = append(exp.NotImported, Skipped{What: "redirect pattern", Count: patterns, Note: "only literal addresses are imported"})
	}
	if foreign > 0 {
		exp.NotImported = append(exp.NotImported, Skipped{What: "redirect to another site", Count: foreign})
	}
	return nil
}

// literalFrom returns the path of a redirect source that is not a pattern.
func literalFrom(from string) (string, bool) {
	s := strings.TrimSpace(from)
	s = strings.TrimPrefix(s, "^")
	for _, suffix := range []string{"/?$", "$"} {
		if strings.HasSuffix(s, suffix) {
			s = strings.TrimSuffix(s, suffix)
			break
		}
	}
	if s == "" || strings.ContainsAny(s, redirectPatternChars) || !strings.HasPrefix(s, "/") {
		return "", false
	}
	return normPath(s), true
}

// localTarget returns to as a path when it is one, or a URL on siteURL's host.
func localTarget(to, siteURL string) (string, bool) {
	to = strings.TrimSpace(to)
	if strings.HasPrefix(to, "/") && !strings.HasPrefix(to, "//") {
		return normPath(to), true
	}
	u, err := url.Parse(to)
	site, serr := url.Parse(siteURL)
	if err != nil || serr != nil || (u.Scheme != "http" && u.Scheme != "https") || site.Host == "" || !strings.EqualFold(u.Host, site.Host) {
		return "", false
	}
	p := u.EscapedPath()
	if u.RawQuery != "" {
		p += "?" + u.RawQuery
	}
	return normPath(p), p != ""
}
