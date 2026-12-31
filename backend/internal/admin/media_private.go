package admin

import (
	"net/http"
	"net/url"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/media"
)

var msgMediaFileOpenFail = i18n.AM("admin.media.file_open_fail", "The file could not be opened.")

// privateFileURL is where the admin opens or downloads a private file: the file
// route, which answers a navigation with a short-lived link. There is no second
// serving path.
func (a *Admin) privateFileURL(m *media.Media, size string, download bool) string {
	q := url.Values{"size": {size}}
	if download {
		q.Set("download", "1")
	}
	return a.adminPath + "/media/" + m.ID.String() + "/file?" + q.Encode()
}

// privateEmbedURL is a short-lived signed address of a private file for an
// <img src>. A browser asks for an image without the admin's navigation or
// token headers, so the file route cannot serve it: the page embeds the signed
// link itself. "" when links cannot be signed.
func (a *Admin) privateEmbedURL(m *media.Media, size string) string {
	link := a.deps.Content.PrivateMediaLink
	if link == nil {
		return ""
	}
	u, err := link(m.ID, size, false)
	if err != nil {
		a.logger().Error("private media link failed", "err", err)
		return ""
	}
	return u
}

// handleMediaFile sends the signed-in reader to the bytes of a file: a private
// file goes to a short-lived /-/pm/ link, a public one to its public address.
func (a *Admin) handleMediaFile(w http.ResponseWriter, r *http.Request) {
	m, ok := a.loadMedia(w, r)
	if !ok {
		return
	}
	if !a.canMedia(r.Context(), authz.ActionMediaRead, m) {
		a.forbidden(w, r)
		return
	}
	size := r.URL.Query().Get("size")
	switch {
	case !m.IsImage(), size != "thumbnail" && size != "medium" && size != "large":
		size = "original"
	}
	download := r.URL.Query().Get("download") == "1"
	to := ""
	if m.Private {
		link := a.deps.Content.PrivateMediaLink
		if link == nil {
			a.errorBackT(w, r, http.StatusNotFound, msgMediaFileNotFound, msgMediaFileNotFoundBody, a.adminPath+"/media", msgMediaBackLibrary)
			return
		}
		var err error
		if to, err = link(m.ID, size, download); err != nil {
			a.serverErrorT(w, r, msgMediaFileOpenFail, err)
			return
		}
	} else if to = publicFileURL(m, size); to == "" {
		a.errorBackT(w, r, http.StatusNotFound, msgMediaFileNotFound, msgMediaFileNotFoundBody, a.adminPath+"/media", msgMediaBackLibrary)
		return
	}
	http.Redirect(w, r, to, http.StatusFound)
}

// publicFileURL is the public address of the requested size, falling back to the file.
func publicFileURL(m *media.Media, size string) string {
	for _, v := range m.Variants {
		if v.Size == size && v.Format == "" {
			return v.URL
		}
	}
	return mediaURL(m)
}
