package packages

import (
	"regexp"
	"slices"
	"strings"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/jsonx"
)

// catalogDir is the one directory a language pack holds.
const catalogDir = "catalog"

// LanguagePackMeta is language-pack.json.
type LanguagePackMeta struct {
	Tag     string `json:"tag"`
	Version string `json:"version"`
	Format  int    `json:"format"`
}

// LanguagePack is a parsed language pack: its manifest and the catalogs it
// holds (nil when absent).
type LanguagePack struct {
	LanguagePackMeta
	Public, Admin *i18n.PackFile
}

// langBaseRE keeps a tag to a 2-3 letter language, which refuses x-foo and und.
var langBaseRE = regexp.MustCompile(`^[a-z]{2,3}(-|$)`)

// privateUseRegion is a BCP 47 private-use region (AA, QM-QZ, XA-XZ, ZZ),
// minus XK (Kosovo) and QO (Outlying Oceania), which locale data uses as real regions.
var privateUseRegion = regexp.MustCompile(`^(AA|Q[MNP-Z]|X[A-JL-Z]|ZZ)$`)

// checkPackTag refuses what a language pack must not claim: extension and
// private-use subtags (any single-character subtag), and core's own English
// unless the region is private-use (the pseudo-locales tests and QA use).
func checkPackTag(tag string) error {
	sub := strings.Split(tag, "-")
	for _, s := range sub[1:] {
		if len(s) == 1 {
			return refuse("%s: tag %q has an extension or private-use subtag; a pack tag holds only language, script, region and variants", LanguagePackManifest, tag)
		}
	}
	if sub[0] == "en" && !slices.ContainsFunc(sub[1:], privateUseRegion.MatchString) {
		return refuse("%s: tag %q: core's English is not replaced by a pack (only a private-use region such as en-XA is accepted)", LanguagePackManifest, tag)
	}
	return nil
}

// parseLanguagePack validates the manifest and the catalog entries of a
// language pack: catalogs maps an entry name to its content (nil for a
// directory).
func parseLanguagePack(manifest []byte, catalogs map[string][]byte) (*LanguagePack, error) {
	lp := &LanguagePack{}
	if err := jsonx.Unmarshal(manifest, &lp.LanguagePackMeta, jsonx.StrictNoUnknown); err != nil {
		return nil, refuse("%s: %v", LanguagePackManifest, err)
	}
	m := lp.LanguagePackMeta
	canon, ok := i18n.NormalizeLocale(m.Tag)
	switch {
	case !ok:
		return nil, refuse("%s: tag %q is not a language tag", LanguagePackManifest, m.Tag)
	case canon != m.Tag:
		return nil, refuse("%s: tag %q is not canonical (want %q)", LanguagePackManifest, m.Tag, canon)
	case !langBaseRE.MatchString(m.Tag):
		return nil, refuse("%s: tag %q does not start with a 2 or 3 letter language", LanguagePackManifest, m.Tag)
	case !namePattern.MatchString(strings.ToLower(m.Tag)):
		// Unreachable today: NormalizeLocale caps a tag at 35 characters and
		// langBaseRE forces a leading letter; kept as a guard if either changes.
		return nil, refuse("%s: tag %q gives an invalid package name (want %s)", LanguagePackManifest, m.Tag, namePattern)
	case !semverPattern.MatchString(m.Version):
		return nil, refuse("%s: version %q is not semver", LanguagePackManifest, m.Version)
	}
	if err := checkPackTag(m.Tag); err != nil {
		return nil, err
	}
	if err := i18n.CheckFormat(m.Format); err != nil {
		return nil, refuseWrap(err, "%s: %v", LanguagePackManifest, err)
	}
	names := make([]string, 0, len(catalogs))
	for name := range catalogs {
		names = append(names, name)
	}
	slices.Sort(names)
	entries := 0
	for _, name := range names {
		var scope string
		switch name {
		case catalogDir + "/public.json":
			scope = i18n.ScopePublic
		case catalogDir + "/admin.json":
			scope = i18n.ScopeAdmin
		default:
			return nil, refuse("%s: a language pack holds only %s/public.json and %s/admin.json", name, catalogDir, catalogDir)
		}
		if catalogs[name] == nil {
			return nil, refuse("%s: not a file", name)
		}
		f, err := i18n.ParsePackFile(catalogs[name])
		if err != nil {
			return nil, refuseWrap(err, "%s: %v", name, err)
		}
		switch {
		case f.Scope != scope:
			return nil, refuse("%s: scope %q does not match the file name", name, f.Scope)
		case f.Locale != m.Tag:
			return nil, refuse("%s: locale %q differs from the tag %q", name, f.Locale, m.Tag)
		case f.Format != m.Format:
			return nil, refuse("%s: format %d differs from %s format %d", name, f.Format, LanguagePackManifest, m.Format)
		}
		if entries += len(f.Entries); entries > i18n.PackMaxEntries {
			return nil, refuse("%s: a language pack holds at most %d entries", name, i18n.PackMaxEntries)
		}
		if scope == i18n.ScopePublic {
			lp.Public = f
		} else {
			lp.Admin = f
		}
	}
	if lp.Public == nil && lp.Admin == nil {
		return nil, refuse("a language pack needs %s/public.json or %s/admin.json", catalogDir, catalogDir)
	}
	return lp, nil
}
