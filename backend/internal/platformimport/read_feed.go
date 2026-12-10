package platformimport

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"strings"

	"hatamoto.dev/core/internal/taxonomy"
)

// readFeed reads an RSS 2.0 or Atom feed. It never touches the network.
func readFeed(data []byte, name string, lim Limits) (*Export, error) {
	d := newSafeDecoder(bytes.NewReader(data), lim)
	var (
		root       string
		head       = &node{}
		items      []*node
		childLevel int
	)
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if errors.Is(err, ErrTooComplex) || errors.Is(err, ErrUnknownFormat) {
				return nil, err
			}
			return nil, fmt.Errorf("%w: %s: %v", ErrUnknownFormat, name, err)
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch {
		case root == "":
			if start.Name.Local != "rss" && start.Name.Local != "feed" {
				return nil, fmt.Errorf("%w: %s is not an RSS or Atom feed", ErrUnknownFormat, name)
			}
			root = start.Name.Local
			childLevel = map[string]int{"rss": 3, "feed": 2}[root]
		case start.Name.Local == "item" || start.Name.Local == "entry":
			n, err := d.readNode(start)
			if err != nil {
				return nil, err
			}
			if len(items) >= lim.Items {
				return nil, fmt.Errorf("%w: more than %d items", ErrTooComplex, lim.Items)
			}
			items = append(items, n)
		case d.depth == childLevel:
			n, err := d.readNode(start)
			if err != nil {
				return nil, err
			}
			head.children = append(head.children, n)
		}
	}
	if root == "" {
		return nil, fmt.Errorf("%w: %s is not an RSS or Atom feed", ErrUnknownFormat, name)
	}
	return buildFeed(root, head, items, name), nil
}

func buildFeed(root string, head *node, items []*node, name string) *Export {
	exp := &Export{Source: SourceFeed, File: name, Title: capRunes(head.str("title"), maxTitleRunes)}
	var self, alt string
	for _, l := range head.all("link") {
		switch rel := l.attrs["rel"]; {
		case rel == "self":
			self = l.attrs["href"]
		case root == "feed" && (rel == "alternate" || rel == ""):
			alt = l.attrs["href"]
		case root == "rss" && rel == "":
			alt = strings.TrimSpace(l.text.String())
		}
	}
	exp.SiteURL = alt
	switch {
	case root == "rss" && alt != "":
		exp.Ref = alt
	case root == "feed" && self != "":
		exp.Ref = self
	case head.str("id") != "":
		exp.Ref = head.str("id")
	case taxonomy.Slugify(exp.Title) != "":
		exp.Ref = taxonomy.Slugify(exp.Title)
	default:
		exp.Ref = "export"
	}
	feedAuthor := ""
	if a := head.child("author"); a != nil {
		feedAuthor = capRunes(a.str("name"), maxTitleRunes)
	}

	authors, tags := map[string]bool{}, map[string]bool{}
	for _, it := range items {
		p := feedPost(exp, root, it, feedAuthor, authors, tags)
		exp.Posts = append(exp.Posts, p)
		if len(p.AuthorIDs) == 0 {
			exp.NeedsAuthor = true
		}
	}
	if len(exp.Posts) == 0 {
		exp.Warnings = append(exp.Warnings, "the feed holds no items")
	}
	return exp
}

func feedPost(exp *Export, root string, it *node, feedAuthor string, authors, tags map[string]bool) Post {
	p := Post{Kind: KindPost, Status: StatusDraft, Title: capRunes(it.str("title"), maxTitleRunes)}
	var link, summary, body, dateText string
	fields := map[string]string{}
	set := func(key, v string) {
		if v = strings.TrimSpace(v); v != "" {
			fields[key] = v
		}
	}
	enclosure := func(e *node, hrefAttr string) {
		if u := strings.TrimSpace(e.attrs[hrefAttr]); isHTTPURL(u) {
			set(FieldAudioURL, u)
			set(FieldAudioLength, e.attrs["length"])
			set(FieldAudioType, e.attrs["type"])
		}
	}
	if root == "rss" {
		link = it.str("link")
		p.ID = it.str("guid")
		set(FieldGUID, p.ID)
		if e := it.child("enclosure"); e != nil {
			enclosure(e, "url")
		}
		dateText = it.str("pubDate")
		body = it.str("encoded")
		summary = it.str("description")
	} else {
		for _, l := range it.all("link") {
			if r := l.attrs["rel"]; r == "alternate" || r == "" {
				link = l.attrs["href"]
				break
			}
		}
		p.ID = it.str("id")
		set(FieldGUID, p.ID)
		for _, l := range it.all("link") {
			if l.attrs["rel"] == "enclosure" {
				enclosure(l, "href")
				break
			}
		}
		dateText = it.str("published")
		if dateText == "" {
			dateText = it.str("updated")
		}
		summary = it.str("summary")
		if c := it.child("content"); c != nil {
			if c.attrs["type"] == "xhtml" {
				exp.Warnings = append(exp.Warnings, p.Title+": XHTML content is not supported, the summary is used")
			} else {
				body = strings.TrimSpace(c.text.String())
			}
		}
	}
	if p.ID == "" {
		p.ID = link
	}
	set(FieldDuration, it.itunes("duration"))
	set(FieldSeason, it.itunes("season"))
	set(FieldEpisode, it.itunes("episode"))
	set(FieldEpisodeType, it.itunes("episodeType"))
	set(FieldExplicit, it.itunes("explicit"))
	if len(fields) > 0 {
		p.Fields = fields
	}
	u, _ := url.Parse(link)
	absolute := u != nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
	if absolute {
		p.Slug = taxonomy.Slugify(path.Base(strings.TrimRight(u.Path, "/")))
	}
	if p.Slug == "" || p.Slug == "." {
		p.Slug = taxonomy.Slugify(p.Title)
	}
	p.Slug = capRunes(p.Slug, maxSlugRunes)
	if p.Title == "" {
		p.Title = p.Slug
	}
	switch {
	case body != "":
		p.HTML = body
	case fields[FieldAudioURL] != "":
		// An item that carries audio is a full item: its summary is the notes.
		p.HTML = summary
	default:
		p.HTML, p.SummaryOnly = summary, true
		exp.Warnings = append(exp.Warnings, p.Title+": the feed has only a summary, imported as a draft")
	}
	if t, ok := parseTime(dateText); ok {
		p.PublishedAt = t
		if !p.SummaryOnly {
			p.Status = StatusPublished
		}
	} else if !p.SummaryOnly {
		exp.Warnings = append(exp.Warnings, p.Title+": no valid date, imported as a draft")
	}
	if p.Status == StatusPublished && absolute {
		if op := normPath(u.EscapedPath()); op != "" && op != "/" {
			p.OldPaths = []string{op}
		}
	}

	names := []string{}
	if root == "rss" {
		names = append(names, it.str("creator"))
	} else if a := it.child("author"); a != nil {
		names = append(names, a.str("name"))
	} else {
		names = append(names, feedAuthor)
	}
	for _, n := range names {
		if id := feedAuthorID(exp, n, authors); id != "" {
			p.AuthorIDs = append(p.AuthorIDs, id)
		}
	}
	for _, c := range it.all("category") {
		label := strings.TrimSpace(c.text.String())
		if root == "feed" {
			label = strings.TrimSpace(c.attrs["term"])
		}
		if id := taxonomy.Slugify(label); id != "" {
			if !tags[id] {
				tags[id] = true
				exp.Tags = append(exp.Tags, Tag{ID: id, Name: capRunes(label, maxTitleRunes), Slug: id})
			}
			p.TagIDs = append(p.TagIDs, id)
		}
	}
	return p
}

func feedAuthorID(exp *Export, name string, seen map[string]bool) string {
	name = capRunes(strings.TrimSpace(name), maxTitleRunes)
	id := taxonomy.Slugify(name)
	if id == "" {
		return ""
	}
	if !seen[id] {
		seen[id] = true
		exp.Authors = append(exp.Authors, Author{ID: id, Name: name, Slug: id})
	}
	return id
}
