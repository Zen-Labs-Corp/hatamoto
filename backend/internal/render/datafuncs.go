package render

import (
	"encoding/json/jsontext"
	"fmt"
	"html"
	"html/template"
	"math"
	"net/url"
	"reflect"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

const (
	// maxListFunc caps the limit of recent, related and terms.
	maxListFunc = 50
	// maxSrcset bounds the entries of one srcset attribute.
	maxSrcset = 6
	// maxAttrValues caps the limit of attrValues.
	maxAttrValues = 500
)

// dataFuncs are the template funcs backed by the engine's DataSource. They are
// fail-open: with no DataSource every one returns no data.
func dataFuncs(ds DataSource) template.FuncMap {
	return template.FuncMap{
		// recent "post" 5: the newest published entities of a schema.
		"recent": func(schema string, limit int) []RelatedItem {
			if ds == nil {
				return nil
			}
			return ds.Recent(schema, clampLimit(limit))
		},
		// popular "post" 5 30: the published entities of a schema with the most
		// pageviews over the last 7, 30 or 90 days (default 30; any other value
		// is 30), the newest filling any gap. Sugar over query's popular orders.
		"popular": func(schema string, limit int, days ...any) []RelatedItem {
			if ds == nil {
				return nil
			}
			n := 30
			if len(days) > 0 {
				if d := toInt(days[0]); d == 7 || d == 90 {
					n = d
				}
			}
			return ds.Query(QuerySpec{Schema: strings.TrimSpace(schema), Order: fmt.Sprintf("popular_%d", n),
				Limit: clampLimit(limit), Page: 1}).Items
		},
		// terms "category" 10: the site's terms of a kind with entity counts,
		// most used first; a third argument "manual" gives the owner's order.
		"terms": func(kind string, limit int, order ...string) []TermView {
			if ds == nil {
				return nil
			}
			return ds.Terms(kind, clampLimit(limit), len(order) > 0 && order[0] == "manual")
		},
		// menu "header": the items of the menu at a location.
		"menu": func(location string) []NavItem {
			if ds == nil {
				return nil
			}
			return ds.Menu(location)
		},
		// navPos (menu "sidebar") .Path: the current item, its ancestors
		// (Trail) and its depth-first neighbours (Prev, Next).
		"navPos": navPos,
		// query (dict "schema" "blog" "attr" "series_slug" "eq" "x" "author" "jo"
		// "term" "category:news" "order" "-published_at" "limit" 12 "page" 2):
		// a page of published entities of any schema with Items, Total, Page,
		// Pages and Limit. Only "schema" is required.
		// "range_attr" with "range_min" (inclusive) and/or "range_max" (exclusive)
		// keeps entities whose numeric attribute lies in that range. An array
		// attribute matches "eq" when it contains the value.
		// "ref" (an attribute holding references) with "ref_to" (an entry id)
		// keeps entities whose reference attribute holds that id; it combines
		// with "attr"/"eq". A nil or empty "ref_to", or "ref_to" without "ref",
		// gives an empty result.
		"query": func(args map[string]any) QueryResult { return query(ds, args) },
		// attrValues "blog" "category" 50: the distinct non-empty string values
		// of an attribute across a schema's published entities, with counts,
		// sorted by value.
		"attrValues": func(schema, attr, limit any) []AttrCount {
			if ds == nil {
				return nil
			}
			return ds.AttrValues(strings.TrimSpace(toStr(schema)), strings.TrimSpace(toStr(attr)), min(max(toInt(limit), 1), maxAttrValues))
		},
		// refs .Attrs.guests: the published entries a reference value names (ids,
		// else slugs), stored order, at most 50; drafts and missing ones skipped.
		"refs": func(v any) []RelatedItem { return refsFunc(ds, v) },
		// ref .Attrs.venue: the first entry refs would give, nil when none.
		"ref": func(v any) *RelatedItem {
			if r := refsFunc(ds, v); len(r) > 0 {
				return &r[0]
			}
			return nil
		},
		// related . 3: other published entities of the page's schema.
		"pageNum": pageNum,
		// queryParam . "name": the first value of a request query parameter,
		// capped at maxParamLen bytes, "" when absent.
		"queryParam": queryParam,
		"related":    related,
		"paginate":   paginate,
		// srcset .Entity.Image: an srcset value for a local media URL, "" when
		// there are no resized copies.
		"srcset": func(src any) string { return srcset(ds, strVal(src)) },
		// picturesources .Entity.Image "<sizes>": the <source> tags (AVIF, then
		// WebP) of the copies in modern formats, "" when there are none. Put them
		// inside <picture> before the <img>.
		"picturesources": func(src, sizes any) template.HTML {
			return template.HTML(pictureSources(ds, strVal(src), strVal(sizes)))
		},
	}
}

// query builds a QuerySpec from the dict of the query func and runs it. Limit
// and page are clamped (defaults 12 and 1); a missing schema or DataSource
// gives an empty result with Page and Pages 1.
func query(ds DataSource, args map[string]any) QueryResult {
	q := QuerySpec{
		Schema: strings.TrimSpace(toStr(args["schema"])),
		Attr:   strings.TrimSpace(toStr(args["attr"])),
		Author: strings.TrimSpace(toStr(args["author"])),
		Term:   strings.TrimSpace(toStr(args["term"])),
		Order:  strings.TrimSpace(toStr(args["order"])),
		Limit:  DefaultQueryLimit,
		Page:   min(max(toInt(args["page"]), 1), MaxQueryPage),
	}
	if q.RangeAttr = strings.TrimSpace(toStr(args["range_attr"])); q.RangeAttr != "" {
		q.RangeMin, q.RangeMax = toFloat(args["range_min"]), toFloat(args["range_max"])
	}
	if v, ok := args["eq"]; ok {
		if v == nil { // e.g. .Attrs.missing: nothing can equal it
			return QueryResult{Page: 1, Pages: 1, Limit: q.Limit}
		}
		q.EqSet = true
		if b, isBool := v.(bool); isBool {
			q.Eq = strconv.FormatBool(b)
		} else {
			q.Eq = toStr(v)
		}
	}
	switch toStr(args["status"]) {
	case "", "published":
	case "published+scheduled":
		q.IncludeScheduled = true
	}
	if n := toInt(args["limit"]); n > 0 {
		q.Limit = min(n, MaxQueryLimit)
	}
	_, hasTo := args["ref_to"]
	_, hasRef := args["ref"]
	if hasTo || hasRef {
		key, to := strings.TrimSpace(toStr(args["ref"])), strings.TrimSpace(toStr(args["ref_to"]))
		if key == "" || to == "" {
			return QueryResult{Page: 1, Pages: 1, Limit: q.Limit}
		}
		if id, err := uuid.Parse(to); err == nil {
			to = id.String()
		}
		q.Filters = append(q.Filters, AttrFilter{Attr: key, Op: "eq", Text: to})
	}
	if ds == nil || q.Schema == "" {
		return QueryResult{Page: 1, Pages: 1, Limit: q.Limit}
	}
	r := ds.Query(q)
	r.Limit = q.Limit
	r.Page, r.Pages = max(r.Page, 1), max(r.Pages, 1)
	return r
}

// refsFunc resolves the reference value v through the DataSource's
// RefResolver; nil when there is none or v holds no value.
func refsFunc(ds DataSource, v any) []RelatedItem {
	rr, ok := ds.(RefResolver) // a nil ds is not a RefResolver
	vals := refValues(v)
	if !ok || len(vals) == 0 {
		return nil
	}
	return rr.Refs(vals)
}

// refValues normalises a reference value (a string, or a list of them) into
// trimmed, non-empty, distinct strings (first wins), at most maxListFunc.
func refValues(v any) []string {
	var raw []string
	switch t := v.(type) {
	case nil:
		return nil
	case []string:
		raw = t
	case []any:
		raw = make([]string, 0, len(t))
		for _, e := range t {
			raw = append(raw, toStr(e))
		}
	default:
		raw = []string{toStr(v)}
	}
	var out []string
	seen := make(map[string]bool, len(raw))
	for _, s := range raw {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		if out = append(out, s); len(out) == maxListFunc {
			break
		}
	}
	return out
}

// toFloat is v as a finite number, nil when v is absent or not a number.
func toFloat(v any) *float64 {
	var f float64
	switch t := v.(type) {
	case nil:
		return nil
	case string:
		var err error
		if f, err = strconv.ParseFloat(strings.TrimSpace(t), 64); err != nil {
			return nil
		}
	case template.HTML:
		return toFloat(string(t))
	case jsontext.Value:
		return toFloat(string(t))
	default:
		rv := reflect.ValueOf(v)
		switch rv.Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			f = float64(rv.Int())
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			f = float64(rv.Uint())
		case reflect.Float32, reflect.Float64:
			f = rv.Float()
		default:
			return nil
		}
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return nil
	}
	return &f
}

// pageNum is the page number of the request (?page=, 1..MaxQueryPage, default
// 1); v is the page data (the template's "." or "$").
func pageNum(v any) int {
	n := 0
	switch p := v.(type) {
	case *preparedSection:
		n = p.Page.PageNum
	case preparedSection:
		n = p.Page.PageNum
	case *pageData:
		n = p.PageNum
	case pageData:
		n = p.PageNum
	case *PageView:
		n = p.PageNum
	case PageView:
		n = p.PageNum
	}
	return min(max(n, 1), MaxQueryPage)
}

// maxParamLen caps what queryParam returns.
const maxParamLen = 200

// queryParam is the first value of the request's query parameter name, cut to
// maxParamLen bytes at a rune boundary; v is the page data or a section ("."
// or "$"). Absent or unknown data gives "".
func queryParam(v any, name string) string {
	var q url.Values
	switch p := v.(type) {
	case *pageData:
		q = p.Params
	case pageData:
		q = p.Params
	case *PageView:
		q = p.Params
	case PageView:
		q = p.Params
	case *preparedSection:
		q = p.Page.Params
	case preparedSection:
		q = p.Page.Params
	}
	return strings.ToValidUTF8(truncateUTF8(q.Get(name), maxParamLen), "")
}

// truncateUTF8 cuts s to at most n bytes (the cut may split a rune; callers
// drop the invalid tail).
func truncateUTF8(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func clampLimit(n int) int { return min(max(n, 1), maxListFunc) }

// related returns up to limit related items for a page; v is the page data
// (the template's "." or "$").
func related(v any, limit int) []RelatedItem {
	var fn func(int) []RelatedItem
	switch p := v.(type) {
	case *pageData:
		fn = p.Related
	case pageData:
		fn = p.Related
	case *PageView:
		fn = p.Related
	case PageView:
		fn = p.Related
	}
	if fn == nil {
		return nil
	}
	return fn(clampLimit(limit))
}

// srcset builds "url 300w, url 1024w" from the variants of a local media URL.
// Remote and unknown URLs give "": only copies that exist are listed.
func srcset(ds DataSource, src string) string {
	src = imgSrc(src)
	if ds == nil || !strings.HasPrefix(src, "/") && !strings.HasPrefix(src, "http") {
		return ""
	}
	return srcsetOf(variantsOfType(ds.ImageVariants(src), ""))
}

// variantsOfType keeps the variants of one format ("" = the image's own).
func variantsOfType(vs []ImageVariant, typ string) []ImageVariant {
	var out []ImageVariant
	for _, v := range vs {
		if v.Type == typ {
			out = append(out, v)
		}
	}
	return out
}

// srcsetOf formats variants as "url 300w, url 1024w", capped at maxSrcset.
func srcsetOf(vs []ImageVariant) string {
	if len(vs) > maxSrcset {
		vs = vs[:maxSrcset]
	}
	parts := make([]string, 0, len(vs))
	for _, v := range vs {
		if v.Width > 0 && imgSrc(v.URL) != "" {
			parts = append(parts, fmt.Sprintf("%s %dw", strings.ReplaceAll(v.URL, ",", "%2C"), v.Width))
		}
	}
	return strings.Join(parts, ", ")
}

// modernTypes lists the formats a <picture> offers, best first.
var modernTypes = []string{"image/avif", "image/webp"}

// widestOf is the largest width among vs.
func widestOf(vs []ImageVariant) int {
	w := 0
	for _, v := range vs {
		w = max(w, v.Width)
	}
	return w
}

// pictureSources builds the <source> tags that go before an <img> inside a
// <picture>: one per modern format that has copies, best format first. A
// format whose widest copy is narrower than the widest fallback copy (up to
// the largest resized copy, at least 1024 px so rows stored before the 1600
// and 2400 px sizes render as before) is left out, so choosing it can never
// give a smaller picture than the fallback would. "" means: no <picture>.
func pictureSources(ds DataSource, src, sizes string) string {
	src = imgSrc(src)
	if ds == nil || !strings.HasPrefix(src, "/") && !strings.HasPrefix(src, "http") {
		return ""
	}
	all := ds.ImageVariants(src)
	fallback := variantsOfType(all, "")
	widest := widestOf(fallback)
	resized := 0 // widest resized copy: the widest fallback entry narrower than the original
	for _, f := range fallback {
		if f.Width < widest {
			resized = max(resized, f.Width)
		}
	}
	need := min(widest, max(1024, resized))
	var b strings.Builder
	for _, typ := range modernTypes {
		vs := variantsOfType(all, typ)
		if len(vs) == 0 || widestOf(vs) < need {
			continue
		}
		// A browser that picks a <source> never reads the <img> srcset, so the
		// original must be a candidate here too or HiDPI screens would get an
		// upscaled resized copy. The type attribute only gates the source.
		if widestOf(vs) < widest {
			for _, f := range fallback {
				if f.Width == widest {
					vs = append(vs, f)
					break
				}
			}
		}
		ss := srcsetOf(vs)
		if ss == "" {
			continue
		}
		fmt.Fprintf(&b, `<source type="%s" srcset="%s" sizes="%s">`, html.EscapeString(typ), html.EscapeString(ss), html.EscapeString(sizes))
	}
	return b.String()
}
