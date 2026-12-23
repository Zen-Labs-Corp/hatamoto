package wpimport

import (
	"bytes"
	"encoding/csv"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/redirect"
)

// MaxRedirectsFileBytes caps an uploaded redirects export file.
const MaxRedirectsFileBytes = 1 << 20

// ErrRedirectsFileFormat means the file is not a supported redirects export.
var ErrRedirectsFileFormat = errors.New("not a supported redirects file")

// MaxRedirectRules caps the usable rules one file may add.
const MaxRedirectRules = 5000

var errRedirectsFormat = fmt.Errorf("%w: expected a Redirection, Rank Math or Yoast Premium export (.json or .csv) or an Apache .htaccess file", ErrRedirectsFileFormat)

// Stable skip reasons shared by the parser, the report and the tests. Action
// and match skips are built from the plugin's own words: "410 action",
// "pass action", "login match".
const (
	SkipRegex        = "regex rule"
	SkipQuery        = "query match"
	SkipWildcard     = "wildcard character in source"
	SkipSelf         = "points to itself"
	SkipDuplicate    = "duplicate source"
	SkipNoSource     = "no source"
	SkipUnsafeTarget = "unsafe target"
	SkipUnsafeSource = "unsafe source"
	// SkipUnknownShape marks a row of a recognised export whose fields fit
	// no documented shape. It is skipped, never guessed into a rule.
	SkipUnknownShape = "unknown shape"
)

// Origin labels say which export format a rule came from.
const (
	OriginRedirection = "Redirection file"
	OriginRankMath    = "Rank Math file"
	OriginYoast       = "Yoast Premium file"
	// OriginRedirectionSite marks rules read from the Redirection plugin over
	// the REST API of the old site, with no file.
	OriginRedirectionSite = "Redirection plugin on the old site"
)

// RedirectRule is one redirect the file asks for. Source is kept as written
// (it may be host-absolute; the import phase strips the old host).
type RedirectRule struct {
	Source, Target string
	Code           int
	Regex, Enabled bool
	Origin         string
}

// RedirectSkip is a rule the importer cannot represent, with a stable reason.
type RedirectSkip struct {
	Source, Target, Reason string
}

// RedirectsFile is the parsed export: usable rules plus everything skipped.
type RedirectsFile struct {
	Rules   []RedirectRule
	Skipped []RedirectSkip
	// Origin is the export format; one per file.
	Origin string
	// UnknownShape counts rows of the recognised format that fit no
	// documented shape (they are also in Skipped).
	UnknownShape int
	// OverLimit counts usable rules dropped after the first MaxRedirectRules.
	OverLimit int
	// keepWildcards lets * sources through (the Redirects screen; the store validates them).
	keepWildcards bool
}

// RedirectsFromRedirectionREST builds the rules from the items and groups the
// Redirection plugin's REST API returned, with the same checks as a file.
func RedirectsFromRedirectionREST(items, groups []any) *RedirectsFile {
	out := &RedirectsFile{Origin: OriginRedirectionSite}
	seen := map[string]bool{}
	for _, raw := range redirectionRaws(items, groups) {
		out.add(raw, seen)
	}
	return out
}

// isFalse is true for a JSON false (or "0" / "false"); absent is not false.
func isFalse(v any) bool {
	b, ok := boolOf(v)
	return ok && !b
}

// ParseRedirectsFile parses a Redirection, Rank Math or Yoast Premium export
// (JSON or CSV), or the redirect lines of an Apache .htaccess file. Data
// only, never executed. Rules the importer cannot represent become Skipped
// entries; they never fail the file.
func ParseRedirectsFile(r io.Reader) (*RedirectsFile, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxRedirectsFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read redirects file: %w", err)
	}
	if len(data) > MaxRedirectsFileBytes {
		return nil, fmt.Errorf("%w: file is larger than 1 MiB", ErrRedirectsFileFormat)
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	trimmed := bytes.TrimSpace(data)
	var raws []rawRedirect
	var origin string
	if len(trimmed) > 0 && trimmed[0] == '{' {
		raws, origin, err = redirectsFromJSON(trimmed)
	} else if looksLikeHtaccess(trimmed) {
		raws, origin = redirectsFromHtaccess(trimmed), OriginApache
	} else {
		raws, origin, err = redirectsFromCSV(trimmed)
	}
	if err != nil {
		return nil, err
	}
	out := &RedirectsFile{Origin: origin}
	seen := map[string]bool{}
	for _, raw := range raws {
		out.add(raw, seen)
	}
	return out, nil
}

// rawRedirect is one rule before classification, whichever format it came from.
type rawRedirect struct {
	source, target string
	regex, enabled bool
	actionType     string
	code           int
	matchType      string
	unknown        bool // the row fits no documented shape
	line           int  // 1-based line in the file; set by the Redirects screen reader only
}

func (f *RedirectsFile) add(raw rawRedirect, seen map[string]bool) {
	skip := func(reason string) {
		f.Skipped = append(f.Skipped, RedirectSkip{Source: raw.source, Target: raw.target, Reason: reason})
	}
	if raw.unknown {
		skip(SkipUnknownShape)
		f.UnknownShape++
		return
	}
	switch {
	case raw.regex:
		skip(SkipRegex)
		return
	case raw.actionType != "url":
		if raw.actionType == "error" && raw.code != 0 {
			skip(fmt.Sprintf("%d action", raw.code))
		} else {
			skip(raw.actionType + " action")
		}
		return
	case !redirect.ValidStatusCode(raw.code):
		skip(fmt.Sprintf("%d action", raw.code))
		return
	case raw.matchType != "url":
		skip(raw.matchType + " match")
		return
	case raw.source == "":
		skip(SkipNoSource)
		return
	case strings.Contains(raw.source, "?"):
		skip(SkipQuery)
		return
	case strings.Contains(raw.source, "*") && !f.keepWildcards:
		skip(SkipWildcard)
		return
	case !safeRedirectSource(raw.source):
		skip(SkipUnsafeSource)
		return
	case !safeRedirectTarget(raw.target):
		skip(SkipUnsafeTarget)
		return
	}
	host, path := splitRedirectURL(raw.source)
	key := redirect.Normalise(path)
	if tHost, tPath, ok := relativeTarget(raw.target); ok && redirect.Normalise(tPath) == key && (tHost == "" || tHost == host) {
		skip(SkipSelf)
		return
	}
	if seen[key] {
		skip(SkipDuplicate)
		return
	}
	seen[key] = true
	if len(f.Rules) >= MaxRedirectRules {
		f.OverLimit++
		return
	}
	f.Rules = append(f.Rules, RedirectRule{
		Source: raw.source, Target: raw.target, Code: raw.code,
		Enabled: raw.enabled, Origin: f.Origin,
	})
}

// splitRedirectURL returns the lowercased host (empty for a path) and the path.
func splitRedirectURL(s string) (host, path string) {
	if hasHTTPScheme(s) {
		if u, err := url.Parse(s); err == nil {
			return strings.ToLower(u.Hostname()), u.Path
		}
	}
	return "", s
}

// relativeTarget returns the host and path of a target that can name the same
// place as the source (no query, no fragment). ok is false otherwise.
func relativeTarget(t string) (host, path string, ok bool) {
	if strings.ContainsAny(t, "?#") {
		return "", "", false
	}
	host, path = splitRedirectURL(t)
	return host, path, true
}

func hasHTTPScheme(s string) bool {
	l := strings.ToLower(s)
	return strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://")
}

// isLocalPath reports whether s is a site-local path: it starts with a single
// slash that is not followed by another slash or a backslash, so "//host" and
// "/\host" (which browsers read as another host) are not local.
func isLocalPath(s string) bool {
	if len(s) == 0 || s[0] != '/' {
		return false
	}
	return len(s) == 1 || (s[1] != '/' && s[1] != '\\')
}

// safeRedirectSource accepts a local path or an absolute http(s) URL. Any other
// value starting with a slash (such as "//host") is not a source.
func safeRedirectSource(s string) bool {
	if s != "" && s[0] == '/' {
		return isLocalPath(s)
	}
	return true
}

// safeRedirectTarget accepts a single-slash site path or an absolute http(s) URL.
func safeRedirectTarget(t string) bool {
	if t == "" || strings.ContainsAny(t, "\\\x00\r\n\t") {
		return false
	}
	for _, r := range t {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	if t[0] == '/' {
		return isLocalPath(t)
	}
	if !hasHTTPScheme(t) {
		return false
	}
	u, err := url.Parse(t)
	return err == nil && u.Hostname() != ""
}

func redirectsFromJSON(data []byte) ([]rawRedirect, string, error) {
	var root map[string]any
	if err := jsonx.Unmarshal(data, &root, jsonx.ExactNumbers); err != nil {
		return nil, "", errRedirectsFormat
	}
	list, ok := root["redirects"].([]any)
	if !ok {
		if rm, ok := root["redirections"].([]any); ok {
			return rankMathFromJSON(rm), OriginRankMath, nil
		}
		return nil, "", errRedirectsFormat
	}
	groups, _ := root["groups"].([]any)
	return redirectionRaws(list, groups), OriginRedirection, nil
}

// redirectionRaws reads Redirection rules: the "redirects" and "groups" of its
// JSON export, or the items of its REST API (redirection/v1), which carry
// "enabled" where the export has "status".
func redirectionRaws(list, groups []any) []rawRedirect {
	disabledGroups := map[int]bool{}
	for _, g := range groups {
		m, _ := g.(map[string]any)
		id, ok := intOf(m["id"])
		if ok && (strings.EqualFold(strOf(m["status"]), "disabled") || isFalse(m["enabled"])) {
			disabledGroups[id] = true
		}
	}
	out := make([]rawRedirect, 0, len(list))
	for _, item := range list {
		m, _ := item.(map[string]any)
		raw := rawRedirect{
			source:     strings.TrimSpace(strOf(m["url"])),
			enabled:    !strings.EqualFold(strOf(m["status"]), "disabled") && !isFalse(m["enabled"]),
			actionType: strings.ToLower(strOf(m["action_type"])),
			matchType:  strings.ToLower(strOf(m["match_type"])),
		}
		if raw.source == "" {
			raw.source = strings.TrimSpace(strOf(m["match_url"]))
		}
		if raw.actionType == "" {
			raw.actionType = "url"
		}
		if raw.matchType == "" {
			raw.matchType = "url"
		}
		raw.code, _ = intOf(m["action_code"])
		if gid, ok := intOf(m["group_id"]); ok && disabledGroups[gid] {
			raw.enabled = false
		}
		raw.regex, _ = boolOf(m["regex"])
		if !raw.regex {
			md, _ := m["match_data"].(map[string]any)
			src, _ := md["source"].(map[string]any)
			raw.regex, _ = boolOf(src["flag_regex"])
		}
		switch ad := m["action_data"].(type) {
		case string:
			raw.target = strings.TrimSpace(ad)
		case map[string]any:
			raw.target = strings.TrimSpace(strOf(ad["url"]))
		}
		out = append(out, raw)
	}
	return out
}

func redirectsFromCSV(data []byte) ([]rawRedirect, string, error) {
	rd := csv.NewReader(bytes.NewReader(data))
	rd.LazyQuotes = true
	rd.FieldsPerRecord = -1
	header, err := rd.Read()
	if err != nil {
		return nil, "", errRedirectsFormat
	}
	col := map[string]int{}
	for i, h := range header {
		name := strings.ToLower(strings.TrimSpace(h))
		if _, dup := col[name]; !dup {
			col[name] = i
		}
	}
	_, hasSource := col["source"]
	_, hasTarget := col["target"]
	_, hasDestination := col["destination"]
	_, hasMatching := col["matching"]
	_, hasOrigin := col["origin"]
	switch {
	case hasSource && hasTarget:
	case hasSource && hasDestination && hasMatching:
		return rankMathFromCSV(rd, col), OriginRankMath, nil
	case hasOrigin && hasTarget && !hasSource:
		return yoastFromCSV(rd, col), OriginYoast, nil
	default:
		return nil, "", errRedirectsFormat
	}
	var out []rawRedirect
	for {
		rec, err := rd.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			// A malformed line is one bad rule, not a bad file.
			continue
		}
		get := func(name, def string) string {
			if i, ok := col[name]; ok && i < len(rec) {
				if v := strings.TrimSpace(rec[i]); v != "" {
					return v
				}
			}
			return def
		}
		raw := rawRedirect{
			source:     get("source", ""),
			target:     get("target", ""),
			enabled:    !strings.EqualFold(get("status", "enabled"), "disabled"),
			actionType: strings.ToLower(get("type", "url")),
			matchType:  strings.ToLower(get("match", "url")),
			code:       301,
		}
		raw.regex, _ = boolOf(get("regex", "0"))
		if c, err := strconv.Atoi(get("code", "301")); err == nil {
			raw.code = c
		} else {
			raw.code = 0
		}
		if raw.source == "" && raw.target == "" {
			continue // blank line
		}
		out = append(out, raw)
	}
	return out, OriginRedirection, nil
}

func strOf(v any) string {
	s, _ := v.(string)
	return s
}

// intOf reads a JSON number (exact raw text under jsonx.ExactNumbers, or a
// float64) or a numeric string.
func intOf(v any) (int, bool) {
	switch t := v.(type) {
	case jsontext.Value:
		n, err := strconv.Atoi(string(t))
		return n, err == nil
	case float64:
		return int(t), t == float64(int(t))
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(t))
		return n, err == nil
	}
	return 0, false
}

// boolOf reads a bool, a 0/1 number or a "0"/"1"/"true"/"false" string.
func boolOf(v any) (val, ok bool) {
	switch t := v.(type) {
	case bool:
		return t, true
	case string:
		switch strings.ToLower(strings.TrimSpace(t)) {
		case "1", "true":
			return true, true
		case "0", "false", "":
			return false, true
		}
		return false, false
	}
	n, ok := intOf(v)
	return n != 0, ok
}

// OriginRankMathSettings marks the redirections a Rank Math settings export
// carries (Status & Tools > Import & Export > Export Settings).
const OriginRankMathSettings = "Rank Math settings file"

// rankMathSettingsRedirects builds the rules of the "redirections" list of a
// Rank Math settings export, with the same checks as a redirects file.
func rankMathSettingsRedirects(list []any) *RedirectsFile {
	out := &RedirectsFile{Origin: OriginRankMathSettings}
	seen := map[string]bool{}
	for _, raw := range rankMathFromJSON(list) {
		out.add(raw, seen)
	}
	return out
}
