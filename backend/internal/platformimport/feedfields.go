package platformimport

import (
	"slices"
	"strings"
)

// Feed item field keys: the values a feed item can carry beyond title and body.
const (
	FieldAudioURL    = "audio_url"
	FieldAudioLength = "audio_length"
	FieldAudioType   = "audio_type"
	FieldGUID        = "guid"
	FieldDuration    = "duration"
	FieldSeason      = "season"
	FieldEpisode     = "episode"
	FieldEpisodeType = "episode_type"
	FieldExplicit    = "explicit"
)

// FeedField is one mappable field of a feed item.
type FeedField struct{ Key, Label string }

// FeedFields lists the mappable fields in display order.
var FeedFields = []FeedField{
	{FieldAudioURL, "Audio address"},
	{FieldAudioLength, "Audio size (bytes)"},
	{FieldAudioType, "Audio type"},
	{FieldGUID, "GUID"},
	{FieldDuration, "Duration"},
	{FieldSeason, "Season"},
	{FieldEpisode, "Episode number"},
	{FieldEpisodeType, "Episode type"},
	{FieldExplicit, "Explicit"},
}

// IsFeedField reports whether key is one of FeedFields.
func IsFeedField(key string) bool {
	for _, f := range FeedFields {
		if f.Key == key {
			return true
		}
	}
	return false
}

// itunesNS reports whether space is the itunes namespace (http or https, any case).
func itunesNS(space string) bool {
	s := strings.ToLower(strings.TrimSuffix(space, "/"))
	return s == "http://www.itunes.com/dtds/podcast-1.0.dtd" || s == "https://www.itunes.com/dtds/podcast-1.0.dtd"
}

// feedAliases are the attribute names a feed field is suggested for, in order
// of preference; the field's own key always comes first.
var feedAliases = map[string][]string{
	FieldAudioURL:    {"audio", "enclosure_url", "enclosure"},
	FieldAudioLength: {"audio_bytes", "audio_size", "length", "size", "enclosure_length"},
	FieldAudioType:   {"enclosure_type", "mime_type", "audio_mime"},
	FieldGUID:        {"guid"},
	FieldDuration:    {"audio_duration", "length_seconds"},
	FieldSeason:      {"season_number"},
	FieldEpisode:     {"episode_number", "number"},
	FieldEpisodeType: {"type"},
	FieldExplicit:    {"explicit_content", "is_explicit"},
}

// feedTypes are the JSON types an attribute may have to take a feed field.
var feedTypes = map[string][]string{
	FieldAudioLength: {"integer", "number"},
	FieldDuration:    {"integer", "number", "string"},
	FieldSeason:      {"integer", "number"},
	FieldEpisode:     {"integer", "number"},
	FieldExplicit:    {"boolean", "string"},
}

// SuggestFeedMapping proposes an attribute for each of the wanted feed fields
// by matching the field key and its aliases (case-insensitively) against props.
// An attribute is only suggested when its type can hold the value, and never
// for two fields. Fields with no match are left out.
func SuggestFeedMapping(props []SchemaProp, wanted []string) map[string]string {
	byName := map[string]SchemaProp{}
	for _, p := range props {
		byName[strings.ToLower(p.Name)] = p
	}
	out, used := map[string]string{}, map[string]bool{}
	for _, f := range FeedFields {
		if !slices.Contains(wanted, f.Key) {
			continue
		}
		okTypes, restricted := feedTypes[f.Key]
		for _, name := range append([]string{f.Key}, feedAliases[f.Key]...) {
			p, ok := byName[name]
			if !ok || used[p.Name] {
				continue
			}
			if restricted && !slices.Contains(okTypes, p.Type) {
				continue
			}
			if !restricted && p.Type != "" && p.Type != "string" {
				continue
			}
			out[f.Key], used[p.Name] = p.Name, true
			break
		}
	}
	return out
}
