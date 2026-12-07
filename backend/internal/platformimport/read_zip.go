package platformimport

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"hatamoto.dev/core/internal/taxonomy"
)

// Field caps of the export zip reader.
const (
	maxTitleRunes    = 500
	maxSlugRunes     = 200
	maxSubtitleRunes = 1000
)

// readZip reads an export zip: posts.csv with one post per row and the body of
// each post in posts/<post_id>.html. name is the upload's file name.
func readZip(a *Archive, name string) (*Export, error) {
	if !a.Has("posts.csv") {
		return nil, fmt.Errorf("%w: posts.csv is missing", ErrUnknownFormat)
	}
	data, err := a.Read("posts.csv")
	if err != nil {
		return nil, err
	}
	cr := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(data), "\ufeff")))
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	header, err := cr.Read()
	if err != nil {
		return nil, fmt.Errorf("%w: posts.csv has no header", ErrUnknownFormat)
	}
	col := map[string]int{}
	for i, h := range header {
		col[strings.ToLower(strings.TrimSpace(h))] = i
	}
	if _, ok := col["post_id"]; !ok {
		return nil, fmt.Errorf("%w: posts.csv has no post_id column", ErrUnknownFormat)
	}
	ref := taxonomy.Slugify(strings.TrimSuffix(baseName(name), ".zip"))
	if ref == "" {
		ref = "export"
	}
	exp := &Export{Source: SourceSubstack, Ref: ref, Title: ref, File: name, NeedsAuthor: true}
	get := func(rec []string, k string) string {
		if i, ok := col[k]; ok && i < len(rec) {
			return strings.TrimSpace(rec[i])
		}
		return ""
	}
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: posts.csv: %v", ErrUnknownFormat, err)
		}
		if len(exp.Posts) >= a.lim.Items {
			return nil, fmt.Errorf("%w: more than %d posts", ErrUnsafeArchive, a.lim.Items)
		}
		pid := get(rec, "post_id")
		if pid == "" {
			continue
		}
		exp.Posts = append(exp.Posts, zipPost(a, exp, rec, pid, get))
	}
	zipSkipped(a, exp)
	return exp, nil
}

func zipPost(a *Archive, exp *Export, rec []string, pid string, get func([]string, string) string) Post {
	id, slug, _ := strings.Cut(pid, ".")
	title := capRunes(get(rec, "title"), maxTitleRunes)
	if slug == "" {
		slug = taxonomy.Slugify(title)
	}
	p := Post{
		ID: id, Kind: KindPost, Title: title, Slug: capRunes(slug, maxSlugRunes),
		Excerpt: capRunes(get(rec, "subtitle"), maxSubtitleRunes), Status: StatusDraft,
	}
	if p.Title == "" {
		p.Title = p.Slug
	}
	if aud, ok := zipAudience(get(rec, "audience")); ok {
		p.Access = aud
	} else {
		p.Access = aud
		exp.Warnings = append(exp.Warnings, fmt.Sprintf("%s: unknown audience %q, imported as public", p.Title, get(rec, "audience")))
	}
	if strings.EqualFold(get(rec, "is_published"), "true") {
		if t, ok := parseTime(get(rec, "post_date")); ok {
			p.Status, p.PublishedAt = StatusPublished, t
		} else {
			exp.Warnings = append(exp.Warnings, p.Title+": no valid post date, imported as a draft")
		}
	}
	if p.Status == StatusPublished && p.Slug != "" {
		p.OldPaths = []string{normPath("/p/" + p.Slug)}
	}
	if body := "posts/" + pid + ".html"; a.Has(body) {
		if b, err := a.Read(body); err == nil {
			p.HTML = string(b)
		} else {
			exp.Warnings = append(exp.Warnings, p.Title+": the post body could not be read, imported as a draft")
			p.Status, p.OldPaths = StatusDraft, nil
		}
	} else {
		exp.Warnings = append(exp.Warnings, p.Title+": no HTML file in the export, imported as a draft")
		p.Status, p.OldPaths = StatusDraft, nil
	}
	return p
}

// zipSkipped counts what the zip holds that is not imported. Member lists are
// recognised by their header line only and never read further.
func zipSkipped(a *Archive, exp *Export) {
	var stats, members int
	for _, n := range a.Names() {
		l := strings.ToLower(n)
		if !strings.HasSuffix(l, ".csv") || l == "posts.csv" {
			continue
		}
		switch {
		case strings.HasSuffix(l, ".opens.csv"), strings.HasSuffix(l, ".delivers.csv"), strings.HasSuffix(l, ".clicks.csv"):
			stats++
		default:
			if line, err := a.FirstLine(n); err == nil && isMemberHeader(line) {
				members++
			}
		}
	}
	if stats > 0 {
		exp.NotImported = append(exp.NotImported, Skipped{What: "stats", Count: stats, Note: "not part of this import"})
	}
	if members > 0 {
		exp.NotImported = append(exp.NotImported, Skipped{What: "member list", Count: members, Note: "import it with your membership plugin"})
	}
}

func baseName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	return name[strings.LastIndex(name, "/")+1:]
}

func capRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// parseTime reads the timestamp formats exports use, as UTC.
func parseTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02 15:04:05", time.DateOnly, time.RFC1123Z, time.RFC1123} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}
