package wpimport

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/jsonx"
)

// KindSetting rows record, for each site setting the import writes on an
// empty site (title, tagline, home page, trailing slash, Additional CSS, the
// SEO settings, URL patterns and so on), a fingerprint of the value the import
// left in place. A re-sync compares the setting with it: a setting that still
// holds that value is the import's and is refreshed from WordPress, one that
// differs was changed here and is left alone (Result.KeptSettings). That is
// the rule --keep-edited applies to items, here without the flag: a setting
// has no version history, so overwriting it would lose the owner's value for
// good. The source id is the setting key; the target id is unused (uuid.Nil).
const KindSetting = "setting"

// KeptSetting is a site setting a re-sync left as it is because it was changed
// here after the import last wrote it.
type KeptSetting struct {
	// Name is the setting as the admin names it, with where it lives:
	// "Tagline (Settings > General)".
	Name string `json:"name"`
	// Here and WordPress are the value on this site and the one the old site
	// has now, shortened for the report.
	Here      string `json:"here"`
	WordPress string `json:"wordpress"`
}

// Setting keys used in more than one place.
const (
	settingSlash    = "site.trailing_slash"
	settingHomepage = "site.homepage"
	settingName     = "site.name"
	settingLogo     = "site.logo"
	settingSameAs   = "site.same_as"
)

// schemaSettingKey is the setting key of one URL setting of a content type.
func schemaSettingKey(slug, key string) string { return "type." + slug + "." + key }

// schemaSettingName names one URL setting of a content type as the type's
// settings page does.
func schemaSettingName(typeName, key string) string {
	label := map[string]string{"url_pattern": "Address pattern", "archive_path": "Archive address", "archive_title": "Archive title"}[key]
	if label == "" {
		label = key
	}
	return label + " of " + typeName + " (Settings > Entity models)"
}

// schemaSetting reads one key of a schema's settings as text ("" when unset).
func schemaSetting(settings []byte, key string) string {
	var m map[string]any
	if len(settings) == 0 || jsonx.Unmarshal(settings, &m, jsonx.StoredLoose) != nil || m[key] == nil {
		return ""
	}
	return fmt.Sprint(m[key])
}

// settingPrint is the fingerprint stored for a setting value.
func settingPrint(v string) string {
	sum := sha256.Sum256([]byte(v))
	return "v1:" + hex.EncodeToString(sum[:16])
}

// loadSettingPrints reads what earlier runs of this source recorded, and
// whether this run is the first import of the source: no other run of it has
// completed. A resumed first import is still the first, so it applies every
// setting as the interrupted run would have.
func (r *Runner) loadSettingPrints(ctx context.Context) error {
	r.settingPrints, r.firstImport = map[string]string{}, true
	if r.st == nil || r.run == nil {
		return nil
	}
	prints, err := r.st.Hashes(ctx, KindSetting)
	if err != nil {
		return err
	}
	others, err := r.st.OtherCompletedRuns(ctx, r.run.ID)
	if err != nil {
		return err
	}
	r.settingPrints, r.firstImport = prints, others == 0
	return nil
}

// settingOpen reports whether the import may set the setting key, which holds
// current here and next on the old site. It may when nothing changes, when
// the setting still holds the value the import last left there, and on the
// first import of a source when the import never wrote it. Otherwise the
// setting was changed here (or, for an import made before these records
// existed, may have been): it is left alone and listed under name.
func (r *Runner) settingOpen(key, name, current, next string) bool {
	return r.settingOpenShown(key, name, current, next, current, next)
}

// settingOpenShown is settingOpen for a setting whose stored value is not what
// the report shows (an entity id): here and there are shown instead.
func (r *Runner) settingOpenShown(key, name, current, next, here, there string) bool {
	if current == next || r.settingPrints == nil {
		return true
	}
	if was, ok := r.settingPrints[key]; ok {
		if was == settingPrint(current) {
			return true
		}
	} else if r.firstImport {
		return true
	}
	r.res.KeptSettings = append(r.res.KeptSettings, KeptSetting{Name: name, Here: settingShown(here), WordPress: settingShown(there)})
	return false
}

// homepageOpen is settingOpen for the home page: have is the page chosen here
// (uuid.Nil for none), want the imported WordPress front page.
func (r *Runner) homepageOpen(ctx context.Context, have, want uuid.UUID, wantTitle string) bool {
	cur, here := "", "(none chosen)"
	if have != uuid.Nil {
		cur, here = have.String(), have.String()
		if e, err := r.d.Entities.GetEntity(ctx, have); err == nil {
			here = e.Name
		}
	}
	return r.settingOpenShown(settingHomepage, "Homepage (Settings > General)", cur, want.String(), here, wantTitle)
}

// settingSet records value as what the import left in the setting key.
func (r *Runner) settingSet(ctx context.Context, key, value string) {
	p := settingPrint(value)
	if r.st == nil || r.run == nil || r.settingPrints[key] == p {
		return
	}
	if err := r.st.Put(ctx, r.run.ID, KindSetting, key, uuid.Nil, p); err != nil {
		r.warn(fmt.Sprintf("site setting %s: the value the import set was not recorded (%v); the next re-sync treats it as changed here", key, err))
		return
	}
	if site, ok := siteConfigKey[key]; ok {
		r.ledger(ctx, LedgerEntry{Kind: LedgerSiteSetting, Target: site, Action: ActionChanged, Label: key})
	}
	if r.settingPrints != nil {
		r.settingPrints[key] = p
	}
}

// siteConfigKey maps the setting keys the import tracks to the site settings
// keys the history restore knows (siteconfig.RestorableKeys). Only these can be
// restored by an undo; the others (time zone, language, home page, address
// settings, SEO, additional CSS) are not in that allowlist and are not ledgered.
var siteConfigKey = map[string]string{
	settingName:    "company_name",
	"site.tagline": "tagline",
	settingLogo:    "logo_url",
	"site.icon":    "favicon_url",
}

// recordUntouchedSettings notes, at the end of the first import into an empty
// site, the address and home page settings this source had nothing to say about
// and that therefore hold their value of before. A site is often moved with
// two export files: the pages file knows no post addresses and the posts file
// no home page. Without the note the second file's settings would count as
// changed here.
func (r *Runner) recordUntouchedSettings(ctx context.Context) {
	if !r.firstImport || r.settingPrints == nil || r.state.Mode == ModeExisting {
		return
	}
	note := func(key, current string) {
		if _, ok := r.settingPrints[key]; !ok {
			r.settingSet(ctx, key, current)
		}
	}
	for _, slug := range []string{"post", "page"} {
		sc, err := r.schema(ctx, slug)
		if err != nil {
			continue
		}
		for _, k := range []string{"url_pattern", "archive_path", "archive_title"} {
			note(schemaSettingKey(slug, k), schemaSetting(sc.Settings, k))
		}
	}
	if cfg, err := r.d.Site.Get(ctx); err == nil {
		home := ""
		if cfg.HomepageEntityID != uuid.Nil {
			home = cfg.HomepageEntityID.String()
		}
		note(settingHomepage, home)
		note(settingSlash, onOff(cfg.TrailingSlash()))
	}
}

// logoOpen is settingOpen for an image the import only sets where the site has
// none (the logo, the site icon): the old site's file never replaces one, and
// an image removed here after the import set it is not put back. An image that
// is already the old site's is recorded as the import's.
func (r *Runner) logoOpen(ctx context.Context, key, name, have, next string) bool {
	if have != "" {
		if have == next {
			r.settingSet(ctx, key, have)
		}
		return false
	}
	return r.settingOpen(key, name, have, next)
}

// keptSettingsWarning is the report line of the settings a re-sync left alone.
func keptSettingsWarning(kept []KeptSetting) string {
	switch len(kept) {
	case 0:
		return ""
	case 1:
		return "1 site setting was changed here since the last import, so this run left it as it is: " + kept[0].Name
	}
	names := make([]string, len(kept))
	for i, k := range kept {
		names[i] = k.Name
	}
	return fmt.Sprintf("%d site settings were changed here since the last import, so this run left them as they are: %s", len(kept), strings.Join(names, ", "))
}

// settingShownMax bounds a value shown in the report.
const settingShownMax = 80

// settingShown is a setting value as the report shows it: "(empty)" for
// nothing, long values cut.
func settingShown(v string) string {
	v = strings.Join(strings.Fields(v), " ")
	if v == "" {
		return "(empty)"
	}
	if utf8.RuneCountInString(v) > settingShownMax {
		return string([]rune(v)[:settingShownMax-3]) + "..."
	}
	return v
}

// onOff is a boolean setting as the report shows it.
func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}
