package admin

import (
	"context"
	"net/url"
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
