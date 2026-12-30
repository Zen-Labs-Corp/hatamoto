package entity

import (
	"context"
	"encoding/json/jsontext"
	"slices"
	"strings"

	"hatamoto.dev/core/internal/jsonx"
)

// TypeFeedFiles are the files a type feed serves under its archive path.
var TypeFeedFiles = []string{"feed.xml", "atom.xml"}

// TypeFeedPath is the public path of a type feed file under an archive path.
func TypeFeedPath(archive, file string) string {
	return strings.TrimRight(archive, "/") + "/" + file
}

// feedSettings decodes settings leniently; undecodable settings read as zero.
func feedSettings(raw jsontext.Value) SchemaURLSettings {
	var st SchemaURLSettings
	if len(raw) == 0 || jsonx.Unmarshal(raw, &st, jsonx.StoredLoose) != nil {
		return SchemaURLSettings{}
	}
	return st
}

// checkFeedCollision refuses settings.feed when an entry, a page or another
// type's archive already answers at <archive_path>/feed.xml or atom.xml. It
// runs only when the feed turns on or its archive_path moves, so a later
// conflicting row never blocks unrelated saves. prev is nil on create.
//
// The reverse case (an entry created later at either path) cannot happen:
// entity slugs are normalised to [a-z0-9-], so they never contain a dot.
func (s *Service) checkFeedCollision(ctx context.Context, slug string, prev, next jsontext.Value) error {
	st := feedSettings(next)
	if !st.FeedOn() {
		return nil
	}
	if strings.TrimRight(st.ArchivePath, "/") == "" {
		return settingsCodeErr("feed", SettingsFeedRoot, nil, "settings.feed needs an archive_path other than /: the feed would be the site feed")
	}
	if prev != nil {
		ps := feedSettings(prev)
		if ps.FeedOn() && strings.TrimRight(ps.ArchivePath, "/") == strings.TrimRight(st.ArchivePath, "/") {
			return nil
		}
	}
	snap, err := s.urls.Snapshot(ctx)
	if err != nil {
		return err
	}
	for _, file := range TypeFeedFiles {
		p := TypeFeedPath(st.ArchivePath, file)
		for _, c := range snap.Configs() {
			if c.SchemaSlug != slug && c.Feed && strings.TrimRight(c.ArchivePath, "/") == strings.TrimRight(st.ArchivePath, "/") {
				return settingsCodeErr("feed", SettingsFeedClashFeed, map[string]string{"name": c.Name, "path": p}, "settings.feed: the %s feed already answers at %s", c.Name, p)
			}
			if strings.TrimRight(c.ArchivePath, "/") == p {
				return settingsCodeErr("feed", SettingsFeedClashArchive, map[string]string{"name": c.Name, "path": p}, "settings.feed: the %s archive already answers at %s", c.Name, p)
			}
		}
		cands := snap.Router().Resolve(p)
		if len(cands) == 0 {
			continue
		}
		rows, err := s.entityRepo.ListBySlug(ctx, file)
		if err != nil {
			return err
		}
		for _, c := range cands {
			for _, ent := range rows {
				if ent.Status == StatusPublished && ent.Schema != nil && slices.Contains(c.SchemaSlugs, ent.Schema.Slug) &&
					(ent.ParentID != nil) == (c.Vars.Parent != "") {
					return settingsCodeErr("feed", SettingsFeedClashEntry, map[string]string{"path": p}, "settings.feed: an entry or page already answers at %s", p)
				}
			}
		}
	}
	return nil
}
