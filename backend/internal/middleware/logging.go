package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"hatamoto.dev/core/internal/logutil"
)

// responseWriter wraps http.ResponseWriter to capture status code.
type responseWriter struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
	size        int
}

func wrapResponseWriter(w http.ResponseWriter) *responseWriter {
	return &responseWriter{ResponseWriter: w, status: http.StatusOK}
}

// Unwrap lets http.ResponseController reach the real writer, so streaming
// handlers (MCP's server-sent events) can flush through the logger.
func (rw *responseWriter) Unwrap() http.ResponseWriter { return rw.ResponseWriter }

func (rw *responseWriter) WriteHeader(code int) {
	if !rw.wroteHeader {
		rw.status = code
		rw.wroteHeader = true
		rw.ResponseWriter.WriteHeader(code)
	}
}

func (rw *responseWriter) Write(b []byte) (int, error) {
	if !rw.wroteHeader {
		rw.WriteHeader(http.StatusOK)
	}
	size, err := rw.ResponseWriter.Write(b)
	rw.size += size
	return size, err
}

type quietLogKey struct{}

// WithoutRequestLog marks ctx so RequestLogger does not log the request (an
// in-process static export renders thousands of pages; they are not traffic).
func WithoutRequestLog(ctx context.Context) context.Context {
	return context.WithValue(ctx, quietLogKey{}, true)
}

type anonLogKey struct{}

// anonLog is the per-request flag RequestLogger installs before the handler.
type anonLog struct{ on atomic.Bool }

// AnonymiseRequestLog makes RequestLogger leave remote_addr and user_agent out
// of this request's log line. A handler calls it when the request belongs to
// something that promises not to record the visitor (a form with no_ip). It is
// a no-op outside RequestLogger.
func AnonymiseRequestLog(ctx context.Context) {
	if a, ok := ctx.Value(anonLogKey{}).(*anonLog); ok {
		a.on.Store(true)
	}
}

// ShortUserAgentLen is the user-agent prefix logged for a path that hid a secret.
const ShortUserAgentLen = 40

// LogOption tunes RequestLogger.
type LogOption func(*logOpts)

type logOpts struct{ shortUA func(path string) bool }

// ShortUserAgent makes RequestLogger log only a short user-agent prefix when
// hidden reports that the request path carries a secret value. A nil hidden is a no-op.
func ShortUserAgent(hidden func(path string) bool) LogOption {
	return func(o *logOpts) { o.shortUA = hidden }
}

// shortUA cuts s to at most ShortUserAgentLen bytes on a rune start; "..." marks a cut.
func shortUA(s string) string {
	if len(s) <= ShortUserAgentLen {
		return s
	}
	cut := ShortUserAgentLen
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "..."
}

// RequestLogger logs HTTP requests with structured logging. redact maps the
// request path to the string that is logged (nil logs it unchanged); it runs
// before the handler so a prefix swapped mid-request is still the one redacted.
// The ShortUserAgent option trims the logged user agent on paths that hide a secret.
func RequestLogger(logger *slog.Logger, redact func(path string) string, opts ...LogOption) func(http.Handler) http.Handler {
	var o logOpts
	for _, opt := range opts {
		opt(&o)
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Context().Value(quietLogKey{}) != nil {
				next.ServeHTTP(w, r)
				return
			}
			start := time.Now()
			path := redactPath(redact, r.URL.Path)
			short := o.shortUA != nil && o.shortUA(r.URL.Path) // before next, like redact

			anon := &anonLog{}
			r = r.WithContext(context.WithValue(r.Context(), anonLogKey{}, anon))
			wrapped := wrapResponseWriter(w)
			next.ServeHTTP(wrapped, r)

			duration := time.Since(start)

			ua := logutil.CapField(r.UserAgent())
			if short {
				ua = shortUA(r.UserAgent())
			}

			// Log request
			level := slog.LevelInfo
			if wrapped.status == http.StatusTooManyRequests {
				// A limiter answers floods; one Info line each would drown the log.
				level = slog.LevelDebug
			}
			attrs := []slog.Attr{
				slog.String("method", logutil.CapField(r.Method)),
				slog.String("path", logutil.Line(path)),
			}
			if !anon.on.Load() {
				attrs = append(attrs, slog.String("remote_addr", r.RemoteAddr))
			}
			attrs = append(attrs,
				slog.Int("status", wrapped.status),
				slog.Int("size", wrapped.size),
				slog.Duration("duration", duration),
			)
			if !anon.on.Load() {
				attrs = append(attrs, slog.String("user_agent", logutil.Line(ua)))
			}
			logger.LogAttrs(r.Context(), level, "http request", attrs...)
		})
	}
}

// redactPath applies redact to p (a nil redact leaves it unchanged), replaces
// invalid UTF-8 and caps the result.
func redactPath(redact func(string) string, p string) string {
	if redact != nil {
		p = redact(p)
	}
	p = strings.ToValidUTF8(p, "\uFFFD")
	return logutil.CapField(p)
}

// RecoveryOption tunes RecoveryLogger.
type RecoveryOption func(*recoveryOpts)

type recoveryOpts struct{ onPanic func() }

// OnPanic registers f, called once per recovered panic before the 500 is
// written. A nil f is a no-op.
func OnPanic(f func()) RecoveryOption {
	return func(o *recoveryOpts) { o.onPanic = f }
}

// RecoveryLogger recovers from panics and logs them, except http.ErrAbortHandler,
// which it re-panics untouched (not logged, not counted). redact works as in
// RequestLogger.
func RecoveryLogger(logger *slog.Logger, redact func(path string) string, opts ...RecoveryOption) func(http.Handler) http.Handler {
	var o recoveryOpts
	for _, opt := range opts {
		opt(&o)
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			path := redactPath(redact, r.URL.Path)
			defer func() {
				if err := recover(); err != nil {
					if err == http.ErrAbortHandler {
						// A deliberate abort (truncated download, module page):
						// net/http must see it to cut the connection; a 500 body
						// here would read as the tail of a finished response.
						panic(err)
					}
					if o.onPanic != nil {
						o.onPanic()
					}
					logger.Error("panic recovered",
						slog.Any("error", err),
						slog.String("method", logutil.CapField(r.Method)),
						slog.String("path", logutil.Line(path)),
					)
					http.Error(w, `{"error":"internal server error"}`, http.StatusInternalServerError)
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// CountServerErrors calls onErr once per response whose final status is 500 or
// higher, except 503: the server answers that on purpose (maintenance mode,
// /readyz while the database is away, a feature that is not configured, a busy
// upload queue), so counting it would bury real failures. Place it outside RecoveryLogger so the 500 written for a recovered
// panic is seen too (that request counts as both a panic and a server error).
// A nil onErr makes it a pass-through.
func CountServerErrors(onErr func()) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		if onErr == nil {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			wrapped := wrapResponseWriter(w)
			next.ServeHTTP(wrapped, r)
			if wrapped.status >= http.StatusInternalServerError && wrapped.status != http.StatusServiceUnavailable {
				onErr()
			}
		})
	}
}
