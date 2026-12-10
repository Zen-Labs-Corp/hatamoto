package admin

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/user"
)

// privateRig is a media rig with one private file (id fid(60)) and a signed
// link maker that records what it was asked for.
func privateRig(t *testing.T) (*contentRig, *[]string) {
	t.Helper()
	var asked []string
	c := newContentRigWith(t, func(d *Deps) {
		d.Content.PrivateMediaLink = func(id uuid.UUID, size string, download bool) (string, error) {
			asked = append(asked, id.String()+" "+size)
			if download {
				asked = append(asked, "download")
			}
			return "/-/pm/signed-token", nil
		}
	})
	m := c.media.add(60, "secret.png", "image/png", "")
	m.Private, m.PublicURL, m.Folder = true, nil, "/Vault"
	m.Variants[0].URL = ""
	return c, &asked
}

func TestMediaFileRouteRedirectsAPrivateFileToASignedLink(t *testing.T) {
	t.Parallel()
	c, asked := privateRig(t)

	rec := c.do("GET", "/admin/media/"+fid(60).String()+"/file?size=thumbnail&download=1", "owner-token", nil, nil)
	if rec.Code != 302 || rec.Header().Get("Location") != "/-/pm/signed-token" {
		t.Fatalf("file = %d to %q", rec.Code, rec.Header().Get("Location"))
	}
	if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Errorf("Cache-Control = %q", cc)
	}
	if got := strings.Join(*asked, ","); got != fid(60).String()+" thumbnail,download" {
		t.Errorf("link asked for %q", got)
	}

	// A public file goes to its public address; a size it does not have falls back to the file.
	rec = c.do("GET", "/admin/media/"+fid(51).String()+"/file?size=thumbnail", "owner-token", nil, nil)
	if rec.Code != 302 || rec.Header().Get("Location") != "/media/x/file-51_thumbnail.png" {
		t.Errorf("public thumbnail = %d to %q", rec.Code, rec.Header().Get("Location"))
	}
	rec = c.do("GET", "/admin/media/"+fid(51).String()+"/file?size=nonsense", "owner-token", nil, nil)
	if rec.Header().Get("Location") != "/media/x/file-51.png" {
		t.Errorf("public original = %q", rec.Header().Get("Location"))
	}
}

func TestMediaFileRouteRefusesTheUnknownAndTheUnauthorised(t *testing.T) {
	t.Parallel()
	c, _ := privateRig(t)

	if rec := c.do("GET", "/admin/media/"+fid(999).String()+"/file", "owner-token", nil, nil); rec.Code != 404 {
		t.Errorf("unknown id = %d", rec.Code)
	}

	// A role that holds no media rights is refused.
	viewer := &user.User{ID: uuid.New(), Email: "v@example.com", Role: "viewer"}
	c.a.deps.Users.(fakeUsers)[viewer.ID] = viewer
	tok := c.freshToken(viewer.ID)
	if rec := c.do("GET", "/admin/media/"+fid(60).String()+"/file", tok, nil, nil); rec.Code != 403 {
		t.Errorf("role without media read = %d", rec.Code)
	}
}

func TestMediaFileRouteWithoutSigningKeyIsNotFound(t *testing.T) {
	t.Parallel()
	c := newContentRigWith(t, nil)
	m := c.media.add(60, "secret.png", "image/png", "")
	m.Private, m.PublicURL = true, nil
	if rec := c.do("GET", "/admin/media/"+fid(60).String()+"/file", "owner-token", nil, nil); rec.Code != 404 {
		t.Errorf("no signer = %d", rec.Code)
	}
}

func TestMediaLibraryShowsPrivateFilesThroughTheFileRoute(t *testing.T) {
	t.Parallel()
	c, _ := privateRig(t)

	body := c.get(t, "owner-token", "/admin/media", "")
	has(t, body, "secret.png", "/admin/media/"+fid(60).String()+"/file?size=thumbnail")
}
