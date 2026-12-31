package admin

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/media"
)

const (
	mediaPerPage  = 24
	pickerPerPage = 12
	// maxUploadFiles is how many files one upload request may carry.
	maxUploadFiles = 20
)

func (a *Admin) mountMedia(authed *httpx.Group) {
	// /media/new, /media/formats and /media/rebuild are literals, so they win
	// over /media/{id}.
	owner := authed.Group("", a.RequireCan(authz.ActionMediaSettingsManage))
	owner.HandleFunc("POST /media/formats", a.handleMediaFormatsSave)
	owner.HandleFunc("POST /media/rebuild", a.handleMediaRebuild)
	owner.HandleFunc("GET /media/folder", a.handleMediaFolder)
	owner.HandleFunc("POST /media/folder", a.handleMediaFolderSave)
	authed.HandleFunc("GET /media", a.handleMedia)
	authed.HandleFunc("GET /media/new", a.handleMediaNew)
	authed.HandleFunc("POST /media/upload", a.handleMediaUpload)
	authed.HandleFunc("GET /media/picker", a.handleMediaPicker)
	authed.HandleFunc("POST /media/bulk", a.handleMediaBulk)
	authed.HandleFunc("GET /media/{id}/file", a.handleMediaFile)
	authed.HandleFunc("GET /media/{id}", a.handleMediaDetail)
	authed.HandleFunc("POST /media/{id}", a.handleMediaUpdate)
	authed.HandleFunc("POST /media/{id}/replace", a.handleMediaReplace)
	authed.HandleFunc("GET /media/{id}/delete", a.handleMediaDeleteConfirm)
	authed.HandleFunc("POST /media/{id}/delete", a.handleMediaDelete)
}

// folderQuery is the query that carries the active folder to the upload page.
func folderQuery(folder string) string {
	if folder == "" || folder == media.RootFolder {
		return ""
	}
	return "?folder=" + url.QueryEscape(folderParamValue(folder))
}

// mediaURL is the public URL of the file ("" when unknown).
func mediaURL(m *media.Media) string {
	if m.PublicURL != nil {
		return *m.PublicURL
	}
	return ""
}

// mediaThumb is the small variant's URL, else the file itself for images. A
// private file has no public address: its thumbnail comes through the file route.
func (a *Admin) mediaThumb(m *media.Media) string {
	if m.Private {
		if !m.IsImage() {
			return ""
		}
		return a.privateEmbedURL(m, "thumbnail")
	}
	for _, v := range m.Variants {
		if v.Size == "thumbnail" || v.Size == "medium" {
			return v.URL
		}
	}
	if m.IsImage() {
		return mediaURL(m)
	}
	return ""
}

func humanSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d bytes", n)
}

func mediaMeta(m *media.Media) string {
	meta := humanSize(m.FileSize)
	if m.Width != nil && m.Height != nil {
		meta += fmt.Sprintf(" · %d×%d", *m.Width, *m.Height)
	}
	return meta
}

// mediaExt is the upper-case file extension shown on a tile without a preview.
func mediaExt(m *media.Media) string {
	name := m.OriginalFilename
	if name == "" {
		name = m.Filename
	}
	if e := strings.TrimPrefix(path.Ext(name), "."); e != "" {
		return strings.ToUpper(e)
	}
	_, sub, _ := strings.Cut(m.MimeType, "/")
	return strings.ToUpper(sub)
}

const (
	storageScanPage = 100  // within media.MaxListLimit
	storageScanCap  = 2000 // files counted for the storage bar
)

// Admin text of the media library list, upload and picker.
var (
	msgMediaTitle       = i18n.AM("admin.media.title", "Media")
	msgMediaUnavailable = i18n.AM("admin.media.unavailable", "Media is not available on this server.")
	msgMediaLoadFail    = i18n.AM("admin.media.load_fail", "The media library could not be loaded.")
	msgMediaAllFiles    = i18n.AM("admin.media.all_files", "All files")
	msgMediaAllFolders  = i18n.AM("admin.media.all_folders", "All folders")
	msgMediaUncat       = i18n.AM("admin.media.uncategorised", "Uncategorised")
	msgMediaPrivate     = i18n.AM("admin.media.private", "Private")
	msgMediaFolderSet   = i18n.AM("admin.media.folder_settings", "Folder settings")
	msgMediaMoveTo      = i18n.AM("admin.media.move_to", "Move to")
	msgMediaGrid        = i18n.AM("admin.media.grid", "Grid")
	msgMediaList        = i18n.AM("admin.media.list", "List")
	msgMediaCaption     = i18n.AM("admin.media.caption", "Media files")
	msgMediaColFile     = i18n.AM("admin.media.col_file", "File")
	msgMediaColType     = i18n.AM("admin.media.col_type", "Type")
	msgMediaColSize     = i18n.AM("admin.media.col_size", "Size")
	msgMediaColAlt      = i18n.AM("admin.media.col_alt", "Alt text")
	msgMediaColUploaded = i18n.AM("admin.media.col_uploaded", "Uploaded")
	msgMediaNoMatch     = i18n.AM("admin.media.no_match", "No files match")
	msgMediaNoMatchBody = i18n.AM("admin.media.no_match_body", "Upload a file, or try another search.")
	msgMediaMissing     = i18n.AM("admin.media.missing", "Missing")
	msgMediaDeleteFile  = i18n.AM("admin.media.delete_file", "Delete file")
	msgMediaDeleteRow   = i18n.AM("admin.media.delete_row_confirm", "“{name}” is deleted from the library. Check where it is used first.")
	msgMediaTypeImages  = i18n.AM("admin.media.type_images", "Images")
	msgMediaTypeVideos  = i18n.AM("admin.media.type_videos", "Videos")
	msgMediaTypeAudio   = i18n.AM("admin.media.type_audio", "Audio")
	msgMediaTypeDocs    = i18n.AM("admin.media.type_documents", "Documents")
	msgMediaStorageLbl  = i18n.AM("admin.media.storage_label", "Storage used by file type")
	msgMediaStorageVid  = i18n.AM("admin.media.storage_video", "Video")
	msgMediaStorageOth  = i18n.AM("admin.media.storage_other", "Other")
	msgMediaStorageNote = i18n.AM("admin.media.storage_note", "Counted from the first {n} files.")
	msgMediaUpload      = i18n.AM("admin.media.upload", "Upload")
	msgMediaUploadFiles = i18n.AM("admin.media.upload_files", "Upload files")

	msgMediaUploadTooBig  = i18n.AM("admin.media.upload_too_large", "That upload is too large or was cut off. Try fewer or smaller files.")
	msgMediaUploadNone    = i18n.AM("admin.media.upload_none", "Choose at least one file to upload.")
	msgMediaUploadMax     = i18n.AP("admin.media.upload_max", "Upload at most {n} files at a time.", "one", "Upload at most {n} file at a time.")
	msgMediaUploadFail    = i18n.AM("admin.media.upload_fail", "The upload failed. Try again.")
	msgMediaFolderInvalid = i18n.AM("admin.media.folder_invalid", "a folder name is 1 to 60 letters, digits, spaces, hyphens or underscores; folders cannot be nested")
	msgMediaReadFail      = i18n.AM("admin.media.read_fail", "{name}: the file could not be read.")
	msgMediaErrTooLarge   = i18n.AM("admin.media.err_too_large", "{name}: the file is too large (the limit is {mb} MB).")
	msgMediaErrQuota      = i18n.AM("admin.media.err_quota", "{name}: the demo's storage is full. It resets every hour.")
	msgMediaErrPixels     = i18n.AM("admin.media.err_pixels", "{name}: the image has too many pixels.")
	msgMediaErrType       = i18n.AM("admin.media.err_type", "{name}: this file type is not allowed, or the extension does not match the content.")
	msgMediaErrDamaged    = i18n.AM("admin.media.err_damaged", "{name}: this file is damaged or not a valid image.")
	msgMediaErrReplace    = i18n.AM("admin.media.err_replace_kind", "{name}: replace with the same kind of file.")
	msgMediaErrPrivate    = i18n.AM("admin.media.err_private", "{name}: private folders are not available on this site.")
	msgMediaErrSVG        = i18n.AM("admin.media.err_svg", "{name} was not uploaded: {reason}. Remove it and try again.")
	msgMediaErrSVGLine    = i18n.AM("admin.media.err_svg_line", "{name} was not uploaded: {reason} (line {line}). Remove it and try again.")
	msgMediaErrFailed     = i18n.AM("admin.media.err_failed", "{name}: the upload failed.")
	msgMediaCleaned       = i18n.AM("admin.media.cleaned", "{name} was cleaned: removed {list}.")
	msgMediaUploaded      = i18n.AP("admin.media.uploaded", "Uploaded {n} files.", "one", "Uploaded {n} file.")
	msgMediaUploadedSome  = i18n.AP("admin.media.uploaded_some", "Uploaded {n}.", "one", "Uploaded {n}.")

	msgMediaPickerImage = i18n.AM("admin.media.picker_image", "Choose an image")
	msgMediaPickerDoc   = i18n.AM("admin.media.picker_document", "Choose a document")
	msgMediaPickerAudio = i18n.AM("admin.media.picker_audio", "Choose an audio file")
)

// storageBar splits the stored bytes by file type: images, documents, video, other.
func storageBar(l i18n.Localizer, items []*media.Media) *ui.CategoryBar {
	var img, doc, vid, other int64
	for _, m := range items {
		switch {
		case strings.HasPrefix(m.MimeType, "image/"):
			img += m.FileSize
		case strings.HasPrefix(m.MimeType, "video/"):
			vid += m.FileSize
		case m.MimeType == "application/pdf":
			doc += m.FileSize
		default:
			other += m.FileSize
		}
	}
	seg := func(label, kind string, n int64) ui.CategorySegment {
		return ui.CategorySegment{Label: label, Value: humanSize(n), N: float64(n), Kind: kind}
	}
	return &ui.CategoryBar{Label: l.T(msgMediaStorageLbl), Segments: []ui.CategorySegment{
		seg(l.T(msgMediaTypeImages), "info", img), seg(l.T(msgMediaTypeDocs), "success", doc), seg(l.T(msgMediaStorageVid), "warning", vid), seg(l.T(msgMediaStorageOth), "neutral", other),
	}}
}

// mediaStorage scans the library in pages of 100 (up to storageScanCap files)
// for the storage bar; the service has no aggregate. A failed scan hides the bar.
// It also returns the note and the total size of the files counted.
func (a *Admin) mediaStorage(ctx context.Context, l i18n.Localizer, ms MediaStore) (*ui.CategoryBar, string, string) {
	var all []*media.Media
	total := 0
	for len(all) < storageScanCap {
		res, err := ms.List(ctx, &media.ListMediaFilter{IncludePrivate: true}, storageScanPage, len(all))
		if err != nil || len(res.Items) == 0 {
			if err != nil {
				return nil, "", ""
			}
			break
		}
		all = append(all, res.Items...)
		total = res.Total
		if len(all) >= total {
			break
		}
	}
	if len(all) == 0 {
		return nil, "", ""
	}
	var size int64
	for _, m := range all {
		size += m.FileSize
	}
	note := ""
	if total > len(all) {
		note = l.T(msgMediaStorageNote, i18n.N(len(all)))
	}
	return storageBar(l, all), note, humanSize(size)
}

func mimePrefix(kind string) string {
	switch kind {
	case "image":
		return "image/"
	case "video":
		return "video/"
	case "document":
		return "application/pdf"
	}
	return ""
}

type mediaTileView struct {
	ID, URL, Thumb, Filename, Alt, Meta, Href, Ext, Mime string
	Size                                                 int64
	Decorative, Selectable, Selected, New                bool
}

// typeFilter is the library filter for a type tab or picker type.
func typeFilter(kind, q, folder string) *media.ListMediaFilter {
	f := &media.ListMediaFilter{Search: q, MimeType: mimePrefix(kind), Audio: kind == "audio", Folder: folder}
	if kind == "image" {
		f.ExcludeMimes = media.NotEmbeddableImageMIMEs
	}
	return f
}

type mediaListData struct {
	Actions []ui.Button
	// Badge marks a private folder in the page header.
	Badge *ui.Badge
	Tabs  []ui.Tab
	// FolderTabs is the folder pill row (empty when there are no folders and no
	// folder filter); Folder is the active filter as the URL carries it, and
	// Folders feeds the bulk move select.
	FolderTabs []ui.Tab
	Folder     string
	Folders    []ui.Option
	View       string
	Q, Type    string
	Types      []ui.Option
	Tiles      []mediaTileView
	Table      ui.Table
	Page       ui.Pagination
	Total      int
	MaxMB      int // limit for every type but audio and video
	MaxAVMB    int // limit for audio and video
	// UpDropMB is what the dropzone lets through client side: the larger of the
	// two, the server refuses each file by its own type.
	UpDropMB int
	Upload   string // action of the upload form
	// UpFolders is the "Upload into" select, UpCap the most bytes one upload
	// request may carry and UpMaxFiles the most files.
	UpFolders  []ui.Option
	UpCap      int64
	UpMaxFiles int
	UpView     string // the view the upload form hands back so the redirect keeps it
	CSRFPath   string
	Back       string // where the bulk delete returns to
	// Storage is the share of space per file type; StorageNote says when only the first files were counted.
	Storage     *ui.CategoryBar
	StorageNote string
	StorageSize string // total size of the files the bar counted
	Formats     *mediaFormatsView
}

// mediaFilter reads the library filter. folder is "" for all files, "/" for
// Uncategorised, else a folder name; a name that breaks the rules is ignored.
func (a *Admin) mediaFilter(r *http.Request) (f *media.ListMediaFilter, q, typ, folder string) {
	q = strings.TrimSpace(r.URL.Query().Get("q"))
	typ = r.URL.Query().Get("type")
	folder = folderParam(r)
	f = typeFilter(typ, q, folder)
	f.IncludePrivate = true // the library lists private files; the picker keeps the default
	return f, q, typ, folder
}

// folderParam is the folder query value in its stored form ("" when absent).
// A value that breaks the naming rules is a legacy stored folder and is kept as given.
func folderParam(r *http.Request) string {
	raw := strings.TrimSpace(r.URL.Query().Get("folder"))
	if raw == "" {
		return ""
	}
	if f, err := media.NormalizeFolder(raw); err == nil {
		return f
	}
	return raw
}

// folderLabel is how a stored folder reads in the admin.
func folderLabel(l i18n.Localizer, f string) string {
	if f == media.RootFolder || f == "" {
		return l.T(msgMediaUncat)
	}
	return strings.TrimPrefix(f, "/")
}

// folderParamValue is the folder in the URL: the name without its slash, "/" for none.
func folderParamValue(f string) string {
	if f == media.RootFolder {
		return f
	}
	return strings.TrimPrefix(f, "/")
}

// mediaFolders lists the folders in use (legacy names that break the naming
// rules included, so they stay filterable and selectable), named folders first
// by name, and the number of files with no folder.
func (a *Admin) mediaFolders(ctx context.Context, ms MediaStore) (named []media.FolderCount, root, total int) {
	all, err := ms.Folders(ctx)
	if err != nil {
		a.logger().Error("media folders failed", "err", err)
		return nil, 0, 0
	}
	for _, f := range all {
		total += f.Count
		if f.Name == media.RootFolder {
			root = f.Count
		} else {
			named = append(named, f)
		}
	}
	slices.SortFunc(named, func(x, y media.FolderCount) int {
		return strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
	})
	return named, root, total
}

// folderOptions are the options of a folder select: Uncategorised, then every
// folder; selected is a stored folder ("" selects nothing).
func folderOptions(l i18n.Localizer, named []media.FolderCount, selected string, placeholder string) []ui.Option {
	var out []ui.Option
	if placeholder != "" {
		out = append(out, ui.Option{Value: "", Label: placeholder, Selected: selected == ""})
	}
	out = append(out, ui.Option{Value: media.RootFolder, Label: l.T(msgMediaUncat), Selected: selected == media.RootFolder})
	for _, f := range named {
		out = append(out, ui.Option{Value: folderParamValue(f.Name), Label: folderLabel(l, f.Name), Selected: strings.EqualFold(f.Name, selected)})
	}
	return out
}

// sameFolder reports whether two folder values name the same folder, ignoring
// case and the leading slash.
func sameFolder(a, b string) bool {
	return strings.EqualFold(strings.TrimPrefix(strings.TrimSpace(a), "/"), strings.TrimPrefix(strings.TrimSpace(b), "/"))
}

// chosenFolder is the folder a move form asks for: the typed new name wins
// over the select. ok is false when neither was given.
func chosenFolder(r *http.Request) (name string, ok bool) {
	if n := strings.TrimSpace(r.PostFormValue("new_folder")); n != "" {
		return n, true
	}
	if f := strings.TrimSpace(r.PostFormValue("folder")); f != "" {
		return f, true
	}
	return "", false
}

func mediaTypeOptions(l i18n.Localizer, selected string) []ui.Option {
	var out []ui.Option
	for _, o := range []struct{ v, l string }{{"", l.T(msgMediaAllFiles)}, {"image", l.T(msgMediaTypeImages)}, {"video", l.T(msgMediaTypeVideos)}, {"audio", l.T(msgMediaTypeAudio)}, {"document", l.T(msgMediaTypeDocs)}} {
		out = append(out, ui.Option{Value: o.v, Label: o.l, Selected: o.v == selected})
	}
	return out
}

func (a *Admin) handleMedia(w http.ResponseWriter, r *http.Request) {
	ms := a.deps.Content.Media
	if ms == nil {
		a.unavailableT(w, r, msgMediaUnavailable)
		return
	}
	l := a.requestLocalizer(r)
	ctx := r.Context()
	filter, q, typ, folder := a.mediaFilter(r)
	view := r.URL.Query().Get("view")
	if view != "list" {
		view = "grid"
	}
	var folderTabs []ui.Tab
	per := mediaPerPage
	if view == "list" {
		per = 25
	}
	page := pageParam(r)
	res, err := ms.List(ctx, filter, per, (page-1)*per)
	if err != nil {
		a.serverErrorT(w, r, msgMediaLoadFail, err)
		return
	}
	if last := max((res.Total+per-1)/per, 1); page > last {
		page = last
		if res, err = ms.List(ctx, filter, per, (page-1)*per); err != nil {
			a.serverErrorT(w, r, msgMediaLoadFail, err)
			return
		}
	}
	keep := url.Values{}
	if q != "" {
		keep.Set("q", q)
	}
	if typ != "" {
		keep.Set("type", typ)
	}
	named, root, allFiles := a.mediaFolders(ctx, ms)
	folderTab := func(label, value string, count int, active bool) ui.Tab {
		fq := url.Values{}
		for k, vs := range keep {
			fq[k] = vs
		}
		if value != "" {
			fq.Set("folder", value)
		}
		if view == "list" {
			fq.Set("view", "list")
		}
		return ui.Tab{Label: label, Href: a.adminPath + "/media?" + fq.Encode(), Count: count, Active: active}
	}
	if len(named) > 0 || folder != "" {
		d0 := []ui.Tab{folderTab(l.T(msgMediaAllFiles), "", allFiles, folder == "")}
		for _, f := range named {
			d0 = append(d0, folderTab(folderLabel(l, f.Name), folderParamValue(f.Name), f.Count, strings.EqualFold(f.Name, folder)))
		}
		d0 = append(d0, folderTab(l.T(msgMediaUncat), media.RootFolder, root, folder == media.RootFolder))
		folderTabs = d0
	}
	if folder != "" {
		keep.Set("folder", folder)
		if folder != media.RootFolder {
			keep.Set("folder", folderParamValue(folder))
		}
	}
	created := createdID(r)
	lim := ms.Limits(r.Context())
	d := mediaListData{Actions: []ui.Button{{Label: l.T(msgMediaUpload), Icon: "upload", Variant: "primary", Href: a.adminPath + "/media/new" + folderQuery(folder), Attrs: map[string]string{"data-hm-open": "upload"}}}, View: view, Q: q, Type: typ, Types: mediaTypeOptions(l, typ), Total: res.Total, MaxMB: lim.MaxSizeMB,
		Upload: a.adminPath + "/media/upload"}
	for _, f := range named {
		if folder == "" || !strings.EqualFold(f.Name, folder) {
			continue
		}
		if f.Private {
			d.Badge = &ui.Badge{Label: l.T(msgMediaPrivate), Kind: "info", Icon: "lock"}
		}
		if a.can(ctx, authz.ActionMediaSettingsManage) {
			d.Actions = append([]ui.Button{{Label: l.T(msgMediaFolderSet), Icon: "settings", Href: a.adminPath + "/media/folder?name=" + url.QueryEscape(folderParamValue(f.Name))}}, d.Actions...)
		}
	}
	d.MaxAVMB, d.UpDropMB = avLimits(lim)
	d.FolderTabs, d.Folder, d.Folders = folderTabs, folderParamValue(folder), folderOptions(l, named, "", l.T(msgMediaMoveTo))
	d.UpFolders, d.UpCap, d.UpMaxFiles = folderOptions(l, named, cmp.Or(folder, media.RootFolder), ""), uploadRequestCap(d.MaxMB), maxUploadFiles
	if view == "list" {
		d.UpView = view
	}
	for i, v := range []string{"grid", "list"} {
		kq := url.Values{}
		for k, vs := range keep {
			kq[k] = vs
		}
		kq.Set("view", v)
		d.Tabs = append(d.Tabs, ui.Tab{Label: [2]string{l.T(msgMediaGrid), l.T(msgMediaList)}[i], Href: a.adminPath + "/media?" + kq.Encode(), Active: v == view})
	}
	pq := url.Values{}
	for k, vs := range keep {
		pq[k] = vs
	}
	if view == "list" {
		pq.Set("view", "list")
	}
	d.Back = a.adminPath + "/media?" + pq.Encode()
	// The bar sits outside the swapped results, so search keystrokes and filters never rescan the library.
	if !IsHTMX(r) && page == 1 && q == "" && typ == "" && folder == "" {
		d.Storage, d.StorageNote, d.StorageSize = a.mediaStorage(ctx, l, ms)
	}
	if a.can(ctx, authz.ActionMediaSettingsManage) {
		d.Formats = a.mediaFormatsView(ctx, l)
	}
	d.Page = ui.Pagination{Page: page, PerPage: per, Total: res.Total, BaseURL: a.adminPath + "/media", Query: pq}
	loc := a.siteLocation(ctx)
	t := ui.Table{
		ID: "media", Caption: l.T(msgMediaCaption), BaseURL: a.adminPath + "/media", CSRF: csrfToken(ctx),
		Columns: []ui.Col{{Key: "name", Label: l.T(msgMediaColFile)}, {Key: "type", Label: l.T(msgMediaColType)}, {Key: "size", Label: l.T(msgMediaColSize), Align: "right"}, {Key: "alt", Label: l.T(msgMediaColAlt)}, {Key: "uploaded", Label: l.T(msgMediaColUploaded), Align: "right"}},
		Page:    d.Page,
		Empty:   ui.Empty{Icon: "image", Title: l.T(msgMediaNoMatch), Body: l.T(msgMediaNoMatchBody)},
	}
	for _, m := range res.Items {
		id := m.ID.String()
		name := m.OriginalFilename
		if name == "" {
			name = m.Filename
		}
		tile := mediaTileView{ID: id, URL: mediaURL(m), Thumb: a.mediaThumb(m), Filename: name, Meta: mediaMeta(m), Href: a.adminPath + "/media/" + id, Ext: mediaExt(m), New: page == 1 && id == created}
		if m.AltText != nil {
			tile.Alt = *m.AltText
		}
		if tile.New {
			d.Tiles = append([]mediaTileView{tile}, d.Tiles...) // pinned first, like the table row
		} else {
			d.Tiles = append(d.Tiles, tile)
		}
		alt := ui.Cell{Text: "—"}
		if m.IsImage() {
			alt = ui.Cell{Badge: &ui.Badge{Label: l.T(msgMediaMissing), Kind: "warning"}}
			if tile.Alt != "" {
				alt = ui.Cell{Text: tile.Alt}
			}
		}
		t.Rows = append(t.Rows, ui.Row{ID: id, Label: name, Cells: []ui.Cell{
			{Text: name, Link: tile.Href}, {Text: m.MimeType}, {Text: humanSize(m.FileSize)}, alt, {Text: fmtDate(m.CreatedAt.In(loc))},
		}, Actions: []ui.Action{
			{Label: l.T(msgCommonEdit), Href: tile.Href},
			{Label: l.T(msgCommonDelete), Href: a.adminPath + "/media/" + id + "/delete", Post: a.adminPath + "/media/" + id + "/delete", Danger: true, ConfirmLabel: l.T(msgMediaDeleteFile),
				Confirm: l.T(msgMediaDeleteRow, i18n.A("name", name))},
		}})
	}
	if page == 1 {
		t.Rows = pinFirst(t.Rows, created)
		t.CreatedID = created
	}
	d.Table = t
	v := a.newViewT(w, r, msgMediaTitle)
	v.Data = d
	a.Render(w, r, http.StatusOK, "media/list", v)
}

// handleMediaNew is the no-JavaScript page behind the header Upload button:
// the same dropzone form the list page shows in a dialog.
func (a *Admin) handleMediaNew(w http.ResponseWriter, r *http.Request) {
	ms := a.deps.Content.Media
	if ms == nil {
		a.unavailableT(w, r, msgMediaUnavailable)
		return
	}
	v := a.newViewT(w, r, msgMediaUploadFiles)
	lim := ms.Limits(r.Context())
	d := mediaListData{MaxMB: lim.MaxSizeMB, Upload: a.adminPath + "/media/upload", UpMaxFiles: maxUploadFiles}
	d.MaxAVMB, d.UpDropMB = avLimits(lim)
	named, _, _ := a.mediaFolders(r.Context(), ms)
	d.UpFolders, d.UpCap = folderOptions(a.requestLocalizer(r), named, cmp.Or(folderParam(r), media.RootFolder), ""), uploadRequestCap(d.MaxMB)
	v.Data = d
	a.Render(w, r, http.StatusOK, "media/new", v)
}

// avLimits is the audio/video limit and the larger of the two limits (the
// client-side dropzone cap) of a media configuration.
func avLimits(c media.Config) (avMB, dropMB int) {
	return c.LimitMBFor("audio/mpeg"), c.LargestMB()
}

// mediaUploadWindow is how long a media upload may take: the server's read
// timeout is meant for ordinary requests, not for a 300 MB file on a slow line.
const mediaUploadWindow = 15 * time.Minute

// extendUploadDeadlines lets a large body arrive. Not every ResponseWriter can
// extend the deadlines (tests); the default stays then.
func extendUploadDeadlines(w http.ResponseWriter) {
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(mediaUploadWindow))
	_ = rc.SetWriteDeadline(time.Now().Add(mediaUploadWindow))
}

// uploadErrorText is the sentence for a rejected upload. maxMB is the limit to
// name when the error does not carry its own.
func uploadErrorText(l i18n.Localizer, name string, err error, maxMB int) string {
	var tooLarge *media.FileTooLargeError
	if errors.As(err, &tooLarge) {
		maxMB = tooLarge.LimitMB
	}
	n := i18n.A("name", name)
	switch {
	case errors.Is(err, media.ErrFileTooLarge):
		return l.T(msgMediaErrTooLarge, n, i18n.A("mb", strconv.Itoa(maxMB)))
	case errors.Is(err, media.ErrQuotaExceeded):
		return l.T(msgMediaErrQuota, n)
	case errors.Is(err, media.ErrImageTooLarge):
		return l.T(msgMediaErrPixels, n)
	case errors.Is(err, media.ErrInvalidMimeType):
		return l.T(msgMediaErrType, n)
	case errors.Is(err, media.ErrInvalidFile):
		return l.T(msgMediaErrDamaged, n)
	case errors.Is(err, media.ErrReplaceKind):
		return l.T(msgMediaErrReplace, n)
	case errors.Is(err, media.ErrInvalidFolder):
		return l.T(msgMediaFolderInvalid)
	case errors.Is(err, media.ErrPrivateUnavailable):
		return l.T(msgMediaErrPrivate, n)
	}
	var svgErr *media.SVGError
	if errors.As(err, &svgErr) {
		if svgErr.Line > 0 {
			return l.T(msgMediaErrSVGLine, n, i18n.A("reason", svgErr.Reason), i18n.A("line", strconv.Itoa(svgErr.Line)))
		}
		return l.T(msgMediaErrSVG, n, i18n.A("reason", svgErr.Reason))
	}
	return l.T(msgMediaErrFailed, n)
}

// expectedUploadError is a refusal the user caused and can fix; it is not logged as a failure.
func expectedUploadError(err error) bool {
	var svgErr *media.SVGError
	return errors.Is(err, media.ErrFileTooLarge) || errors.Is(err, media.ErrQuotaExceeded) || errors.Is(err, media.ErrImageTooLarge) ||
		errors.Is(err, media.ErrInvalidMimeType) || errors.Is(err, media.ErrInvalidFile) || errors.Is(err, media.ErrReplaceKind) || errors.Is(err, media.ErrInvalidFolder) || errors.As(err, &svgErr)
}

// uploadedFile is one file of a JSON upload answer.
type uploadedFile struct {
	ID   string `json:"id"`
	URL  string `json:"url"`
	Name string `json:"name"`
}

// uploadResult is one file part of a JSON upload answer, in request order.
type uploadResult struct {
	Name  string `json:"name"`
	OK    bool   `json:"ok"`
	ID    string `json:"id,omitempty"`
	Error string `json:"error,omitempty"`
	Note  string `json:"note,omitempty"` // e.g. "x.svg was cleaned: removed script."
}

// uploadBodyCap is the most one upload request may carry on the server: the
// batch cap, or one file of the largest per-kind limit plus 1 MiB of framing.
// The browser sends such a file in a request of its own.
func uploadBodyCap(c media.Config) int64 {
	return max(uploadRequestCap(c.MaxSizeMB), int64(c.LargestMB())<<20+1<<20)
}

// uploadRequestCap is the most one upload request may carry: the service
// enforces the per-file limit; this bounds what one request can spool to disk.
func uploadRequestCap(maxMB int) int64 {
	b := int64(maxMB) << 20
	return min(b*maxUploadFiles, max(b*2, 64<<20))
}

// uploadFolder resolves the folder an upload goes into, once per request: an
// existing folder (case-insensitive, legacy names included) keeps its stored
// spelling; a new name must follow the folder rules. "" and "/" are Uncategorised.
func (a *Admin) uploadFolder(ctx context.Context, ms MediaStore, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == media.RootFolder {
		return media.RootFolder, nil
	}
	all, err := ms.Folders(ctx)
	if err != nil {
		return "", err
	}
	for _, f := range all {
		if f.Name != media.RootFolder && sameFolder(f.Name, raw) {
			return f.Name, nil
		}
	}
	return media.NormalizeFolder(raw)
}

func (a *Admin) handleMediaUpload(w http.ResponseWriter, r *http.Request) {
	ms := a.deps.Content.Media
	if ms == nil {
		a.unavailableT(w, r, msgMediaUnavailable)
		return
	}
	l := a.requestLocalizer(r)
	extendUploadDeadlines(w)
	r.Body = http.MaxBytesReader(w, r.Body, uploadBodyCap(ms.Config()))
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		a.fail(w, r, http.StatusRequestEntityTooLarge, l.T(msgMediaUploadTooBig))
		return
	}
	defer r.MultipartForm.RemoveAll() //nolint:errcheck
	files := r.MultipartForm.File["file"]
	if len(files) == 0 {
		a.fail(w, r, http.StatusUnprocessableEntity, l.T(msgMediaUploadNone))
		return
	}
	if len(files) > maxUploadFiles {
		a.fail(w, r, http.StatusUnprocessableEntity, l.Plural(msgMediaUploadMax, maxUploadFiles))
		return
	}
	folder, err := a.uploadFolder(r.Context(), ms, r.FormValue("folder"))
	if errors.Is(err, media.ErrInvalidFolder) {
		a.fail(w, r, http.StatusUnprocessableEntity, l.T(msgMediaFolderInvalid))
		return
	}
	if err != nil {
		a.logger().Error("media upload folder failed", "err", err)
		a.fail(w, r, http.StatusInternalServerError, l.T(msgMediaUploadFail))
		return
	}
	done := 0
	results := []uploadResult{}
	var problems []string
	var uploaded []uploadedFile
	var cleanedNotes []string
	for _, h := range files {
		f, err := h.Open()
		if err != nil {
			msg := l.T(msgMediaReadFail, i18n.A("name", h.Filename))
			problems = append(problems, msg)
			results = append(results, uploadResult{Name: h.Filename, Error: msg})
			continue
		}
		m, err := ms.UploadInFolder(r.Context(), actorID(r), f, h.Filename, folder, h.Size)
		f.Close()
		if err != nil {
			if !expectedUploadError(err) {
				a.logger().Error("media upload failed", "err", err)
			}
			msg := uploadErrorText(l, h.Filename, err, ms.Limits(r.Context()).MaxSizeMB)
			problems = append(problems, msg)
			results = append(results, uploadResult{Name: h.Filename, Error: msg})
			continue
		}
		done++
		res := uploadResult{Name: h.Filename, OK: true, ID: m.ID.String()}
		a.audit(r, AuditMediaUploaded, m.ID.String(), map[string]any{"name": h.Filename, "mime": m.MimeType, "size": m.FileSize, "folder": m.Folder})
		uploaded = append(uploaded, uploadedFile{ID: m.ID.String(), URL: mediaURL(m), Name: h.Filename})
		if len(m.Cleaned) > 0 {
			note := l.T(msgMediaCleaned, i18n.A("name", h.Filename), i18n.A("list", strings.Join(m.Cleaned, ", ")))
			cleanedNotes = append(cleanedNotes, note)
			res.Note = strings.TrimSpace(res.Note + " " + note)
			a.audit(r, "media.svg.upload", m.ID.String(), map[string]any{"name": h.Filename, "removed": m.Cleaned})
		}
		results = append(results, res)
	}
	if r.URL.Query().Get("json") == "1" {
		// The writing view's paste and drop upload: it shows its own progress
		// and errors, so it gets data, not a redirect.
		status := http.StatusOK
		if done == 0 {
			status = http.StatusUnprocessableEntity
		}
		a.writeJSON(w, status, struct {
			Files   []uploadedFile `json:"files"`
			Errors  []string       `json:"errors"`
			Results []uploadResult `json:"results"`
		}{append([]uploadedFile{}, uploaded...), append([]string{}, problems...), results})
		return
	}
	if r.URL.Query().Get("picker") == "1" {
		// The picker dialog stays open and shows the new files first.
		if len(problems) > 0 {
			w.Header().Set("HX-Trigger", `{"hm:toast":{"kind":"error","message":`+jsonString(strings.Join(problems, " "))+`}}`)
		}
		fresh := make([]string, 0, len(uploaded))
		for _, u := range uploaded {
			fresh = append(fresh, u.ID)
		}
		a.renderPicker(w, r, "", "", 1, fresh...)
		return
	}
	dest := a.adminPath + "/media"
	if r.FormValue("view") == "list" {
		dest += "?view=list" // the user stays in the view they uploaded from
	}
	if len(uploaded) > 0 {
		dest = createdRedirect(dest, uploaded[0].ID)
	}
	switch {
	case len(problems) == 0:
		a.SetFlash(w, r, "success", strings.TrimSpace(l.Plural(msgMediaUploaded, done)+" "+strings.Join(cleanedNotes, " ")))
	case done == 0:
		a.SetFlash(w, r, "error", strings.Join(problems, " "))
	default:
		a.SetFlash(w, r, "error", strings.TrimSpace(l.Plural(msgMediaUploadedSome, done)+" "+strings.Join(cleanedNotes, " ")+" "+strings.Join(problems, " ")))
	}
	Redirect(w, r, dest)
}

// fail answers a failed action: a flash and redirect for forms, a toast for
// fragment requests.
func (a *Admin) fail(w http.ResponseWriter, r *http.Request, status int, msg string) {
	if r.URL.Query().Get("json") == "1" {
		a.writeJSON(w, status, map[string]any{"files": []uploadedFile{}, "errors": []string{msg}})
		return
	}
	if IsHTMX(r) {
		w.Header().Set("HX-Reswap", "none")
		w.Header().Set("HX-Trigger", `{"hm:toast":{"kind":"error","message":`+jsonString(msg)+`}}`)
		w.WriteHeader(status)
		return
	}
	a.SetFlash(w, r, "error", msg)
	Redirect(w, r, a.adminPath+"/media")
}

// Admin text of the media detail page, replace, delete and bulk actions.
var (
	msgMediaFileNotFound     = i18n.AM("admin.media.file_not_found", "File not found")
	msgMediaFileNotFoundBody = i18n.AM("admin.media.file_not_found_body", "That file does not exist or was deleted.")
	msgMediaBackLibrary      = i18n.AM("admin.media.back_library", "Back to the library")
	msgMediaFileLoadFail     = i18n.AM("admin.media.file_load_fail", "The file could not be loaded.")
	msgMediaDims             = i18n.AM("admin.media.dims", "{width} × {height} px")
	msgMediaUsageKindSite    = i18n.AM("admin.media.usage_kind_site", "Site settings")
	msgMediaUsageKindPlugin  = i18n.AM("admin.media.usage_kind_plugin", "Plugin settings")
	msgMediaTooLong          = i18n.AM("admin.media.too_long", "Alt text can be up to 500 characters, the caption up to 2000 and the credit up to 500.")
	msgMediaFileSaveFail     = i18n.AM("admin.media.file_save_fail", "The file could not be saved.")
	msgMediaDetailDeleteBody = i18n.AM("admin.media.detail_delete_body", "It is deleted from the library and the server. This cannot be undone.")
	msgMediaDetailDeleteUsed = i18n.AP("admin.media.detail_delete_used", "This file is used in {n} places: deleting it leaves broken images.",
		"one", "This file is used in {n} place: deleting it leaves broken images.")
	msgMediaReplaceTooLarge  = i18n.AM("admin.media.replace_too_large", "That upload is too large or was cut off. Try a smaller file.")
	msgMediaReplaceChooseOne = i18n.AM("admin.media.replace_choose_one", "Choose one file to replace it with.")
	msgMediaReplaced         = i18n.AM("admin.media.replaced", "Replaced. The address stays the same.")
	msgMediaDeleteBody       = i18n.AM("admin.media.delete_body", "The file is deleted from the library and from the server. This cannot be undone.")
	msgMediaDeleteUsed       = i18n.AP("admin.media.delete_used", "Warning: this file is used in {n} places ({names}). They will show a broken image.",
		"one", "Warning: this file is used in {n} place ({names}). They will show a broken image.")
	msgMediaDeleteTitle    = i18n.AM("admin.media.delete_title", "Delete “{name}”?")
	msgMediaFileDeleted    = i18n.AM("admin.media.file_deleted", "File deleted.")
	msgMediaFileDeleteFail = i18n.AM("admin.media.file_delete_fail", "The file could not be deleted.")
	msgMediaSkippedNote    = i18n.AP("admin.media.skipped_note", "{n} items were skipped: you can change only media you uploaded.",
		"one", "{n} item was skipped: you can change only media you uploaded.")
	msgMediaChooseFolderOrNew = i18n.AM("admin.media.choose_folder_or_new", "Choose a folder, or type a new folder name.")
	msgMediaMovedTo           = i18n.AP("admin.media.moved_to", "Moved {n} files to {folder}.", "one", "Moved {n} file to {folder}.")
	msgMediaMoveFailed        = i18n.AP("admin.media.move_failed", "{n} could not be moved.", "one", "{n} could not be moved.")
	msgMediaMakePublicBody    = i18n.AP("admin.media.make_public_body",
		"{n} private files would move to {folder} and become public: they get a public address anyone can open. Cancel keeps them private where they are.",
		"one", "{n} private file would move to {folder} and become public: it gets a public address anyone can open. Cancel keeps it private where it is.")
	msgMediaMovedCount      = i18n.AP("admin.media.moved_count", "Moved {n} files.", "one", "Moved {n} file.")
	msgMediaMakePublicTitle = i18n.AP("admin.media.make_public_title", "Make {n} files public?", "one", "Make {n} file public?")
	msgMediaMakePublicMove  = i18n.AM("admin.media.make_public_move", "Make public and move")
	msgMediaSelectOne       = i18n.AM("admin.media.select_one", "Select at least one file first.")
	msgMediaSelectMax       = i18n.AP("admin.media.select_max", "Select at most {n} files at a time.", "one", "Select at most {n} file at a time.")
	msgMediaChooseAction    = i18n.AM("admin.media.choose_action", "Choose an action for the selected files.")
	msgMediaBulkDeleteBody  = i18n.AM("admin.media.bulk_delete_body", "They are deleted from the library and from the server. This cannot be undone.")
	msgMediaBulkDeleteUsed  = i18n.AP("admin.media.bulk_delete_used", "Warning: {n} of these files are used on your site and will show a broken image.",
		"one", "Warning: {n} of these files is used on your site and will show a broken image.")
	msgMediaBulkDeleteTitle = i18n.AP("admin.media.bulk_delete_title", "Delete {n} files?", "one", "Delete {n} file?")
	msgMediaDeleteFiles     = i18n.AM("admin.media.delete_files", "Delete files")
	msgMediaDeleted         = i18n.AP("admin.media.deleted", "Deleted {n} files.", "one", "Deleted {n} file.")
	msgMediaDeleteFailed    = i18n.AP("admin.media.delete_failed", "{n} could not be deleted.", "one", "{n} could not be deleted.")
)

type mediaDetailData struct {
	ID, Name, URL, Filename, Mime, Size, Dims, Uploaded string
	IsImage                                             bool
	Alt, Caption, Credit                                string
	Variants                                            []media.ImageVariant
	Usage                                               []usageView
	UsageErr                                            bool
	Error                                               string
	Crumbs                                              []ui.Crumb
	// Folder is the folder as shown; FolderOptions feeds its select and
	// FolderError is shown under the folder fields.
	Folder        string
	FolderOptions []ui.Option
	FolderError   string
	Replace       string // action of the Replace form
	ReplaceAccept string
	// Private files have no public address: Private replaces the Address field,
	// and the preview, open and download links go through the file route.
	Private                          bool
	PreviewURL, OpenURL, DownloadURL string
	Access                           *mediaAccessPanel // "Who can open this file"; nil hides it
	// DeleteConfirm is the sentence the Delete button's dialog shows.
	DeleteConfirm string
}

type usageView struct{ Kind, Name, Href, Type string }

func (a *Admin) usageView(l i18n.Localizer, u media.Usage) usageView {
	v := usageView{Kind: u.Kind, Name: u.Name, Type: u.SchemaSlug}
	if u.Kind == "entity" {
		v.Href = a.adminPath + "/entities/" + u.ID.String()
	} else {
		v.Type = map[string]string{"site": l.T(msgMediaUsageKindSite), "menu": l.T(msgEntitiesUsageKindMenu), "plugin": l.T(msgMediaUsageKindPlugin)}[u.Kind]
	}
	return v
}

func (a *Admin) usageViews(r *http.Request, m *media.Media) ([]usageView, bool) {
	us, err := a.deps.Content.Media.Usage(r.Context(), m)
	if err != nil {
		a.logger().Error("media usage failed", "err", err)
		return nil, true
	}
	l := a.requestLocalizer(r)
	var out []usageView
	for _, u := range us {
		out = append(out, a.usageView(l, u))
	}
	return out, false
}

func (a *Admin) loadMedia(w http.ResponseWriter, r *http.Request) (*media.Media, bool) {
	ms := a.deps.Content.Media
	id, ok := uuidParam(r, "id")
	if !ok || ms == nil {
		a.errorBackT(w, r, http.StatusNotFound, msgMediaFileNotFound, msgMediaFileNotFoundBody, a.adminPath+"/media", msgMediaBackLibrary)
		return nil, false
	}
	m, err := ms.Get(r.Context(), id)
	if err != nil {
		if errors.Is(err, media.ErrMediaNotFound) {
			a.errorBackT(w, r, http.StatusNotFound, msgMediaFileNotFound, msgMediaFileNotFoundBody, a.adminPath+"/media", msgMediaBackLibrary)
		} else {
			a.serverErrorT(w, r, msgMediaFileLoadFail, err)
		}
		return nil, false
	}
	return m, true
}

func (a *Admin) renderMediaDetail(w http.ResponseWriter, r *http.Request, status int, m *media.Media, alt, caption, credit, errMsg, folderErr string) {
	name := m.OriginalFilename
	if name == "" {
		name = m.Filename
	}
	l := a.requestLocalizer(r)
	d := mediaDetailData{ID: m.ID.String(), Name: name, URL: mediaURL(m), Filename: m.Filename, Mime: m.MimeType, Size: humanSize(m.FileSize),
		IsImage: m.IsImage(), Alt: alt, Caption: caption, Credit: credit, Variants: m.Variants, Error: errMsg,
		Uploaded: fmtDateTime(m.CreatedAt.In(a.siteLocation(r.Context()))), Crumbs: []Crumb{{Label: l.T(msgMediaTitle), Href: a.adminPath + "/media"}, {Label: name}},
		Folder: folderLabel(l, m.Folder), FolderError: folderErr, Replace: a.adminPath + "/media/" + m.ID.String() + "/replace",
		ReplaceAccept: replaceAccept(m)}
	if ms := a.deps.Content.Media; ms != nil {
		named, _, _ := a.mediaFolders(r.Context(), ms)
		d.FolderOptions = folderOptions(l, named, m.Folder, "")
	}
	d.PreviewURL, d.OpenURL, d.DownloadURL = d.URL, d.URL, d.URL
	if m.Private {
		d.Private, d.URL = true, ""
		d.PreviewURL, d.OpenURL, d.DownloadURL = a.privateEmbedURL(m, "medium"), a.privateFileURL(m, "original", false), a.privateFileURL(m, "original", true)
		d.Variants = nil
		for _, v := range m.Variants {
			if v.Format == "" {
				v.URL = a.privateFileURL(m, v.Size, false)
				d.Variants = append(d.Variants, v)
			}
		}
	}
	if m.Width != nil && m.Height != nil {
		d.Dims = l.T(msgMediaDims, i18n.A("width", strconv.Itoa(*m.Width)), i18n.A("height", strconv.Itoa(*m.Height)))
	}
	d.Access = a.mediaAccessPanel(r, m)
	d.Usage, d.UsageErr = a.usageViews(r, m)
	d.DeleteConfirm = l.T(msgMediaDetailDeleteBody)
	if len(d.Usage) > 0 {
		d.DeleteConfirm = l.Plural(msgMediaDetailDeleteUsed, len(d.Usage)) + " " + d.DeleteConfirm
	}
	v := a.NewView(w, r, name)
	v.Data = d
	v.Crumbs = d.Crumbs
	a.Render(w, r, status, "media/detail", v)
}

func (a *Admin) handleMediaDetail(w http.ResponseWriter, r *http.Request) {
	m, ok := a.loadMedia(w, r)
	if !ok {
		return
	}
	alt, caption, credit := "", "", ""
	if m.AltText != nil {
		alt = *m.AltText
	}
	if m.Caption != nil {
		caption = *m.Caption
	}
	if m.Credit != nil {
		credit = *m.Credit
	}
	a.renderMediaDetail(w, r, http.StatusOK, m, alt, caption, credit, "", "")
}

// mediaChangedFields names the fields an edit sets to another value than the
// stored one.
func mediaChangedFields(m *media.Media, in *media.UpdateMediaInput, accessChanged bool) []string {
	var names []string
	for _, f := range []struct {
		name string
		old  *string
		new  *string
	}{{"alt_text", m.AltText, in.AltText}, {"caption", m.Caption, in.Caption}, {"credit", m.Credit, in.Credit}} {
		var old string
		if f.old != nil {
			old = *f.old
		}
		if f.new != nil && *f.new != old {
			names = append(names, f.name)
		}
	}
	if in.Folder != nil {
		names = append(names, "folder")
	}
	if accessChanged {
		names = append(names, "access")
	}
	return names
}

func (a *Admin) handleMediaUpdate(w http.ResponseWriter, r *http.Request) {
	m, ok := a.loadMedia(w, r)
	if !ok {
		return
	}
	if !a.canMedia(r.Context(), authz.ActionMediaUpdate, m) {
		a.forbidden(w, r)
		return
	}
	l := a.requestLocalizer(r)
	alt, caption, credit := strings.TrimSpace(r.PostFormValue("alt_text")), strings.TrimSpace(r.PostFormValue("caption")), strings.TrimSpace(r.PostFormValue("credit"))
	if len([]rune(alt)) > 500 || len([]rune(caption)) > 2000 || len([]rune(credit)) > 500 {
		a.renderMediaDetail(w, r, http.StatusUnprocessableEntity, m, alt, caption, credit, l.T(msgMediaTooLong), "")
		return
	}
	in := &media.UpdateMediaInput{AltText: &alt, Caption: &caption, Credit: &credit, MakePublic: r.PostFormValue("make_public") == "1"}
	if want, ok := chosenFolder(r); ok {
		// Posting the file's own folder back is no move, even when the stored
		// value is a legacy one that would not pass today's naming rules.
		if !sameFolder(want, m.Folder) {
			// Not checked here: the media service accepts an existing legacy
			// folder that today's naming rules refuse, and a bad new name
			// fails in Update, which rolls the access level back.
			in.Folder = &want
		}
	}
	var newAccess, oldAccess entity.Access
	accessChanged := false
	if store := a.deps.Content.MediaAccess; store != nil {
		cur, err := store.Get(r.Context(), m.ID)
		if err != nil {
			a.serverErrorT(w, r, msgMediaFileSaveFail, err)
			return
		}
		oldAccess = cur
		var msg string
		if newAccess, accessChanged, msg = a.postedMediaAccess(r, cur); msg != "" {
			a.renderMediaDetail(w, r, http.StatusUnprocessableEntity, m, alt, caption, credit, "", "")
			return
		}
		if accessChanged && branchFrom(r.Context()) != nil { // the access level is stored live and has no branch item
			a.errorT(w, r, http.StatusConflict, msgBranchLiveOnlyTitle, msgBranchLiveOnly)
			return
		}
		if accessChanged {
			// Before Update, so its change notification sees the new level.
			if err := store.Set(r.Context(), m.ID, newAccess); err != nil {
				if newAccess.Gated() && store.OffSite() {
					a.renderMediaDetail(w, r, http.StatusUnprocessableEntity, m, alt, caption, credit, "", "")
					return
				}
				a.serverErrorT(w, r, msgMediaFileSaveFail, err)
				return
			}
		}
	}
	updated, err := a.deps.Content.Media.Update(r.Context(), m.ID, in)
	if err != nil {
		if a.branchRefused(w, r, err) {
			return
		}
		if accessChanged {
			// No audit entry follows, so the level must not stay changed.
			// Not on the request context: Update may have failed because it ended.
			ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Second)
			defer cancel()
			if rbErr := a.deps.Content.MediaAccess.Set(ctx, m.ID, oldAccess); rbErr != nil {
				a.logger().Error("media access rollback failed", "err", rbErr, "media", m.ID)
			}
		}
		if errors.Is(err, media.ErrInvalidFolder) {
			a.renderMediaDetail(w, r, http.StatusUnprocessableEntity, m, alt, caption, credit, "", l.T(msgMediaFolderInvalid))
			return
		}
		if errors.Is(err, media.ErrMakePublicRequired) {
			a.renderMakePublicConfirm(w, r, 1, *in.Folder, a.adminPath+"/media/"+m.ID.String(), []string{m.ID.String()},
				[]string{"alt_text", "caption", "credit", "_access", "access_level", "access_tiers"}, 0, 0, 0)
			return
		}
		a.serverErrorT(w, r, msgMediaFileSaveFail, err)
		return
	}
	if in.Folder != nil && updated != nil && !sameFolder(updated.Folder, m.Folder) {
		a.audit(r, "media.move", "media", map[string]any{"count": 1, "folder": updated.Folder})
	}
	if changed := mediaChangedFields(m, in, accessChanged); len(changed) > 0 {
		a.audit(r, AuditMediaUpdated, m.ID.String(), map[string]any{"changed": changed})
	}
	a.SetFlash(w, r, "success", l.T(msgEntitiesSaved))
	Redirect(w, r, a.adminPath+"/media/"+m.ID.String())
}

// replaceAccept is the file types the Replace form offers: the kind of the stored file.
func replaceAccept(m *media.Media) string {
	if exts, ok := media.AllowedExtensionsForMIME(m.MimeType); ok {
		return strings.Join(exts, ",")
	}
	return ""
}

// handleMediaReplace swaps the bytes of a file and keeps its address.
func (a *Admin) handleMediaReplace(w http.ResponseWriter, r *http.Request) {
	m, ok := a.loadMedia(w, r)
	if !ok {
		return
	}
	if !a.canMedia(r.Context(), authz.ActionMediaUpdate, m) {
		a.forbidden(w, r)
		return
	}
	l := a.requestLocalizer(r)
	ms := a.deps.Content.Media
	maxBytes := int64(ms.Config().LargestMB()) << 20
	back := a.adminPath + "/media/" + m.ID.String()
	extendUploadDeadlines(w)
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes+(1<<20))
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		a.SetFlash(w, r, "error", l.T(msgMediaReplaceTooLarge))
		Redirect(w, r, back)
		return
	}
	defer r.MultipartForm.RemoveAll() //nolint:errcheck
	files := r.MultipartForm.File["file"]
	if len(files) != 1 {
		a.SetFlash(w, r, "error", l.T(msgMediaReplaceChooseOne))
		Redirect(w, r, back)
		return
	}
	h := files[0]
	f, err := h.Open()
	if err != nil {
		msg := l.T(msgMediaReadFail, i18n.A("name", h.Filename))
		a.SetFlash(w, r, "error", msg)
		Redirect(w, r, back)
		return
	}
	defer f.Close()
	nm, err := ms.Replace(r.Context(), m.ID, f, h.Filename, h.Size)
	if err != nil {
		if !expectedUploadError(err) {
			a.logger().Error("media replace failed", "err", err)
		}
		a.SetFlash(w, r, "error", uploadErrorText(l, h.Filename, err, ms.Limits(r.Context()).MaxSizeMB))
		Redirect(w, r, back)
		return
	}
	a.audit(r, "media.replace", m.ID.String(), map[string]any{"id": m.ID.String(), "from": m.FileSize, "to": nm.FileSize})
	msg := l.T(msgMediaReplaced)
	if len(nm.Cleaned) > 0 {
		msg += " " + l.T(msgMediaCleaned, i18n.A("name", h.Filename), i18n.A("list", strings.Join(nm.Cleaned, ", ")))
		a.audit(r, "media.svg.upload", m.ID.String(), map[string]any{"name": h.Filename, "removed": nm.Cleaned})
	}
	a.SetFlash(w, r, "success", msg)
	Redirect(w, r, back)
}

func (a *Admin) handleMediaDeleteConfirm(w http.ResponseWriter, r *http.Request) {
	m, ok := a.loadMedia(w, r)
	if !ok {
		return
	}
	l := a.requestLocalizer(r)
	usage, _ := a.usageViews(r, m)
	msg := l.T(msgMediaDeleteBody)
	if len(usage) > 0 {
		var names []string
		for i, u := range usage {
			if i == 3 {
				names = append(names, "…")
				break
			}
			names = append(names, u.Name)
		}
		msg = l.Plural(msgMediaDeleteUsed, len(usage), i18n.A("names", strings.Join(names, ", "))) + " " + msg
	}
	name := m.OriginalFilename
	if name == "" {
		name = m.Filename
	}
	a.renderConfirm(w, r, confirmData{Title: l.T(msgMediaDeleteTitle, i18n.A("name", name)), Message: msg, Post: a.adminPath + "/media/" + m.ID.String() + "/delete", Label: l.T(msgMediaDeleteFile), Back: a.adminPath + "/media/" + m.ID.String(), Danger: true})
}

// mediaAuditName is the file's original name (empty for a nil file).
func mediaAuditName(m *media.Media) string {
	if m == nil {
		return ""
	}
	return m.OriginalFilename
}

func (a *Admin) handleMediaDelete(w http.ResponseWriter, r *http.Request) {
	m, ok := a.loadMedia(w, r)
	if !ok {
		return
	}
	if !a.canMedia(r.Context(), authz.ActionMediaDelete, m) {
		a.forbidden(w, r)
		return
	}
	if err := a.deps.Content.Media.Delete(r.Context(), m.ID); err != nil {
		a.serverErrorT(w, r, msgMediaFileDeleteFail, err)
		return
	}
	a.audit(r, AuditMediaDeleted, m.ID.String(), map[string]any{"name": mediaAuditName(m)})
	a.SetFlash(w, r, "success", a.T(r, msgMediaFileDeleted))
	Redirect(w, r, a.adminPath+"/media")
}

// mediaInUse counts how many of the files are used somewhere. A file that cannot be read or
// checked is skipped: the warning is advice and must not block the confirm page.
func (a *Admin) mediaInUse(r *http.Request, ms MediaStore, ids []string) int {
	used := 0
	for _, raw := range ids {
		id, err := uuid.Parse(raw)
		if err != nil {
			continue
		}
		m, err := ms.Get(r.Context(), id)
		if err != nil {
			continue
		}
		if us, err := ms.Usage(r.Context(), m); err == nil && len(us) > 0 {
			used++
		}
	}
	return used
}

// mediaAllowed reports whether the signed-in user may perform act on the file id. A file that cannot be
// read is left to the caller's own error path.
func (a *Admin) mediaAllowed(r *http.Request, ms MediaStore, id uuid.UUID, act authz.Action) bool {
	m, err := ms.Get(r.Context(), id)
	return err != nil || a.canMedia(r.Context(), act, m)
}

// skippedMediaNote is the sentence appended to a bulk result when files were left alone.
func skippedMediaNote(l i18n.Localizer, n int) string {
	if n == 0 {
		return ""
	}
	return " " + l.Plural(msgMediaSkippedNote, n)
}

// bulkMove puts the ticked files in one folder: the typed new name, else the chosen one.
func (a *Admin) bulkMove(w http.ResponseWriter, r *http.Request, ms MediaStore, ids []string, back string) {
	l := a.requestLocalizer(r)
	want, ok := chosenFolder(r)
	if !ok {
		a.SetFlash(w, r, "error", l.T(msgMediaChooseFolderOrNew))
		Redirect(w, r, back)
		return
	}
	// The service checks the name; a stored legacy folder is accepted as it is.
	folder := want
	makePublic := r.PostFormValue("make_public") == "1"
	done, failed, skipped := 0, 0, 0
	var needConfirm []string // private files that would become public
	for _, raw := range ids {
		id, err := uuid.Parse(raw)
		if err == nil {
			if !a.mediaAllowed(r, ms, id, authz.ActionMediaUpdate) {
				skipped++
				continue
			}
			var m *media.Media
			if m, err = ms.Update(r.Context(), id, &media.UpdateMediaInput{Folder: &want, MakePublic: makePublic}); err == nil && m != nil {
				folder = m.Folder
			}
		}
		if errors.Is(err, media.ErrMakePublicRequired) {
			needConfirm = append(needConfirm, raw)
			continue
		}
		if errors.Is(err, media.ErrInvalidFolder) {
			a.SetFlash(w, r, "error", l.T(msgMediaFolderInvalid))
			Redirect(w, r, back)
			return
		}
		if err != nil {
			failed++
			continue
		}
		done++
	}
	if done > 0 {
		a.audit(r, "media.move", "media", map[string]any{"count": done, "folder": folder})
	}
	if len(needConfirm) > 0 {
		a.renderMakePublicConfirm(w, r, len(needConfirm), want, back, needConfirm, nil, done, skipped, failed)
		return
	}
	msg := l.Plural(msgMediaMovedTo, done, i18n.A("folder", folderLabel(l, folder)))
	msg += skippedMediaNote(l, skipped)
	if failed > 0 {
		msg += " " + l.Plural(msgMediaMoveFailed, failed)
		a.SetFlash(w, r, "error", msg)
	} else if skipped > 0 && done == 0 {
		a.SetFlash(w, r, "error", msg)
	} else {
		a.SetFlash(w, r, "success", msg)
	}
	Redirect(w, r, back)
}

// renderMakePublicConfirm is the step before private files move to a public
// folder: how many become public. Posting it again carries make_public=1, the
// owner's yes; the files stay private until then. keep names the posted form
// fields (besides the folder) the confirmed request needs; the page posts to
// the bulk route for several files, to the file's own page for one.
func (a *Admin) renderMakePublicConfirm(w http.ResponseWriter, r *http.Request, n int, folder, back string, ids, keep []string, moved, skipped, failed int) {
	l := a.requestLocalizer(r)
	post, hidden := a.adminPath+"/media/bulk", []hiddenField{{"action", "move"}, {"back", back}}
	for _, id := range ids {
		hidden = append(hidden, hiddenField{"id", id})
	}
	if len(keep) > 0 { // the detail form
		post = back
		hidden = nil
	}
	hidden = append(hidden, hiddenField{"make_public", "1"})
	for _, f := range append([]string{"folder", "new_folder"}, keep...) {
		for _, v := range r.PostForm[f] {
			hidden = append(hidden, hiddenField{f, v})
		}
	}
	msg := l.Plural(msgMediaMakePublicBody, n, i18n.A("folder", folderLabel(l, folder)))
	if moved > 0 {
		msg = l.Plural(msgMediaMovedCount, moved) + " " + msg
	}
	msg += skippedMediaNote(l, skipped)
	if failed > 0 {
		msg += " " + l.Plural(msgMediaMoveFailed, failed)
	}
	a.renderConfirm(w, r, confirmData{
		Title: l.Plural(msgMediaMakePublicTitle, n), Message: msg,
		Post: post, Danger: true, Label: l.T(msgMediaMakePublicMove), Back: back, Hidden: hidden,
	})
}

// handleMediaBulk deletes or moves the ticked files. The first request answers a
// confirmation page; the confirmed one deletes.
func (a *Admin) handleMediaBulk(w http.ResponseWriter, r *http.Request) {
	ms := a.deps.Content.Media
	if ms == nil {
		a.unavailableT(w, r, msgMediaUnavailable)
		return
	}
	l := a.requestLocalizer(r)
	_ = r.ParseForm()
	back := backTo(r, a.adminPath+"/media", a.adminPath+"/media")
	ids := r.PostForm["id"]
	switch {
	case len(ids) == 0:
		a.SetFlash(w, r, "error", l.T(msgMediaSelectOne))
		Redirect(w, r, back)
		return
	case len(ids) > 100:
		a.SetFlash(w, r, "error", l.Plural(msgMediaSelectMax, 100))
		Redirect(w, r, back)
		return
	case r.PostFormValue("action") == "move":
		a.bulkMove(w, r, ms, ids, back)
		return
	case r.PostFormValue("action") != "delete":
		a.SetFlash(w, r, "error", l.T(msgMediaChooseAction))
		Redirect(w, r, back)
		return
	}
	if r.PostFormValue("confirmed") != "1" {
		hidden := []hiddenField{{"action", "delete"}, {"confirmed", "1"}, {"back", back}}
		for _, id := range ids {
			hidden = append(hidden, hiddenField{"id", id})
		}
		msg := l.T(msgMediaBulkDeleteBody)
		if used := a.mediaInUse(r, ms, ids); used > 0 {
			msg = l.Plural(msgMediaBulkDeleteUsed, used) + " " + msg
		}
		a.renderConfirm(w, r, confirmData{
			Title: l.Plural(msgMediaBulkDeleteTitle, len(ids)), Message: msg,
			Post: a.adminPath + "/media/bulk", Label: l.T(msgMediaDeleteFiles), Back: back, Danger: true, Hidden: hidden,
		})
		return
	}
	done, failed, skipped := 0, 0, 0
	for _, raw := range ids {
		id, err := uuid.Parse(raw)
		var m *media.Media
		if err == nil {
			// The name is only for the audit row; a failed read leaves it empty.
			m, _ = ms.Get(r.Context(), id)
			if m != nil && !a.canMedia(r.Context(), authz.ActionMediaDelete, m) {
				skipped++
				continue
			}
			err = ms.Delete(r.Context(), id)
		}
		if err != nil {
			failed++
			continue
		}
		a.audit(r, AuditMediaDeleted, id.String(), map[string]any{"name": mediaAuditName(m)})
		done++
	}
	msg := l.Plural(msgMediaDeleted, done)
	msg += skippedMediaNote(l, skipped)
	if failed > 0 {
		msg += " " + l.Plural(msgMediaDeleteFailed, failed)
		a.SetFlash(w, r, "error", msg)
	} else if skipped > 0 {
		a.SetFlash(w, r, "error", msg)
	} else {
		a.SetFlash(w, r, "success", msg)
	}
	Redirect(w, r, back)
}

type pickerData struct {
	Type       string // "image" (default), "document" or "audio"
	Q          string
	Folders    []ui.Option // All folders, Uncategorised and each folder; the active one is selected
	HasFolders bool
	Tiles      []mediaTileView
	Prev, Next string
	Total      int
	MaxMB      int
	MaxAVMB    int
	Page       int
	Pages      int
}

// pickerType is what the picker lists: images, or PDF documents or audio files
// when a field asks for them with ?type=document or ?type=audio.
func pickerType(r *http.Request) string {
	switch t := r.URL.Query().Get("type"); t {
	case "document", "audio":
		return t
	}
	return "image"
}

func (a *Admin) handleMediaPicker(w http.ResponseWriter, r *http.Request) {
	if a.deps.Content.Media == nil {
		a.unavailableT(w, r, msgMediaUnavailable)
		return
	}
	a.renderPicker(w, r, strings.TrimSpace(r.URL.Query().Get("q")), folderParam(r), pageParam(r))
}

// renderPicker is the contents of the media picker dialog: images (or PDFs for
// type=document) matching q in folder ("" for every folder), one page at a time. Image fields open it (schemaform's data-hm-media-picker).
// fresh are the IDs of the files this request just uploaded: their tiles carry
// data-hm-picker-new, so the dialog can choose a single new file at once.
func (a *Admin) renderPicker(w http.ResponseWriter, r *http.Request, q, folder string, page int, fresh ...string) {
	ms := a.deps.Content.Media
	l := a.requestLocalizer(r)
	typ := pickerType(r)
	res, err := ms.List(r.Context(), typeFilter(typ, q, folder), pickerPerPage, (page-1)*pickerPerPage)
	if err != nil {
		a.serverErrorT(w, r, msgMediaLoadFail, err)
		return
	}
	named, _, _ := a.mediaFolders(r.Context(), ms)
	named = slices.DeleteFunc(named, func(f media.FolderCount) bool { return f.Private }) // private folders are not offered
	lim := ms.Limits(r.Context())
	avMB, _ := avLimits(lim)
	d := pickerData{MaxAVMB: avMB, Type: typ, Q: q, Folders: folderOptions(l, named, folder, l.T(msgMediaAllFolders)), HasFolders: len(named) > 0, Total: res.Total, MaxMB: lim.MaxSizeMB, Page: page, Pages: max((res.Total+pickerPerPage-1)/pickerPerPage, 1)}
	for _, m := range res.Items {
		name := m.OriginalFilename
		if name == "" {
			name = m.Filename
		}
		t := mediaTileView{ID: m.ID.String(), URL: mediaURL(m), Thumb: a.mediaThumb(m), Filename: name, Meta: mediaMeta(m), Size: m.FileSize, Mime: m.MimeType}
		t.New = slices.Contains(fresh, t.ID)
		if m.AltText != nil {
			t.Alt = *m.AltText
		}
		if t.Thumb == "" && !m.IsImage() {
			t.Ext = mediaExt(m) // a file without a preview shows its type
		}
		d.Tiles = append(d.Tiles, t)
	}
	link := func(p int) string {
		nq := url.Values{"page": {strconv.Itoa(p)}}
		if q != "" {
			nq.Set("q", q)
		}
		if typ != "image" {
			nq.Set("type", typ)
		}
		if folder != "" {
			nq.Set("folder", folderParamValue(folder))
		}
		return a.adminPath + "/media/picker?" + nq.Encode()
	}
	if page > 1 {
		d.Prev = link(page - 1)
	}
	if page*pickerPerPage < res.Total {
		d.Next = link(page + 1)
	}
	title := msgMediaPickerImage
	switch typ {
	case "document":
		title = msgMediaPickerDoc
	case "audio":
		title = msgMediaPickerAudio
	}
	v := a.newViewT(w, r, title)
	v.Data = d
	a.Render(w, r, http.StatusOK, "media/picker", v)
}
