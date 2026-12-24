package wpimport

import "strings"

// seoFromTSFMeta maps The SEO Framework's post meta, or returns the zero SEO
// when the item has none. TSF titles take no variables: the plugin adds the
// site name itself unless the editor ticked "Remove the site title"
// (_tsf_title_no_blogname), so only such a title is the whole <title>.
func seoFromTSFMeta(meta map[string]string) SEO {
	s := SEO{Source: "tsf",
		Title:       strings.TrimSpace(meta["_genesis_title"]),
		Description: strings.TrimSpace(meta["_genesis_description"]),
		Canonical:   strings.TrimSpace(meta["_genesis_canonical_uri"]),
		OGImage:     strings.TrimSpace(meta["_social_image_url"]),
		NoIndex:     meta["_genesis_noindex"] == "1",
		NoFollow:    meta["_genesis_nofollow"] == "1",
	}
	if s.Title == "" && s.Description == "" && s.Canonical == "" && s.OGImage == "" && !s.NoIndex && !s.NoFollow {
		return SEO{}
	}
	s.TitleExact = s.Title != "" && meta["_tsf_title_no_blogname"] == "1"
	// The SEO Framework has an X (Twitter) title and description of its own,
	// and no X image.
	s.XTitle = apartFrom(meta["_twitter_title"], meta["_open_graph_title"])
	s.XDescription = apartFrom(meta["_twitter_description"], meta["_open_graph_description"])
	return s
}
