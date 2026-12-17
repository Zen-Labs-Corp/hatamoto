// Package schemaimpact reports what installed plugins and templates use a content type's fields.
package schemaimpact

import (
	"io/fs"
	"path"
	"regexp"
	"strings"
)

const (
	maxTemplateBytes = 1 << 20
	ignoreLine       = "hm:schema-impact ignore"
	ignoreFile       = "hm:schema-impact ignore-file"
)

// Ref is one place a template reads a field of a content type.
type Ref struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Field  string `json:"field"`
	Schema string `json:"schema,omitempty"` // empty: the template does not say which type
	// Certain is true when the template names the type, either through its
	// file name (single-<slug>.html) or a literal slug in a query.
	Certain bool `json:"certain"`
}

var (
	attrsRx      = regexp.MustCompile(`\.Attrs\.([A-Za-z_][A-Za-z0-9_]*)`)
	indexAttrsRx = regexp.MustCompile(`index\s+\S*\.Attrs\s+"([A-Za-z0-9_-]{1,64})"`)
	attrValuesRx = regexp.MustCompile(`attrValues\s+"([a-z0-9-]+)"\s+"([A-Za-z0-9_-]{1,64})"`)
	querySchemaR = regexp.MustCompile(`"schema"\s+"([a-z0-9-]+)"`)
	queryAttrRx  = regexp.MustCompile(`"attr"\s+"([A-Za-z0-9_-]{1,64})"`)
	queryOrderRx = regexp.MustCompile(`"order"\s+"attr:([A-Za-z0-9_-]{1,64})"`)
)

// layoutSchema returns the slug a per-type layout belongs to.
func layoutSchema(file string) string {
	if path.Dir(file) != "layouts" {
		return ""
	}
	base := strings.TrimSuffix(path.Base(file), ".html")
	for _, p := range []string{"single-", "archive-"} {
		if s, ok := strings.CutPrefix(base, p); ok {
			return s
		}
	}
	return ""
}

// ScanFS finds field references in the *.html files of a package. The scan is
// textual: it does not parse templates and does not follow variables. A line
// containing "hm:schema-impact ignore" is skipped, and a file containing
// "hm:schema-impact ignore-file" yields nothing.
func ScanFS(fsys fs.FS) ([]Ref, error) {
	var out []Ref
	err := fs.WalkDir(fsys, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(name, ".html") {
			return nil
		}
		if info, err := d.Info(); err != nil || info.Size() > maxTemplateBytes {
			return nil
		}
		b, err := fs.ReadFile(fsys, name)
		if err != nil {
			return err
		}
		out = append(out, scanTemplate(name, string(b))...)
		return nil
	})
	return out, err
}

func scanTemplate(name, body string) []Ref {
	if strings.Contains(body, ignoreFile) {
		return nil
	}
	scope := layoutSchema(name)
	var out []Ref
	for i, line := range strings.Split(body, "\n") {
		if strings.Contains(line, ignoreLine) {
			continue
		}
		seen := map[string]bool{}
		add := func(field, schema string, certain bool) {
			if seen[field] {
				return
			}
			seen[field] = true
			out = append(out, Ref{File: name, Line: i + 1, Field: field, Schema: schema, Certain: certain})
		}
		for _, m := range attrsRx.FindAllStringSubmatch(line, -1) {
			add(m[1], scope, scope != "")
		}
		for _, m := range indexAttrsRx.FindAllStringSubmatch(line, -1) {
			add(m[1], scope, scope != "")
		}
		for _, m := range attrValuesRx.FindAllStringSubmatch(line, -1) {
			add(m[2], m[1], true)
		}
		if s := querySchemaR.FindStringSubmatch(line); s != nil {
			for _, m := range queryAttrRx.FindAllStringSubmatch(line, -1) {
				add(m[1], s[1], true)
			}
			for _, m := range queryOrderRx.FindAllStringSubmatch(line, -1) {
				add(m[1], s[1], true)
			}
		}
	}
	return out
}
