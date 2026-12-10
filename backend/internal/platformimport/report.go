package platformimport

import (
	"fmt"
	"strconv"
	"strings"
)

// PostCounts tallies posts (or pages). Drafts and scheduled posts are counted
// on their own and not under an access level; SummaryOnly is the part of
// Drafts that came from a feed item without a body.
type PostCounts struct {
	Total       int `json:"total,omitzero"`
	Public      int `json:"public,omitzero"`
	Members     int `json:"members,omitzero"`
	Paid        int `json:"paid,omitzero"`
	Tiers       int `json:"tiers,omitzero"`
	Drafts      int `json:"drafts,omitzero"`
	Scheduled   int `json:"scheduled,omitzero"`
	SummaryOnly int `json:"summary_only,omitzero"`
}

// Report is what a scan found: the owner reads it before anything is written.
type Report struct {
	Source      string     `json:"source"`
	Ref         string     `json:"ref,omitzero"`
	Title       string     `json:"title,omitzero"`
	File        string     `json:"file,omitzero"`
	Posts       PostCounts `json:"posts"`
	Pages       PostCounts `json:"pages"`
	Authors     int        `json:"authors,omitzero"`
	NeedsAuthor bool       `json:"needs_author,omitzero"`
	Tags        int        `json:"tags,omitzero"`
	Images      int        `json:"images,omitzero"`
	// Audio counts items with an audio enclosure; AudioBytes adds up their
	// declared sizes (the feed's own numbers: the scan fetches nothing).
	Audio      int   `json:"audio,omitzero"`
	AudioBytes int64 `json:"audio_bytes,omitzero"`
	// FeedFields are the FeedField keys that at least one item carries.
	FeedFields     []string  `json:"feed_fields,omitzero"`
	OldAddresses   int       `json:"old_addresses,omitzero"`
	AddressExample string    `json:"address_example,omitzero"`
	KeptAsIs       []string  `json:"kept_as_is,omitzero"`
	NotImported    []Skipped `json:"not_imported,omitzero"`
	Warnings       []string  `json:"warnings,omitzero"`
}

// Scan is the dry run: it reads nothing but exp, so it touches neither the
// database nor the network.
func Scan(exp *Export) *Report {
	r := &Report{Source: exp.Source, Ref: exp.Ref, Title: exp.Title, File: exp.File,
		Authors: len(exp.Authors), NeedsAuthor: exp.NeedsAuthor, Tags: len(exp.Tags),
		Warnings: append([]string(nil), exp.Warnings...)}
	images := map[string]bool{}
	add := func(u string) {
		if isHTTPURL(u) {
			images[u] = true
		}
	}
	present := map[string]bool{}
	for _, p := range exp.Posts {
		for k, v := range p.Fields {
			if v != "" {
				present[k] = true
			}
		}
		c := &r.Posts
		if p.Kind == KindPage {
			c = &r.Pages
		}
		c.Total++
		if p.Fields[FieldAudioURL] != "" {
			r.Audio++
			if n, err := strconv.ParseInt(p.Fields[FieldAudioLength], 10, 64); err == nil && n > 0 {
				r.AudioBytes += n
			}
		}
		switch {
		case p.Status == StatusDraft:
			c.Drafts++
			if p.SummaryOnly {
				c.SummaryOnly++
			}
		case p.Status == StatusScheduled:
			c.Scheduled++
		default:
			v, set, warn := AccessAttr(p.Access)
			if warn != "" {
				r.Warnings = append(r.Warnings, p.Title+": "+warn)
			}
			level := "public"
			if set {
				level, _ = v["level"].(string)
			}
			switch level {
			case "members":
				c.Members++
			case "paid":
				c.Paid++
			case "tiers":
				c.Tiers++
			default:
				c.Public++
			}
		}
		for _, u := range imageURLs(p.HTML) {
			add(u)
		}
		add(p.FeatureImage)
		r.OldAddresses += len(p.OldPaths)
	}
	for _, a := range exp.Authors {
		add(a.Avatar)
		if a.OldPath != "" {
			r.OldAddresses++
		}
	}
	for _, t := range exp.Tags {
		if t.OldPath != "" {
			r.OldAddresses++
		}
	}
	r.OldAddresses += len(exp.Redirects)
	r.Images = len(images)
	r.AddressExample = addressExample(exp)

	r.KeptAsIs = []string{"slugs", "publish dates", "excerpts"}
	if exp.Source == SourceSubstack {
		r.KeptAsIs = append(r.KeptAsIs, "subtitles as excerpts")
	}
	r.KeptAsIs = append(r.KeptAsIs, "access levels")
	if len(exp.Authors) > 0 {
		r.KeptAsIs = append(r.KeptAsIs, "bylines")
	}
	r.NotImported = append([]Skipped(nil), exp.NotImported...)
	for _, what := range []string{"comments", "stats"} {
		found := false
		for _, s := range r.NotImported {
			found = found || s.What == what
		}
		if !found {
			r.NotImported = append(r.NotImported, Skipped{What: what, Note: "not part of this import"})
		}
	}
	for _, f := range FeedFields {
		if present[f.Key] {
			r.FeedFields = append(r.FeedFields, f.Key)
		}
	}
	return r
}

// addressExample shows the old address layout of the first post that has one,
// with its slug as "{slug}".
func addressExample(exp *Export) string {
	for _, p := range exp.Posts {
		if len(p.OldPaths) == 0 || p.Slug == "" {
			continue
		}
		if prefix, ok := strings.CutSuffix(p.OldPaths[0], "/"+p.Slug); ok {
			return fmt.Sprintf("%s/{slug}", prefix)
		}
		return p.OldPaths[0]
	}
	return ""
}
