package gallery

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"hatamoto.dev/core/internal/jsonx"
)

// maxSeedBytes caps seed.json so a hostile or broken bundle cannot exhaust memory.
const maxSeedBytes = 2 << 20

// maxMediaBytes caps one committed media file read from a bundle.
const maxMediaBytes = 20 << 20

// Seed is the sample content of one demo site, read from a seed.json. The format is the
// site-type seed format; stage 1 applies a subset and lists the rest in Skipped.
type Seed struct {
	Owner         SeedOwner                 `json:"owner"`
	Site          SeedSite                  `json:"site"`
	Media         []SeedMedia               `json:"media"`
	Categories    []SeedTerm                `json:"categories"`
	People        []SeedPerson              `json:"people"`
	Pages         []SeedEntry               `json:"pages"`
	Posts         []SeedEntry               `json:"posts"`
	Menus         map[string][]SeedMenuItem `json:"menus"`
	ThemeSettings map[string]any            `json:"theme_settings"`

	// Dir is the bundle directory; media file paths resolve inside it and never outside.
	Dir string `json:"-"`
	// Skipped lists top-level keys that are present but not applied in stage 1.
	Skipped []string `json:"-"`
}

// SeedOwner is the first user and, optionally, the owner's author profile.
type SeedOwner struct {
	Email    string `json:"email"`
	Name     string `json:"name"`
	Password string `json:"password"`
	JobTitle string `json:"job_title"`
	ShortBio string `json:"short_bio"`
	Bio      string `json:"bio"`
	OnTeam   *bool  `json:"on_team"`
	Photo    string `json:"photo"`
}

// SeedSite is the site identity.
type SeedSite struct {
	Name         string `json:"name"`
	Tagline      string `json:"tagline"`
	Colour       string `json:"colour"`
	Language     string `json:"language"`
	HeaderButton *struct {
		Text string `json:"text"`
		URL  string `json:"url"`
	} `json:"header_button"`
}

// SeedMedia is one library image: a committed File inside the bundle, or a generated PNG.
type SeedMedia struct {
	Name    string   `json:"name"`
	W       int      `json:"w"`
	H       int      `json:"h"`
	Colours []string `json:"colours"`
	Style   string   `json:"style"`
	File    string   `json:"file"`
}

// SeedTerm is a category.
type SeedTerm struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

// SeedPerson is an author profile that is not a user.
type SeedPerson struct {
	Name     string `json:"name"`
	Slug     string `json:"slug"`
	JobTitle string `json:"job_title"`
	ShortBio string `json:"short_bio"`
	Bio      string `json:"bio"`
	Photo    string `json:"photo"`
	OnTeam   *bool  `json:"on_team"`
	Public   *bool  `json:"public"`
}

// SeedEntry is a page or post.
type SeedEntry struct {
	Home          bool           `json:"home"`
	Slug          string         `json:"slug"`
	Name          string         `json:"name"`
	Description   string         `json:"description"`
	Content       string         `json:"content"`
	Sections      []SeedSection  `json:"sections"`
	DaysAgo       *int           `json:"days_ago"`
	Category      string         `json:"category"`
	CategorySlug  string         `json:"category_slug"`
	Excerpt       string         `json:"excerpt"`
	FeaturedImage string         `json:"featured_image"`
	Byline        string         `json:"byline"`
	Attributes    map[string]any `json:"attributes"`

	// Comments is read only to report that it is skipped.
	Comments jsontext.Value `json:"comments"`
}

// SeedSection is one page-builder section of a page.
type SeedSection struct {
	ID      string         `json:"id"`
	Type    string         `json:"type"`
	Content map[string]any `json:"content"`
}

// SeedMenuItem is one menu entry linking to a page, an archive or a URL.
type SeedMenuItem struct {
	Label    string         `json:"label"`
	Page     string         `json:"page"`
	Archive  string         `json:"archive"`
	URL      string         `json:"url"`
	Children []SeedMenuItem `json:"children"`
}

// seedKeys are the top-level keys that are applied, or known and deliberately ignored.
var seedKeys = map[string]bool{
	"owner": true, "site": true, "media": true, "categories": true, "people": true,
	"pages": true, "posts": true, "menus": true, "theme_settings": true,
	"screenshot": true, "shots": true, // read by the themes tooling, not by core
}

// LoadSeed reads a seed from path, which is a seed.json file or a directory holding one.
func LoadSeed(path string) (*Seed, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("seed: %w", err)
	}
	file, dir := path, filepath.Dir(path)
	if fi.IsDir() {
		file, dir = filepath.Join(path, "seed.json"), path
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, fmt.Errorf("seed: %w", err)
	}
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, maxSeedBytes+1))
	if err != nil {
		return nil, fmt.Errorf("seed: read %s: %w", file, err)
	}
	if len(raw) > maxSeedBytes {
		return nil, fmt.Errorf("seed: %s is larger than %d bytes", file, maxSeedBytes)
	}
	var s Seed
	if err := jsonx.Unmarshal(raw, &s); err != nil {
		return nil, fmt.Errorf("seed: parse %s: %w", file, err)
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	s.Dir = dir

	// A second decode finds the top-level keys, so unknown ones are reported instead of lost.
	var top map[string]jsontext.Value
	if err := jsonx.Unmarshal(raw, &top); err != nil {
		return nil, fmt.Errorf("seed: parse %s: %w", file, err)
	}
	for k := range top {
		if !seedKeys[k] {
			s.Skipped = append(s.Skipped, k)
		}
	}
	sort.Strings(s.Skipped)
	for _, e := range append(append([]SeedEntry{}, s.Pages...), s.Posts...) {
		if len(e.Comments) > 0 && string(e.Comments) != "null" {
			s.Skipped = append(s.Skipped, "comments")
			break
		}
	}
	if s.Owner.Email == "" || s.Site.Name == "" {
		return nil, errors.New("seed: owner.email and site.name are required")
	}
	return &s, nil
}

// MediaBytes returns the bytes and MIME type of m: the committed file, confined to the bundle
// directory, or a generated PNG.
func (s *Seed) MediaBytes(m SeedMedia) ([]byte, string, error) {
	if m.File != "" {
		return s.readMediaFile(m.File)
	}
	w, h := m.W, m.H
	if w == 0 {
		w = 1600
	}
	if h == 0 {
		h = 1000
	}
	if w < 1 || h < 1 || w > 4096 || h > 4096 {
		return nil, "", fmt.Errorf("media %q: size %dx%d is out of range", m.Name, w, h)
	}
	if len(m.Colours) == 0 {
		return nil, "", fmt.Errorf("media %q: colours are required for a generated image", m.Name)
	}
	b, err := generatePNG(w, h, m.Colours, m.Style)
	if err != nil {
		return nil, "", fmt.Errorf("media %q: %w", m.Name, err)
	}
	return b, "image/png", nil
}

var mediaMimes = map[string]string{
	".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".webp": "image/webp",
}

func (s *Seed) readMediaFile(rel string) ([]byte, string, error) {
	// os.Root refuses absolute paths, "..", and symlinks that leave the bundle directory.
	root, err := os.OpenRoot(s.Dir)
	if err != nil {
		return nil, "", fmt.Errorf("media file %q: %w", rel, err)
	}
	defer func() { _ = root.Close() }()
	f, err := root.Open(filepath.Clean(rel))
	if err != nil {
		return nil, "", fmt.Errorf("media file %q: %w", rel, err)
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, maxMediaBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("media file %q: %w", rel, err)
	}
	if len(b) > maxMediaBytes {
		return nil, "", fmt.Errorf("media file %q is larger than %d bytes", rel, maxMediaBytes)
	}
	mime := mediaMimes[strings.ToLower(filepath.Ext(rel))]
	if mime == "" {
		mime = "application/octet-stream"
	}
	return b, mime, nil
}

func parseHex(h string) ([3]int, error) {
	h = strings.TrimPrefix(h, "#")
	if len(h) != 6 {
		return [3]int{}, fmt.Errorf("colour %q is not #rrggbb", h)
	}
	var out [3]int
	for i := range out {
		v, err := strconv.ParseUint(h[i*2:i*2+2], 16, 8)
		if err != nil {
			return [3]int{}, fmt.Errorf("colour %q is not #rrggbb", h)
		}
		out[i] = int(v)
	}
	return out, nil
}

// generatePNG draws a flat, deterministic illustration: a diagonal gradient plus a pattern.
func generatePNG(w, h int, colours []string, style string) ([]byte, error) {
	var c [3][3]int
	for i := range c {
		v, err := parseHex(colours[i%len(colours)])
		if err != nil {
			return nil, err
		}
		c[i] = v
	}
	a, b, d := c[0], c[1], c[2]
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	fw, fh := float64(w), float64(h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			t := (float64(x)/fw + float64(y)/fh) / 2
			var px [3]int
			for i := range px {
				px[i] = int(float64(a[i]) + float64(b[i]-a[i])*t)
			}
			if patternOn(style, x, y, w, h) {
				for i := range px {
					px[i] = int(float64(px[i])*0.78 + float64(d[i])*0.22)
				}
			}
			img.SetRGBA(x, y, color.RGBA{uint8(px[0]), uint8(px[1]), uint8(px[2]), 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func patternOn(style string, x, y, w, h int) bool {
	switch style {
	case "stripes":
		return ((x+y)/max(8, w/40))%2 == 0
	case "dots":
		g := max(16, w/24)
		dx, dy := float64(x%g)-float64(g)/2, float64(y%g)-float64(g)/2
		return dx*dx+dy*dy < float64(g*g)/36
	case "arcs":
		dx, dy := float64(x)-float64(w)*0.7, float64(y)-float64(h)*1.1
		return int(math.Sqrt(dx*dx+dy*dy)/float64(max(10, w/30)))%2 == 0
	case "grid":
		g := max(20, w/16)
		return x%g < 2 || y%g < 2
	}
	return false
}

var mediaRef = regexp.MustCompile(`\{\{media:([^}]+)\}\}`)

// Substitute replaces {{media:name}} in every string of v, recursing into lists and maps, with
// the URL in urls; an unknown name becomes the empty string.
func Substitute(v any, urls map[string]string) any {
	switch t := v.(type) {
	case string:
		return mediaRef.ReplaceAllStringFunc(t, func(m string) string {
			return urls[mediaRef.FindStringSubmatch(m)[1]]
		})
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = Substitute(x, urls)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			out[k] = Substitute(x, urls)
		}
		return out
	}
	return v
}

// PageDoc builds a page-builder document (v2): each section is a full-width container holding
// one component.
func PageDoc(sections []SeedSection) map[string]any {
	nodes := make([]any, 0, len(sections))
	for i, s := range sections {
		id := s.ID
		if id == "" {
			id = "s" + strconv.Itoa(i+1)
		}
		content := s.Content
		if content == nil {
			content = map[string]any{}
		}
		nodes = append(nodes, map[string]any{
			"id": "c-" + id, "t": "container", "p": map[string]any{"tag": "section", "v1": true},
			"c": []any{map[string]any{"id": id, "t": "component", "p": map[string]any{"type": s.Type, "content": content}}},
		})
	}
	return map[string]any{"v": 2, "nodes": nodes}
}
