package siteconfig

import (
	"bytes"
	"encoding/json/jsontext"
	"log/slog"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
)

// EmbedProvidersKey is the theme settings key that holds the embed providers;
// the admin writes it with PatchThemeExtra.
const EmbedProvidersKey = "embedProviders"

// ParseEmbedProviders reads the embedProviders key of the theme settings JSON.
// No settings or no such key is the stock list; a stored list, even an empty
// one, is used as it is (an empty list switches every embed off). A stored
// value that cannot be read fails closed: the list is empty (no embeds) and a
// warning is logged, rather than quietly re-enabling every stock provider the
// site owner may have switched off.
func ParseEmbedProviders(themeExtra []byte) []entity.EmbedProvider {
	if len(bytes.TrimSpace(themeExtra)) == 0 {
		return entity.DefaultEmbedProviders()
	}
	var top map[string]jsontext.Value
	if err := jsonx.Unmarshal(themeExtra, &top, jsonx.StoredLoose); err != nil {
		slog.Warn("embed providers: theme settings unreadable, embeds are off", "err", err)
		return []entity.EmbedProvider{}
	}
	if len(top[EmbedProvidersKey]) == 0 {
		return entity.DefaultEmbedProviders()
	}
	list := []entity.EmbedProvider{}
	if err := jsonx.Unmarshal(top[EmbedProvidersKey], &list, jsonx.StoredLoose); err != nil {
		slog.Warn("embed providers: stored list unreadable, embeds are off", "err", err)
		return []entity.EmbedProvider{}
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
