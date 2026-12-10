package admin

import (
	"net/url"
	"strings"
	"testing"
)

func TestMediaDetailOfAPrivateFileHasNoPublicAddress(t *testing.T) {
	t.Parallel()
	c, _ := privateRig(t)

	body := c.get(t, "owner-token", "/admin/media/"+fid(60).String(), "")
	file := "/admin/media/" + fid(60).String() + "/file"
	has(t, body, "Private. No public address.", `src="/-/pm/signed-token"`, file+"?download=1&amp;size=original", "The file stays private.")
	lacks(t, body, `"/media/`, "Copy address", `id="file-address"`, "The address stays the same")
}

func TestMediaDetailOfAPublicFileKeepsItsAddress(t *testing.T) {
	t.Parallel()
	c, _ := privateRig(t)

	body := c.get(t, "owner-token", "/admin/media/"+fid(51).String(), "")
	has(t, body, "/media/x/file-51.png", "Copy address", "The address stays the same")
	lacks(t, body, "Private. No public address.")
}

func TestMediaPickerHidesPrivateFilesAndFolders(t *testing.T) {
	t.Parallel()
	c, _ := privateRig(t)
	c.media.privFolders = map[string]bool{"/Vault": true}

	body := c.do("GET", "/admin/media/picker", "owner-token", nil, pickerHeaders).Body.String()
	has(t, body, "team.png")
	lacks(t, body, "secret.png", "Vault")
}

func TestMediaUploadCarriesTheActiveFolder(t *testing.T) {
	t.Parallel()
	c, _ := privateRig(t)
	c.media.privFolders = map[string]bool{"/Vault": true}

	has(t, c.get(t, "owner-token", "/admin/media/new?folder=Vault", ""), `name="folder" value="Vault" form="upload-form"`)
	has(t, c.get(t, "owner-token", "/admin/media?folder=Vault", ""), "/admin/media/new?folder=Vault", `name="folder" value="Vault" form="upload-form"`)

	rec := c.upload(t, "/admin/media/upload?folder="+url.QueryEscape("Vault"), map[string][]byte{"a.png": png1x1}, true)
	if rec.Code != 303 {
		t.Fatalf("upload = %d %s", rec.Code, rec.Body.String())
	}
	if got := strings.Join(c.media.uploadedIn, ","); got != "Vault" {
		t.Errorf("UploadInFolder folders = %q", got)
	}
}
