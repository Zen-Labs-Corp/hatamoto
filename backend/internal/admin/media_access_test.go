package admin

import (
	"context"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
)

type fakeMediaAccess struct {
	level   entity.Access
	offSite bool
	sets    int
}

func (f *fakeMediaAccess) Get(context.Context, uuid.UUID) (entity.Access, error) {
	return f.level, nil
}
func (f *fakeMediaAccess) Set(_ context.Context, _ uuid.UUID, a entity.Access) error {
	f.level = a
	f.sets++
	return nil
}
func (f *fakeMediaAccess) OffSite() bool { return f.offSite }

func mediaAccessRig(t *testing.T, store *fakeMediaAccess, provider bool) (*contentRig, *auditLog) {
	t.Helper()
	log := &auditLog{}
	return newContentRigWith(t, func(d *Deps) {
		d.Audit = log.add
		d.Content.MediaAccess = store
		if provider {
			d.Content.AccessOptions = func(context.Context) (AccessOptions, bool) {
				return AccessOptions{Options: []AccessOption{{Level: "members", Label: "Members"}}}, true
			}
		}
	}), log
}

func TestMediaDetailAccessSelectHiddenWithoutStore(t *testing.T) {
	t.Parallel()
	c, _ := newMediaRig(t)
	if page := c.get(t, "owner-token", "/admin/media/"+fid(51).String(), ""); strings.Contains(page, "Who can open this file") {
		t.Error("select shown without a MediaAccess store")
	}
}

func TestMediaDetailAccessSetsLevelAndAudits(t *testing.T) {
	t.Parallel()
	store := &fakeMediaAccess{level: entity.Access{Level: entity.LevelPublic}}
	c, log := mediaAccessRig(t, store, true)
	path := "/admin/media/" + fid(51).String()
	has(t, c.get(t, "owner-token", path, ""), "Who can open this file", `<option value="members">Members</option>`)

	rec := c.post(path, url.Values{"alt_text": {"x"}, "_access": {"1"}, "access_level": {"members"}})
	if rec.Code != 303 || store.level.Level != entity.LevelMembers {
		t.Fatalf("set: %d level %q", rec.Code, store.level.Level)
	}
	if ev := log.find(AuditMediaUpdated); ev == nil || !strings.Contains(strings.Join(toStrings(ev.Detail["changed"]), ","), "access") {
		t.Errorf("audit = %+v", ev)
	}
	// No marker: the stored level stays.
	rec = c.post(path, url.Values{"alt_text": {"y"}})
	if rec.Code != 303 || store.level.Level != entity.LevelMembers || store.sets != 1 {
		t.Errorf("save without marker: %d level %q sets %d", rec.Code, store.level.Level, store.sets)
	}
}

func TestMediaDetailAccessOffSiteRefusesAGatedLevel(t *testing.T) {
	t.Parallel()
	store := &fakeMediaAccess{level: entity.Access{Level: entity.LevelPublic}, offSite: true}
	c, _ := mediaAccessRig(t, store, true)
	path := "/admin/media/" + fid(51).String()
	has(t, c.get(t, "owner-token", path, ""), "served from another address", "disabled")
	rec := c.post(path, url.Values{"alt_text": {"x"}, "_access": {"1"}, "access_level": {"members"}})
	if rec.Code != 422 || store.sets != 0 {
		t.Errorf("off-site gated: %d sets %d", rec.Code, store.sets)
	}
}

func TestMediaDetailAccessGolden(t *testing.T) {
	t.Parallel()
	store := &fakeMediaAccess{level: entity.Access{Level: entity.LevelTiers, Tiers: []string{"pro"}}}
	c := newContentRigWith(t, func(d *Deps) {
		d.Content.MediaAccess = store
		d.Content.AccessOptions = func(context.Context) (AccessOptions, bool) { return fakeAccessOptions, true }
	})
	page := c.get(t, "owner-token", "/admin/media/"+fid(51).String(), "media-detail-access")
	has(t, page, "Who can open this file", "Members", "Paid", "Pro", "Founding")
}

func TestMediaDetailAccessUnavailableProviderKeepsGatedLevel(t *testing.T) {
	t.Parallel()
	store := &fakeMediaAccess{level: entity.Access{Level: entity.LevelPaid}}
	c := newContentRigWith(t, func(d *Deps) {
		d.Content.MediaAccess = store
		d.Content.AccessOptions = func(context.Context) (AccessOptions, bool) { return AccessOptions{}, false }
	})
	has(t, c.get(t, "owner-token", "/admin/media/"+fid(51).String(), ""), "The access provider did not answer; this file stays paid.")
}

func toStrings(v any) []string {
	switch s := v.(type) {
	case []string:
		return s
	case []any:
		var out []string
		for _, e := range s {
			out = append(out, e.(string))
		}
		return out
	}
	return nil
}

// selectedAccessOption returns the value the browser would submit for the
// access select: its selected option, else the first one.
func selectedAccessOption(t *testing.T, page string) string {
	t.Helper()
	sel := page[strings.Index(page, `name="access_level"`):]
	sel = sel[:strings.Index(sel, "</select>")]
	opts := regexp.MustCompile(`<option value="([^"]*)"([^>]*)>`).FindAllStringSubmatch(sel, -1)
	if len(opts) == 0 {
		t.Fatal("no options in access select")
	}
	for _, o := range opts {
		if strings.Contains(o[2], "selected") {
			return o[1]
		}
	}
	return opts[0][1]
}

func TestMediaDetailAccessKeepsLevelTheProviderDoesNotOffer(t *testing.T) {
	t.Parallel()
	for _, level := range []entity.AccessLevel{entity.LevelPaid, entity.LevelUnknown} {
		store := &fakeMediaAccess{level: entity.Access{Level: level}}
		c, _ := mediaAccessRig(t, store, true) // offers members only
		path := "/admin/media/" + fid(51).String()
		page := c.get(t, "owner-token", path, "")
		has(t, page, "(current)")
		// Caption-only save: the form's own defaults.
		rec := c.post(path, url.Values{"caption": {"fixed"}, "_access": {"1"}, "access_level": {selectedAccessOption(t, page)}})
		if rec.Code != 303 || store.level.Level != level || store.sets != 0 {
			t.Errorf("%s: %d level %q sets %d", level, rec.Code, store.level.Level, store.sets)
		}
	}
}

func TestMediaDetailAccessUnchangedWhenTheSaveIsRefused(t *testing.T) {
	t.Parallel()
	store := &fakeMediaAccess{level: entity.Access{Level: entity.LevelPublic}}
	c, log := mediaAccessRig(t, store, true)
	path := "/admin/media/" + fid(51).String()
	rec := c.post(path, url.Values{"alt_text": {"x"}, "_access": {"1"}, "access_level": {"members"}, "new_folder": {"bad/name"}})
	if rec.Code != 422 {
		t.Fatalf("code %d, want 422", rec.Code)
	}
	if store.level.Level != entity.LevelPublic {
		t.Errorf("level %q after %d sets, want public restored", store.level.Level, store.sets)
	}
	if log.find(AuditMediaUpdated) != nil {
		t.Error("audit entry for a refused save")
	}
}

// Stored tiers the provider no longer offers stay on a caption-only save.
func TestMediaDetailAccessKeepsTiersTheProviderDoesNotOffer(t *testing.T) {
	t.Parallel()
	store := &fakeMediaAccess{level: entity.Access{Level: entity.LevelTiers, Tiers: []string{"gold", "silver"}}}
	log := &auditLog{}
	c := newContentRigWith(t, func(d *Deps) {
		d.Audit = log.add
		d.Content.MediaAccess = store
		d.Content.AccessOptions = func(context.Context) (AccessOptions, bool) {
			return AccessOptions{Options: []AccessOption{{Level: "tiers", Tier: "silver", Label: "Silver"}}}, true
		}
	})
	path := "/admin/media/" + fid(51).String()
	page := c.get(t, "owner-token", path, "")
	has(t, page, "gold (current)")
	// What the browser submits: the selected level and every checked chip.
	form := url.Values{"caption": {"fixed"}, "_access": {"1"}, "access_level": {selectedAccessOption(t, page)}}
	for _, m := range regexp.MustCompile(`<input[^>]*name="access_tiers"[^>]*>`).FindAllString(page, -1) {
		if strings.Contains(m, "checked") {
			form.Add("access_tiers", regexp.MustCompile(`value="([^"]*)"`).FindStringSubmatch(m)[1])
		}
	}
	rec := c.post(path, form)
	if rec.Code != 303 || store.level.Level != entity.LevelTiers || store.sets != 0 || len(store.level.Tiers) != 2 {
		t.Errorf("%d level %+v sets %d, want [gold silver] kept", rec.Code, store.level, store.sets)
	}
}
