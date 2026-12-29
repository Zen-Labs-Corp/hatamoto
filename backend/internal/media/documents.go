package media

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Office documents and ZIP archives. Word, Excel and PowerPoint files
// (.docx, .xlsx, .pptx) and OpenDocument files (.odt, .ods, .odp) are ZIP
// containers, so each sniffs as application/zip; the extension says which
// document it is, and the container is checked to be one (the same check
// form uploads make). They are stored under the document's own type and are
// only ever served as a download: attachment, nosniff and a sandbox policy,
// so nothing in one can run in the site's origin. Legacy binary Office files
// (.doc, .xls, .ppt) carry no structure the sniffer can check, and macro
// formats (.docm and the like) are left out on purpose.

const zipMIME = "application/zip"

// documentTypes maps the extension of each accepted document to the type it
// is stored and served with.
var documentTypes = map[string]string{
	".zip":  zipMIME,
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".odt":  "application/vnd.oasis.opendocument.text",
	".ods":  "application/vnd.oasis.opendocument.spreadsheet",
	".odp":  "application/vnd.oasis.opendocument.presentation",
}

// ErrInvalidDocument is returned for a ZIP-based upload whose contents are not
// the document its extension names (a .docx that is a plain archive, say).
// It is an ErrInvalidMimeType, so callers that word that error need no change.
var ErrInvalidDocument = fmt.Errorf("%w: the file is not the document its extension names", ErrInvalidMimeType)

// ServedType is the type a stored file is sent with: the sniffed type, or for
// a ZIP container the document type of the file's extension.
func ServedType(sniffed, name string) string {
	if sniffed == zipMIME {
		if t, ok := documentTypes[strings.ToLower(filepath.Ext(name))]; ok {
			return t
		}
	}
	return sniffed
}

// IsDownloadType reports whether a type is one the library serves only as a
// download: a ZIP archive or an Office or OpenDocument file.
func IsDownloadType(mimeType string) bool {
	for _, t := range documentTypes {
		if t == mimeType {
			return true
		}
	}
	return false
}

// checkDocument checks that the file at path, size bytes, is the ZIP-based
// document ext names: any readable archive for .zip, an archive holding
// [Content_Types].xml for the Office formats, and for OpenDocument one whose
// mimetype entry names the format.
func checkDocument(path string, size int64, ext string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	zr, err := zip.NewReader(f, size)
	if err != nil {
		return ErrInvalidDocument
	}
	want := documentTypes[strings.ToLower(ext)]
	switch {
	case want == "":
		return ErrInvalidDocument
	case want == zipMIME:
		return nil
	case strings.Contains(want, "openxmlformats"):
		if slices.ContainsFunc(zr.File, func(f *zip.File) bool { return f.Name == "[Content_Types].xml" }) {
			return nil
		}
		return ErrInvalidDocument
	}
	for _, zf := range zr.File {
		if zf.Name != "mimetype" {
			continue
		}
		rc, err := zf.Open()
		if err != nil {
			return ErrInvalidDocument
		}
		b, err := io.ReadAll(io.LimitReader(rc, 128))
		rc.Close()
		if err == nil && strings.TrimSpace(string(b)) == want {
			return nil
		}
		break
	}
	return ErrInvalidDocument
}
