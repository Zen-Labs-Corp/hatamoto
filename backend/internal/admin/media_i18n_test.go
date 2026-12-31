package admin

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/media"
)

// mediaBad is a file that is not what its extension says: the upload refuses it.
var mediaBad = []byte("<script>alert(1)</script>")

func TestMediaLibraryFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	P := i18ntest.Pseudo
	pl := pseudoL(t)
	c, control := pseudoEditorRig(t, func(c *contentRig) {
		c.media.files[0].Folder = "/Team" // a folder tab and the move select
		c.media.files[2].Variants = nil   // no preview: the tile names the file for screen readers
	})
	grid := c.do("GET", "/admin/media?created="+fid(53).String(), "owner-token", nil, nil).Body.String()

	wantAt(t, grid, "<h1>", "Media", "</h1>")
	wantAt(t, grid, `<p class="hm-muted">`, "Upload, browse and describe the files on your site.", "</p>")
	wantAt(t, grid, `for="media-q">`, "Search files", "</label>")
	wantAt(t, grid, `placeholder="`, "Search files", `"`)
	wantAt(t, grid, `for="media-type">`, "File type", "</label>")
	wantAt(t, grid, `>`, "All files", "</option>")
	wantAt(t, grid, `<option value="image">`, "Images", "</option>")
	wantAt(t, grid, `<option value="video">`, "Videos", "</option>")
	wantAt(t, grid, `<option value="audio">`, "Audio", "</option>")
	wantAt(t, grid, `<option value="document">`, "Documents", "</option>")
	wantAt(t, grid, `<span>`, "Filter", "</span>")
	wantAt(t, grid, `data-hm-busy-text="`, "Loading files", `"`)
	wantAt(t, grid, `hm-media-storage__total">`, "Storage", " <strong>")
	wantAt(t, grid, `<figure class="hm-catbar" aria-label="`, "Storage used by file type", `"`)
	wantOwn(t, grid, control, "Video", "Other")
	wantAt(t, grid, `>`, "Grid", `</a>`)
	wantAt(t, grid, `>`, "List", `</a>`)
	wantAt(t, grid, `>`, "Move to", "</option>")
	wantAt(t, grid, `<option value="/">`, "Uncategorised", "</option>")
	wantRaw(t, grid, `<option value="Team">Team</option>`) // a folder name is data
	wantOwn(t, grid, control, "Folders", "Tick files, then choose:", "Move to folder", "New folder name", "Upload into",
		"Choose a folder", "Upload progress", "Uploads in progress", "Folder to upload", "Retry failed", "View in media", "Upload files")
	wantAt(t, grid, `placeholder="`, "New folder name", `"`)
	wantAt(t, grid, `<span>`, "Clear", "</span>")
	wantAt(t, grid, `data-hm-remove=""><span>`, "Remove", "</span>")
	wantAt(t, grid, `data-hm-retry=""><span>`, "Try again", "</span>")
	wantAt(t, grid, `id="upload-file-text">`, "Drop files here, or", " <u>"+P("browse")+"</u>.</span>")
	// the tiles: the PDF has no preview, so its link names it for screen readers
	wantRaw(t, grid, `<span class="hm-visually-hidden">`+pl.T("admin.media.view_file", i18n.A("name", "brochure.pdf")), "</span>")
	wantRaw(t, grid, `<span class="hm-visually-hidden">`+pl.T("admin.table.select_row", i18n.A("label", "team.png")), "</span>")
	wantAt(t, grid, `<span class="hm-visually-hidden"> `, "(new)", "</span>")
	wantOwn(t, grid, control, "New")
	wantAt(t, grid, `<button type="submit" class="hm-visually-hidden" tabindex="-1" aria-hidden="true" name="action" value="move">`, "Move", "</button>")
	// the formats card is for a site with the service only
	lacks(t, grid, P("Image formats"))

	list := c.do("GET", "/admin/media?view=list", "owner-token", nil, nil).Body.String()
	wantAt(t, list, `<caption class="hm-visually-hidden">`, "Media files", "</caption>")
	for _, h := range []string{"File", "Type", "Size", "Alt text", "Uploaded"} {
		if !strings.Contains(list, ">"+P(h)+"</th>") {
			t.Errorf("column %q is not in the pack", h)
		}
	}
	wantAt(t, list, `</span>`, "Missing", "</span></td>")
	wantAt(t, list, `data-hm-danger>`, "Delete", "</a>")
	wantAt(t, list, `data-hm-confirm-label="`, "Move to Trash", `"`)
	wantRaw(t, list, `data-hm-confirm="`+pl.T("admin.media.delete_row_confirm", i18n.A("name", "team.png")), `"`)
	wantAt(t, list, `role="menuitem" href="/admin/media/`+fid(51).String()+`">`, "Edit", "</a>")

	empty := c.do("GET", "/admin/media?q=zzz", "owner-token", nil, nil).Body.String()
	wantAt(t, empty, `<p class="hm-empty__title">`, "No files match", "</p>")
	wantAt(t, empty, `<p class="hm-muted">`, "Upload a file, or try another search.", "</p>")

	// the storage note shows at the scan cap only
	big, _ := pseudoEditorRig(t, func(c *contentRig) {
		for i := 0; i < storageScanCap+1; i++ {
			c.media.add(1000+i, fmt.Sprintf("bulk-%d.png", i), "image/png", "")
		}
	})
	note := big.do("GET", "/admin/media", "owner-token", nil, nil).Body.String()
	wantRaw(t, note, `<p class="hm-muted">`+pl.T("admin.media.storage_note", i18n.N(storageScanCap)), "</p>")
}

func TestMediaFormatsFollowUserLanguage(t *testing.T) {
	t.Parallel()

	pl := pseudoL(t)
	fake := &fakeMediaFormats{set: media.Settings{WebP: true}, state: media.State{Running: true, Total: 40, Done: 10}}
	c, control := pseudoEditorRig(t, func(c *contentRig) { c.a.deps.MediaFormats = fake })
	page := func() string { return c.do("GET", "/admin/media", "owner-token", nil, nil).Body.String() }

	body := page()
	wantOwn(t, body, control, "Image formats", "Rebuild copies", "WebP copies", "AVIF copies", "Smallest files, slowest to make.",
		"Resized copies of JPEG, PNG and WebP images are also made as WebP and AVIF. Pages send them to browsers that support them and keep the original format for the rest. A copy is kept only when it is smaller.")
	wantAt(t, body, `<label class="hm-setrow__name" for="fmt-webp">`, "WebP copies", "</label>")
	wantAt(t, body, `<span>`, "Save", "</span>")
	wantAt(t, body, `aria-label="`, "Rebuilding copies", `"`)
	wantRaw(t, body, ">"+pl.T(msgMediaFormatsProgress, i18n.A("done", "10"), i18n.A("total", "40")), "<")
	wantAt(t, body, `<p class="hm-field__help">`, "The rebuild keeps going if you leave this page, and continues after a restart.", "</p>")

	fin := time.Date(2026, 11, 4, 9, 0, 0, 0, time.UTC)
	when := fmtDateTime(fin)
	for _, n := range []int{1, 1234} {
		fake.state = media.State{Last: &media.LastRun{FinishedAt: fin, Images: n}}
		wantRaw(t, page(), `<p class="hm-field__help">`+pl.Plural(msgMediaFormatsLast, n, i18n.A("n", thousands(n)), i18n.A("when", when)), "</p>")
		fake.state = media.State{Last: &media.LastRun{FinishedAt: fin, Images: n, Skipped: 2}}
		wantRaw(t, page(), `<p class="hm-field__help">`+pl.Plural(msgMediaFormatsLastSkipped, n, i18n.A("n", thousands(n)), i18n.A("when", when), i18n.A("skipped", "2")), "</p>")
	}
	if pl.Plural(msgMediaFormatsLast, 1, i18n.A("n", "1"), i18n.A("when", when)) == pl.Plural(msgMediaFormatsLast, 2, i18n.A("n", "2"), i18n.A("when", when)) {
		t.Error("the one and other forms read the same")
	}
	fake.state = media.State{Last: &media.LastRun{FinishedAt: fin, Images: 5, Skipped: 3}, SkippedCount: 9, Skipped: []media.Skipped{{Name: "a.png", Reason: "bad"}}}
	body = page()
	wantAt(t, body, `<summary>`, "Skipped images", "</summary>")
	wantRaw(t, body, `<li>a.png: bad</li></ul><p class="hm-muted">`+pl.Plural("admin.media.skipped_more", 8), "</p>") // the reason is data

	flash := func(path string, form url.Values) string {
		rec := c.post(path, form)
		if rec.Code != 303 {
			t.Fatalf("POST %s: %d", path, rec.Code)
		}
		return flashText(t, rec)
	}
	if got := flash("/admin/media/formats", url.Values{"webp": {"on"}}); got != pl.T(msgMediaFormatsSaved) {
		t.Errorf("saved flash %q", got)
	}
	if got := flash("/admin/media/rebuild", url.Values{}); got != pl.T(msgMediaRebuildStarted) {
		t.Errorf("started flash %q", got)
	}
	fake.err = media.ErrRebuildRunning
	if got := flash("/admin/media/rebuild", url.Values{}); got != pl.T(msgMediaRebuildRunning) {
		t.Errorf("running flash %q", got)
	}
	fake.err = errors.New("boom")
	if got := flash("/admin/media/rebuild", url.Values{}); got != pl.T(msgMediaRebuildFail) {
		t.Errorf("fail flash %q", got)
	}

	c.a.deps.MediaFormats = nil
	for _, path := range []string{"/admin/media/formats", "/admin/media/rebuild"} {
		rec := c.post(path, url.Values{})
		if rec.Code != 503 || !strings.Contains(rec.Body.String(), pl.T(msgMediaFormatsUnavailable)) {
			t.Errorf("POST %s without the service: %d", path, rec.Code)
		}
	}
}

func TestMediaPickerFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	P := i18ntest.Pseudo
	pl := pseudoL(t)
	c, control := pseudoEditorRig(t, func(c *contentRig) {
		c.media.files[0].Folder = "/Team"
		for i := 0; i < pickerPerPage; i++ {
			c.media.add(900+i, fmt.Sprintf("more-%d.png", i), "image/png", "")
		}
	})
	get := func(q string) string {
		return c.do("GET", "/admin/media/picker"+q, "owner-token", nil, nil).Body.String()
	}
	mb := c.media.Limits(context.Background()).MaxSizeMB
	avMB, _ := avLimits(c.media.Limits(context.Background()))

	img := get("")
	wantAt(t, img, `<li aria-current="page">`, "Choose an image", "</li>")
	wantOwn(t, img, control, "Search images")
	wantAt(t, img, `placeholder="`, "Search images", `"`)
	wantAt(t, img, `for="picker-folder">`, "Folder", "</label>")
	wantAt(t, img, `>`, "All folders", "</option>")
	wantAt(t, img, `<button type="submit" class="hm-btn hm-btn--primary"><span>`, "Upload", "</span>")
	wantAt(t, img, `<button type="submit" class="hm-btn hm-btn--secondary"><span>`, "Search", "</span>")
	wantAt(t, img, `data-hm-busy-text="`, "Searching", `"`)
	wantRaw(t, img, `id="picker-file-help">`+pl.T("admin.media.help_images", i18n.A("mb", strconv.Itoa(mb))), "</span>")
	wantAt(t, img, `id="picker-file-text">`, "Drop files here, or", " <u>"+P("browse")+"</u>.</span>")
	wantAt(t, img, `<nav class="hm-row hm-picker__pages" aria-label="`, "Picker pages", `"`)
	wantRaw(t, img, `<span class="hm-muted">`+pl.T("admin.media.page_of", i18n.A("page", "1"), i18n.A("pages", "2")), "</span>")
	wantAt(t, img, `<span>`, "Next", "</span>")
	lacks(t, img, P("Previous"))
	wantAt(t, get("?page=2"), `<span>`, "Previous", "</span>")

	doc := get("?type=document")
	wantAt(t, doc, `<li aria-current="page">`, "Choose a document", "</li>")
	wantOwn(t, doc, control, "Search documents")
	wantRaw(t, doc, `id="picker-file-help">`+pl.T("admin.media.help_pdf", i18n.A("mb", strconv.Itoa(mb))), "</span>")
	aud := get("?type=audio")
	wantAt(t, aud, `<li aria-current="page">`, "Choose an audio file", "</li>")
	wantOwn(t, aud, control, "Search audio")
	wantRaw(t, aud, `id="picker-file-help">`+pl.T("admin.media.help_audio", i18n.A("mb", strconv.Itoa(avMB))), "</span>")

	for typ, want := range map[string]string{"": "No images match", "document": "No documents match", "audio": "No audio files match"} {
		q := "?q=zzz"
		if typ != "" {
			q += "&type=" + typ
		}
		body := get(q)
		wantAt(t, body, `<p class="hm-empty__title">`, want, "</p>")
		wantAt(t, body, `<p class="hm-muted">`, "Upload one above.", "</p>")
	}

	page := c.do("GET", "/admin/media/new", "owner-token", nil, nil).Body.String()
	wantAt(t, page, "<h1>", "Upload files", "</h1>")
	wantRaw(t, page, `id="upload-file-help">`+pl.T("admin.media.help_upload", i18n.A("mb", strconv.Itoa(mb)), i18n.A("av_mb", strconv.Itoa(avMB))), "</span>")
	wantOwn(t, page, control, "Upload into", "Retry failed")
	wantAt(t, page, `<span>`, "Cancel", "</span>")
	wantAt(t, page, `<span>`, "Upload", "</span>")

	// the service is off
	c.a.deps.Content.Media = nil
	for _, path := range []string{"/admin/media", "/admin/media/new", "/admin/media/picker"} {
		rec := c.do("GET", path, "owner-token", nil, nil)
		if rec.Code != 503 || !strings.Contains(rec.Body.String(), pl.T(msgMediaUnavailable)) {
			t.Errorf("GET %s without the service: %d", path, rec.Code)
		}
	}
}

// uploadJSON is the JSON answer of a writing view upload.
type uploadJSON struct {
	Errors  []string `json:"errors"`
	Results []struct {
		Name  string `json:"name"`
		Error string `json:"error"`
		Note  string `json:"note"`
	} `json:"results"`
}

func TestMediaUploadFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	pl := pseudoL(t)
	c, _ := pseudoEditorRig(t, nil)
	name := i18n.A("name", "evil.png")
	badType := pl.T(msgMediaErrType, name)
	dirty := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script><rect width="1"/></svg>`)
	flashOf := func(files map[string][]byte, target string) string {
		t.Helper()
		return flashText(t, c.upload(t, target, files, true))
	}
	same := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}

	one := flashOf(map[string][]byte{"one.png": png1x1}, "/admin/media/upload")
	same("one file", one, pl.Plural(msgMediaUploaded, 1))
	two := flashOf(map[string][]byte{"a.png": png1x1, "b.png": png1x1}, "/admin/media/upload")
	same("two files", two, pl.Plural(msgMediaUploaded, 2))
	if one == two {
		t.Error("one and other read the same")
	}
	same("refused", flashOf(map[string][]byte{"evil.png": mediaBad}, "/admin/media/upload"), badType)
	same("partial", flashOf(map[string][]byte{"ok.png": png1x1, "evil.png": mediaBad}, "/admin/media/upload"),
		strings.TrimSpace(pl.Plural(msgMediaUploadedSome, 1)+"  "+badType))
	note := pl.T(msgMediaCleaned, i18n.A("name", "logo.svg"), i18n.A("list", "<script> element"))
	same("cleaned", flashOf(map[string][]byte{"logo.svg": dirty}, "/admin/media/upload"), strings.TrimSpace(pl.Plural(msgMediaUploaded, 1)+" "+note))
	bomb := []byte(`<!DOCTYPE svg [<!ENTITY a "b">]><svg xmlns="http://www.w3.org/2000/svg"><rect/></svg>`)
	same("svg refusal", flashOf(map[string][]byte{"bomb.svg": bomb}, "/admin/media/upload"),
		pl.T(msgMediaErrSVGLine, i18n.A("name", "bomb.svg"), i18n.A("reason", "it contains a DOCTYPE or ENTITY declaration"), i18n.A("line", "1")))
	many := map[string][]byte{}
	for i := 0; i <= maxUploadFiles; i++ {
		many[fmt.Sprintf("f%d.png", i)] = png1x1
	}
	same("too many", flashOf(many, "/admin/media/upload"), pl.Plural(msgMediaUploadMax, maxUploadFiles))
	same("none", flashOf(nil, "/admin/media/upload"), pl.T(msgMediaUploadNone))

	// the JSON answer of the writing view
	var out uploadJSON
	rec := c.upload(t, "/admin/media/upload?json=1", map[string][]byte{"evil.png": mediaBad}, false)
	if err := jsonx.Unmarshal(rec.Body.Bytes(), &out, jsonx.StoredLoose); err != nil || len(out.Errors) != 1 || len(out.Results) != 1 {
		t.Fatalf("json answer: %v %s", err, rec.Body.String())
	}
	same("json errors", out.Errors[0], badType)
	same("json result", out.Results[0].Error, badType)
	out = uploadJSON{}
	rec = c.upload(t, "/admin/media/upload?json=1", map[string][]byte{"logo.svg": dirty}, false)
	if err := jsonx.Unmarshal(rec.Body.Bytes(), &out, jsonx.StoredLoose); err != nil || len(out.Results) != 1 {
		t.Fatalf("json answer: %v %s", err, rec.Body.String())
	}
	same("json note", out.Results[0].Note, note)
	out = uploadJSON{}
	rec = c.upload(t, "/admin/media/upload?json=1", nil, false)
	if err := jsonx.Unmarshal(rec.Body.Bytes(), &out, jsonx.StoredLoose); err != nil || len(out.Errors) != 1 {
		t.Fatalf("json answer: %v %s", err, rec.Body.String())
	}
	same("json none", out.Errors[0], pl.T(msgMediaUploadNone))

	// the toast of a fragment request (htmx), also the picker's
	toast := func(rec *httptest.ResponseRecorder) string {
		t.Helper()
		var h struct {
			Toast struct{ Message string } `json:"hm:toast"`
		}
		if err := jsonx.Unmarshal([]byte(rec.Header().Get("HX-Trigger")), &h, jsonx.StoredLoose); err != nil {
			t.Fatalf("toast header %q: %v", rec.Header().Get("HX-Trigger"), err)
		}
		return h.Toast.Message
	}
	same("toast none", toast(c.upload(t, "/admin/media/upload", nil, false)), pl.T(msgMediaUploadNone))
	same("toast picker", toast(c.upload(t, "/admin/media/upload?picker=1", map[string][]byte{"evil.png": mediaBad}, false)), badType)

	// a folder name the rules refuse
	bodyB, ctype := multipartWithFolderField(t, "a/b")
	req := httptest.NewRequest("POST", "/admin/media/upload", bodyB)
	req.Header.Set("Content-Type", ctype)
	req.AddCookie(ownerCookie())
	c.addFetchMeta(req, "owner-token", map[string]string{"HX-Request": "true", "HX-Target": "hm-picker"})
	rec = httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	same("invalid folder", toast(rec), pl.T(msgMediaFolderInvalid))
}

func TestUploadErrorTextPack(t *testing.T) {
	t.Parallel()

	pl := pseudoL(t)
	n := i18n.A("name", "a.png")
	for _, tc := range []struct {
		what string
		err  error
		id   string
		args []i18n.Arg
	}{
		{"too large", media.ErrFileTooLarge, msgMediaErrTooLarge, []i18n.Arg{n, i18n.A("mb", "10")}},
		{"own limit", &media.FileTooLargeError{LimitMB: 300}, msgMediaErrTooLarge, []i18n.Arg{n, i18n.A("mb", "300")}},
		{"quota", media.ErrQuotaExceeded, msgMediaErrQuota, []i18n.Arg{n}},
		{"pixels", media.ErrImageTooLarge, msgMediaErrPixels, []i18n.Arg{n}},
		{"type", media.ErrInvalidMimeType, msgMediaErrType, []i18n.Arg{n}},
		{"damaged", media.ErrInvalidFile, msgMediaErrDamaged, []i18n.Arg{n}},
		{"replace", media.ErrReplaceKind, msgMediaErrReplace, []i18n.Arg{n}},
		{"folder", media.ErrInvalidFolder, msgMediaFolderInvalid, nil},
		{"private", media.ErrPrivateUnavailable, msgMediaErrPrivate, []i18n.Arg{n}},
		{"svg line", &media.SVGError{Reason: "no scripts", Line: 3}, msgMediaErrSVGLine, []i18n.Arg{n, i18n.A("reason", "no scripts"), i18n.A("line", "3")}},
		{"svg", &media.SVGError{Reason: "no scripts"}, msgMediaErrSVG, []i18n.Arg{n, i18n.A("reason", "no scripts")}},
		{"other", errors.New("boom"), msgMediaErrFailed, []i18n.Arg{n}},
	} {
		got := uploadErrorText(pl, "a.png", tc.err, 10)
		if want := pl.T(tc.id, tc.args...); got != want {
			t.Errorf("%s: %q, want %q", tc.what, got, want)
		}
		if en := uploadErrorText(adminEnglish(), "a.png", tc.err, 10); got == en {
			t.Errorf("%s: the pack text equals English %q", tc.what, en)
		}
	}
}

func ownerCookie() *http.Cookie { return &http.Cookie{Name: "hatamoto_session", Value: "owner-token"} }

func multipartWithFolderField(t *testing.T, folder string) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if err := w.WriteField("folder", folder); err != nil {
		t.Fatal(err)
	}
	fw, err := w.CreateFormFile("file", "x.png")
	if err != nil {
		t.Fatal(err)
	}
	fw.Write(png1x1)
	w.Close()
	return &buf, w.FormDataContentType()
}

// wantRaw asserts the parts, joined, appear in body: text that is already localized.
func wantRaw(t *testing.T, body string, parts ...string) {
	t.Helper()
	if want := strings.Join(parts, ""); !strings.Contains(body, want) {
		t.Errorf("missing %q", want)
	}
}
