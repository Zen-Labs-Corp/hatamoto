// Package packages implements the .hmp package format (a zip holding a plugin
// or a theme), its zip-safety rules, ed25519 signing, the signed registry
// index and the Postgres store plus manager that installs, activates and
// removes packages while the server runs. See docs/PACKAGES.md.
package packages

import (
	"archive/zip"
	"bufio"
	"bytes"
	"compress/flate"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"io/fs"
	"os"
	"path"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/jsonx/keynorm"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/plugmanifest"
	"hatamoto.dev/core/internal/themecsp"
	"hatamoto.dev/core/internal/themestrings"
	"hatamoto.dev/sdk"
)

// Kind is what a package holds.
type Kind string

// The package kinds, named by their manifest: plugin.json, theme.json, kit.json
// or language-pack.json.
const (
	KindPlugin       Kind = "plugin"
	KindTheme        Kind = "theme"
	KindKit          Kind = "kit"
	KindLanguagePack Kind = "language-pack"
)

// Well-known entries of a package.
const (
	PluginManifest = "plugin.json"
	ThemeManifest  = "theme.json"
	KitManifest    = "kit.json"
	// LanguagePackManifest is the manifest of a language pack.
	LanguagePackManifest = "language-pack.json"
	PluginWasm           = "plugin.wasm"
	SignatureFile        = "signature.json"
	// Extension is the file extension of a package.
	Extension = ".hmp"
)

// Limits bound what an archive may expand to. Parse enforces them on the bytes
// actually read, never on the sizes the archive declares.
type Limits struct {
	Archive int64 // size of the .hmp file
	Entries int   // files and directories
	File    int64 // one file, uncompressed
	Total   int64 // all files, uncompressed
	// Ratio is the largest uncompressed:compressed ratio of a file bigger than
	// RatioFloor (a zip bomb compresses far beyond any real asset).
	Ratio      int64
	RatioFloor int64
	Path       int // longest entry name
}

// DefaultLimits are generous for real plugins (a wasm module is the big file)
// and far below what a bomb needs.
var DefaultLimits = Limits{
	Archive: 64 << 20, Entries: 2048, File: 64 << 20, Total: 128 << 20,
	Ratio: 200, RatioFloor: 1 << 20, Path: 200,
}

// topDirs are the directories a package may hold. Anything else is refused.
var topDirs = map[string]bool{
	"sections": true, "schemas": true, "layouts": true, "partials": true,
	"assets": true, "migrations": true, "ui": true, "widgets": true, "tags": true,
}

// PackTopDirs returns the top-level directories a package may hold, sorted.
// Builders that stage a plugin before `plugin pack` copy exactly these
// (`hatamoto plugin pack --list-dirs` prints them). The slice is a copy.
func PackTopDirs() []string {
	out := make([]string, 0, len(topDirs))
	for d := range topDirs {
		out = append(out, d)
	}
	slices.Sort(out)
	return out
}

// topFiles are the files allowed at the root next to the directories.
var topFiles = map[string]bool{
	PluginManifest: true, ThemeManifest: true, KitManifest: true, LanguagePackManifest: true, PluginWasm: true, SignatureFile: true,
	"README.md": true, "LICENSE": true, "CHANGELOG.md": true,
}

var namePattern = sdk.NamePattern

// Package is a parsed, validated .hmp. It is immutable.
type Package struct {
	Kind     Kind
	Name     string
	Version  string
	Manifest jsontext.Value // plugin.json or theme.json, as shipped
	// Digest is what the signature covers: a hash over every file name and
	// content hash except signature.json, so it does not depend on how the
	// zip was compressed.
	Digest [32]byte
	// Signature is the embedded signature.json, nil when the package is unsigned.
	Signature *Signature
	// ScreenshotErr is why theme.json's "screenshot" was ignored (nil: valid or
	// absent). Parse stays lenient so installed themes keep loading; publishing
	// paths (theme check --registry) refuse on it.
	ScreenshotErr error
	// MenusErr is why theme.json's "menus" is invalid (nil: valid or absent).
	// Parse stays lenient like ScreenshotErr; theme check and pack refuse on it.
	MenusErr error
	// StringsErr is why theme.json's "strings" is invalid (nil: valid or
	// absent). Parse stays lenient like MenusErr; theme check and pack refuse on it.
	StringsErr error
	// CSPErr is why theme.json's "csp" font or style host lists are invalid
	// (nil: valid or absent). Parse stays lenient like MenusErr; theme check
	// and pack refuse on it.
	CSPErr error

	data []byte
	zr   *zip.Reader
}

// Data is the archive bytes the package was parsed from.
func (p *Package) Data() []byte { return p.data }

// SHA256 is the hash of the archive bytes (what registries list).
func (p *Package) SHA256() [32]byte { return sha256.Sum256(p.data) }

// FS is the package's files (without signature.json). Reads decompress on
// demand; Parse already read every file once, so they cannot fail on a lying
// header.
func (p *Package) FS() fs.FS { return packageFS{p.zr} }

// ReadFile returns one file of the package.
func (p *Package) ReadFile(name string) ([]byte, error) { return fs.ReadFile(p.FS(), name) }

// Has reports whether the package holds the file.
func (p *Package) Has(name string) bool {
	_, err := fs.Stat(p.FS(), name)
	return err == nil
}

// Wasm returns plugin.wasm of a plugin package.
func (p *Package) Wasm() ([]byte, error) { return p.ReadFile(PluginWasm) }

// PluginManifest decodes plugin.json of a plugin package.
func (p *Package) PluginManifest() (sdk.Manifest, error) {
	var m sdk.Manifest
	if p.Kind != KindPlugin {
		return m, errors.New("not a plugin package")
	}
	err := decodeManifest(p.Manifest, &m)
	return m, err
}

// decodeManifest reads a plugin manifest the way the plugin host does.
func decodeManifest(raw []byte, m *sdk.Manifest) error { return plugmanifest.Decode(raw, m) }

// checkManifestNames refuses a plugin manifest that is ambiguous: two members
// that name one field, or a member that only the v2 folding (ignoring "_" and
// "-") would bind to a field. Such a manifest reads differently in other
// readers, so what the owner confirms could differ from what is enforced.
func checkManifestNames(raw []byte) error {
	_, changes, err := keynorm.Normalise(plugmanifest.ReplaceInvalidUTF8(raw), plugmanifest.Shape())
	if err != nil {
		return err
	}
	for _, c := range changes {
		if c.Dropped {
			return fmt.Errorf("member %q repeats %q", c.From, c.To)
		}
	}
	var strict, folded sdk.Manifest
	if err := decodeManifest(raw, &strict); err != nil {
		return err
	}
	if err := jsonx.UnmarshalPinned(raw, &folded); err != nil {
		return err
	}
	if !reflect.DeepEqual(strict, folded) {
		return errors.New(`a member name differs from its field only by "_" or "-"`)
	}
	return nil
}

// ThemeMeta is the part of theme.json the host reads.
type ThemeMeta struct {
	Name           string         `json:"name"`
	Version        string         `json:"version"`
	Description    string         `json:"description,omitempty"`
	SettingsSchema jsontext.Value `json:"settings_schema,omitzero"`
	// Screenshot is an optional preview image under assets/, see ValidateScreenshot.
	Screenshot string `json:"screenshot,omitempty"`
	// Menus declares menu locations, see menu.ParseDecl.
	Menus jsontext.Value `json:"menus,omitzero"`
	// Strings declares the theme's UI strings, see themestrings.ParseDecl.
	Strings jsontext.Value `json:"strings,omitzero"`
	// CSP holds the font and style hosts (and strictScripts), see themecsp.Parse.
	CSP jsontext.Value `json:"csp,omitzero"`
}

// ThemeMeta decodes theme.json of a theme package.
func (p *Package) ThemeMeta() (ThemeMeta, error) {
	var m ThemeMeta
	if p.Kind != KindTheme {
		return m, errors.New("not a theme package")
	}
	err := jsonx.UnmarshalPinned(p.Manifest, &m)
	if p.ScreenshotErr != nil {
		m.Screenshot = ""
	}
	return m, err
}

// LanguagePack decodes language-pack.json and the catalogs of a language pack.
func (p *Package) LanguagePack() (*LanguagePack, error) {
	if p.Kind != KindLanguagePack {
		return nil, errors.New("not a language pack")
	}
	catalogs := map[string][]byte{}
	for _, name := range []string{catalogDir + "/" + i18n.ScopePublic + ".json", catalogDir + "/" + i18n.ScopeAdmin + ".json"} {
		if b, err := p.ReadFile(name); err == nil {
			catalogs[name] = b
		}
	}
	return parseLanguagePack(p.Manifest, catalogs)
}

// Kit decodes kit.json of a kit package.
func (p *Package) Kit() (*Kit, error) {
	if p.Kind != KindKit {
		return nil, errors.New("not a kit package")
	}
	return parseKit(p.Manifest)
}

// packageFS hides signature.json from consumers of the package's files.
type packageFS struct{ zr *zip.Reader }

func (f packageFS) Open(name string) (fs.File, error) {
	if name == SignatureFile {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	return f.zr.Open(name)
}

// ParseError is a package that was refused; its message is safe to show.
type ParseError struct {
	Msg string
	err error // the cause, when callers can act on its type
}

func (e *ParseError) Error() string { return "package: " + e.Msg }

// Unwrap returns the cause, so errors.As can reach it (a *i18n.FormatError).
func (e *ParseError) Unwrap() error { return e.err }

// readEntry inflates one entry, at most limit+1 bytes, and reports how many
// compressed bytes the stream consumed. The sizes and checksum in the header
// are checked against what was read.
func readEntry(f *zip.File, limit int64) ([]byte, int64, error) {
	raw, err := f.OpenRaw()
	if err != nil {
		return nil, 0, err
	}
	cr := &countingByteReader{r: bufio.NewReader(raw)}
	var src io.Reader
	switch f.Method {
	case zip.Store:
		src = cr
	case zip.Deflate:
		fr := flate.NewReader(cr)
		defer fr.Close()
		src = fr
	default:
		return nil, 0, fmt.Errorf("unsupported compression method %d", f.Method)
	}
	b, err := io.ReadAll(io.LimitReader(src, limit+1))
	if err != nil {
		return nil, 0, err
	}
	if int64(len(b)) > limit {
		return b, cr.n, nil // the caller reports which limit it broke
	}
	if uint64(len(b)) != f.UncompressedSize64 || crc32.ChecksumIEEE(b) != f.CRC32 {
		return nil, 0, errors.New("the contents do not match the archive header")
	}
	return b, cr.n, nil
}

// countingByteReader counts the bytes read through it (flate takes single
// bytes from an io.ByteReader, so the count is what the stream consumed).
type countingByteReader struct {
	r *bufio.Reader
	n int64
}

func (c *countingByteReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

func (c *countingByteReader) ReadByte() (byte, error) {
	b, err := c.r.ReadByte()
	if err == nil {
		c.n++
	}
	return b, err
}

// checkEnvelope refuses what the signed digest does not cover and what costs
// memory before the entry cap could apply: data before the first entry, an
// archive comment, and more central-directory records than the limit.
func checkEnvelope(raw []byte, lim Limits) error {
	if !bytes.HasPrefix(raw, []byte("PK\x03\x04")) {
		return refuse("not a valid zip archive: it must start with its first entry")
	}
	// The end-of-central-directory record is 22 bytes plus the comment; with no
	// comment it is the last 22 bytes.
	if len(raw) < 22 || !bytes.HasPrefix(raw[len(raw)-22:], []byte("PK\x05\x06")) {
		if bytes.Contains(raw[max(0, len(raw)-22-0xffff):], []byte("PK\x05\x06")) {
			return refuse("an archive comment is not allowed")
		}
		return refuse("not a valid zip archive")
	}
	eocd := raw[len(raw)-22:]
	if int(binary.LittleEndian.Uint16(eocd[20:])) != 0 {
		return refuse("an archive comment is not allowed")
	}
	if n := int(binary.LittleEndian.Uint16(eocd[10:])); n > lim.Entries {
		return refuse("more than %d entries", lim.Entries)
	}
	return nil
}

// ParseNew is Parse for a package that enters the system (upload, registry
// download, index build, pack). It also refuses an ambiguous plugin.json, see
// checkManifestNames. Parse alone reads a package that is already installed
// and must keep loading it, so it stays tolerant.
func ParseNew(raw []byte, lim Limits) (*Package, error) {
	p, err := Parse(raw, lim)
	if err != nil {
		return nil, err
	}
	if p.Kind == KindPlugin {
		if err := checkManifestNames(p.Manifest); err != nil {
			return nil, refuse("%s: %v", PluginManifest, err)
		}
		if man, err := p.PluginManifest(); err == nil && !man.License.Valid() {
			return nil, refuse("%s: license %q (want \"\" or %q)", PluginManifest, string(man.License), sdk.LicenseCommercial)
		}
	}
	return p, nil
}

func refuse(format string, a ...any) error { return &ParseError{Msg: fmt.Sprintf(format, a...)} }

// refuseWrap is refuse that keeps err reachable with errors.As.
func refuseWrap(err error, format string, a ...any) error {
	return &ParseError{Msg: fmt.Sprintf(format, a...), err: err}
}

// Parse validates raw as a .hmp: zip safety (no traversal, links, odd names,
// oversized or highly compressed entries), the layout, and the manifest. It
// does not check the signature; see TrustSet.Verify and Manager.Install.
func Parse(raw []byte, lim Limits) (*Package, error) {
	if int64(len(raw)) > lim.Archive {
		return nil, refuse("archive is larger than %d bytes", lim.Archive)
	}
	if err := checkEnvelope(raw, lim); err != nil {
		return nil, err
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, refuse("not a valid zip archive: %v", err)
	}
	if len(zr.File) > lim.Entries {
		return nil, refuse("more than %d entries", lim.Entries)
	}
	// A language pack is capped at the pack size, so Parse never inflates more
	// for it than that.
	if slices.ContainsFunc(zr.File, func(f *zip.File) bool { return f.Name == LanguagePackManifest }) {
		if int64(len(raw)) > i18n.PackMaxBytes {
			return nil, refuse("a language pack is larger than %d bytes", i18n.PackMaxBytes)
		}
		lim.File, lim.Total = min(lim.File, i18n.PackMaxBytes), min(lim.Total, i18n.PackMaxBytes)
	}
	type entry struct {
		name string
		sum  [32]byte
		size int
	}
	var (
		entries  []entry
		seen     = map[string]bool{}
		total    int64
		manifest []byte
		kinds    []Kind
		sigRaw   []byte
		hasWasm  bool
		// anyWidgets: an entry under widgets/ (a theme may hold none);
		// hasWidgetFiles: a file there (a widget-only plugin needs one).
		anyWidgets, hasWidgetFiles bool
		// anyTags: an entry under tags/; tagFiles: the files there; otherDir:
		// the first other package directory (a tag pack may hold none).
		anyTags  bool
		tagFiles int
		otherDir string
		// firstDir: the first directory of any kind (a kit may hold none).
		firstDir string
		// firstCatalog: the first catalog/ entry (only a language pack may hold
		// any); nonCatalogDir: the first directory other than catalog/;
		// catalogs: the catalog/ entries by name (nil for a directory).
		firstCatalog, nonCatalogDir string
		catalogs                    = map[string][]byte{}
		assets                      = map[string][]byte{} // assets/ contents, for the screenshot check
	)
	for _, f := range zr.File {
		name := f.Name
		isDir := strings.HasSuffix(name, "/")
		clean := strings.TrimSuffix(name, "/")
		if err := checkName(clean, lim); err != nil {
			return nil, err
		}
		if f.Flags&0x1 != 0 {
			return nil, refuse("%s: encrypted entry", name)
		}
		if mode := f.Mode(); mode&(os.ModeSymlink|os.ModeDevice|os.ModeNamedPipe|os.ModeSocket|os.ModeIrregular) != 0 {
			return nil, refuse("%s: not a regular file (links and special files are refused)", name)
		}
		key := strings.ToLower(clean)
		if seen[key] {
			return nil, refuse("%s: duplicate entry", name)
		}
		seen[key] = true
		if !strings.Contains(clean, "/") && !isDir {
			if !topFiles[clean] {
				return nil, refuse("%s: not a file a package may hold at its root", name)
			}
		} else if top := strings.SplitN(clean, "/", 2)[0]; top == catalogDir {
			if firstCatalog == "" {
				firstCatalog = name
			}
			if clean != catalogDir {
				catalogs[clean] = nil
			}
		} else if !topDirs[top] {
			return nil, refuse("%s: not in a directory a package may hold", name)
		} else if nonCatalogDir == "" {
			nonCatalogDir = top + "/"
		}
		if clean == "widgets" || strings.HasPrefix(clean, "widgets/") {
			if err := checkWidgetEntry(clean, isDir); err != nil {
				return nil, err
			}
			anyWidgets = true
			if !isDir {
				hasWidgetFiles = true
			}
		}
		if clean == tagsDir || strings.HasPrefix(clean, tagsDir+"/") {
			if err := checkTagEntry(clean, isDir); err != nil {
				return nil, err
			}
			anyTags = true
			if !isDir {
				tagFiles++
			}
		} else if top := strings.SplitN(clean, "/", 2)[0]; (isDir || strings.Contains(clean, "/")) && otherDir == "" {
			otherDir = top + "/"
		}
		if firstDir == "" && (isDir || strings.Contains(clean, "/")) {
			firstDir = strings.SplitN(clean, "/", 2)[0] + "/"
		}
		if isDir {
			if f.UncompressedSize64 != 0 {
				return nil, refuse("%s: directory with content", name)
			}
			continue
		}
		if f.UncompressedSize64 > uint64(lim.File) {
			return nil, refuse("%s: larger than %d bytes", name, lim.File)
		}
		// Read what is really there, bounded: the header is not trusted.
		limit := min(lim.File, lim.Total-total)
		b, compressed, err := readEntry(f, limit)
		if err != nil {
			return nil, refuse("%s: %v", name, err)
		}
		if int64(len(b)) > limit {
			if int64(len(b)) > lim.File {
				return nil, refuse("%s: larger than %d bytes", name, lim.File)
			}
			return nil, refuse("archive expands to more than %d bytes", lim.Total)
		}
		// The ratio uses the compressed bytes the stream really took.
		if int64(len(b)) > lim.RatioFloor && compressed > 0 && int64(len(b))/compressed > lim.Ratio {
			return nil, refuse("%s: compression ratio above %d:1 (zip bomb)", name, lim.Ratio)
		}
		total += int64(len(b))
		if strings.HasPrefix(clean, "assets/") {
			assets[clean] = b
		}
		switch clean {
		case PluginManifest:
			manifest, kinds = b, append(kinds, KindPlugin)
		case ThemeManifest:
			manifest, kinds = b, append(kinds, KindTheme)
		case KitManifest:
			manifest, kinds = b, append(kinds, KindKit)
		case LanguagePackManifest:
			manifest, kinds = b, append(kinds, KindLanguagePack)
		case SignatureFile:
			sigRaw = b
			continue // not part of the digest
		case PluginWasm:
			hasWasm = true
		}
		if _, ok := catalogs[clean]; ok {
			catalogs[clean] = b
		}
		entries = append(entries, entry{clean, sha256.Sum256(b), len(b)})
	}
	if len(kinds) != 1 {
		return nil, refuse("a package holds exactly one of %s, %s, %s or %s", PluginManifest, ThemeManifest, KitManifest, LanguagePackManifest)
	}
	if kinds[0] != KindLanguagePack && firstCatalog != "" {
		return nil, refuse("%s: not in a directory a package may hold", firstCatalog)
	}
	p := &Package{Kind: kinds[0], Manifest: manifest, data: raw, zr: zr}
	switch p.Kind {
	case KindPlugin:
		if anyTags {
			if err := tagPackContentError(otherDir, hasWasm); err != nil {
				return nil, err
			}
			if tagFiles == 0 {
				return nil, refuse("tags/: holds no tag files")
			}
			if tagFiles > maxPackTags {
				return nil, refuse("tags/: a package holds at most %d tag files", maxPackTags)
			}
			if err := p.tagPackManifestError(); err != nil {
				return nil, err
			}
		} else if !hasWasm && !hasWidgetFiles {
			return nil, refuse("a plugin package needs %s (or widgets/ or tags/)", PluginWasm)
		}
		m, err := p.PluginManifest()
		if err != nil {
			return nil, refuse("%s: %v", PluginManifest, err)
		}
		if err := m.Validate(); err != nil {
			return nil, refuse("%s: %v", PluginManifest, err)
		}
		p.Name, p.Version = m.Name, m.Version
	case KindTheme:
		if hasWasm {
			return nil, refuse("a theme package cannot hold %s", PluginWasm)
		}
		if anyWidgets {
			return nil, refuse("a theme package cannot hold widgets/")
		}
		if anyTags {
			return nil, refuse("a theme package cannot hold tags/")
		}
		m, err := p.ThemeMeta()
		if err != nil {
			return nil, refuse("%s: %v", ThemeManifest, err)
		}
		if !namePattern.MatchString(m.Name) {
			return nil, refuse("%s: invalid theme name %q (want %s)", ThemeManifest, m.Name, namePattern)
		}
		if !semverPattern.MatchString(m.Version) {
			return nil, refuse("%s: version %q is not semver", ThemeManifest, m.Version)
		}
		if m.Screenshot != "" {
			p.ScreenshotErr = ValidateScreenshot(m.Screenshot, assets)
		}
		_, p.MenusErr = menu.ParseDecl(m.Menus)
		_, p.StringsErr = themestrings.ParseDecl(m.Strings)
		_, p.CSPErr = themecsp.Parse(m.CSP)
		p.Name, p.Version = m.Name, m.Version
	case KindKit:
		if hasWasm {
			return nil, refuse("a kit package cannot hold %s", PluginWasm)
		}
		if firstDir != "" {
			return nil, refuse("a kit package holds no directories (found %s)", firstDir)
		}
		k, err := p.Kit()
		if err != nil {
			return nil, refuse("%s: %v", KitManifest, err)
		}
		p.Name, p.Version = k.Name, k.Version
	case KindLanguagePack:
		if hasWasm {
			return nil, refuse("a language pack cannot hold %s", PluginWasm)
		}
		if nonCatalogDir != "" {
			return nil, refuse("a language pack holds only %s/ (found %s)", catalogDir, nonCatalogDir)
		}
		lp, err := parseLanguagePack(manifest, catalogs)
		if err != nil {
			return nil, err
		}
		p.Name, p.Version = strings.ToLower(lp.Tag), lp.Version
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].name < entries[j].name })
	h := sha256.New()
	for _, e := range entries {
		fmt.Fprintf(h, "%s\x00%d\x00", e.name, e.size)
		h.Write(e.sum[:])
	}
	copy(p.Digest[:], h.Sum(nil))
	if sigRaw != nil {
		var s Signature
		if err := jsonx.UnmarshalPinned(sigRaw, &s); err != nil {
			return nil, refuse("%s: %v", SignatureFile, err)
		}
		p.Signature = &s
	}
	return p, nil
}

var semverPattern = regexp.MustCompile(`^\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$`)

// checkName refuses entry names that could escape or confuse an extractor, even
// though nothing is extracted to disk.
func checkName(name string, lim Limits) error {
	switch {
	case name == "":
		return refuse("empty entry name")
	case len(name) > lim.Path:
		return refuse("entry name longer than %d bytes", lim.Path)
	case !utf8.ValidString(name):
		return refuse("entry name is not valid UTF-8")
	case strings.ContainsAny(name, "\\\x00:") || strings.ContainsFunc(name, func(r rune) bool { return r < 0x20 || r == 0x7f }):
		return refuse("%q: entry name has a backslash, colon or control character", name)
	case strings.HasPrefix(name, "/"):
		return refuse("%q: absolute path", name)
	case !fs.ValidPath(name) || path.Clean(name) != name:
		return refuse("%q: path traversal or unclean path", name)
	}
	for _, seg := range strings.Split(name, "/") {
		if strings.HasPrefix(seg, ".") {
			return refuse("%q: hidden files are not allowed", name)
		}
	}
	return nil
}
