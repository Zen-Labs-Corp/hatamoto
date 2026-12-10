package platformimport

import "strings"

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
