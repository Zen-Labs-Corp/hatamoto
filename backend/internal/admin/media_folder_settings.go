package admin

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/media"
)

const (
	// folderMoveBudget is how long one folder flip may spend moving files.
	folderMoveBudget = 5 * time.Minute
	// folderUsageShown is how many pages the confirm step lists.
	folderUsageShown = 20
	folderUsageScan  = 200
)

// Admin text of the folder settings page and its confirm step.
var (
	msgMediaFoldersLoadFail      = i18n.AM("admin.media.folders_load_fail", "The folders could not be loaded.")
	msgMediaFolderNotFound       = i18n.AM("admin.media.folder_not_found", "Folder not found")
	msgMediaFolderNotFoundBody   = i18n.AM("admin.media.folder_not_found_body", "That folder does not exist or was deleted.")
	msgMediaPrivateHelp          = i18n.AM("admin.media.private_help", "Files in this folder are never public: no /media/ address, not in pickers, sitemaps or exports. Only plugins allowed to share private files can send links to them.")
	msgMediaFolderTitle          = i18n.AM("admin.media.folder_title", "Folder: {name}")
	msgMediaSettings             = i18n.AM("admin.media.settings", "Settings")
	msgMediaNothingChanged       = i18n.AM("admin.media.nothing_changed", "Nothing changed.")
	msgMediaFolderNowPublic      = i18n.AP("admin.media.folder_now_public", "Folder is now public. Moved {n} files.", "one", "Folder is now public. Moved {n} file.")
	msgMediaFolderNowPrivate     = i18n.AP("admin.media.folder_now_private", "Folder is now private. Moved {n} files.", "one", "Folder is now private. Moved {n} file.")
	msgMediaFolderPrivateTitle   = i18n.AM("admin.media.folder_private_title", "Make this folder private?")
	msgMediaFolderPublicTitle    = i18n.AM("admin.media.folder_public_title", "Make this folder public?")
	msgMediaFolderConfirmPrivate = i18n.AP("admin.media.folder_confirm_private",
		"{n} files move to private storage. Their current addresses stop working (404).",
		"one", "{n} file moves to private storage. Its current address stops working (404).")
	msgMediaFolderConfirmPublic = i18n.AP("admin.media.folder_confirm_public", "{n} files get public addresses.", "one", "{n} file gets a public address.")
)

type folderSettingsData struct {
	Help       string
	Name       string // the folder as the URL carries it
	Label      string
	Private    bool
	Files      int
	Unavail    string // why private folders cannot be used ("" when they can)
	Error      string
	Remaining  int // files a flip could not move
	Back       string
	Confirm    bool // render the confirm step
	TurnOn     bool
	Usage      []usageView
	UsageMore  int
	UsageErr   bool
	Post       string
	ConfirmMsg string
	Title      string
	Hidden     []hiddenField // what the confirm and re-post forms send
}

// folderState finds the folder named by the request among the library's folders.
func (a *Admin) folderState(w http.ResponseWriter, r *http.Request, raw string) (folderSettingsData, bool) {
	ms := a.deps.Content.Media
	back := a.adminPath + "/media"
	if ms == nil {
		a.unavailableT(w, r, msgMediaUnavailable)
		return folderSettingsData{}, false
	}
	l := a.requestLocalizer(r)
	folder := strings.TrimSpace(raw)
	if f, err := media.NormalizeFolder(folder); err == nil {
		folder = f
	}
	if folder != "" && folder != media.RootFolder {
		all, err := ms.Folders(r.Context())
		if err != nil {
			a.serverErrorT(w, r, msgMediaFoldersLoadFail, err)
			return folderSettingsData{}, false
		}
		for _, f := range all {
			if strings.EqualFold(f.Name, folder) {
				d := folderSettingsData{Name: folderParamValue(f.Name), Label: folderLabel(l, f.Name), Private: f.Private, Files: f.Count, Back: back + "?folder=" + url.QueryEscape(folderParamValue(f.Name))}
				d.Post, d.Help = a.adminPath+"/media/folder", l.T(msgMediaPrivateHelp)
				if err := ms.PrivateAvailable(); err != nil {
					d.Unavail = sentence(err.Error())
				}
				return d, true
			}
		}
	}
	a.errorBackT(w, r, http.StatusNotFound, msgMediaFolderNotFound, msgMediaFolderNotFoundBody, back, msgMediaBackLibrary)
	return folderSettingsData{}, false
}

func (a *Admin) renderFolderSettings(w http.ResponseWriter, r *http.Request, status int, d folderSettingsData) {
	v := a.newViewT(w, r, msgMediaFolderTitle, i18n.A("name", d.Label))
	v.Data = d
	v.Crumbs = []Crumb{{Label: v.T(msgMediaTitle), Href: a.adminPath + "/media"}, {Label: d.Label, Href: d.Back}, {Label: v.T(msgMediaSettings)}}
	if d.Confirm {
		v.Width = "narrow"
	}
	a.Render(w, r, status, "media/folder", v)
}

func (a *Admin) handleMediaFolder(w http.ResponseWriter, r *http.Request) {
	d, ok := a.folderState(w, r, r.URL.Query().Get("name"))
	if !ok {
		return
	}
	a.renderFolderSettings(w, r, http.StatusOK, d)
}

func (a *Admin) handleMediaFolderSave(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	d, ok := a.folderState(w, r, r.PostFormValue("name"))
	if !ok {
		return
	}
	ms := a.deps.Content.Media
	want := r.PostFormValue("private") == "on"
	if want && d.Unavail != "" && !d.Private {
		d.Error = d.Unavail
		a.renderFolderSettings(w, r, http.StatusUnprocessableEntity, d)
		return
	}
	confirmed := r.PostFormValue("confirmed") == "1"
	if want == d.Private && !confirmed {
		a.SetFlash(w, r, "info", a.T(r, msgMediaNothingChanged))
		http.Redirect(w, r, d.Post+"?name="+url.QueryEscape(d.Name), http.StatusSeeOther)
		return
	}
	if d.Files > 0 && !confirmed {
		a.renderFolderConfirm(w, r, d, want)
		return
	}
	// A big folder takes a while: the move outlives the usual write deadline.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	res, err := ms.SetFolderPrivate(r.Context(), d.Name, want, actorID(r), folderMoveBudget)
	if err != nil {
		d.Error = sentence(err.Error())
		a.renderFolderSettings(w, r, http.StatusUnprocessableEntity, d)
		return
	}
	action := "media.folder.public"
	if want {
		action = "media.folder.private"
	}
	a.audit(r, action, "media", map[string]any{"folder": d.Name, "moved": res.Moved, "failed": res.Failed})
	if left := res.Failed + res.Remaining; left > 0 {
		d.Private, d.Remaining = want, left
		d.Hidden = flipFields(d.Name, want)
		a.renderFolderSettings(w, r, http.StatusOK, d)
		return
	}
	l := a.requestLocalizer(r)
	msg := l.Plural(msgMediaFolderNowPublic, res.Moved)
	if want {
		msg = l.Plural(msgMediaFolderNowPrivate, res.Moved)
	}
	a.SetFlash(w, r, "success", msg)
	http.Redirect(w, r, d.Post+"?name="+url.QueryEscape(d.Name), http.StatusSeeOther)
}

// renderFolderConfirm is the step before files move: how many, and which pages use them.
func (a *Admin) renderFolderConfirm(w http.ResponseWriter, r *http.Request, d folderSettingsData, turnOn bool) {
	l := a.requestLocalizer(r)
	d.Confirm, d.TurnOn = true, turnOn
	d.Hidden = flipFields(d.Name, turnOn)
	if turnOn {
		d.Title = l.T(msgMediaFolderPrivateTitle)
		d.ConfirmMsg = folderConfirmMsg(l, d.Files, true)
		us, _, err := a.deps.Content.Media.FolderUsage(r.Context(), d.Name, folderUsageScan)
		if err != nil {
			a.logger().Error("folder usage failed", "err", err)
			d.UsageErr = true
		}
		for _, u := range us {
			if len(d.Usage) == folderUsageShown {
				d.UsageMore = len(us) - folderUsageShown
				break
			}
			d.Usage = append(d.Usage, a.usageView(l, u))
		}
	} else {
		d.Title = l.T(msgMediaFolderPublicTitle)
		d.ConfirmMsg = folderConfirmMsg(l, d.Files, false)
	}
	a.renderFolderSettings(w, r, http.StatusOK, d)
}

// folderConfirmMsg is the confirm-step sentence, agreeing with the file count.
func folderConfirmMsg(l i18n.Localizer, files int, turnOn bool) string {
	if turnOn {
		return l.Plural(msgMediaFolderConfirmPrivate, files)
	}
	return l.Plural(msgMediaFolderConfirmPublic, files)
}

// flipFields are the fields of a confirmed flip.
func flipFields(name string, on bool) []hiddenField {
	private := "off"
	if on {
		private = "on"
	}
	return []hiddenField{{"name", name}, {"private", private}, {"confirmed", "1"}}
}
