package gallery

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"mime"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"golang.org/x/net/html"

	"hatamoto.dev/core/internal/staticexport"
)

// The export writes site-root URLs because it has no base-path support, while a gallery demo is
// served under /t/<theme>/. These patterns find the URLs to move. Rewriting bytes instead of
// parsing keeps every other byte of the page as the renderer wrote it.
var (
	// attrRe matches the attributes that carry one URL (or, for srcset, a list of them).
	attrRe = regexp.MustCompile(`(?i)\b(href|src|srcset|action|poster|data-src|content)(\s*=\s*)("[^"]*"|'[^']*')`)
	// cssURLRe matches url(...) in a stylesheet, a <style> element or a style attribute. The
	// optional quote group also accepts the entity forms html/template writes inside attributes.
	cssURLRe = regexp.MustCompile(`(?i)(url\(\s*)(&#34;|&#39;|&quot;|['"]?)(/[^)'"\s&]*)`)
	// cssImportRe matches @import with a quoted URL.
	cssImportRe = regexp.MustCompile(`(?i)(@import\s+)(["'])(/[^"']*)`)
)

// rebaseExts are the file types that can hold URLs; everything else is binary or opaque.
var rebaseExts = map[string]bool{".html": true, ".css": true, ".xml": true, ".json": true}

// Rebase rewrites a built folder so it works under prefix (for example "/t/<theme>"). It moves
// root-relative URLs in href, src, srcset, action, poster, data-src, content, CSS url() and
// @import, and absolute URLs on the base origin, in every .html, .css, .xml and .json file.
// Protocol-relative "//host" URLs are left alone and a URL already under prefix is not
// prefixed again, so a second run changes nothing. It returns the number of files changed.
func Rebase(dir, prefix string, base *url.URL) (changed int, err error) {
	prefix = strings.TrimRight(prefix, "/")
	var originRe *regexp.Regexp
	if base != nil && base.Host != "" {
		origin := base.Scheme + "://" + base.Host
		// The origin must end at a path, a quote, a bracket or a space, so that
		// "https://host.other" is not taken for "https://host".
		originRe = regexp.MustCompile(`(?i)` + regexp.QuoteMeta(origin) + `(/[^\s"'<>)]*|["'<>)\s])`)
	}
	rewrite := func(raw []byte) []byte {
		if originRe != nil {
			raw = originRe.ReplaceAllFunc(raw, func(m []byte) []byte {
				rest := string(originRe.FindSubmatch(m)[1])
				if !strings.HasPrefix(rest, "/") {
					return []byte(prefix + "/" + rest)
				}
				return []byte(prefix + rest)
			})
		}
		raw = attrRe.ReplaceAllFunc(raw, func(m []byte) []byte {
			g := attrRe.FindSubmatch(m)
			val := string(g[3])
			quote, inner := val[:1], val[1:len(val)-1]
			if strings.EqualFold(string(g[1]), "srcset") {
				inner = rebaseSrcset(inner, prefix)
			} else {
				inner = rebaseURL(inner, prefix)
			}
			return []byte(string(g[1]) + string(g[2]) + quote + inner + quote)
		})
		for _, re := range []*regexp.Regexp{cssURLRe, cssImportRe} {
			raw = re.ReplaceAllFunc(raw, func(m []byte) []byte {
				g := re.FindSubmatch(m)
				return []byte(string(g[1]) + string(g[2]) + rebaseURL(string(g[3]), prefix))
			})
		}
		return raw
	}

	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !d.Type().IsRegular() || !rebaseExts[strings.ToLower(filepath.Ext(p))] {
			return err
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		out := rewrite(raw)
		if bytes.Equal(raw, out) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if err := os.WriteFile(p, out, info.Mode().Perm()); err != nil {
			return err
		}
		changed++
		return nil
	})
	if err != nil {
		return changed, fmt.Errorf("rebase %s: %w", dir, err)
	}
	return changed, nil
}

// rebaseURL prefixes a root-relative URL and leaves everything else alone.
func rebaseURL(u, prefix string) string {
	if !strings.HasPrefix(u, "/") || strings.HasPrefix(u, "//") || underPrefix(u, prefix) {
		return u
	}
	return prefix + u
}

// underPrefix reports whether u is prefix itself or a path, query or fragment below it.
func underPrefix(u, prefix string) bool {
	rest, ok := strings.CutPrefix(u, prefix)
	return ok && (rest == "" || rest[0] == '/' || rest[0] == '?' || rest[0] == '#')
}

// rebaseSrcset rewrites the URL of each candidate of a srcset value.
func rebaseSrcset(v, prefix string) string {
	parts := strings.Split(v, ",")
	for i, c := range parts {
		trimmed := strings.TrimLeft(c, " \t\r\n")
		lead := c[:len(c)-len(trimmed)]
		u, rest, _ := strings.Cut(trimmed, " ")
		if rest != "" {
			rest = " " + rest
		}
		parts[i] = lead + rebaseURL(u, prefix) + rest
	}
	return strings.Join(parts, ",")
}

// CheckLinks finds stylesheet links and local URLs in the rebased output that do not resolve to
// a file under dir. A broken stylesheet is an error because the demo would render unstyled; a
// broken CSS url(), script or image link is a warning. A stylesheet that was not rebased counts
// as broken too. Links to other origins, data: URIs and fragments are not checked.
func CheckLinks(dir, prefix string) (errs, warns []string, err error) {
	prefix = strings.TrimRight(prefix, "/")
	check := func(file, ref string, hard bool, what string) {
		target, ok := localTarget(ref, prefix, file, dir)
		if !ok {
			return
		}
		if target == "" || !resolves(dir, target) {
			msg := fmt.Sprintf("%s %q in %s does not resolve to a file", what, ref, file)
			if hard {
				errs = append(errs, msg)
			} else {
				warns = append(warns, msg)
			}
		}
	}

	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		ext := strings.ToLower(filepath.Ext(p))
		if err != nil || d.IsDir() || !d.Type().IsRegular() || (ext != ".html" && ext != ".css") {
			return err
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		for _, m := range cssURLRe.FindAllSubmatch(raw, -1) {
			check(rel, string(m[3]), false, "css url")
		}
		if ext == ".html" {
			htmlRefs(raw, func(tag, ref string, sheet bool) {
				what := "link"
				if sheet {
					what = "stylesheet"
				} else if tag == "script" {
					what = "script"
				} else if tag == "img" || tag == "source" {
					what = "image"
				}
				check(rel, ref, sheet, what)
			})
		}
		return nil
	})
	sort.Strings(errs)
	sort.Strings(warns)
	return errs, warns, err
}

// htmlRefs calls fn for every stylesheet, script and image reference of a page.
func htmlRefs(body []byte, fn func(tag, ref string, sheet bool)) {
	z := html.NewTokenizer(bytes.NewReader(body))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return
		case html.StartTagToken, html.SelfClosingTagToken:
			name, hasAttr := z.TagName()
			tag := string(name)
			if !hasAttr {
				continue
			}
			attrs := map[string]string{}
			for {
				k, v, more := z.TagAttr()
				attrs[string(k)] = string(v)
				if !more {
					break
				}
			}
			switch tag {
			case "link":
				if hasToken(attrs["rel"], "stylesheet") && attrs["href"] != "" {
					fn(tag, attrs["href"], true)
				}
			case "script", "img", "source":
				if attrs["src"] != "" {
					fn(tag, attrs["src"], false)
				}
			}
		}
	}
}

func hasToken(list, want string) bool {
	for _, f := range strings.Fields(strings.ToLower(list)) {
		if f == want {
			return true
		}
	}
	return false
}

// localTarget turns a reference found in file into a path relative to the folder root. ok is
// false for references that are not local (other origins, data: URIs, fragments). An empty
// target with ok true means the reference is local but outside prefix, so it cannot resolve.
func localTarget(ref, prefix, file, dir string) (target string, ok bool) {
	ref = html.UnescapeString(strings.TrimSpace(ref))
	if ref == "" || strings.HasPrefix(ref, "//") || strings.HasPrefix(ref, "#") {
		return "", false
	}
	if u, err := url.Parse(ref); err != nil || u.Scheme != "" || u.Host != "" {
		return "", false
	}
	p := ref
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	if un, err := url.PathUnescape(p); err == nil {
		p = un
	}
	switch {
	case strings.HasPrefix(p, "/"):
		rest, under := strings.CutPrefix(p, prefix)
		if !under || (rest != "" && rest[0] != '/') {
			return "", true
		}
		return path.Clean("/" + rest)[1:], true
	default:
		return path.Clean(path.Join(path.Dir(file), p)), true
	}
}

// resolves reports whether target names a file under dir, directly or as a directory index.
func resolves(dir, target string) bool {
	if target == ".." || strings.HasPrefix(target, "../") {
		return false
	}
	for _, c := range []string{target, target + "/index.html", target + ".html"} {
		if c == "/index.html" {
			c = "index.html"
		}
		if info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(c))); err == nil && info.Mode().IsRegular() {
			return true
		}
	}
	return false
}

// ManifestOf records the size, hash and content type of every file under dir. The caller runs it
// after Rebase, so the hashes describe the bytes that are served. result.json and manifest.json
// in the root are left out because they describe the build, not the site.
func ManifestOf(dir string) (staticexport.Manifest, error) {
	m := staticexport.Manifest{Files: map[string]staticexport.Entry{}}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !d.Type().IsRegular() {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "result.json" || rel == "manifest.json" {
			return nil
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(raw)
		m.Files[rel] = staticexport.Entry{
			SHA256: hex.EncodeToString(sum[:]),
			Size:   int64(len(raw)),
			Type:   mime.TypeByExtension(strings.ToLower(filepath.Ext(rel))),
		}
		return nil
	})
	if err != nil {
		return staticexport.Manifest{}, fmt.Errorf("manifest of %s: %w", dir, err)
	}
	return m, nil
}
