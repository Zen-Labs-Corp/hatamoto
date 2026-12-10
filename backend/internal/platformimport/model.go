package platformimport

import (
	"strings"
	"time"
)

// Import sources. The names are functional labels of import screens and the CLI.
const (
	SourceSubstack = "substack"
	SourceGhost    = "ghost"
	SourceFeed     = "feed"
)

// Sources lists the supported import sources.
func Sources() []string { return []string{SourceSubstack, SourceGhost, SourceFeed} }

// Valid reports whether s is a supported import source.
func Valid(s string) bool {
	for _, v := range Sources() {
		if v == s {
			return true
		}
	}
	return false
}

// Phases are the steps of an import run, in order.
var Phases = []string{"inspect", "media", "authors", "terms", "content", "redirects", "finish", "audit"}

// Access is the audience of a post as the source states it. Level is one of
// public, members, paid or tiers; Tiers holds tier names (not slugs).
type Access struct {
	Level string
	Tiers []string
}

// Post kinds and statuses.
const (
	KindPost = "post"
	KindPage = "page"

	StatusPublished = "published"
	StatusDraft     = "draft"
	StatusScheduled = "scheduled"
)

// Post is one post or page of an export.
type Post struct {
	ID, Kind, Title, Slug, HTML, Excerpt, FeatureImage, Status string
	Access                                                     Access
	PublishedAt, CreatedAt, UpdatedAt                          time.Time
	AuthorIDs, TagIDs                                          []string
	// OldPaths are the addresses the post had: normalised, leading "/", no trailing "/".
	OldPaths    []string
	SummaryOnly bool
	// Fields are a feed item's extra values by FeedField key (raw text); other sources leave it nil.
	Fields map[string]string
}

// Author is a byline of the source. It never carries an email address.
type Author struct{ ID, Name, Slug, Bio, Avatar, OldPath string }

// Tag is a tag or category of the source.
type Tag struct{ ID, Name, Slug, Description, OldPath string }

// Redirect is a literal redirect of the source's own redirects file.
type Redirect struct{ From, To string }

// Skipped is something the export holds that is not imported.
type Skipped struct {
	What  string `json:"what"`
	Count int    `json:"count"`
	Note  string `json:"note,omitzero"`
}

// Export is the source-neutral content of one file.
type Export struct {
	Source, Ref, Title, SiteURL, File string
	Posts                             []Post
	Authors                           []Author
	Tags                              []Tag
	Redirects                         []Redirect
	NotImported                       []Skipped
	Warnings                          []string
	// NeedsAuthor is true when the source names no authors: the owner picks one.
	NeedsAuthor bool
}

// normPath trims one trailing slash and makes sure a path starts with "/".
// "" stays "" and "/" stays "/".
func normPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	if len(p) > 1 {
		p = strings.TrimRight(p, "/")
		if p == "" {
			p = "/"
		}
	}
	return p
}

// keyOf is the entity key of an imported item: "<source>:<kind>:<id>".
func keyOf(source, kind, id string) string { return source + ":" + kind + ":" + id }
