package wpimport

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
)

// wpV2 is the REST namespace of WordPress's own content routes.
const wpV2 = "wp/v2"

// pluginTypeUnreadable reports that err stops only this content type: a plugin's
// own route that does not answer like a WordPress one, or a type listed without
// a route. Posts and pages are the site, so their errors always stop the scan.
func pluginTypeUnreadable(slug, ns string, err error) bool {
	if slug == "post" || slug == "page" {
		return false
	}
	if ns != wpV2 {
		return true
	}
	var he *HTTPError
	return errors.As(err, &he) && he.Status == http.StatusNotFound
}

// shortError is err without the request address and the answer's body.
func shortError(err error) string {
	var he *HTTPError
	if errors.As(err, &he) {
		return fmt.Sprintf("its REST route answers HTTP %d", he.Status)
	}
	return "its REST route does not answer the way WordPress does"
}

// typesWithoutPages notes the custom types WordPress shows no page for
// (galleries, venues and other records a plugin draws elsewhere). Only the edit
// context says so, so this needs the application password.
func (s *RESTSource) typesWithoutPages(ctx context.Context, d *Dump) {
	if !s.c.Authed() || len(d.Detect.CustomTypes) == 0 {
		return
	}
	var types map[string]struct {
		Viewable *bool `json:"viewable"`
	}
	if _, err := s.c.JSON(ctx, "/wp/v2/types", url.Values{"context": {"edit"}}, &types); err != nil {
		return // the known types (defaultOffTypes) still apply
	}
	for _, ct := range d.Detect.CustomTypes {
		if v := types[ct.Slug].Viewable; v != nil && !*v {
			d.Detect.NoPageTypes = append(d.Detect.NoPageTypes, ct.Slug)
		}
	}
}

// offByDefault reports whether a type is offered unchecked and left out when
// the import names no types.
func (d *Dump) offByDefault(slug string) bool {
	return DefaultOffType(slug) || slices.Contains(d.Detect.NoPageTypes, slug)
}
