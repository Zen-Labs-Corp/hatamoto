package server

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"

	"hatamoto.dev/core/internal/staticexport"
)

// KitExportSource is ExportSource for a kit export: pages carry a notice above
// every section that needs a live site, and /search is exported with a note.
func (s *Server) KitExportSource(ctx context.Context) staticexport.Source {
	src := s.ExportSource(ctx).(*staticSource)
	src.notices = true
	return src
}

// noticeBody buffers an HTML 200 body for exportNotices; any other body
// streams straight to out, so media are never held in memory.
type noticeBody struct {
	w       *streamWriter
	out     io.Writer
	buf     *bytes.Buffer
	decided bool
}

func (n *noticeBody) Write(b []byte) (int, error) {
	if !n.decided {
		n.decided = true
		if n.w.status == http.StatusOK && strings.HasPrefix(n.w.h.Get("Content-Type"), "text/html") {
			n.buf = &bytes.Buffer{}
		}
	}
	if n.buf != nil {
		return n.buf.Write(b)
	}
	return n.out.Write(b)
}

// flush writes the buffered HTML page with its notices.
func (n *noticeBody) flush(path string) error {
	if n.buf == nil {
		return nil
	}
	_, err := n.out.Write(exportNotices(path, n.buf.Bytes()))
	return err
}
