package wpimport

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"

	"hatamoto.dev/core/internal/safefetch"
)

// mediaError is the report's entry of a file that could not be fetched. When
// the old site did not answer at all, the reason is said in words and the
// entry is marked, so the report can tell an import that lost its source from
// one with a few missing files.
func mediaError(id, rawURL string, err error) ItemError {
	e := ItemError{Kind: "media", ID: id, Title: rawURL, Err: err.Error()}
	if why := noAnswer(err); why != "" {
		host := "the old site"
		if u, perr := url.Parse(rawURL); perr == nil && u.Hostname() != "" {
			host = u.Hostname()
		}
		e.Unreachable, e.Err = true, host+" did not answer: "+why
	}
	return e
}

// noAnswer says why the old site did not answer a request, "" when it did
// (a missing or refused file) or when the request was never made.
func noAnswer(err error) string {
	var he *HTTPError
	if errors.As(err, &he) {
		switch he.Status {
		case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
			return fmt.Sprintf("the server says the site is not available (HTTP %d)", he.Status)
		}
		return ""
	}
	if errors.Is(err, safefetch.ErrBlocked) {
		return ""
	}
	var ne net.Error
	var dns *net.DNSError
	var op *net.OpError
	switch {
	case errors.As(err, &ne) && ne.Timeout():
		return "it took too long"
	case errors.As(err, &dns):
		return "its address was not found"
	case errors.As(err, &op) && op.Op == "dial":
		return "the server did not take the connection"
	case errors.As(err, &op), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "the connection broke off"
	}
	return ""
}

// Unreachable counts the files that are missing because the old site did not
// answer. Above zero the import is incomplete, though it ran to its end.
func (r *Result) Unreachable() int {
	n := 0
	if r != nil {
		for _, e := range r.Errors {
			if e.Unreachable {
				n++
			}
		}
	}
	return n
}
