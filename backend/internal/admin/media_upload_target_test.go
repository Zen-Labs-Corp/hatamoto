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
