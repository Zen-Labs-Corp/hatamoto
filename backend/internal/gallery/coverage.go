package gallery

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"hatamoto.dev/core/internal/staticexport"
)

// Kind is a page kind a theme can render. The values match the layout vocabulary of the renderer.
type Kind string

// Page kinds probed by a build.
const (
	KindHome     Kind = "home"
	KindSingle   Kind = "single"
	KindArchive  Kind = "archive"
	KindTaxonomy Kind = "taxonomy"
	KindAuthor   Kind = "author"
	KindSearch   Kind = "search"
	KindPage     Kind = "page"
	KindNotFound Kind = "notfound"
)

// requiredKinds are probed for every theme, whether or not it ships a layout of its own: the
// renderer falls back to the page layout, so a missing layout must still produce a page.
var requiredKinds = []Kind{KindHome, KindSingle, KindArchive, KindPage, KindNotFound}

// DeclaredKinds returns the required kinds plus every kind the theme ships a layout for, sorted.
// It reads layouts/*.html of the theme package root. Layouts that are not page kinds (base,
// error, comment-*, coming-soon) are ignored.
func DeclaredKinds(theme fs.FS) ([]Kind, error) {
	set := map[Kind]bool{}
	for _, k := range requiredKinds {
		set[k] = true
	}
	entries, err := fs.ReadDir(theme, "layouts")
	if err != nil && !isNotExist(err) {
		return nil, fmt.Errorf("read theme layouts: %w", err)
	}
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".html")
		if e.IsDir() || !ok {
			continue
		}
		if k, ok := layoutKind(name); ok {
			set[k] = true
		}
	}
	out := make([]Kind, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	slices.Sort(out)
	return out, nil
}

func isNotExist(err error) bool { return errors.Is(err, fs.ErrNotExist) }

// layoutKind maps a layout file name (without extension) to the kind it renders.
func layoutKind(name string) (Kind, bool) {
	switch name {
	case "home", "author", "search", "page":
		return Kind(name), true
	case "404":
		return KindNotFound, true
	}
	for _, k := range []Kind{KindSingle, KindArchive, KindTaxonomy} {
		if name == string(k) || strings.HasPrefix(name, string(k)+"-") {
			return k, true
		}
	}
	return "", false
}

// Probe is one page a build fetches to prove a kind renders.
type Probe struct {
	Kind   Kind
	Path   string
	Status int
	// Want is text that must appear in the body after HTML unescaping; empty skips the check.
	Want string
}

// Probes picks one page per kind from what the seed created. The second result holds one failure
// reason for each kind the seed has no data for, so the build fails instead of skipping it.
func Probes(kinds []Kind, s *Seeded) ([]Probe, []string) {
	var probes []Probe
	var reasons []string
	missing := func(k Kind, what string) {
		reasons = append(reasons, fmt.Sprintf("kind %q: the seed has no %s", k, what))
	}
	for _, k := range kinds {
		switch k {
		case KindHome:
			probes = append(probes, Probe{Kind: k, Path: "/", Status: http.StatusOK, Want: s.Home.Title})
		case KindSingle:
			if s.FirstPost.URL == "" {
				missing(k, "post")
				continue
			}
			probes = append(probes, Probe{Kind: k, Path: s.FirstPost.URL, Status: http.StatusOK, Want: s.FirstPost.Title})
		case KindArchive:
			if s.PostArchive == "" || s.FirstPost.URL == "" {
				missing(k, "post archive")
				continue
			}
			probes = append(probes, Probe{Kind: k, Path: s.PostArchive, Status: http.StatusOK, Want: s.FirstPost.Title})
		case KindPage:
			if s.FirstPage.URL == "" {
				missing(k, "page")
				continue
			}
			probes = append(probes, Probe{Kind: k, Path: s.FirstPage.URL, Status: http.StatusOK, Want: s.FirstPage.Title})
		case KindTaxonomy:
			if s.FirstCategory.URL == "" {
				missing(k, "category")
				continue
			}
			probes = append(probes, Probe{Kind: k, Path: s.FirstCategory.URL, Status: http.StatusOK, Want: s.FirstCategory.Title})
		case KindAuthor:
			if s.Author.URL == "" {
				missing(k, "author")
				continue
			}
			probes = append(probes, Probe{Kind: k, Path: s.Author.URL, Status: http.StatusOK, Want: s.Author.Title})
		case KindSearch:
			if s.SearchWord == "" || s.FirstPost.Title == "" {
				missing(k, "searchable post")
				continue
			}
			probes = append(probes, Probe{Kind: k, Path: "/search?q=" + url.QueryEscape(s.SearchWord),
				Status: http.StatusOK, Want: s.FirstPost.Title})
		case KindNotFound:
			probes = append(probes, Probe{Kind: k, Path: "/404.html", Status: http.StatusNotFound})
		}
	}
	return probes, reasons
}

// KindResult is the outcome of one probe, stored in result.json.
type KindResult struct {
	Kind   Kind   `json:"kind"`
	Path   string `json:"path"`
	Status int    `json:"status"`
	Bytes  int    `json:"bytes"`
	OK     bool   `json:"ok"`
	Reason string `json:"reason,omitempty"`
}

// CheckKinds fetches every probe through src, the same way the export does, and checks the
// status, the content type, a non-empty body and the wanted text.
func CheckKinds(ctx context.Context, src staticexport.Source, probes []Probe) []KindResult {
	out := make([]KindResult, 0, len(probes))
	for _, p := range probes {
		out = append(out, checkKind(ctx, src, p))
	}
	return out
}

func checkKind(ctx context.Context, src staticexport.Source, p Probe) KindResult {
	r := KindResult{Kind: p.Kind, Path: p.Path}
	var body bytes.Buffer
	resp, err := src.Fetch(ctx, p.Path, &body)
	r.Status, r.Bytes = resp.Status, body.Len()
	switch {
	case err != nil:
		r.Reason = fmt.Sprintf("kind %q: fetch failed: %v", p.Kind, err)
	case resp.Status != p.Status:
		r.Reason = fmt.Sprintf("kind %q: status %d", p.Kind, resp.Status)
	case !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html"):
		r.Reason = fmt.Sprintf("kind %q: content type %q is not html", p.Kind, resp.Header.Get("Content-Type"))
	case strings.TrimSpace(body.String()) == "":
		r.Reason = fmt.Sprintf("kind %q: body empty", p.Kind)
	case p.Want != "" && !strings.Contains(html.UnescapeString(body.String()), p.Want):
		r.Reason = fmt.Sprintf("kind %q: title %q not found", p.Kind, p.Want)
	default:
		r.OK = true
	}
	return r
}
