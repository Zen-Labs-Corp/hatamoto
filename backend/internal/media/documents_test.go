package media

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"testing"
)

// zipOf builds an archive; the first entry is stored, as OpenDocument wants
// its mimetype entry.
func zipOf(t *testing.T, entries ...[2]string) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for i, e := range entries {
		method := zip.Deflate
		if i == 0 {
			method = zip.Store
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: e[0], Method: method})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func ooxml(t *testing.T, part string) []byte {
	return zipOf(t, [2]string{"[Content_Types].xml", `<?xml version="1.0"?><Types/>`}, [2]string{part, "<x/>"})
}

func odf(t *testing.T, mimetype string) []byte {
	return zipOf(t, [2]string{"mimetype", mimetype}, [2]string{"content.xml", "<x/>"})
}

// Word, Excel, PowerPoint, OpenDocument and ZIP files are taken, each stored
// under its own type. They are the files a WordPress site links from its pages
// (a booking form, a price list); before, the import dropped them and their links.
func TestUploadDocuments_Accepted(t *testing.T) {
	cases := []struct {
		filename, want string
		data           []byte
	}{
		{"booking-form.docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document", ooxml(t, "word/document.xml")},
		{"price-list.xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", ooxml(t, "xl/workbook.xml")},
		{"safety-talk.PPTX", "application/vnd.openxmlformats-officedocument.presentationml.presentation", ooxml(t, "ppt/presentation.xml")},
		{"checklist.odt", "application/vnd.oasis.opendocument.text", odf(t, "application/vnd.oasis.opendocument.text")},
		{"rota.ods", "application/vnd.oasis.opendocument.spreadsheet", odf(t, "application/vnd.oasis.opendocument.spreadsheet")},
		{"talk.odp", "application/vnd.oasis.opendocument.presentation", odf(t, "application/vnd.oasis.opendocument.presentation")},
		{"ride-routes.zip", "application/zip", zipOf(t, [2]string{"harbour-loop.txt", "12 km"})},
	}
	for _, c := range cases {
		t.Run(c.filename, func(t *testing.T) {
			svc := newTestService(t, Config{MaxPixels: defaultMaxPixels})
			m, err := svc.Upload(context.Background(), nil, bytes.NewReader(c.data), c.filename, "application/octet-stream", int64(len(c.data)))
			if err != nil {
				t.Fatalf("Upload: %v", err)
			}
			if m.MimeType != c.want {
				t.Errorf("MimeType = %q, want %q", m.MimeType, c.want)
			}
			if m.IsImage() || len(m.Variants) != 0 {
				t.Errorf("a document got image handling: %+v", m)
			}
		})
	}
}

// A file whose contents are not the document its extension names is refused,
// and so are the formats left out on purpose.
func TestUploadDocuments_Refused(t *testing.T) {
	ole := append([]byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1"), make([]byte, SniffLen)...)
	cases := []struct {
		name, filename string
		data           []byte
	}{
		{"plain archive named docx", "x.docx", zipOf(t, [2]string{"a.txt", "a"})},
		{"spreadsheet named odt", "x.odt", odf(t, "application/vnd.oasis.opendocument.spreadsheet")},
		{"odt without mimetype", "x.odt", zipOf(t, [2]string{"content.xml", "<x/>"})},
		{"html named docx", "x.docx", []byte("<!doctype html><script>alert(1)</script>")},
		{"cut-off archive", "x.zip", zipOf(t, [2]string{"a.txt", "aaaa"})[:30]},
		{"macro document", "x.docm", ooxml(t, "word/document.xml")},
		{"legacy Word", "x.doc", ole},
	}
	for _, c := range cases {
		svc := newTestService(t, Config{MaxPixels: defaultMaxPixels})
		if _, err := svc.Upload(context.Background(), nil, bytes.NewReader(c.data), c.filename, "", int64(len(c.data))); !errors.Is(err, ErrInvalidMimeType) {
			t.Errorf("%s: err = %v, want ErrInvalidMimeType", c.name, err)
		}
	}
}
