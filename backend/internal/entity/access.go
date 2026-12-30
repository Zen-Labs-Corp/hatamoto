package entity

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"html"
	"regexp"
	"strings"

	"hatamoto.dev/core/internal/jsonx"
)

const (
	// CutClass marks the cut: the point where an access-gated entry stops
	// being public. Part of the publisher contract.
	CutClass = "hm-cut"
	// GatedClass is the class of the wrapper around a gated entry's teaser.
	// Part of the publisher contract.
	GatedClass = "hm-gated"
	// TeaserWords is the word budget of the teaser of a gated entry without a cut.
	TeaserWords = 55
	// MaxAccessTiers bounds the tiers one entry may list.
	MaxAccessTiers = 32
)

// cutRe matches the cut marker. The search indexing SQL mirrors this exact pattern.
var cutRe = regexp.MustCompile(`<hr class="hm-cut"\s*/?>`)

// tierSlugRe is the tier slug rule of the publisher contract (the same as the
// entity schema slug rule).
var tierSlugRe = regexp.MustCompile(`^[a-z]([a-z0-9]|-[a-z0-9]){0,39}$`)

// AccessLevel is what an entry requires of the reader. The known values equal
// the access levels of the plugin SDK; this package keeps its own constants.
type AccessLevel string

const (
	LevelPublic  AccessLevel = "public"
	LevelMembers AccessLevel = "members"
	LevelPaid    AccessLevel = "paid"
	LevelTiers   AccessLevel = "tiers"
	// LevelUnknown is a malformed or unrecognised access attribute. It is
	// gated, so it fails closed.
	LevelUnknown AccessLevel = "unknown"
)

// Access is the parsed access attribute of an entry.
type Access struct {
	Level AccessLevel
	Tiers []string
}

// Gated reports whether the body is withheld from readers who are not checked.
func (a Access) Gated() bool { return a.Level != LevelPublic }

// Checkable reports whether an access provider can be asked about the entry:
// members, paid, or tiers with at least one slug. LevelUnknown is gated but
// never sent to a provider; everyone gets the teaser.
func (a Access) Checkable() bool {
	switch a.Level {
	case LevelMembers, LevelPaid:
		return true
	case LevelTiers:
		return len(a.Tiers) > 0
	}
	return false
}

var unknownAccess = Access{Level: LevelUnknown}

// accessAttr is the attribute that holds an entry's access requirement.
const accessAttr = "access"

// AccessOf reads the access requirement from an entity's attributes. An absent,
// null or "public" access is public; "members" and "paid" (as a string or as
// {"level":...}) and {"level":"tiers","tiers":[...]} are gated and checkable;
// anything else, including unparsable attributes, is LevelUnknown (gated).
func AccessOf(attrs jsontext.Value) Access {
	if len(bytes.TrimSpace(attrs)) == 0 {
		return Access{Level: LevelPublic}
	}
	var m map[string]jsontext.Value
	if err := jsonx.Unmarshal(attrs, &m, jsonx.StoredLoose); err != nil {
		return unknownAccess
	}
	raw, ok := m[accessAttr]
	if !ok {
		return Access{Level: LevelPublic}
	}
	return parseAccess(raw)
}

func parseAccess(raw jsontext.Value) Access {
	raw = jsontext.Value(bytes.TrimSpace(raw))
	switch raw.Kind() {
	case 'n':
		return Access{Level: LevelPublic}
	case '"':
		var s string
		if jsonx.Unmarshal(raw, &s, jsonx.StoredLoose) != nil {
			return unknownAccess
		}
		return flatLevel(s)
	case '{':
		var o struct {
			Level *string  `json:"level"`
			Tiers []string `json:"tiers"`
		}
		if jsonx.Unmarshal(raw, &o, jsonx.StoredLoose) != nil || o.Level == nil {
			return unknownAccess
		}
		if *o.Level == string(LevelTiers) {
			return Access{Level: LevelTiers, Tiers: o.Tiers}
		}
		return flatLevel(*o.Level)
	}
	return unknownAccess
}

// flatLevel maps the levels that carry no tiers.
func flatLevel(s string) Access {
	switch AccessLevel(s) {
	case LevelPublic, LevelMembers, LevelPaid:
		return Access{Level: AccessLevel(s)}
	}
	return unknownAccess
}

// ValidateAccess is the strict check for write paths: the canonical object
// {"level":"public"|"members"|"paid"} or {"level":"tiers","tiers":[slugs]}.
func ValidateAccess(raw jsontext.Value) error {
	var o map[string]jsontext.Value
	if err := jsonx.Unmarshal(raw, &o, jsonx.Stored); err != nil || jsontext.Value(bytes.TrimSpace(raw)).Kind() != '{' {
		return errors.New(`access must be an object like {"level":"members"}`)
	}
	var level string
	if err := jsonx.Unmarshal(o["level"], &level, jsonx.Stored); err != nil {
		return errors.New("access.level must be a string")
	}
	tiers, hasTiers := o["tiers"]
	for k := range o {
		if k != "level" && k != "tiers" {
			return fmt.Errorf("access has an unknown key %q", k)
		}
	}
	switch AccessLevel(level) {
	case LevelPublic, LevelMembers, LevelPaid:
		if hasTiers {
			return errors.New(`access.tiers is only allowed with level "tiers"`)
		}
		return nil
	case LevelTiers:
	default:
		return fmt.Errorf("access.level %q is not public, members, paid or tiers", level)
	}
	var slugs []string
	if err := jsonx.Unmarshal(tiers, &slugs, jsonx.Stored); err != nil || len(slugs) == 0 {
		return errors.New("access.tiers must be a non-empty list of tier slugs")
	}
	if len(slugs) > MaxAccessTiers {
		return fmt.Errorf("access.tiers has more than %d tiers", MaxAccessTiers)
	}
	seen := make(map[string]bool, len(slugs))
	for _, s := range slugs {
		if !tierSlugRe.MatchString(s) {
			return fmt.Errorf("access.tiers: %q is not a valid tier slug", s)
		}
		if seen[s] {
			return fmt.Errorf("access.tiers: %q is listed twice", s)
		}
		seen[s] = true
	}
	return nil
}

// CountCuts returns how many cut markers html holds.
func CountCuts(html string) int { return len(cutRe.FindAllStringIndex(html, -1)) }

// SplitAtCut splits html at the first cut marker and drops the marker.
func SplitAtCut(html string) (before, after string, cut bool) {
	loc := cutRe.FindStringIndex(html)
	if loc == nil {
		return html, "", false
	}
	return html[:loc[0]], html[loc[1]:], true
}

// teaserScanRunes bounds the text PlainText reads for the word-cut fallback.
const teaserScanRunes = 2000

// teaserMaxShare is the share of the body, in fifths, that the word-cut
// fallback may cover: a teaser of 4/5 or more gives the entry away.
const teaserMaxShare = 4

// TeaserHTML is the public part of a gated entry's body: everything before the
// cut; without a cut, a paragraph with the excerpt or the first TeaserWords
// words of the content. Without an excerpt, a body whose first words would be
// most of it (teaserMaxShare) has no teaser at all: "".
func TeaserHTML(attrs map[string]any) string {
	content, _ := attrs["content"].(string)
	if before, _, ok := SplitAtCut(content); ok {
		return before
	}
	text := ""
	if ex, _ := attrs["excerpt"].(string); strings.TrimSpace(ex) != "" {
		text = strings.TrimSpace(ex)
	} else {
		words := strings.Fields(PlainText(content, teaserScanRunes))
		n := min(len(words), TeaserWords)
		// The scan is bounded, so a long body can only look shorter: this errs
		// towards omitting the teaser.
		if n*5 >= len(words)*teaserMaxShare {
			return ""
		}
		text = strings.Join(words[:n], " ")
	}
	return "<p>" + html.EscapeString(text) + "</p>"
}

// bodyKeys are the attributes that carry an entry's body besides content.
var bodyKeys = []string{"body", keyDoc, keySections}

// WritesBody reports whether the attributes object sets content or any other
// body attribute.
func WritesBody(raw jsontext.Value) bool {
	var m map[string]jsontext.Value
	if jsonx.Unmarshal(raw, &m, jsonx.StoredLoose) != nil {
		return false
	}
	if _, ok := m["content"]; ok {
		return true
	}
	for _, k := range bodyKeys {
		if _, ok := m[k]; ok {
			return true
		}
	}
	return false
}

// TeaserAttributes returns the attributes that may be shown to a reader without
// access. Public attributes come back as the same bytes. Gated ones keep every
// attribute, but content becomes the teaser and the other body keys go.
func TeaserAttributes(raw jsontext.Value) jsontext.Value {
	if !AccessOf(raw).Gated() {
		return raw
	}
	var m map[string]jsontext.Value
	if jsonx.Unmarshal(raw, &m, jsonx.StoredLoose) != nil || m == nil {
		m = map[string]jsontext.Value{}
	}
	tmp := map[string]any{}
	for _, k := range []string{"content", "excerpt"} {
		var s string
		if jsonx.Unmarshal(m[k], &s, jsonx.StoredLoose) == nil {
			tmp[k] = s
		}
	}
	teaser, err := jsonx.Marshal(TeaserHTML(tmp))
	if err != nil {
		teaser = []byte(`""`)
	}
	m["content"] = teaser
	for _, k := range bodyKeys {
		delete(m, k)
	}
	out, err := jsonx.Marshal(m)
	if err != nil {
		return jsontext.Value(`{"content":` + string(teaser) + `}`)
	}
	return out
}

// TeaserOf returns a shallow copy of e with teaser attributes. It never
// changes e: entity rows are shared between requests.
func TeaserOf(e *Entity) *Entity {
	c := *e
	c.Attributes = TeaserAttributes(e.Attributes)
	return &c
}

// PublicTarget reports whether e may be quoted on a public, shared page: it
// carries its schema and is not access-gated (members, paid, tiers or unknown).
// It never depends on the viewer, because the page is cached for everyone.
func PublicTarget(e *Entity) bool {
	return e != nil && e.Schema != nil && !AccessOf(e.Attributes).Gated()
}
