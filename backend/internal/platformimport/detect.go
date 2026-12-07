package platformimport

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"strings"
)

// sniffBytes is how much of a file Detect looks at to tell XML and CSV apart.
const sniffBytes = 64 << 10

// Detect names the source of an upload from its content, or refuses it:
// ErrMemberFile for a member list, ErrUnknownFormat for anything else.
func Detect(r io.ReaderAt, size int64, name string) (string, error) {
	if size > MaxFileBytes {
		return "", ErrTooLarge
	}
	head := make([]byte, min(size, sniffBytes))
	if _, err := r.ReadAt(head, 0); err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	if bytes.HasPrefix(head, []byte("PK\x03\x04")) {
		return detectZip(r, size)
	}
	trimmed := bytes.TrimLeft(bytes.TrimPrefix(head, []byte("\xef\xbb\xbf")), " \t\r\n")
	switch {
	case bytes.HasPrefix(trimmed, []byte("{")):
		if hasDB(io.NewSectionReader(r, 0, size)) {
			return SourceGhost, nil
		}
	case bytes.HasPrefix(trimmed, []byte("<")):
		low := bytes.ToLower(trimmed)
		if bytes.Contains(low, []byte("<rss")) || bytes.Contains(low, []byte("<feed")) {
			return SourceFeed, nil
		}
	default:
		if isMemberHeader(firstLine(bytes.NewReader(head))) {
			return "", ErrMemberFile
		}
	}
	return "", fmt.Errorf("%w: %s", ErrUnknownFormat, name)
}

func detectZip(r io.ReaderAt, size int64) (string, error) {
	a, err := OpenArchive(r, size, DefaultLimits())
	if err != nil {
		return "", err
	}
	if a.Has("posts.csv") {
		return SourceSubstack, nil
	}
	if n := contentJSON(a); len(n) == 1 {
		if b, err := a.Read(n[0]); err == nil && hasDB(bytes.NewReader(b)) {
			return SourceGhost, nil
		}
	}
	var csvs, members int
	for _, n := range a.Names() {
		if strings.HasSuffix(strings.ToLower(n), ".csv") {
			csvs++
			if line, err := a.FirstLine(n); err == nil && isMemberHeader(line) {
				members++
			}
		}
	}
	if csvs > 0 && members == len(a.Names()) {
		return "", ErrMemberFile
	}
	return "", ErrUnknownFormat
}

// contentJSON lists the JSON files of an archive that may be the content
// export (everything but the redirects file).
func contentJSON(a *Archive) []string {
	var out []string
	for _, n := range a.Names() {
		l := strings.ToLower(n)
		if strings.HasSuffix(l, ".json") && l != "redirects.json" && !strings.HasSuffix(l, "/redirects.json") {
			out = append(out, n)
		}
	}
	return out
}

// hasDB reports whether the JSON object in r has a top-level "db" member.
func hasDB(r io.Reader) bool {
	d := jsontext.NewDecoder(r)
	if tok, err := d.ReadToken(); err != nil || tok.Kind() != '{' {
		return false
	}
	for d.PeekKind() == '"' {
		tok, err := d.ReadToken()
		if err != nil {
			return false
		}
		if tok.String() == "db" {
			return true
		}
		if d.SkipValue() != nil {
			return false
		}
	}
	return false
}

// isMemberHeader reports whether a CSV header line looks like a member list:
// an "email" column next to a subscription-style column.
func isMemberHeader(line string) bool {
	var email, other bool
	for _, col := range strings.Split(strings.ToLower(line), ",") {
		col = strings.Trim(strings.TrimSpace(col), `"`)
		if col == "email" {
			email = true
			continue
		}
		for _, k := range []string{"subscribed", "subscription", "complimentary", "tiers", "labels", "stripe", "plan", "expiry", "status"} {
			if strings.Contains(col, k) {
				other = true
			}
		}
	}
	return email && other
}

// MemberFileMessage is the refusal text for a member list. membersPlugin is
// true when a plugin named "members" is installed.
func MemberFileMessage(membersPlugin bool) string {
	if membersPlugin {
		return "Member lists are imported in Plugins > members > Import."
	}
	return "Member lists are imported by your membership plugin."
}
