package admin

import (
	"bytes"
	"hatamoto.dev/core/internal/jsonx"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/media"
)

type uploadAnswer struct {
	Files   []uploadedFile `json:"files"`
	Errors  []string       `json:"errors"`
	Results []uploadResult `json:"results"`
}

type uploadPart struct {
	name string
	data []byte
}

// uploadJSON posts a JSON upload with an optional folder field before the files.
func (c *contentRig) uploadJSON(t *testing.T, folder *string, parts ...uploadPart) (int, uploadAnswer) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if folder != nil {
		_ = w.WriteField("folder", *folder)
	}
	for _, p := range parts {
		fw, err := w.CreateFormFile("file", p.name)
		if err != nil {
			t.Fatal(err)
		}
		fw.Write(p.data)
	}
	w.Close()
	req := httptest.NewRequest("POST", "/admin/media/upload?json=1", &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.AddCookie(&http.Cookie{Name: "hatamoto_session", Value: "owner-token"})
	c.addFetchMeta(req, "owner-token", nil)
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	var ans uploadAnswer
	if err := jsonx.Unmarshal(rec.Body.Bytes(), &ans, jsonx.StoredLoose); err != nil {
		t.Fatalf("answer is not JSON (%d): %v\n%s", rec.Code, err, rec.Body.String())
	}
	return rec.Code, ans
}

func (c *contentRig) folderOf(id string) string {
	for _, m := range c.media.files {
		if m.ID.String() == id {
			return m.Folder
		}
	}
	return "?"
}

func TestMediaUploadIntoNewFolder(t *testing.T) {
	t.Parallel()
	c := newContentRig(t)
	code, ans := c.uploadJSON(t, ptr("Holidays"), uploadPart{"a.png", png1x1}, uploadPart{"b.png", png1x1})
	if code != 200 || len(ans.Files) != 2 || len(ans.Errors) != 0 || len(ans.Results) != 2 {
		t.Fatalf("answer: %d %+v", code, ans)
	}
	for i, r := range ans.Results {
		if !r.OK || r.ID == "" || r.ID != ans.Files[i].ID || c.folderOf(r.ID) != "/Holidays" {
			t.Errorf("result %d: %+v folder %q", i, r, c.folderOf(r.ID))
		}
	}
	// an existing folder is matched ignoring case and keeps its stored spelling
	code, ans = c.uploadJSON(t, ptr("holidays"), uploadPart{"c.png", png1x1})
	if code != 200 || len(ans.Results) != 1 || c.folderOf(ans.Results[0].ID) != "/Holidays" {
		t.Fatalf("existing folder: %d %+v", code, ans)
	}
}

func TestMediaUploadInvalidFolderStoresNothing(t *testing.T) {
	t.Parallel()
	c := newContentRig(t)
	n := len(c.media.files)
	code, ans := c.uploadJSON(t, ptr("a/b"), uploadPart{"a.png", png1x1})
	if code != 422 || len(c.media.files) != n {
		t.Fatalf("invalid folder: %d, %d files (was %d)", code, len(c.media.files), n)
	}
	if len(ans.Errors) != 1 || ans.Errors[0] != media.ErrInvalidFolder.Error() {
		t.Errorf("errors: %v", ans.Errors)
	}
}

func TestMediaUploadAnswersPerFile(t *testing.T) {
	t.Parallel()
	c := newContentRig(t)
	code, ans := c.uploadJSON(t, nil, uploadPart{"evil.png", []byte("<script>alert(1)</script>")}, uploadPart{"good.png", png1x1})
	if code != 200 || len(ans.Results) != 2 {
		t.Fatalf("answer: %d %+v", code, ans)
	}
	if bad := ans.Results[0]; bad.OK || bad.Name != "evil.png" || !strings.Contains(bad.Error, "not allowed") || bad.ID != "" {
		t.Errorf("bad file: %+v", bad)
	}
	good := ans.Results[1]
	if !good.OK || good.ID == "" || c.folderOf(good.ID) != "/" {
		t.Errorf("good file: %+v folder %q", good, c.folderOf(good.ID))
	}
	if len(ans.Files) != 1 || len(ans.Errors) != 1 {
		t.Errorf("files/errors changed: %+v", ans)
	}
}

func TestMediaUploadWithoutFolderStaysUncategorised(t *testing.T) {
	t.Parallel()
	c := newContentRig(t)
	for _, f := range []*string{nil, ptr(""), ptr("/")} {
		code, ans := c.uploadJSON(t, f, uploadPart{"a.png", png1x1})
		if code != 200 || len(ans.Results) != 1 || c.folderOf(ans.Results[0].ID) != "/" || ans.Results[0].Note != "" {
			t.Errorf("folder %v: %d %+v", f, code, ans)
		}
	}
}

func TestUploadRequestCap(t *testing.T) {
	t.Parallel()
	for mb, want := range map[int]int64{10: 64 << 20, 100: 200 << 20, 1: 20 << 20} {
		if got := uploadRequestCap(mb); got != want {
			t.Errorf("uploadRequestCap(%d) = %d, want %d", mb, got, want)
		}
	}
}

// An SVG uploaded into a named folder keeps its "was cleaned" note and audit row,
// and filing it does not run Update (which purges rendered pages once per file).
func TestMediaUploadIntoFolderKeepsSVGNoteAndSkipsUpdate(t *testing.T) {
	t.Parallel()
	c, log := newMediaRig(t)
	dirty := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script><rect width="1"/></svg>`)
	code, ans := c.uploadJSON(t, ptr("Logos"), uploadPart{"logo.svg", dirty}, uploadPart{"a.png", png1x1}, uploadPart{"b.png", png1x1})
	if code != 200 || len(ans.Results) != 3 {
		t.Fatalf("answer: %d %+v", code, ans)
	}
	if n := ans.Results[0].Note; !strings.Contains(n, "logo.svg was cleaned: removed") {
		t.Errorf("svg note lost: %q", n)
	}
	for _, r := range ans.Results {
		if c.folderOf(r.ID) != "/Logos" {
			t.Errorf("%s not filed: %q", r.Name, c.folderOf(r.ID))
		}
	}
	if log.find("media.svg.upload") == nil {
		t.Error("no svg audit row for an upload into a folder")
	}
	if c.media.updates != 0 {
		t.Errorf("Update ran %d times for an upload; each run purges the page cache", c.media.updates)
	}
}

// UploadInFolder files the upload itself: the handler adds no second write
// (which, without the per-id lock, could undo a concurrent private move), and
// each result still names the target folder.
func TestMediaUploadFilesInOneStep(t *testing.T) {
	t.Parallel()
	c := newContentRig(t)
	c.media.privFolders = map[string]bool{"/Vault": true}
	code, ans := c.uploadJSON(t, ptr("Vault"), uploadPart{"a.png", png1x1}, uploadPart{"b.png", png1x1})
	if code != 200 || len(ans.Results) != 2 {
		t.Fatalf("answer: %d %+v", code, ans)
	}
	if got := len(c.media.uploadedIn); got != 2 || c.media.updates != 0 {
		t.Errorf("writes: %d UploadInFolder calls, %d Update calls; want 2 and 0", got, c.media.updates)
	}
	for _, r := range ans.Results {
		if !r.OK || r.Note != "" || c.folderOf(r.ID) != "/Vault" {
			t.Errorf("result %+v folder %q", r, c.folderOf(r.ID))
		}
	}
}

// One file of the largest per-kind limit must fit the server cap, while the
// batch cap the browser budgets with stays the one of the general limit.
func TestUploadBodyCap(t *testing.T) {
	t.Parallel()
	if got := uploadBodyCap(media.Config{MaxSizeMB: 10, MaxAVSizeMB: 300}); got < 300<<20+1<<20 {
		t.Errorf("cap with a 300 MB limit = %d, too small for one file", got)
	}
	if got, want := uploadBodyCap(media.Config{MaxSizeMB: 10, MaxAVSizeMB: 10}), uploadRequestCap(10); got != want {
		t.Errorf("cap without a larger limit = %d, want %d", got, want)
	}
	if got, want := uploadBodyCap(media.Config{MaxSizeMB: 10}), uploadRequestCap(10); got != want {
		t.Errorf("cap with the AV limit unset = %d, want %d", got, want)
	}
}
