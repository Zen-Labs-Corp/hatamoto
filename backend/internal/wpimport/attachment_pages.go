package wpimport

import (
	"context"
	"net/url"
)

// WordPress gives every library file an attachment page (/gallery-chain/, or
// /?attachment_id=40 with plain permalinks). A classic [gallery] links each
// image to it by default, and so does an image block set to "Link to
// attachment page". Those pages are not imported, so the links ended on "page
// not found". WordPress 6.4 and later answers an attachment page with its file,
// and the import does the same: the link points at the imported file, and the
// old page address gets a redirect to it.

// attachTarget is the imported file an attachment page now leads to.
type attachTarget struct {
	file  string // public URL of the imported file
	title string // title of the attachment, for the redirect's error line
}

// attachmentPages maps the normalised path of each file's attachment page to
// the file's source id. A page address with a query (plain permalinks) is
// found by its attachment_id instead.
func attachmentPages(ms []Media) map[string]string {
	out := map[string]string{}
	for _, m := range ms {
		u, err := url.Parse(m.Link)
		if m.Link == "" || err != nil || u.RawQuery != "" {
			continue
		}
		if p := normPath(u.Path); p != "/" {
			out[p] = m.ID
		}
	}
	return out
}

// attachmentFile is the Rewriter's Attachment lookup: the imported file of the
// attachment page a link points at. Each page path it resolves is kept for
// importRedirects.
func (r *Runner) attachmentFile(ctx context.Context) func(p string, q url.Values) (string, bool) {
	resolve := r.resolveMedia(ctx)
	return func(p string, q url.Values) (string, bool) {
		id, page := q.Get("attachment_id"), ""
		if id == "" {
			if len(q) > 0 {
				return "", false
			}
			page = normPath(p)
			id = r.attachPages[page]
		}
		m, ok := r.mediaByID[id]
		if !ok || m.URL == "" {
			return "", false
		}
		u, err := url.Parse(m.URL)
		if err != nil {
			return "", false
		}
		file, ok := resolve(u)
		if !ok {
			return "", false
		}
		if page != "" {
			if r.attachLinked == nil {
				r.attachLinked = map[string]attachTarget{}
			}
			r.attachLinked[page] = attachTarget{file: file, title: m.Title}
		}
		return file, true
	}
}
