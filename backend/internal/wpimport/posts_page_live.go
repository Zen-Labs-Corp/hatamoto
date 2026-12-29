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
//
// The index also names the time zone, which a WXR does not carry either.
func (r *Runner) postsPageLive(ctx context.Context) {
	if !r.dump.RawBodies || r.client == nil {
		return
	}
	c, err := NewClient(ClientOptions{URL: r.client.Base.String(), AllowPrivate: r.opts.AllowPrivate,
		MaxRetries: 1, Timeout: designLiveTimeout, MaxTotalBytes: 16 << 20})
	if err != nil {
		return
	}
	var idx struct {
		ShowOnFront string   `json:"show_on_front"`
		PageOnFront int      `json:"page_on_front"`
		PageForPost int      `json:"page_for_posts"`
		Timezone    string   `json:"timezone_string"`
		GMTOffset   wpNumber `json:"gmt_offset"`
	}
	// Without _fields the index lists every route of every plugin, which can take
	// more than a megabyte.
	fields := url.Values{"_fields": {"show_on_front,page_on_front,page_for_posts,timezone_string,gmt_offset"}}
	if _, err := c.JSON(ctx, "/", fields, &idx); err != nil {
		r.res.Warnings = append(r.res.Warnings, "the old site did not say which page shows its posts or what its time zone is, and an export file does not hold them. Check the time zone under Settings > General. If the blog had a page of its own, open it here: when it is empty, import again over the site's address")
		return
	}
	if r.dump.Site.Timezone == "" {
		r.dump.Site.Timezone = siteTimezone(idx.Timezone, idx.GMTOffset)
	}
	if r.dump.Site.PostsPageID != 0 || idx.ShowOnFront != "page" || idx.PageForPost == 0 {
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

// siteTimezone is the zone name of the REST index. A site set to a fixed offset
// has none: Etc/GMT zones count the other way round (UTC+2 is Etc/GMT-2).
func siteTimezone(name string, offset wpNumber) string {
	if off := float64(offset); name == "" && off == float64(int(off)) && off != 0 {
		return fmt.Sprintf("Etc/GMT%+d", -int(off))
	}
	return name
}
