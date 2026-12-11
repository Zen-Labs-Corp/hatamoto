package wpimport

import (
	"encoding/csv"
	"errors"
	"io"
	"strconv"
	"strings"
)

// Rank Math and Yoast Premium readers. The layouts follow each plugin's
// documented export; a row that does not fit becomes an unknown-shape row
// (skipped and reported), never a guessed rule.

// actionForCode maps an HTTP code to the parser's action type: 410 and 451 are
// "error" actions (skipped with "<code> action"), everything else a redirect.
func actionForCode(raw *rawRedirect, code int) {
	raw.code = code
	raw.actionType = "url"
	if code == 410 || code == 451 {
		raw.actionType = "error"
	}
}

// applyComparison sets the match fields from a Rank Math comparison (or a
// Yoast format mapped to one). It reports false for an unknown comparison.
func applyComparison(raw *rawRedirect, comparison string) bool {
	switch comparison {
	case "exact", "plain":
		raw.matchType = "url"
	case "regex":
		raw.matchType = "url"
		raw.regex = true
	case "contains", "start", "end":
		raw.matchType = comparison
	default:
		return false
	}
	return true
}

// leadingSlash gives a bare path its leading slash (the plugins store relative
// sources and targets without one). Empty, local paths and
// http(s)-absolute values are unchanged, and so are values that start with a
// non-local "//", which the caller refuses.
func leadingSlash(p string) string {
	if p == "" || isLocalPath(p) || hasHTTPScheme(p) {
		return p
	}
	if p[0] == '/' {
		return p // "//host": not local, refused later as unsafe
	}
	return "/" + p
}

func unknownRaw(source string) rawRedirect {
	return rawRedirect{source: source, unknown: true}
}

func rankMathFromJSON(list []any) []rawRedirect {
	var out []rawRedirect
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			out = append(out, unknownRaw(""))
			continue
		}
		type src struct{ pattern, comparison string }
		var sources []src
		valid := true
		switch s := m["sources"].(type) {
		case []any:
			for _, e := range s {
				em, ok := e.(map[string]any)
				p, pok := em["pattern"].(string)
				c, cok := em["comparison"].(string)
				if !ok || !pok || !cok {
					valid = false
					break
				}
				sources = append(sources, src{p, c})
			}
		case string:
			maps, ok := phpSerializedSources(s)
			valid = ok
			for _, e := range maps {
				p, pok := e["pattern"]
				c, cok := e["comparison"]
				if !pok || !cok {
					valid = false
					break
				}
				sources = append(sources, src{p, c})
			}
		default:
			valid = false
		}
		code := 301
		if v, present := m["header_code"]; present {
			n, ok := intOf(v)
			if !ok {
				valid = false
			}
			code = n
		}
		if !valid || len(sources) == 0 {
			first := ""
			if len(sources) > 0 {
				first = sources[0].pattern
			}
			out = append(out, unknownRaw(first))
			continue
		}
		target := leadingSlash(strings.TrimSpace(strOf(m["url_to"])))
		enabled := strings.EqualFold(strOf(m["status"]), "active")
		for _, s := range sources {
			raw := rawRedirect{
				source:  strings.TrimSpace(s.pattern),
				target:  target,
				enabled: enabled,
			}
			actionForCode(&raw, code)
			if !applyComparison(&raw, strings.ToLower(strings.TrimSpace(s.comparison))) {
				raw = unknownRaw(raw.source)
				raw.target = target
			} else if !raw.regex {
				raw.source = leadingSlash(raw.source)
			}
			out = append(out, raw)
		}
	}
	return out
}

// csvRows reads the remaining records, skipping malformed lines (one bad rule,
// not a bad file) and calling fn with a field getter for each.
func csvRows(rd *csv.Reader, col map[string]int, fn func(get func(name string) string)) {
	for {
		rec, err := rd.Read()
		if errors.Is(err, io.EOF) {
			return
		}
		if err != nil {
			continue
		}
		fn(func(name string) string {
			if i, ok := col[name]; ok && i < len(rec) {
				return strings.TrimSpace(rec[i])
			}
			return ""
		})
	}
}

// rankMathFromCSV reads id,source,matching,destination,type,category,status,ignore.
func rankMathFromCSV(rd *csv.Reader, col map[string]int) []rawRedirect {
	var out []rawRedirect
	csvRows(rd, col, func(get func(string) string) {
		source, target := get("source"), leadingSlash(get("destination"))
		if source == "" && target == "" {
			return // blank line
		}
		raw := rawRedirect{
			source:  source,
			target:  target,
			enabled: strings.EqualFold(get("status"), "active"),
		}
		code := 301
		if t := get("type"); t != "" {
			n, err := strconv.Atoi(t)
			if err != nil {
				u := unknownRaw(raw.source)
				u.target = target
				out = append(out, u)
				return
			}
			code = n
		}
		actionForCode(&raw, code)
		if !applyComparison(&raw, strings.ToLower(get("matching"))) {
			u := unknownRaw(raw.source)
			u.target = target
			out = append(out, u)
			return
		}
		if !raw.regex {
			raw.source = leadingSlash(raw.source)
		}
		out = append(out, raw)
	})
	return out
}

// yoastFromCSV reads Origin,Target,Type,Format (Format: plain or regex).
func yoastFromCSV(rd *csv.Reader, col map[string]int) []rawRedirect {
	var out []rawRedirect
	csvRows(rd, col, func(get func(string) string) {
		origin, target := get("origin"), leadingSlash(get("target"))
		if origin == "" && target == "" {
			return // blank line
		}
		raw := rawRedirect{source: origin, target: target, enabled: true}
		code, err := strconv.Atoi(get("type"))
		if err != nil {
			u := unknownRaw(raw.source)
			u.target = target
			out = append(out, u)
			return
		}
		actionForCode(&raw, code)
		format := strings.ToLower(get("format"))
		if format != "plain" && format != "regex" || !applyComparison(&raw, format) {
			u := unknownRaw(raw.source)
			u.target = target
			out = append(out, u)
			return
		}
		if !raw.regex {
			raw.source = leadingSlash(raw.source)
		}
		out = append(out, raw)
	})
	return out
}

// phpSerializedSources decodes the strict shape Rank Math stores:
// a:N:{i:K;a:M:{s:L:"k";s:L:"v";s:L:"k";i:N;...}...}. String lengths are byte
// counts and are checked. Any other token fails the whole value.
func phpSerializedSources(s string) ([]map[string]string, bool) {
	d := &phpDecoder{s: s}
	n, ok := d.arrayHeader()
	if !ok {
		return nil, false
	}
	// No capacity from n: it is untrusted and the loop fails on missing input.
	var out []map[string]string
	for i := 0; i < n; i++ {
		if !d.lit("i:" + strconv.Itoa(i) + ";") {
			return nil, false
		}
		m, ok := d.stringMap()
		if !ok {
			return nil, false
		}
		out = append(out, m)
	}
	if !d.lit("}") || d.pos != len(d.s) {
		return nil, false
	}
	return out, true
}

type phpDecoder struct {
	s   string
	pos int
}

func (d *phpDecoder) lit(t string) bool {
	if !strings.HasPrefix(d.s[d.pos:], t) {
		return false
	}
	d.pos += len(t)
	return true
}

// number reads digits up to (and consuming) the terminator byte.
func (d *phpDecoder) number(term byte) (int, bool) {
	i := d.pos
	for i < len(d.s) && d.s[i] >= '0' && d.s[i] <= '9' {
		i++
	}
	if i == d.pos || i-d.pos > 9 || i >= len(d.s) || d.s[i] != term {
		return 0, false
	}
	n, _ := strconv.Atoi(d.s[d.pos:i])
	d.pos = i + 1
	return n, true
}

// arrayHeader reads `a:N:{` and returns N.
func (d *phpDecoder) arrayHeader() (int, bool) {
	if !d.lit("a:") {
		return 0, false
	}
	n, ok := d.number(':')
	if !ok || !d.lit("{") {
		return 0, false
	}
	return n, true
}

// str reads `s:L:"...";` with L checked against the byte length.
func (d *phpDecoder) str() (string, bool) {
	if !d.lit("s:") {
		return "", false
	}
	n, ok := d.number(':')
	if !ok || !d.lit(`"`) || n > len(d.s)-d.pos {
		return "", false
	}
	v := d.s[d.pos : d.pos+n]
	d.pos += n
	if !d.lit(`";`) {
		return "", false
	}
	return v, true
}

// stringMap reads a flat array of string keys to string or int values.
func (d *phpDecoder) stringMap() (map[string]string, bool) {
	n, ok := d.arrayHeader()
	if !ok {
		return nil, false
	}
	m := map[string]string{}
	for i := 0; i < n; i++ {
		k, ok := d.str()
		if !ok {
			return nil, false
		}
		var v string
		if strings.HasPrefix(d.s[d.pos:], "i:") {
			d.pos += 2
			num, ok := d.number(';')
			if !ok {
				return nil, false
			}
			v = strconv.Itoa(num)
		} else if v, ok = d.str(); !ok {
			return nil, false
		}
		m[k] = v
	}
	return m, d.lit("}")
}
