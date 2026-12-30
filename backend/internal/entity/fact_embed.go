package entity

import (
	"regexp"
	"sort"
	"strings"

	"golang.org/x/net/html"
)

// Fact span names. The stored form of a fact is
// <span class="hm-fact" data-fact-entry="<uuid>" data-fact-field="<path>"></span>.
const (
	// FactClass is the class of a fact span.
	FactClass = "hm-fact"
	// FactEntryAttr is the attribute holding the id of the entry a fact reads.
	FactEntryAttr = "data-fact-entry"
	// FactFieldAttr is the attribute holding the dotted field path of a fact.
	FactFieldAttr = "data-fact-field"
)

// factWalkDepth caps how deep FactEmbeds descends into decoded attributes.
const factWalkDepth = 64

var (
	// factEntryRE matches an entry id attribute value (a UUID).
	factEntryRE = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	// factFieldRE matches a field path of one to four segments.
	factFieldRE = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}(\.[A-Za-z0-9_-]{1,64}){0,3}$`)
)

// ValidFactEntry reports whether s is a legal data-fact-entry value.
func ValidFactEntry(s string) bool { return factEntryRE.MatchString(s) }

// ValidFactField reports whether s is a legal data-fact-field value.
func ValidFactField(s string) bool { return factFieldRE.MatchString(s) }

// FactRef is one embed: the entry id (lower-case uuid string) and the dotted field path.
type FactRef struct{ Entry, Field string }

// FactSpans lists the fact spans of an HTML fragment in document order; a span
// counts when both attributes are present and valid, in any attribute order.
func FactSpans(s string) []FactRef {
	if !strings.Contains(s, FactEntryAttr) {
		return nil
	}
	var out []FactRef
	z := html.NewTokenizer(strings.NewReader(s))
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			return out
		}
		if tt != html.StartTagToken && tt != html.SelfClosingTagToken {
			continue
		}
		name, hasAttr := z.TagName()
		if !hasAttr || string(name) != "span" {
			continue
		}
		var entry, field string
		for {
			k, v, more := z.TagAttr()
			switch string(k) {
			case FactEntryAttr:
				entry = string(v)
			case FactFieldAttr:
				field = string(v)
			}
			if !more {
				break
			}
		}
		if ValidFactEntry(entry) && ValidFactField(field) {
			out = append(out, FactRef{Entry: strings.ToLower(entry), Field: field})
		}
	}
}

// FactEmbeds walks decoded attributes and returns the distinct fact references,
// sorted: every fact span in any string, and every builder node
// {"t":"fact","p":{"entry":..,"field":..}} with valid values.
func FactEmbeds(attrs map[string]any) []FactRef {
	seen := map[FactRef]bool{}
	walkFacts(attrs, 0, seen)
	out := make([]FactRef, 0, len(seen))
	for r := range seen {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Entry != out[j].Entry {
			return out[i].Entry < out[j].Entry
		}
		return out[i].Field < out[j].Field
	})
	return out
}

// walkFacts collects the fact references under v into seen.
func walkFacts(v any, depth int, seen map[FactRef]bool) {
	if depth > factWalkDepth {
		return
	}
	switch x := v.(type) {
	case string:
		for _, r := range FactSpans(x) {
			seen[r] = true
		}
	case []any:
		for _, e := range x {
			walkFacts(e, depth+1, seen)
		}
	case map[string]any:
		if t, _ := x["t"].(string); t == "fact" {
			p, _ := x["p"].(map[string]any)
			entry, _ := p["entry"].(string)
			field, _ := p["field"].(string)
			if ValidFactEntry(entry) && ValidFactField(field) {
				seen[FactRef{Entry: strings.ToLower(entry), Field: field}] = true
			}
		}
		for _, e := range x {
			walkFacts(e, depth+1, seen)
		}
	}
}
