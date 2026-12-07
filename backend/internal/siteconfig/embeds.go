package siteconfig

import (
	"encoding/json/jsontext"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
)

// EmbedProvidersKey is the theme settings key that holds the embed providers;
// the admin writes it with PatchThemeExtra.
const EmbedProvidersKey = "embedProviders"

// ParseEmbedProviders reads the embedProviders key of the theme settings JSON.
// An absent or unreadable key is the stock list; a stored list, even an empty
// one, is used as it is (an empty list switches every embed off).
func ParseEmbedProviders(themeExtra []byte) []entity.EmbedProvider {
	var top map[string]jsontext.Value
	if jsonx.Unmarshal(themeExtra, &top, jsonx.StoredLoose) != nil || len(top[EmbedProvidersKey]) == 0 {
		return entity.DefaultEmbedProviders()
	}
	list := []entity.EmbedProvider{}
	if jsonx.Unmarshal(top[EmbedProvidersKey], &list, jsonx.StoredLoose) != nil {
		return entity.DefaultEmbedProviders()
	}
	return list
}

// MarshalEmbedProviders encodes the list for PatchThemeExtra.
func MarshalEmbedProviders(list []entity.EmbedProvider) (jsontext.Value, error) {
	if list == nil {
		list = []entity.EmbedProvider{}
	}
	return jsonx.Marshal(list)
}
