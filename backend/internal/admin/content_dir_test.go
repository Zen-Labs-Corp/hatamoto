package admin

import (
	"net/http/httptest"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n/i18ntest"
)

// dirTag returns the opening tag of the element with the given id.
func dirTag(t *testing.T, body, id string) string {
	t.Helper()
	i := strings.Index(body, ` id="`+id+`"`)
	if i < 0 {
		t.Fatalf("no element %q", id)
	}
	start := strings.LastIndex(body[:i], "<")
	return body[start : i+strings.Index(body[i:], ">")+1]
}

func TestContentDirRTLAdminLTREntry(t *testing.T) {
	t.Parallel()
	st, _ := fixtureLanguages(t)
	r := newBlogRig(t)
	r.a.deps.AdminLanguages = st
	r.owner.Language = ptr(i18ntest.MirroredTag)
	r.ent.Locale = "en"
	body := r.get(t, "owner-token", r.path(), "")
	has(t, body, `<html lang="en-Arab-XB" dir="rtl"`)
	for _, id := range []string{"name", "content", "excerpt"} {
		if tag := dirTag(t, body, id); !strings.Contains(tag, ` dir="ltr"`) {
			t.Errorf("%s has no dir=ltr: %s", id, tag)
		}
	}
}

func TestContentDirEnglishAdminRTLEntry(t *testing.T) {
	t.Parallel()
	st, _ := fixtureLanguages(t)
	r := newBlogRig(t)
	r.a.deps.AdminLanguages = st
	r.ent.Locale = "ar"
	body := r.get(t, "owner-token", r.path(), "")
	for _, id := range []string{"name", "content", "excerpt"} {
		if tag := dirTag(t, body, id); !strings.Contains(tag, ` dir="rtl"`) {
			t.Errorf("%s has no dir=rtl: %s", id, tag)
		}
	}
	if tag := body[strings.Index(body, "<html"):]; strings.Contains(tag[:strings.Index(tag, ">")], " dir=") {
		t.Errorf("html tag has dir: %s", tag[:strings.Index(tag, ">")])
	}
}

func TestContentDirEntityForm(t *testing.T) {
	t.Parallel()
	st, _ := fixtureLanguages(t)
	c := newContentRig(t)
	c.a.deps.AdminLanguages = st
	c.ents.ents[fid(11)].Locale = "ar"
	body := c.get(t, "owner-token", "/admin/entities/"+fid(11).String(), "")
	for _, id := range []string{"name", "sf-attr-summary"} {
		if tag := dirTag(t, body, id); !strings.Contains(tag, ` dir="rtl"`) {
			t.Errorf("%s has no dir=rtl: %s", id, tag)
		}
	}
}

func TestContentDirEnglishIsUnchanged(t *testing.T) {
	t.Parallel()
	r := newBlogRig(t)
	r.ent.Locale = "en"
	if body := r.get(t, "owner-token", r.path(), ""); strings.Contains(body, ` dir="`) {
		t.Errorf("English page carries a dir attribute")
	}
}

func TestContentDir(t *testing.T) {
	t.Parallel()
	st, _ := fixtureLanguages(t)
	g := newRig(t)
	req := httptest.NewRequest("GET", "/admin", nil)
	if got := g.a.contentDir(req, "ar"); got != "rtl" {
		t.Errorf("no dep, ar = %q, want rtl", got)
	}
	for _, loc := range []string{"", "und", "en"} {
		if got := g.a.contentDir(req, loc); got != "" {
			t.Errorf("no dep, %q = %q, want empty", loc, got)
		}
	}
	g.a.deps.AdminLanguages = st
	g.a.deps.Site = nil
	if got := g.a.contentDir(req, "ar"); got != "rtl" {
		t.Errorf("no site, ar = %q, want rtl", got)
	}
	if got := g.a.contentDir(req, "en"); got != "" {
		t.Errorf("no site, en = %q, want empty", got)
	}
}

func TestContentDirNewEntryUsesSiteDefaultLocale(t *testing.T) {
	t.Parallel()
	st, _ := fixtureLanguages(t)
	c, _ := neutralRig(t, "ar", "en")
	c.a.deps.AdminLanguages = st
	c.a.deps.Site.(*fakeSite).cfg.Language = "ar"
	// A type with one locale per entry gets the site's default locale on save, so its form is RTL.
	body := c.get(t, "owner-token", "/admin/entities/new?type=service", "")
	if tag := dirTag(t, body, "name"); !strings.Contains(tag, ` dir="rtl"`) {
		t.Errorf("new service name has no dir=rtl: %s", tag)
	}
	// A locale-neutral type offers "shared" on a multi-locale site: no locale yet, no direction.
	body = c.get(t, "owner-token", "/admin/entities/new?type=recipe", "")
	if tag := dirTag(t, body, "name"); strings.Contains(tag, ` dir=`) {
		t.Errorf("new shared-capable recipe name carries a dir: %s", tag)
	}
}
