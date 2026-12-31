package admin

import (
	"context"
	"errors"
	"html/template"
	"io"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/user"
)

// flakyMedia is the fake media store with failures to order and a Replace that
// reports a cleaned SVG.
type flakyMedia struct {
	*fakeMedia
	getErr, updErr, delErr, usageErr, foldersErr, folderUsageErr error
	cleaned                                                      []string
}

func (f *flakyMedia) Get(ctx context.Context, id uuid.UUID) (*media.Media, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	return f.fakeMedia.Get(ctx, id)
}

func (f *flakyMedia) Update(ctx context.Context, id uuid.UUID, in *media.UpdateMediaInput) (*media.Media, error) {
	if f.updErr != nil {
		return nil, f.updErr
	}
	return f.fakeMedia.Update(ctx, id, in)
}

func (f *flakyMedia) Delete(ctx context.Context, id uuid.UUID) error {
	if f.delErr != nil {
		return f.delErr
	}
	return f.fakeMedia.Delete(ctx, id)
}

func (f *flakyMedia) Usage(ctx context.Context, m *media.Media) ([]media.Usage, error) {
	if f.usageErr != nil {
		return nil, f.usageErr
	}
	return f.fakeMedia.Usage(ctx, m)
}

func (f *flakyMedia) Folders(ctx context.Context) ([]media.FolderCount, error) {
	if f.foldersErr != nil {
		return nil, f.foldersErr
	}
	return f.fakeMedia.Folders(ctx)
}

func (f *flakyMedia) FolderUsage(ctx context.Context, folder string, limit int) ([]media.Usage, int, error) {
	if f.folderUsageErr != nil {
		return nil, 0, f.folderUsageErr
	}
	return f.fakeMedia.FolderUsage(ctx, folder, limit)
}

func (f *flakyMedia) Replace(ctx context.Context, id uuid.UUID, file io.Reader, name string, size int64) (*media.Media, error) {
	m, err := f.fakeMedia.Replace(ctx, id, file, name, size)
	if m != nil {
		m.Cleaned = f.cleaned
	}
	return m, err
}

// flaky puts a flakyMedia in front of the rig's store.
func flaky(c *contentRig) *flakyMedia {
	f := &flakyMedia{fakeMedia: c.media}
	c.a.deps.Content.Media = f
	return f
}

// esc is how the page prints pack text inside an attribute or element.
func esc(s string) string { return template.HTMLEscapeString(s) }

func mediaPath(n int, rest string) string { return "/admin/media/" + fid(n).String() + rest }

func TestMediaDetailFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	P := i18ntest.Pseudo
	pl := pseudoL(t)
	c, control := pseudoEditorRig(t, nil)
	body := c.do("GET", mediaPath(51, ""), "owner-token", nil, nil).Body.String()

	wantAt(t, body, `<li><a href="/admin/media">`, "Media", "</a></li>")
	wantAt(t, body, `id="details-title">`, "Details", "</h2>")
	wantAt(t, body, `for="alt_text">`, "Alt text", "</label>")
	wantAt(t, body, `id="alt_text-help">`, "Describes the image for people who cannot see it. Leave empty for a purely decorative image.", "</p>")
	wantAt(t, body, `for="caption">`, "Caption", "</label>")
	wantAt(t, body, `for="credit">`, "Credit", "</label>")
	wantAt(t, body, `for="folder">`, "Folder", "</label>")
	wantAt(t, body, `for="new_folder">`, "Or a new folder", "</label>")
	wantAt(t, body, `id="new_folder-help">`, "Folders have one level. A name is up to 60 letters, digits, spaces, hyphens or underscores. Leave empty to use the folder above.", "</p>")
	wantAt(t, body, `data-hm-post="`+mediaPath(51, "/delete")+`"><span>`, "Delete", "</span>")
	wantAt(t, body, `download=""><span>`, "Download", "</span>")
	wantAt(t, body, `<button type="submit" class="hm-btn hm-btn--primary"><span>`, "Save", "</span>")
	wantRaw(t, body, `data-hm-confirm="`+esc(pl.Plural(msgMediaDetailDeleteUsed, 1)+" "+pl.T(msgMediaDetailDeleteBody))+`" data-hm-confirm-label="`+P("Move to Trash")+`"`)
	wantAt(t, body, `id="replace-title">`, "Replace file", "</h2>")
	wantAt(t, body, `for="replace-file">`, "New file", " <span")
	wantAt(t, body, `id="replace-file-help">`, "The address stays the same, so pages and links keep working. Use the same kind of file. Browsers and a CDN in front of the site may show the old file for up to a day.", "</p>")
	wantAt(t, body, `<button type="submit" class="hm-btn hm-btn--primary"><span>`, "Replace file", "</span>")
	wantAt(t, body, `id="info-title">`, "File", "</h2>")
	wantAt(t, body, `for="file-address">`, "Address", "</label>")
	wantAt(t, body, `hidden=""><span>`, "Copy address", "</span>")
	for _, dt := range []string{"Type", "Size", "Dimensions", "Folder", "Uploaded", "Original name", "Stored as"} {
		wantAt(t, body, `<dt>`, dt, "</dt>")
	}
	wantRaw(t, body, `<dt>`+P("Dimensions")+`</dt><dd>`+pl.T(msgMediaDims, i18n.A("width", "800"), i18n.A("height", "600"))+`</dd>`)
	wantAt(t, body, `<summary>`, "Technical details", "</summary>")
	wantRaw(t, body, `<dt>`+pl.T("admin.media.variant", i18n.A("size", "thumbnail"))+`</dt><dd>`+pl.T(msgMediaDims, i18n.A("width", "150"), i18n.A("height", "150"))+
		` · <a href="/media/x/file-51_thumbnail.png">`+P("open")+`</a></dd>`)
	wantAt(t, body, `id="usage-title">`, "Where it is used", "</h2>")
	wantRaw(t, body, `<code class="hm-usage__type">service</code>`) // a schema slug is data
	wantOwn(t, body, control, "Technical details", "Original name", "Stored as", "Dimensions", "Or a new folder")
	if strings.Contains(body, "Private. No public address.") || strings.Contains(body, P("Private. No public address.")) {
		t.Error("a public file shows the private note")
	}

	// several usages: the usage kinds and the plural of the delete sentence
	c.media.usage[fid(51)] = []media.Usage{
		{Kind: "entity", ID: fid(11), Name: "Alpha service", SchemaSlug: "service"},
		{Kind: "site", Name: "Home"}, {Kind: "menu", Name: "Main"}, {Kind: "plugin", Name: "Shop"},
	}
	many := c.do("GET", mediaPath(51, ""), "owner-token", nil, nil).Body.String()
	for _, kind := range []string{msgMediaUsageKindSite, msgEntitiesUsageKindMenu, msgMediaUsageKindPlugin} {
		wantRaw(t, many, `<code class="hm-usage__type">`+pl.T(kind)+`</code>`)
	}
	wantRaw(t, many, `data-hm-confirm="`+esc(pl.Plural(msgMediaDetailDeleteUsed, 4)+" "+pl.T(msgMediaDetailDeleteBody))+`"`)
	if pl.Plural(msgMediaDetailDeleteUsed, 1) == pl.Plural(msgMediaDetailDeleteUsed, 4, i18n.N(4)) {
		t.Error("the one and other forms of the delete sentence read the same")
	}

	// no usage: the delete sentence is the body alone, the card says so
	none := c.do("GET", mediaPath(52, ""), "owner-token", nil, nil).Body.String()
	wantRaw(t, none, `data-hm-confirm="`+esc(pl.T(msgMediaDetailDeleteBody))+`"`)
	wantAt(t, none, `<p class="hm-muted">`, "Not used by any entity, author, site setting, menu or plugin setting. Places that embed the file by another address are not detected.", "</p>")

	// the usage check fails
	f := flaky(c)
	f.usageErr = errors.New("boom")
	wantAt(t, c.do("GET", mediaPath(51, ""), "owner-token", nil, nil).Body.String(), `<p class="hm-field__error">`, "Usage could not be checked right now.", "</p>")
}

func TestMediaDetailPrivateFileFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	P := i18ntest.Pseudo
	c, _ := pseudoEditorRig(t, func(c *contentRig) {
		m := c.media.files[0]
		m.Private, m.PublicURL, m.Folder = true, nil, "/Vault"
		m.Variants[0].URL = ""
	})
	body := c.do("GET", mediaPath(51, ""), "owner-token", nil, nil).Body.String()
	wantAt(t, body, `<div class="hm-callout__body">`, "Private. No public address.", "</div>")
	wantAt(t, body, `id="replace-file-help">`, "The file stays private. Use the same kind of file.", "</p>")
	if strings.Contains(body, `for="file-address"`) || strings.Contains(body, P("Copy address")) {
		t.Error("a private file shows an address")
	}
}

func TestMediaAccessFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	pl := pseudoL(t)
	rig := func(store *fakeMediaAccess, opts func(context.Context) (AccessOptions, bool)) (*contentRig, string) {
		return pseudoEditorRig(t, func(c *contentRig) {
			c.a.deps.Content.MediaAccess = store
			c.a.deps.Content.AccessOptions = opts
		})
	}
	offered := func(context.Context) (AccessOptions, bool) { return fakeAccessOptions, true }
	membersOnly := func(context.Context) (AccessOptions, bool) {
		return AccessOptions{Options: []AccessOption{{Level: "members", Label: "Members"}}}, true
	}

	// the block, its help, the tiers legend and the sign-in note of the address
	c, control := rig(&fakeMediaAccess{level: entity.Access{Level: entity.LevelTiers, Tiers: []string{"pro"}}}, offered)
	body := c.do("GET", mediaPath(51, ""), "owner-token", nil, nil).Body.String()
	wantAt(t, body, `for="access">`, "Who can open this file", "</label>")
	wantAt(t, body, `id="access-help">`, "Visitors without access get the sign-in page of the access provider.", "</p>")
	wantAt(t, body, `<legend class="hm-field__label">`, "Tiers", "</legend>")
	wantAt(t, body, `id="file-address-help">`, "(asks for sign-in when opened)", "</p>")
	wantOwn(t, body, control, "Who can open this file")

	// the access service is off-site: the note shows and a gated level is refused
	c, _ = rig(&fakeMediaAccess{level: entity.Access{Level: entity.LevelPublic}, offSite: true}, offered)
	body = c.do("GET", mediaPath(51, ""), "owner-token", nil, nil).Body.String()
	wantAt(t, body, `id="access-note">`, "Files on this site are served from another address, so they cannot be restricted here.", "</p>")
	rec := c.post(mediaPath(51, ""), url.Values{"alt_text": {"x"}, "_access": {"1"}, "access_level": {"members"}})
	if rec.Code != 422 {
		t.Fatalf("off-site gated: %d", rec.Code)
	}
	wantRaw(t, rec.Body.String(), `<p class="hm-field__error" id="access-error">`+pl.T(msgMediaOffSiteNote)+`</p>`)

	// the provider is silent: the stored level stays and the note names it
	c, _ = rig(&fakeMediaAccess{level: entity.Access{Level: entity.LevelPaid}}, func(context.Context) (AccessOptions, bool) { return AccessOptions{}, false })
	wantRaw(t, c.do("GET", mediaPath(51, ""), "owner-token", nil, nil).Body.String(),
		`id="access-note">`+pl.T(msgMediaAccessNote, i18n.A("level", "paid"))+`</p>`)

	// a stored level and a stored tier the provider does not offer read "(current)"
	c, _ = rig(&fakeMediaAccess{level: entity.Access{Level: entity.LevelPaid}}, membersOnly)
	wantRaw(t, c.do("GET", mediaPath(51, ""), "owner-token", nil, nil).Body.String(),
		`>`+pl.T(msgMediaOptionCurrent, i18n.A("label", "paid"))+`</option>`)
	c, _ = rig(&fakeMediaAccess{level: entity.Access{Level: entity.LevelTiers, Tiers: []string{"gold"}}}, func(context.Context) (AccessOptions, bool) {
		return AccessOptions{Options: []AccessOption{{Level: "tiers", Tier: "silver", Label: "Silver"}}}, true
	})
	wantRaw(t, c.do("GET", mediaPath(51, ""), "owner-token", nil, nil).Body.String(), pl.T(msgMediaOptionCurrent, i18n.A("label", "gold")))
	if pl.T(msgMediaOptionCurrent, i18n.A("label", "gold")) == "gold (current)" {
		t.Error("the (current) text is not in the pack")
	}
}

func TestMediaDetailActionsFollowUserLanguage(t *testing.T) {
	t.Parallel()

	pl := pseudoL(t)
	c, _ := pseudoEditorRig(t, nil)
	detail := mediaPath(51, "")
	flashOf := func(rec *httptest.ResponseRecorder, code int) string {
		t.Helper()
		if rec.Code != code {
			t.Fatalf("status %d, want %d", rec.Code, code)
		}
		return flashText(t, rec)
	}
	same := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}

	// refusals of the save
	rec := c.post(detail, url.Values{"alt_text": {strings.Repeat("a", 501)}})
	if rec.Code != 422 {
		t.Fatalf("too long: %d", rec.Code)
	}
	wantRaw(t, rec.Body.String(), `<p class="hm-field__error" id="alt_text-error">`+pl.T(msgMediaTooLong)+`</p>`)
	rec = c.post(detail, url.Values{"alt_text": {"x"}, "new_folder": {"a/b"}})
	if rec.Code != 422 {
		t.Fatalf("invalid folder: %d", rec.Code)
	}
	wantRaw(t, rec.Body.String(), `<p class="hm-field__error" id="folder-error">`+pl.T(msgMediaFolderInvalid)+`</p>`)
	same("saved", flashOf(c.post(detail, url.Values{"alt_text": {"x"}}), 303), pl.T(msgEntitiesSaved))

	// replace
	replace := mediaPath(51, "/replace")
	same("choose one", flashOf(c.upload(t, replace, map[string][]byte{}, true), 303), pl.T(msgMediaReplaceChooseOne))
	same("two files", flashOf(c.upload(t, replace, map[string][]byte{"a.png": png1x1, "b.png": png1x1}, true), 303), pl.T(msgMediaReplaceChooseOne))
	same("wrong type", flashOf(c.upload(t, replace, map[string][]byte{"evil.png": []byte("not an image")}, true), 303), uploadErrorText(pl, "evil.png", media.ErrInvalidMimeType, 10))
	same("other kind", flashOf(c.upload(t, replace, map[string][]byte{"doc.pdf": []byte("%PDF-1.4\n%abc")}, true), 303), uploadErrorText(pl, "doc.pdf", media.ErrReplaceKind, 10))
	same("replaced", flashOf(c.upload(t, replace, map[string][]byte{"fresh.png": png1x1}, true), 303), pl.T(msgMediaReplaced))
	flaky(c).cleaned = []string{"<script> element"}
	same("replaced and cleaned", flashOf(c.upload(t, replace, map[string][]byte{"fresh.png": png1x1}, true), 303),
		pl.T(msgMediaReplaced)+" "+pl.T(msgMediaCleaned, i18n.A("name", "fresh.png"), i18n.A("list", "<script> element")))
	cut := "--B\r\nContent-Disposition: form-data; name=\"_csrf\"\r\n\r\n" + csrfValue + "\r\n--B\r\nContent-Disposition: form-data; name=\"file\"; filename=\"a.png\"\r\n\r\nabc"
	req := httptest.NewRequest("POST", replace, strings.NewReader(cut))
	req.Header.Set("Content-Type", "multipart/form-data; boundary=B")
	req.AddCookie(ownerCookie())
	c.addFetchMeta(req, "owner-token", map[string]string{"X-CSRF-Token": ""})
	cutRec := httptest.NewRecorder()
	c.h.ServeHTTP(cutRec, req)
	same("cut off", flashOf(cutRec, 303), pl.T(msgMediaReplaceTooLarge))

	// the delete confirm page, with and without usage
	page := func(path string) string { return c.do("GET", path, "owner-token", nil, nil).Body.String() }
	used := page(mediaPath(51, "/delete"))
	wantRaw(t, used, `<h1>`+pl.T(msgMediaDeleteTitle, i18n.A("name", "team.png"))+`</h1>`)
	wantRaw(t, used, `<p>`+pl.Plural(msgMediaDeleteUsed, 1, i18n.A("names", "Alpha service"))+" "+pl.T(msgMediaDeleteBody)+`</p>`)
	wantAt(t, used, `<span>`, "Move to Trash", "</span>")
	c.media.usage[fid(51)] = append(c.media.usage[fid(51)], media.Usage{Kind: "site", Name: "Home"}, media.Usage{Kind: "menu", Name: "Main"}, media.Usage{Kind: "plugin", Name: "Shop"})
	wantRaw(t, page(mediaPath(51, "/delete")), `<p>`+pl.Plural(msgMediaDeleteUsed, 4, i18n.A("names", "Alpha service, Home, Main, …"))+" "+pl.T(msgMediaDeleteBody)+`</p>`)
	wantRaw(t, page(mediaPath(52, "/delete")), `<p>`+pl.T(msgMediaDeleteBody)+`</p>`)
	same("file deleted", flashOf(c.post(mediaPath(52, "/delete"), url.Values{}), 303), pl.T(msgMediaFileDeleted))

	// a file that is not there: the detail page and the file route
	for _, path := range []string{mediaPath(99, ""), mediaPath(99, "/delete"), mediaPath(99, "/file")} {
		rec := c.do("GET", path, "owner-token", nil, nil)
		body := rec.Body.String()
		if rec.Code != 404 {
			t.Fatalf("GET %s: %d", path, rec.Code)
		}
		wantAt(t, body, `<h1 class="hm-empty__title">`, "File not found", "</h1>")
		wantAt(t, body, `<p class="hm-muted">`, "That file does not exist or was deleted.", "</p>")
		wantAt(t, body, `<span>`, "Back to the library", "</span>")
	}

	// the failure pages
	f := flaky(c)
	errPage := func(rec *httptest.ResponseRecorder, id string) {
		t.Helper()
		if rec.Code != 500 || !strings.Contains(rec.Body.String(), esc(pl.T(id))) {
			t.Errorf("%s: status %d, no pack text", id, rec.Code)
		}
	}
	f.updErr = errors.New("boom")
	errPage(c.post(detail, url.Values{"alt_text": {"x"}}), msgMediaFileSaveFail)
	f.updErr, f.delErr = nil, errors.New("boom")
	errPage(c.post(detail+"/delete", url.Values{}), msgMediaFileDeleteFail)
	f.delErr, f.getErr = nil, errors.New("boom")
	errPage(c.do("GET", detail, "owner-token", nil, nil), msgMediaFileLoadFail)

	op := newContentRigWith(t, func(d *Deps) {
		d.Content.PrivateMediaLink = func(uuid.UUID, string, bool) (string, error) { return "", errors.New("no key") }
	})
	m := op.media.add(60, "secret.png", "image/png", "")
	m.Private, m.PublicURL = true, nil
	pseudoDefault(t, op.rig)
	errPage(op.do("GET", mediaPath(60, "/file"), "owner-token", nil, nil), msgMediaFileOpenFail)
}

func TestMediaBulkFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	pl := pseudoL(t)
	c, _ := pseudoEditorRig(t, nil)
	ids := func(ns ...int) []string {
		var out []string
		for _, n := range ns {
			out = append(out, fid(n).String())
		}
		return out
	}
	bulk := func(form url.Values) *httptest.ResponseRecorder { return c.post("/admin/media/bulk", form) }
	flash := func(rec *httptest.ResponseRecorder) string {
		t.Helper()
		if rec.Code != 303 {
			t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
		}
		return flashText(t, rec)
	}
	check := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}

	// refusals
	check("none", flash(bulk(url.Values{"action": {"move"}})), pl.T(msgMediaSelectOne))
	many := make([]string, 101)
	for i := range many {
		many[i] = fid(51).String()
	}
	check("101", flash(bulk(url.Values{"action": {"delete"}, "id": many})), pl.Plural(msgMediaSelectMax, 100))
	check("no action", flash(bulk(url.Values{"action": {"x"}, "id": ids(51)})), pl.T(msgMediaChooseAction))
	check("no folder", flash(bulk(url.Values{"action": {"move"}, "id": ids(51)})), pl.T(msgMediaChooseFolderOrNew))
	check("bad folder", flash(bulk(url.Values{"action": {"move"}, "new_folder": {"a/b"}, "id": ids(51)})), pl.T(msgMediaFolderInvalid))

	// moves: one and other, with a file that cannot be moved
	check("move 1", flash(bulk(url.Values{"action": {"move"}, "new_folder": {"Team"}, "id": ids(51)})), pl.Plural(msgMediaMovedTo, 1, i18n.A("folder", "Team")))
	check("move 2", flash(bulk(url.Values{"action": {"move"}, "new_folder": {"Team"}, "id": ids(51, 52)})), pl.Plural(msgMediaMovedTo, 2, i18n.A("folder", "Team")))
	check("move failed", flash(bulk(url.Values{"action": {"move"}, "new_folder": {"Team"}, "id": ids(51, 99)})),
		pl.Plural(msgMediaMovedTo, 1, i18n.A("folder", "Team"))+" "+pl.Plural(msgMediaMoveFailed, 1))
	if pl.Plural(msgMediaMovedTo, 1, i18n.A("folder", "Team")) == pl.Plural(msgMediaMovedTo, 2, i18n.A("folder", "Team")) {
		t.Error("the one and other forms of the move flash read the same")
	}

	// the folder label is read in the pack: the root folder
	check("root", flash(bulk(url.Values{"action": {"move"}, "folder": {"/"}, "id": ids(51)})), pl.Plural(msgMediaMovedTo, 1, i18n.A("folder", folderLabel(pl, "/"))))

	// private files to a public folder: the confirm page
	c.media.privFolders = map[string]bool{"/Vault": true}
	for _, n := range []int{51, 52} {
		m := c.media.files[n-51]
		m.Private, m.Folder = true, "/Vault"
	}
	rec := bulk(url.Values{"action": {"move"}, "new_folder": {"Open"}, "id": ids(51, 52, 53)})
	body := rec.Body.String()
	wantRaw(t, body, `<h1>`+pl.Plural(msgMediaMakePublicTitle, 2)+`</h1>`)
	wantRaw(t, body, `<p>`+pl.Plural(msgMediaMovedCount, 1)+" "+pl.Plural(msgMediaMakePublicBody, 2, i18n.A("folder", "Open"))+`</p>`) // the public file moved
	wantAt(t, body, `<span>`, "Make public and move", "</span>")
	rec = bulk(url.Values{"action": {"move"}, "new_folder": {"Open"}, "id": ids(51)})
	wantRaw(t, rec.Body.String(), `<h1>`+pl.Plural(msgMediaMakePublicTitle, 1)+`</h1>`)
	wantRaw(t, rec.Body.String(), `<p>`+pl.Plural(msgMediaMakePublicBody, 1, i18n.A("folder", "Open"))+`</p>`)
	c.media.failMoves = 0
	rec = bulk(url.Values{"action": {"move"}, "new_folder": {"Open"}, "id": ids(51, 52, 99)})
	wantRaw(t, rec.Body.String(), `<p>`+pl.Plural(msgMediaMakePublicBody, 2, i18n.A("folder", "Open"))+" "+pl.Plural(msgMediaMoveFailed, 1)+`</p>`)

	// delete: the confirm page, then the result
	c2, _ := pseudoEditorRig(t, nil)
	post := func(form url.Values) *httptest.ResponseRecorder { return c2.post("/admin/media/bulk", form) }
	wantRaw(t, post(url.Values{"action": {"delete"}, "id": ids(52, 53)}).Body.String(),
		`<h1>`+pl.Plural(msgMediaBulkDeleteTitle, 2)+`</h1>`)
	body = post(url.Values{"action": {"delete"}, "id": ids(51, 52)}).Body.String()
	wantRaw(t, body, `<h1>`+pl.Plural(msgMediaBulkDeleteTitle, 2)+`</h1>`)
	wantRaw(t, body, `<p>`+pl.Plural(msgMediaBulkDeleteUsed, 1)+" "+pl.T(msgMediaBulkDeleteBody)+`</p>`)
	wantAt(t, body, `<span>`, "Move to Trash", "</span>")
	c2.media.usage[fid(52)] = []media.Usage{{Kind: "site", Name: "Home"}}
	wantRaw(t, post(url.Values{"action": {"delete"}, "id": ids(51, 52)}).Body.String(), `<p>`+pl.Plural(msgMediaBulkDeleteUsed, 2)+" "+pl.T(msgMediaBulkDeleteBody)+`</p>`)
	wantRaw(t, post(url.Values{"action": {"delete"}, "id": ids(53)}).Body.String(), `<h1>`+pl.Plural(msgMediaBulkDeleteTitle, 1)+`</h1>`)
	del := func(ns ...int) string {
		rec := post(url.Values{"action": {"delete"}, "confirmed": {"1"}, "id": ids(ns...)})
		if rec.Code != 303 {
			t.Fatalf("delete: %d", rec.Code)
		}
		return flashText(t, rec)
	}
	check("deleted 1", del(53), pl.Plural(msgMediaDeleted, 1))
	check("deleted 2", del(51, 52), pl.Plural(msgMediaDeleted, 2))
	flaky(c2).delErr = errors.New("boom")
	check("delete failed", del(52), pl.Plural(msgMediaDeleted, 0)+" "+pl.Plural(msgMediaDeleteFailed, 1))

	// the store is off
	c2.a.deps.Content.Media = nil
	if rec := post(url.Values{"action": {"delete"}, "id": ids(51)}); rec.Code != 503 || !strings.Contains(rec.Body.String(), pl.T(msgMediaUnavailable)) {
		t.Errorf("without the service: %d", rec.Code)
	}

	// files of someone else are skipped, with the note
	rc, users := newRolesRig(t)
	pseudoDefault(t, rc.rig)
	author, other := users[user.RoleAuthor], users[user.RoleReviewer]
	tok := rc.freshToken(author.ID)
	mine := contentWritesRulesMedia(rc, 64, author)
	theirs := contentWritesRulesMedia(rc, 65, other)
	skipNote := func(n int) string { return " " + pl.Plural(msgMediaSkippedNote, n) }
	rec = rc.do("POST", "/admin/media/bulk", tok, url.Values{"action": {"delete"}, "confirmed": {"1"}, "id": {mine.String(), theirs.String()}}, nil)
	check("deleted and skipped", flashText(t, rec), pl.Plural(msgMediaDeleted, 1)+skipNote(1))
	rec = rc.do("POST", "/admin/media/bulk", tok, url.Values{"action": {"move"}, "new_folder": {"Press"}, "id": {theirs.String(), contentWritesRulesMedia(rc, 66, other).String()}}, nil)
	check("moved and skipped", flashText(t, rec), pl.Plural(msgMediaMovedTo, 0, i18n.A("folder", "Press"))+skipNote(2))
	if pl.Plural(msgMediaSkippedNote, 1) == pl.Plural(msgMediaSkippedNote, 2) {
		t.Error("the one and other forms of the skipped note read the same")
	}
}

func TestMediaFolderFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	P := i18ntest.Pseudo
	pl := pseudoL(t)
	folderURL := "/admin/media/folder"
	rig := func(prep func(*contentRig)) (*contentRig, string) {
		return pseudoEditorRig(t, func(c *contentRig) {
			c.media.files[0].Folder, c.media.files[1].Folder = "/Team", "/Team"
			c.media.folderUsage = []media.Usage{{Kind: "entity", ID: fid(11), Name: "Alpha service", SchemaSlug: "service"}}
			if prep != nil {
				prep(c)
			}
		})
	}
	flip := func(c *contentRig, on bool, extra ...string) *httptest.ResponseRecorder {
		form := url.Values{"name": {"Team"}, "private": {"off"}}
		if on {
			form.Set("private", "on")
		}
		if len(extra) > 0 {
			form.Set("confirmed", "1")
		}
		return c.post(folderURL, form)
	}

	c, control := rig(nil)
	body := c.do("GET", folderURL+"?name=Team", "owner-token", nil, nil).Body.String()
	wantRaw(t, body, `<h1>`+pl.T(msgMediaFolderTitle, i18n.A("name", "Team"))+`</h1>`)
	wantRaw(t, body, `<li><a href="/admin/media">`+P("Media")+`</a></li><li><a href="/admin/media?folder=Team">Team</a></li><li aria-current="page">`+P("Settings")+`</li>`)
	wantAt(t, body, `id="folder-settings-title">`, "Settings", "</h2>")
	wantAt(t, body, `for="folder-private">`, "Private", "</label>")
	wantRaw(t, body, `id="folder-private-help">`+pl.T(msgMediaPrivateHelp)+`</p>`)
	wantAt(t, body, `<span>`, "Back to the folder", "</span>")
	wantAt(t, body, `<button type="submit" class="hm-btn hm-btn--primary"><span>`, "Save", "</span>")
	wantOwn(t, body, control, "Back to the folder")

	// the same state: nothing changes
	rec := c.post(folderURL, url.Values{"name": {"Team"}})
	if rec.Code != 303 || flashText(t, rec) != pl.T(msgMediaNothingChanged) {
		t.Errorf("same state: %d %q", rec.Code, flashText(t, rec))
	}

	// make private: the confirm step, with the pages that use the files
	body = flip(c, true).Body.String()
	wantRaw(t, body, `<h1>`+pl.T(msgMediaFolderPrivateTitle)+`</h1>`)
	wantRaw(t, body, `<p>`+pl.Plural(msgMediaFolderConfirmPrivate, 2)+`</p>`)
	wantAt(t, body, `<p>`, "Pages that use these files:", "</p>")
	wantRaw(t, body, `<code class="hm-usage__type">service</code>`)
	wantAt(t, body, `hm-btn--danger"><span>`, "Make private", "</span>")
	wantAt(t, body, `<span>`, "Cancel", "</span>")
	// the list is cut after twenty pages
	var long []media.Usage
	for i := 0; i < folderUsageShown+2; i++ {
		long = append(long, media.Usage{Kind: "site", Name: "S" + strconv.Itoa(i)})
	}
	c.media.folderUsage = long
	wantRaw(t, flip(c, true).Body.String(), `<p class="hm-muted">`+pl.Plural("admin.media.usage_more", 2)+`</p>`)
	c.media.folderUsage = nil
	wantAt(t, flip(c, true).Body.String(), `<p class="hm-muted">`, "No page, author, site setting, menu or plugin setting uses these files.", "</p>")
	fk := flaky(c)
	fk.folderUsageErr = errors.New("boom")
	wantAt(t, flip(c, true).Body.String(), `<p class="hm-field__error">`, "The pages that use these files could not be checked right now.", "</p>")
	c.a.deps.Content.Media = c.media

	// the flips: one and other
	rec = flip(c, true, "yes")
	if got := flashText(t, rec); rec.Code != 303 || got != pl.Plural(msgMediaFolderNowPrivate, 2) {
		t.Errorf("now private: %d %q", rec.Code, got)
	}
	c.media.files[1].Folder = "/Other"
	c.media.privFolders = nil
	c.media.files[0].Private = false
	if got := flashText(t, flip(c, true, "yes")); got != pl.Plural(msgMediaFolderNowPrivate, 1) {
		t.Errorf("now private (1): %q", got)
	}
	if pl.Plural(msgMediaFolderNowPrivate, 1) == pl.Plural(msgMediaFolderNowPrivate, 2) {
		t.Error("the one and other forms read the same")
	}

	// make public: the confirm step without the warning, then the flash
	makePrivate := func(c *contentRig) {
		c.media.privFolders = map[string]bool{"/Team": true}
		c.media.files[0].Private, c.media.files[1].Private = true, true
	}
	c, _ = rig(makePrivate)
	body = flip(c, false).Body.String()
	wantRaw(t, body, `<h1>`+pl.T(msgMediaFolderPublicTitle)+`</h1>`)
	wantRaw(t, body, `<p>`+pl.Plural(msgMediaFolderConfirmPublic, 2)+`</p>`)
	wantAt(t, body, `hm-btn--primary"><span>`, "Make public", "</span>")
	if got := flashText(t, flip(c, false, "yes")); got != pl.Plural(msgMediaFolderNowPublic, 2) {
		t.Errorf("now public: %q", got)
	}
	c, _ = rig(func(c *contentRig) { makePrivate(c); c.media.files[1].Folder = "/Other" })
	wantRaw(t, flip(c, false).Body.String(), `<p>`+pl.Plural(msgMediaFolderConfirmPublic, 1)+`</p>`)

	// a flip that leaves files: the remaining card
	for _, left := range []int{1, 2} {
		c, _ := rig(func(c *contentRig) { c.media.failMoves = left })
		body := flip(c, true, "yes").Body.String()
		wantAt(t, body, `id="folder-remaining-title">`, "Some files were not moved", "</h2>")
		wantRaw(t, body, `<p>`+pl.Plural("admin.media.not_moved", left)+`</p>`)
		wantAt(t, body, `<span>`, "Move the remaining files", "</span>")
	}

	// no such folder, no store, the folders fail
	c, _ = rig(nil)
	body = c.do("GET", folderURL+"?name=Nowhere", "owner-token", nil, nil).Body.String()
	wantAt(t, body, `<h1 class="hm-empty__title">`, "Folder not found", "</h1>")
	wantAt(t, body, `<p class="hm-muted">`, "That folder does not exist or was deleted.", "</p>")
	wantAt(t, body, `<span>`, "Back to the library", "</span>")
	flaky(c).foldersErr = errors.New("boom")
	if rec := c.do("GET", folderURL+"?name=Team", "owner-token", nil, nil); rec.Code != 500 || !strings.Contains(rec.Body.String(), pl.T(msgMediaFoldersLoadFail)) {
		t.Errorf("folders fail: %d", rec.Code)
	}
	c.a.deps.Content.Media = nil
	if rec := c.do("GET", folderURL+"?name=Team", "owner-token", nil, nil); rec.Code != 503 || !strings.Contains(rec.Body.String(), pl.T(msgMediaUnavailable)) {
		t.Errorf("without the service: %d", rec.Code)
	}
}
