package wpimport

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"

	"hatamoto.dev/core/internal/csvx"
)

// RedirectRow is one data line of a screen import: the rule, or why it is
// skipped. Line counts from 1; a header, when present, is line 1.
type RedirectRow struct {
	Line   int
	Rule   RedirectRule // Source, Target, Code and Enabled are also set on a skipped line
	Reason string       // "" = usable; else a Skip* constant or "<code> action"
}

// RedirectRows is the parsed text of a screen import, one entry per line.
type RedirectRows struct {
	Rows        []RedirectRow
	OverLimit   int // usable rules past MaxRedirectRules
	MoreSkipped int // skipped lines past MaxRedirectFailures, not kept in Rows
}

// MaxRedirectFailures caps the skipped lines a screen import keeps, so a file
// of junk cannot grow the preview without bound.
const MaxRedirectFailures = 500

// ParseRedirectsCSV reads the CSV file or pasted rows of the Redirects screen:
// columns source|from, target|to, code (optional, 301), enabled (optional) and
// status (optional), with or without a header line. Unlike ParseRedirectsFile
// it keeps wildcard sources (the store validates them), numbers every line and
// reports a malformed line as a skipped row instead of dropping it. The
// classification is the shared RedirectsFile.add.
func ParseRedirectsCSV(r io.Reader) (*RedirectRows, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxRedirectsFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read redirects file: %w", err)
	}
	if len(data) > MaxRedirectsFileBytes {
		return nil, fmt.Errorf("%w: file is larger than 1 MiB", ErrRedirectsFileFormat)
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	raws, err := screenRawsFromCSV(data)
	if err != nil {
		return nil, err
	}
	f := &RedirectsFile{keepWildcards: true}
	seen := map[string]bool{}
	out := &RedirectRows{}
	failures := 0
	for _, raw := range raws {
		nr, ns, no := len(f.Rules), len(f.Skipped), f.OverLimit
		f.add(raw, seen)
		row := RedirectRow{Line: raw.line, Rule: RedirectRule{Source: raw.source, Target: raw.target, Code: raw.code, Enabled: raw.enabled}}
		switch {
		case len(f.Rules) > nr:
			row.Rule = f.Rules[nr]
			row.Rule.Source = screenPath(row.Rule.Source)
		case len(f.Skipped) > ns:
			row.Reason = f.Skipped[ns].Reason
			f.Skipped = f.Skipped[:0]
			if failures++; failures > MaxRedirectFailures {
				out.MoreSkipped++
				continue
			}
		case f.OverLimit > no:
			out.OverLimit = f.OverLimit
			continue
		}
		out.Rows = append(out.Rows, row)
	}
	return out, nil
}

// screenRawsFromCSV reads the records; the first one is a header when it names
// source and target, data when it starts with a path or an http(s) address.
func screenRawsFromCSV(data []byte) ([]rawRedirect, error) {
	// A redirect never spans lines, so each physical line is its own record: a
	// stray quote spoils that one line instead of swallowing the rest.
	lines := strings.Split(string(data), "\n")
	readLine := func(i int) ([]string, error) {
		text := strings.TrimSuffix(lines[i], "\r")
		if text == "" {
			return nil, io.EOF // blank
		}
		rd := csv.NewReader(strings.NewReader(text))
		rd.LazyQuotes = true
		rd.FieldsPerRecord = -1
		return rd.Read()
	}
	next := 0
	var first []string
	firstLine := 0
	for ; next < len(lines); next++ {
		rec, err := readLine(next)
		if errors.Is(err, io.EOF) {
			continue
		}
		if err != nil {
			return nil, errRedirectsFormat
		}
		first, firstLine = rec, next+1
		next++
		break
	}
	if first == nil {
		return nil, errRedirectsFormat
	}
	col := map[string]int{}
	for i, h := range first {
		name := strings.ToLower(strings.TrimSpace(h))
		switch name {
		case "from":
			name = "source"
		case "to":
			name = "target"
		}
		if _, dup := col[name]; !dup {
			col[name] = i
		}
	}
	_, hasSource := col["source"]
	_, hasTarget := col["target"]
	var pending *[]string
	switch {
	case hasSource && hasTarget:
	case looksLikeScreenData(first):
		col = map[string]int{"source": 0, "target": 1, "code": 2}
		pending = &first
	default:
		return nil, errRedirectsFormat
	}
	var out []rawRedirect
	handle := func(rec []string, line int) {
		cell := func(name string) (string, bool) {
			i, ok := col[name]
			if !ok || i >= len(rec) {
				return "", false
			}
			return strings.TrimSpace(csvx.Unsafe(rec[i])), true
		}
		source, okS := cell("source")
		target, okT := cell("target")
		if source == "" && target == "" {
			return // blank line
		}
		raw := rawRedirect{
			line: line, source: source, target: target, code: 301,
			actionType: "url", matchType: "url", enabled: true,
		}
		if !okS || !okT {
			raw.unknown = true
			out = append(out, raw)
			return
		}
		if v, _ := cell("code"); v != "" {
			if c, err := strconv.Atoi(v); err == nil {
				raw.code = c
			} else {
				raw.code = 0
			}
		}
		if v, _ := cell("type"); v != "" {
			raw.actionType = strings.ToLower(v)
		}
		if v, _ := cell("match"); v != "" {
			raw.matchType = strings.ToLower(v)
		}
		if v, _ := cell("regex"); v != "" {
			raw.regex, _ = boolOf(v)
		}
		if v, _ := cell("status"); strings.EqualFold(v, "disabled") {
			raw.enabled = false
		}
		if v, _ := cell("enabled"); v != "" {
			if b, ok := boolOf(v); ok && !b {
				raw.enabled = false
			}
		}
		out = append(out, raw)
	}
	if pending != nil {
		handle(*pending, firstLine)
	}
	for ; next < len(lines); next++ {
		rec, err := readLine(next)
		if errors.Is(err, io.EOF) {
			continue
		}
		if err != nil {
			out = append(out, rawRedirect{line: next + 1, unknown: true})
			continue
		}
		handle(rec, next+1)
	}
	return out, nil
}

func looksLikeScreenData(rec []string) bool {
	if len(rec) == 0 {
		return false
	}
	c := strings.TrimSpace(csvx.Unsafe(rec[0]))
	return strings.HasPrefix(c, "/") || hasHTTPScheme(c)
}

// screenPath reduces a host-absolute source to its path.
func screenPath(s string) string {
	if !hasHTTPScheme(s) {
		return s
	}
	u, err := url.Parse(s)
	if err != nil || u.Fragment != "" {
		return s
	}
	if u.Path == "" {
		return "/"
	}
	return u.Path
}
