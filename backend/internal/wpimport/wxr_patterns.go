package wpimport

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// maxPatternDepth bounds synced patterns placed inside other synced patterns.
const maxPatternDepth = 8

// wxrPattern is a synced pattern (a wp_block item) of a WXR file.
type wxrPattern struct {
	title   string
	content string
	live    bool // published and without a password: WordPress shows it
}

var (
	// patternRefRe matches a synced pattern reference, <!-- wp:block {"ref":12} /-->.
	// The lazy attributes end at the first "}" that closes the comment, so nested
	// objects (pattern overrides) stay inside the match.
	patternRefRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`<!--\s+wp:(?:core/)?block\s+(\{.*?\})\s*/-->`)
	})
	patternIDRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`"ref"\s*:\s*(\d+)`) })
)

// expandSyncedPatterns puts each synced pattern's content where a body refers to
// it, as WordPress does when it shows the page. A WXR body holds only the
// reference, which the converter strips with the other block comments, so the
// pattern's text and images were lost (over REST the rendered body already
// carries them). A pattern that is not published shows nothing on the old site
// and is left out here too. A reference to a pattern missing from the file is
// reported, and so is every pattern copied, because the copies are no longer
// linked.
func expandSyncedPatterns(d *Dump, patterns map[string]wxrPattern) {
	used, missing := map[string]int{}, map[string]int{}
	for i := range d.Items {
		it := &d.Items[i]
		if !strings.Contains(it.Content, "wp:") {
			continue
		}
		usedIn, missingIn := map[string]bool{}, map[string]bool{}
		out := expandPatternRefs(it.Content, patterns, nil, usedIn, missingIn)
		for id := range usedIn {
			used[id]++
		}
		for id := range missingIn {
			missing[id]++
		}
		if out == it.Content {
			continue
		}
		if it.Raw == it.Content {
			it.Raw = out
		}
		it.Content = out
	}
	for _, id := range sortedKeys(used) {
		d.Warnings = append(d.Warnings, patternCopiedWarning(firstNonEmpty(patterns[id].title, id), used[id]))
	}
	for _, id := range sortedKeys(missing) {
		d.Warnings = append(d.Warnings, fmt.Sprintf("synced pattern %s is used by %s but is not in the export file: its content is missing (export All content)",
			id, plural(missing[id], "item", "items")))
	}
}

// expandPatternRefs replaces the pattern references of s. chain holds the
// patterns being expanded, so a pattern placed inside itself shows nothing, as
// in WordPress.
func expandPatternRefs(s string, patterns map[string]wxrPattern, chain []string, used, missing map[string]bool) string {
	if !strings.Contains(s, "wp:") {
		return s
	}
	return patternRefRe().ReplaceAllStringFunc(s, func(m string) string {
		attrs := patternRefRe().FindStringSubmatch(m)[1]
		sub := patternIDRe().FindStringSubmatch(attrs)
		if sub == nil {
			return m
		}
		id := sub[1]
		p, ok := patterns[id]
		switch {
		case !ok:
			missing[id] = true
			return ""
		case !p.live || slices.Contains(chain, id) || len(chain) >= maxPatternDepth:
			return ""
		}
		used[id] = true
		return expandPatternRefs(p.content, patterns, append(slices.Clip(chain), id), used, missing)
	})
}

// patternCopiedWarning says that a synced pattern became a copy in each item
// that uses it.
func patternCopiedWarning(title string, items int) string {
	return fmt.Sprintf("synced pattern %q copied into %s: the copies are not linked, so change each one on its page", title, plural(items, "item", "items"))
}

// patternRefs are the ids of the synced patterns a raw body places.
func patternRefs(raw string) []string {
	var ids []string
	if !strings.Contains(raw, "wp:") {
		return nil
	}
	for _, m := range patternRefRe().FindAllStringSubmatch(raw, -1) {
		if sub := patternIDRe().FindStringSubmatch(m[1]); sub != nil && !slices.Contains(ids, sub[1]) {
			ids = append(ids, sub[1])
		}
	}
	return ids
}
