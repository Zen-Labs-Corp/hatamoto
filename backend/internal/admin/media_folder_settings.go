package admin

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"hatamoto.dev/core/internal/media"
)

const (
	// folderMoveBudget is how long one folder flip may spend moving files.
	folderMoveBudget = 5 * time.Minute
	// folderUsageShown is how many pages the confirm step lists.
	folderUsageShown = 20
	folderUsageScan  = 200

	folderPrivateHelp = "Files in this folder are never public: no /media/ address, not in pickers, sitemaps or exports. Only plugins allowed to share private files can send links to them."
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
		a.unavailable(w, r, "Media")
		return folderSettingsData{}, false
	}
	folder := strings.TrimSpace(raw)
	if f, err := media.NormalizeFolder(folder); err == nil {
		folder = f
	}
	if folder != "" && folder != media.RootFolder {
		all, err := ms.Folders(r.Context())
		if err != nil {
			a.serverError(w, r, "The folders could not be loaded", err)
			return folderSettingsData{}, false
		}
		for _, f := range all {
			if strings.EqualFold(f.Name, folder) {
				d := folderSettingsData{Name: folderParamValue(f.Name), Label: folderLabel(a.requestLocalizer(r), f.Name), Private: f.Private, Files: f.Count, Back: back + "?folder=" + url.QueryEscape(folderParamValue(f.Name))}
				d.Post, d.Help = a.adminPath+"/media/folder", folderPrivateHelp
				if err := ms.PrivateAvailable(); err != nil {
					d.Unavail = sentence(err.Error())
				}
				return d, true
			}
		}
	}
	a.notFound(w, r, "Folder", back, "Back to the library")
	return folderSettingsData{}, false
}

func (a *Admin) renderFolderSettings(w http.ResponseWriter, r *http.Request, status int, d folderSettingsData) {
	v := a.NewView(w, r, "Folder: "+d.Label)
	v.Data = d
	v.Crumbs = []Crumb{{Label: "Media", Href: a.adminPath + "/media"}, {Label: d.Label, Href: d.Back}, {Label: "Settings"}}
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
		a.SetFlash(w, r, "info", "Nothing changed.")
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
	msg := fmt.Sprintf("Folder is now public. Moved %d %s.", res.Moved, plural(res.Moved, "file", "files"))
	if want {
		msg = fmt.Sprintf("Folder is now private. Moved %d %s.", res.Moved, plural(res.Moved, "file", "files"))
	}
	a.SetFlash(w, r, "success", msg)
	http.Redirect(w, r, d.Post+"?name="+url.QueryEscape(d.Name), http.StatusSeeOther)
}

// renderFolderConfirm is the step before files move: how many, and which pages use them.
func (a *Admin) renderFolderConfirm(w http.ResponseWriter, r *http.Request, d folderSettingsData, turnOn bool) {
	d.Confirm, d.TurnOn = true, turnOn
	d.Hidden = flipFields(d.Name, turnOn)
	if turnOn {
		d.Title = "Make this folder private?"
		d.ConfirmMsg = folderConfirmMsg(d.Files, true)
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
			d.Usage = append(d.Usage, a.usageView(a.requestLocalizer(r), u))
		}
	} else {
		d.Title = "Make this folder public?"
		d.ConfirmMsg = folderConfirmMsg(d.Files, false)
	}
	a.renderFolderSettings(w, r, http.StatusOK, d)
}

// folderConfirmMsg is the confirm-step sentence, agreeing with the file count.
func folderConfirmMsg(files int, turnOn bool) string {
	n := fmt.Sprintf("%d %s", files, plural(files, "file", "files"))
	switch {
	case turnOn && files == 1:
		return n + " moves to private storage. Its current address stops working (404)."
	case turnOn:
		return n + " move to private storage. Their current addresses stop working (404)."
	case files == 1:
		return n + " gets a public address."
	}
	return n + " get public addresses."
}

// flipFields are the fields of a confirmed flip.
func flipFields(name string, on bool) []hiddenField {
	private := "off"
	if on {
		private = "on"
	}
	return []hiddenField{{"name", name}, {"private", private}, {"confirmed", "1"}}
}
