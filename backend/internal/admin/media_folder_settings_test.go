package admin

import (
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/admin/a11y"
	"hatamoto.dev/core/internal/media"
)

// folderRig has two files in the folder Team and one page that uses them.
func folderRig(t *testing.T) (*contentRig, *auditLog) {
	t.Helper()
	c, log := newMediaRig(t)
	c.media.files[0].Folder, c.media.files[1].Folder = "/Team", "/Team"
	c.media.folderUsage = []media.Usage{{Kind: "entity", ID: fid(11), Name: "Alpha service", SchemaSlug: "service"}}
	return c, log
}

// checkedGolden checks a response body like contentRig.get does.
func checkedGolden(t *testing.T, body, golden string) {
	t.Helper()
	body = normalizePage(body)
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %s", strings.Join(issues, "; "))
	}
	compareGolden(t, "pages/"+golden+".html", body)
}

func TestMediaFolderSettingsPage(t *testing.T) {
	t.Parallel()
	c, _ := folderRig(t)
	body := c.get(t, "owner-token", "/admin/media/folder?name=Team", "media-folder")
	has(t, body, `role="switch"`, `name="private"`, "Private", "Files in this folder are never public")

	if rec := c.do("GET", "/admin/media/folder?name=Nowhere", "owner-token", nil, nil); rec.Code != 404 {
		t.Errorf("unknown folder = %d", rec.Code)
	}
	if rec := c.do("GET", "/admin/media/folder?name=Team", "editor-token", nil, nil); rec.Code != 403 {
		t.Errorf("editor GET = %d", rec.Code)
	}
	if rec := c.post("/admin/media/folder", url.Values{"name": {"Team"}, "private": {"on"}, "confirmed": {"1"}}); rec.Code != 303 {
		t.Fatalf("owner post = %d", rec.Code)
	}
	if rec := c.do("POST", "/admin/media/folder", "editor-token", url.Values{"name": {"Team"}, "private": {"on"}, "confirmed": {"1"}}, nil); rec.Code != 403 {
		t.Errorf("editor POST = %d", rec.Code)
	}
}

func TestMediaFolderMakePrivateAsksFirstAndListsThePages(t *testing.T) {
	t.Parallel()
	c, log := folderRig(t)

	rec := c.post("/admin/media/folder", url.Values{"name": {"Team"}, "private": {"on"}})
	if rec.Code != 200 {
		t.Fatalf("confirm step = %d", rec.Code)
	}
	body := rec.Body.String()
	has(t, body, "Make this folder private?", "2 files move to private storage. Their current addresses stop working (404).", "Alpha service", `name="confirmed" value="1"`, "Make private")
	checkedGolden(t, body, "media-folder-confirm")
	if len(c.media.flips) != 0 {
		t.Fatalf("files moved before the confirm: %+v", c.media.flips)
	}

	rec = c.post("/admin/media/folder", url.Values{"name": {"Team"}, "private": {"on"}, "confirmed": {"1"}})
	if rec.Code != 303 {
		t.Fatalf("confirmed = %d", rec.Code)
	}
	if len(c.media.flips) != 1 || c.media.flips[0] != (flipCall{Folder: "Team", Private: true, Budget: 5 * time.Minute}) {
		t.Fatalf("flips = %+v", c.media.flips)
	}
	ev := log.find("media.folder.private")
	if ev == nil || ev.Detail["moved"] != 2 || ev.Detail["failed"] != 0 {
		t.Fatalf("audit = %+v", ev)
	}
	if body := c.next(rec, "/admin/media/folder?name=Team"); !strings.Contains(body, "Folder is now private. Moved 2 files.") {
		t.Errorf("no confirmation in %q", body)
	}
}

func TestMediaFolderMakePublicAsksFirstWithoutTheScare(t *testing.T) {
	t.Parallel()
	c, log := folderRig(t)
	c.media.privFolders = map[string]bool{"/Team": true}

	rec := c.post("/admin/media/folder", url.Values{"name": {"Team"}, "private": {"off"}})
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, "2 files get public addresses.") || strings.Contains(body, "Make this folder private?") {
		t.Fatalf("make public step = %d\n%s", rec.Code, body)
	}
	c.post("/admin/media/folder", url.Values{"name": {"Team"}, "private": {"off"}, "confirmed": {"1"}})
	if ev := log.find("media.folder.public"); ev == nil {
		t.Error("no audit for making a folder public")
	}
}

func TestMediaFolderPrivateUnavailableDisablesTheSwitchAndRefusesThePost(t *testing.T) {
	t.Parallel()
	c, _ := folderRig(t)
	c.media.privErr = errors.New("private storage is not set up")

	body := c.get(t, "owner-token", "/admin/media/folder?name=Team", "")
	has(t, body, "Private storage is not set up", " disabled")

	rec := c.post("/admin/media/folder", url.Values{"name": {"Team"}, "private": {"on"}, "confirmed": {"1"}})
	if rec.Code != 422 || !strings.Contains(rec.Body.String(), "Private storage is not set up") || len(c.media.flips) != 0 {
		t.Fatalf("post = %d, flips %+v", rec.Code, c.media.flips)
	}
}

func TestMediaListShowsFolderSettingsAndThePrivateBadge(t *testing.T) {
	t.Parallel()
	c, _ := folderRig(t)
	c.media.privFolders = map[string]bool{"/Team": true}
	body := c.get(t, "owner-token", "/admin/media?folder=Team", "")
	has(t, body, "Folder settings", "/admin/media/folder?name=Team", "Private")
}

func TestMediaFolderFlipThatLeavesFilesOffersTheRest(t *testing.T) {
	t.Parallel()
	c, _ := folderRig(t)
	c.media.failMoves = 1

	rec := c.post("/admin/media/folder", url.Values{"name": {"Team"}, "private": {"on"}, "confirmed": {"1"}})
	body := rec.Body.String()
	if rec.Code != 200 {
		t.Fatalf("status = %d", rec.Code)
	}
	has(t, body, "1 file could not be moved. Move the remaining files.", "Move the remaining files", `name="confirmed" value="1"`)
}

func TestFolderConfirmMsgAgreesWithCount(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		files int
		on    bool
		want  string
	}{
		{1, true, "1 file moves to private storage. Its current address stops working (404)."},
		{2, true, "2 files move to private storage. Their current addresses stop working (404)."},
		{1, false, "1 file gets a public address."},
		{2, false, "2 files get public addresses."},
	} {
		if got := folderConfirmMsg(adminEnglish(), c.files, c.on); got != c.want {
			t.Errorf("folderConfirmMsg(%d, %v) = %q, want %q", c.files, c.on, got, c.want)
		}
	}
}
