package platformimport

import (
	"context"
	"fmt"
	"io"
	"strings"
)

// Read detects the format of the file in r and reads it. A non-empty source
// must match the detected one, else the result is ErrUnknownFormat;
// ErrMemberFile passes through.
func Read(ctx context.Context, source string, r io.ReaderAt, size int64, name string) (*Export, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	detected, err := Detect(r, size, name)
	if err != nil {
		return nil, err
	}
	if source != "" && source != detected {
		return nil, fmt.Errorf("%w: %s is not a %s file", ErrUnknownFormat, name, source)
	}
	lim := DefaultLimits()
	isZip := false
	head := make([]byte, 4)
	if _, err := r.ReadAt(head, 0); err == nil || err == io.EOF {
		isZip = string(head) == "PK\x03\x04"
	}
	switch detected {
	case SourceSubstack:
		a, err := OpenArchive(r, size, lim)
		if err != nil {
			return nil, err
		}
		return readZip(a, name)
	case SourceGhost:
		if isZip {
			return readJSONZip(r, size, name, lim)
		}
		data, err := readPlain(r, size, lim)
		if err != nil {
			return nil, err
		}
		return readJSON(data, nil, name)
	default:
		data, err := readPlain(r, size, lim)
		if err != nil {
			return nil, err
		}
		return readFeed(data, name, lim)
	}
}

// readPlain reads a plain (not zipped) file, which is held in memory whole:
// it gets the same cap as one file of an archive.
func readPlain(r io.ReaderAt, size int64, lim Limits) ([]byte, error) {
	if size > lim.File {
		return nil, fmt.Errorf("%w: a plain file may be at most %d bytes", ErrTooLarge, lim.File)
	}
	return io.ReadAll(io.NewSectionReader(r, 0, size))
}

// readJSONZip reads a zip with one content JSON and, optionally, its
// redirects.json. A YAML redirects file is listed as not imported.
func readJSONZip(r io.ReaderAt, size int64, name string, lim Limits) (*Export, error) {
	a, err := OpenArchive(r, size, lim)
	if err != nil {
		return nil, err
	}
	names := contentJSON(a)
	if len(names) != 1 {
		return nil, fmt.Errorf("%w: the zip must hold exactly one content JSON file", ErrUnknownFormat)
	}
	data, err := a.Read(names[0])
	if err != nil {
		return nil, err
	}
	var redirects []byte
	yaml := 0
	for _, n := range a.Names() {
		switch l := strings.ToLower(n); {
		case l == "redirects.json" || strings.HasSuffix(l, "/redirects.json"):
			if redirects, err = a.Read(n); err != nil {
				return nil, err
			}
		case l == "redirects.yaml" || l == "redirects.yml" || strings.HasSuffix(l, "/redirects.yaml") || strings.HasSuffix(l, "/redirects.yml"):
			yaml++
		}
	}
	exp, err := readJSON(data, redirects, name)
	if err != nil {
		return nil, err
	}
	if yaml > 0 {
		exp.NotImported = append(exp.NotImported, Skipped{What: "redirects (YAML)", Count: yaml, Note: "convert to JSON"})
	}
	return exp, nil
}
