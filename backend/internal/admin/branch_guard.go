package admin

import (
	"net/http"
	"strings"
)

// branchItemField is the form field that carries the item token of the object being saved.
const branchItemField = "hm_branch_item"

// branchWritable lists the non-read routes that may run on a branch (the pattern without the admin path). It is
// default deny: every handler here writes only through the entity, term, media, menu and redirect stores, which
// divert to the branch, or writes nothing live.
var branchWritable = map[string]bool{
	"POST /entities":        true,
	"POST /entities/drafts": true,
	"POST /entities/{id}":   true,

	"POST /entities/{id}/edit":          true,
	"POST /entities/{id}/edit/autosave": true,
	"POST /entities/{id}/builder/save":  true,
	"POST /entities/{id}/status":        true,
	"POST /entities/{id}/delete":        true,
	"POST /entities/{id}/seo":           true,

	// Read-only helpers of the editors: they preview, analyse or keep a recovery copy.
	"POST /entities/{id}/analyze":                  true,
	"POST /entities/{id}/edit/analyze":             true,
	"POST /entities/{id}/builder/analyze":          true,
	"POST /entities/{id}/builder/preview":          true,
	"POST /entities/{id}/builder/stage":            true,
	"POST /entities/{id}/edit/preview":             true,
	"POST /entities/{id}/edit/render":              true,
	"POST /entities/{id}/edit/links/suggest":       true,
	"POST /entities/{id}/builder/recovery":         true,
	"POST /entities/{id}/builder/recovery/discard": true,
	"POST /entities/{id}/edit/recovery":            true,
	"POST /entities/{id}/edit/recovery/discard":    true,

	"POST /settings/taxonomies/terms":             true,
	"POST /settings/taxonomies/terms/{id}":        true,
	"POST /settings/taxonomies/terms/{id}/delete": true,
	"POST /settings/taxonomies/terms/{id}/seo":    true,

	"POST /theme/menus":             true,
	"POST /theme/menus/preview":     true,
	"POST /theme/menus/{id}":        true,
	"POST /theme/menus/{id}/delete": true,

	"POST /settings/redirects":             true,
	"POST /settings/redirects/{id}/edit":   true,
	"POST /settings/redirects/{id}/delete": true,

	"POST /media/upload": true,
	"POST /media/{id}":   true,

	// The Identity form stages name, tagline, logo and favicon as site_settings items; the handler refuses the rest.
	"POST /settings/general/identity": true,

	// The Colours and fonts form stages each changed colour, font and corner as a site_settings item.
	"POST /theme/colours": true,

	// The active theme's settings form stages each changed top-level key as a theme_settings item.
	"POST /theme/themes/{name}/settings": true,

	// The theme strings form stages each changed text of the active theme as a site_settings item.
	"POST /theme/strings": true,

	"POST /branches":                   true,
	"POST /branches/switch":            true,
	"POST /branches/{id}/preview-link": true, // writes a preview link row, no content

	// Keep branch and Take live change only the branch's own item, never live.
	"POST /branches/{id}/items/{item}/keep":      true,
	"POST /branches/{id}/items/{item}/take-live": true,

	// Merging, reviewing, undoing and discarding act on the branch itself through the branch store.
	"POST /branches/{id}/merge":            true,
	"POST /branches/{id}/undo":             true,
	"POST /branches/{id}/discard":          true,
	"POST /branches/{id}/review":           true,
	"POST /branches/{id}/review/approve":   true,
	"POST /branches/{id}/review/send-back": true,
	"POST /branches/{id}/review/withdraw":  true,
}

// liveOnlyPrefixes are the screens that show "Switch to Live to change this." on a branch. It is display only:
// the allow-list refuses the writes.
var liveOnlyPrefixes = []string{"/plugins", "/forms", "/comments", "/theme/", "/settings/"}

// branchSettingsScreens are the screens under a live-only prefix that a branch can still change.
var branchSettingsScreens = []string{"/theme/menus", "/theme/colours", "/theme/strings", "/settings/general", "/settings/taxonomies", "/settings/redirects"}

// liveOnly reports whether the admin screen at path (without the admin prefix) is live-only on a branch.
func liveOnly(path string) bool {
	for _, p := range branchSettingsScreens {
		if path == p || strings.HasPrefix(path, p+"/") {
			return false
		}
	}
	if rest, ok := strings.CutPrefix(path, "/theme/themes/"); ok {
		if name, tail, _ := strings.Cut(rest, "/"); name != "" && (tail == "settings" || strings.HasPrefix(tail, "settings/")) {
			return false
		}
	}
	for _, p := range liveOnlyPrefixes {
		if path == p || strings.HasPrefix(path, strings.TrimSuffix(p, "/")+"/") {
			return true
		}
	}
	return false
}

// branchGuard refuses, while the session works on a branch, every non-read request that is not in branchWritable,
// and hands the item token of an allowed form post to the branch decorators.
func (a *Admin) branchGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		if st := branchLost(r.Context()); st != 0 && r.Pattern != "POST "+a.adminPath+"/branches/switch" {
			msg, title := msgBranchLost, msgBranchLostTitle
			if st == http.StatusServiceUnavailable {
				msg = msgBranchLookup
			}
			if fetchMode(r) {
				a.writeJSON(w, st, map[string]string{"code": "conflict", "error": a.T(r, msg)})
				return
			}
			a.Error(w, r, st, a.T(r, title), a.T(r, msg))
			return
		}
		br := branchFrom(r.Context())
		if br == nil {
			next.ServeHTTP(w, r)
			return
		}
		pattern := strings.TrimPrefix(r.Pattern, r.Method+" "+a.adminPath)
		if !branchWritable[r.Method+" "+pattern] {
			if a.fetchError(w, r, http.StatusConflict, a.T(r, msgBranchLiveOnly)) {
				return
			}
			a.errorT(w, r, http.StatusConflict, msgBranchLiveOnlyTitle, msgBranchLiveOnly)
			return
		}
		if strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") {
			if v := r.PostFormValue(branchItemField); v != "" || r.PostForm.Has(branchItemField) {
				br.setPosted(v)
			}
		}
		next.ServeHTTP(w, r)
	})
}
