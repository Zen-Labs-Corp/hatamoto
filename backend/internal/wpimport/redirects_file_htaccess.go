package wpimport

import (
	"bufio"
	"bytes"
	"strconv"
	"strings"
)

// OriginApache marks rules read from an Apache .htaccess file, such as the
// "Export to .htaccess" file of Rank Math's Redirections screen.
const OriginApache = "Apache .htaccess file"

// looksLikeHtaccess reports whether data holds Apache redirect directives.
func looksLikeHtaccess(data []byte) bool {
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), MaxRedirectsFileBytes)
	for sc.Scan() {
		switch strings.ToLower(firstField(sc.Text())) {
		case "rewriterule", "redirect", "redirectmatch", "redirectpermanent", "redirecttemp":
			return true
		}
	}
	return false
}

func firstField(line string) string {
	f := strings.Fields(line)
	if len(f) == 0 {
		return ""
	}
	return f[0]
}

// redirectsFromHtaccess reads the redirect lines of an Apache file. Only two
// shapes become rules: a RewriteRule whose pattern is a plain path with the
// anchors Rank Math writes ("^old\-page/?$", or "^old" for "starts with"),
// with an [R=code] flag, and a "Redirect <code> /old /new" line. Every other
// RewriteRule or RedirectMatch is listed as skipped with its reason; nothing
// is guessed. Comments, RewriteEngine, RewriteBase and <IfModule> are ignored.
func redirectsFromHtaccess(data []byte) []rawRedirect {
	var out []rawRedirect
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), MaxRedirectsFileBytes)
	cond := ""
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 0 || strings.HasPrefix(f[0], "#") {
			continue
		}
		switch strings.ToLower(f[0]) {
		case "rewritecond":
			if len(f) > 1 && strings.EqualFold(f[1], "%{QUERY_STRING}") {
				cond = "query"
			} else {
				cond = "other"
			}
		case "rewriterule":
			out = append(out, htaccessRewrite(f[1:], cond))
			cond = ""
		case "redirect", "redirectpermanent", "redirecttemp":
			out = append(out, htaccessRedirect(f))
		case "redirectmatch":
			raw := rawRedirect{regex: true, enabled: true, actionType: "url", matchType: "url"}
			if len(f) > 2 {
				raw.source, raw.target = f[len(f)-2], f[len(f)-1]
			}
			out = append(out, raw)
		}
	}
	return out
}

// htaccessRewrite reads "RewriteRule pattern target [flags]".
func htaccessRewrite(args []string, cond string) rawRedirect {
	if len(args) < 2 || strings.HasPrefix(args[1], "[") {
		return unknownRaw(strings.Join(args, " ")) // no target
	}
	pattern, target, flags := args[0], args[1], ""
	if len(args) > 2 {
		flags = strings.ToUpper(strings.Trim(args[2], "[]"))
	}
	raw := rawRedirect{target: target, enabled: true, actionType: "url", matchType: "url", code: 0}
	code, redirects := 0, false
	for _, fl := range strings.Split(flags, ",") {
		fl = strings.TrimSpace(fl)
		switch {
		case fl == "R":
			code, redirects = 302, true // Apache's default
		case strings.HasPrefix(fl, "R="):
			n, err := strconv.Atoi(strings.TrimPrefix(fl, "R="))
			if err != nil {
				return unknownRaw(pattern)
			}
			code, redirects = n, true
		case fl == "G":
			code, redirects = 410, true
		}
	}
	src, match, ok := plainRewritePattern(pattern)
	raw.source = leadingSlash(src)
	raw.target = leadingSlash(target)
	switch {
	case !redirects:
		raw.actionType = "rewrite" // an internal rewrite, not a redirect
	case code == 410 || target == "-":
		raw.actionType, raw.code = "error", code
	default:
		raw.code = code
	}
	if !ok {
		raw.source, raw.regex = pattern, true
	}
	raw.matchType = match
	switch cond {
	case "query":
		raw.source += "?" // listed as a query match
	case "other":
		raw.matchType = "conditional" // listed as a "conditional match"
	}
	return raw
}

// plainRewritePattern undoes the escaping of a RewriteRule pattern built from
// a plain path, as Rank Math writes them: "^path/?$" (exact), "^path"
// (starts with), "path/?$" (ends with) and "^(.*)path(.*)$" (contains). ok is
// false for any other regular expression.
func plainRewritePattern(p string) (path, match string, ok bool) {
	match = "url"
	switch {
	case strings.HasPrefix(p, "^(.*)") && strings.HasSuffix(p, "(.*)$"):
		p, match = strings.TrimSuffix(strings.TrimPrefix(p, "^(.*)"), "(.*)$"), "contains"
	case strings.HasPrefix(p, "^") && strings.HasSuffix(p, "/?$"):
		p = strings.TrimSuffix(strings.TrimPrefix(p, "^"), "/?$")
	case strings.HasPrefix(p, "^") && strings.HasSuffix(p, "$") && !strings.HasSuffix(p, `\$`):
		p = strings.TrimSuffix(strings.TrimPrefix(p, "^"), "$")
	case strings.HasPrefix(p, "^"):
		p, match = strings.TrimPrefix(p, "^"), "start"
	case strings.HasSuffix(p, "/?$"):
		p, match = strings.TrimSuffix(p, "/?$"), "end"
	default:
		return "", "", false
	}
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		c := p[i]
		if c == '\\' {
			if i+1 == len(p) {
				return "", "", false
			}
			i++
			b.WriteByte(p[i])
			continue
		}
		if strings.IndexByte(`.+*?[]^$(){}|`, c) >= 0 {
			return "", "", false
		}
		b.WriteByte(c)
	}
	if b.Len() == 0 {
		return "", "", false
	}
	return b.String(), match, true
}

// htaccessRedirect reads "Redirect [status] /old target" (mod_alias). Apache
// also forwards the paths below /old; the rule covers /old itself.
func htaccessRedirect(f []string) rawRedirect {
	args := f[1:]
	code := 302
	if strings.EqualFold(f[0], "redirectpermanent") {
		code = 301
	}
	if strings.EqualFold(f[0], "redirect") && len(args) > 0 {
		switch s := strings.ToLower(args[0]); s {
		case "permanent":
			code, args = 301, args[1:]
		case "temp":
			code, args = 302, args[1:]
		case "seeother":
			code, args = 303, args[1:]
		case "gone":
			code, args = 410, args[1:]
		default:
			if n, err := strconv.Atoi(s); err == nil {
				code, args = n, args[1:]
			}
		}
	}
	raw := rawRedirect{code: code, enabled: true, actionType: "url", matchType: "url"}
	if code == 410 || code == 451 {
		raw.actionType = "error"
		if len(args) > 0 {
			raw.source = args[0]
		}
		return raw
	}
	if len(args) != 2 {
		return unknownRaw(strings.Join(args, " "))
	}
	raw.source, raw.target = args[0], args[1]
	return raw
}
