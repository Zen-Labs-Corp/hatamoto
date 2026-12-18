package wpimport

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
)

// postsPageLive asks the old site which page shows the blog, for an import from
// an export file. A WXR carries no options, so without page_for_posts the posts
// page was imported as an empty page and the blog kept its default address.
// The REST import reads it from the settings or the index; this reads the
// public REST index the same way, which needs no password.
//
// The answer is used only when the export holds that page and the live page has
// the same slug: an export of a staging copy can number its pages differently.
// Nothing changes when the old site does not answer.
func (r *Runner) postsPageLive(ctx context.Context) {
	if !r.dump.RawBodies || r.dump.Site.PostsPageID != 0 || r.client == nil {
		return
	}
	c, err := NewClient(ClientOptions{URL: r.client.Base.String(), AllowPrivate: r.opts.AllowPrivate,
		MaxRetries: 1, Timeout: designLiveTimeout, MaxTotalBytes: 1 << 20})
	if err != nil {
		return
	}
	var idx struct {
		ShowOnFront string `json:"show_on_front"`
		PageOnFront int    `json:"page_on_front"`
		PageForPost int    `json:"page_for_posts"`
	}
	if _, err := c.JSON(ctx, "/", nil, &idx); err != nil || idx.ShowOnFront != "page" || idx.PageForPost == 0 {
		return
	}
	posts := r.publishedPage(idx.PageForPost)
	if posts == nil {
		return
	}
	var live struct {
		Slug string `json:"slug"`
	}
	q := url.Values{"_fields": {"slug"}}
	if _, err := c.JSON(ctx, "/wp/v2/pages/"+strconv.Itoa(idx.PageForPost), q, &live); err != nil || decodeSlug(live.Slug) != decodeSlug(posts.Slug) {
		return
	}
	r.dump.Site.PostsPageID = idx.PageForPost
	if r.dump.Site.ShowOnFront == "" && r.publishedPage(idx.PageOnFront) != nil {
		r.dump.Site.ShowOnFront, r.dump.Site.FrontPageID = "page", idx.PageOnFront
	}
	r.say("settings", "the old site shows its posts on %q, which becomes the blog", posts.Title)
}

// publishedPage returns the published page of the export with that id.
func (r *Runner) publishedPage(id int) *Item {
	if id == 0 {
		return nil
	}
	want := fmt.Sprint(id)
	for i := range r.dump.Items {
		if it := &r.dump.Items[i]; it.ID == want && it.Type == "page" && it.Status == wpPublish {
			return it
		}
	}
	return nil
}
