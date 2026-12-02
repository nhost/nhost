package serve

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// mountedHandler serves handler under mount. mount is the decoded path and
// escapedMount its canonical escaped form, which is also the ServeMux pattern.
//
// The request reaches handler with the mount removed from URL.Path, and from
// URL.RawPath when the request has one. RawPath must start with the canonical
// escaped mount, so /a%25b/x%2Fy reaches a handler mounted at /a%b as Path
// /x/y and RawPath /x%2Fy. Other spellings of the mount, such as /%61 for /a,
// get a 404. The exact mount path reaches the handler as "/".
//
// A 301 or 307 trailing-slash correction of the handler's own request path
// gets the escaped mount prepended to its Location. Other redirects pass
// through unchanged.
func mountedHandler(mount, escapedMount string, handler http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stripped, ok := stripMount(r, mount, escapedMount)
		if !ok {
			http.NotFound(w, r)

			return
		}

		handler.ServeHTTP(&mountedWriter{
			ResponseWriter: w,
			mount:          escapedMount,
			request: requestTarget{
				path:       stripped.URL.EscapedPath(),
				rawQuery:   stripped.URL.RawQuery,
				forceQuery: stripped.URL.ForceQuery,
			},
		}, stripped)
	})
}

// stripMount returns a copy of r with the mount removed. URL.Path loses the
// decoded mount and URL.RawPath, if set, the canonical escaped mount, so the
// two stay consistent and an encoded suffix stays encoded.
func stripMount(r *http.Request, mount, escapedMount string) (*http.Request, bool) {
	urlPath, ok := trimMount(r.URL.Path, mount)
	if !ok {
		return nil, false
	}

	rawPath := ""
	if r.URL.RawPath != "" {
		if rawPath, ok = trimMount(r.URL.RawPath, escapedMount); !ok {
			return nil, false
		}
	}

	if urlPath == "" {
		urlPath, rawPath = "/", ""
	}

	stripped := new(http.Request)
	*stripped = *r
	stripped.URL = new(url.URL)
	*stripped.URL = *r.URL
	stripped.URL.Path = urlPath
	stripped.URL.RawPath = rawPath

	return stripped, true
}

// trimMount removes prefix from p when it ends on a segment boundary.
func trimMount(p, prefix string) (string, bool) {
	switch {
	case p == prefix:
		return "", true
	case strings.HasPrefix(p, prefix+"/"):
		return p[len(prefix):], true
	default:
		return "", false
	}
}

// requestTarget is the stripped request path and query, captured before the
// handler runs because routers can rewrite the request URL in place.
type requestTarget struct {
	path       string // escaped
	rawQuery   string
	forceQuery bool
}

// mountedLocation returns location with escapedMount prepended when location
// is a trailing-slash correction of request: the same path with one trailing
// "/" added or removed, followed by the same query. Paths are split on literal
// "/" before each segment is unescaped and compared exactly, so an encoded "/"
// stays inside its segment and case must match, while a router that re-escapes
// the path, such as Gin writing "(" as "%28", still qualifies. A Location with
// a fragment, a backslash in its path, a scheme, a host or a protocol-relative
// form is left unchanged, as are case-only and unrelated redirects.
func mountedLocation(location, escapedMount string, request requestTarget) (string, bool) {
	locationPath, query, hasQuery := strings.Cut(location, "?")
	if !strings.HasPrefix(locationPath, "/") || strings.HasPrefix(locationPath, "//") ||
		strings.Contains(location, "#") || strings.Contains(locationPath, "\\") ||
		hasQuery != (request.rawQuery != "" || request.forceQuery) || query != request.rawQuery {
		return "", false
	}

	if !trailingSlashChange(
		strings.Split(locationPath, "/"), strings.Split(request.path, "/"),
	) {
		return "", false
	}

	return escapedMount + location, true
}

// trailingSlashChange reports whether one segment list is the other plus one
// trailing empty segment, comparing the shared segments after unescaping.
func trailingSlashChange(a, b []string) bool {
	if len(a) < len(b) {
		a, b = b, a
	}

	if len(a) != len(b)+1 || a[len(a)-1] != "" {
		return false
	}

	for i := range b {
		aSegment, aErr := url.PathUnescape(a[i])
		bSegment, bErr := url.PathUnescape(b[i])

		if aErr != nil || bErr != nil || aSegment != bSegment {
			return false
		}
	}

	return true
}

// mountedWriter rebases trailing-slash redirects for a mounted handler. It
// keeps no response state of its own: the underlying writer decides whether
// the response is already committed. It forwards flushing, hijacking, body
// copies and the legacy close notification, and exposes the underlying writer
// through Unwrap so http.ResponseController can still set deadlines and
// enable full duplex.
type mountedWriter struct {
	http.ResponseWriter

	mount   string // escaped
	request requestTarget
}

func (w *mountedWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

// WriteHeader sends a qualifying 301 or 307 with the mounted Location, then
// restores the handler's own header value. net/http snapshots the headers
// when it writes the status, and ignores a status written after the response
// is committed, so a late redirect changes nothing.
func (w *mountedWriter) WriteHeader(code int) {
	if code != http.StatusMovedPermanently && code != http.StatusTemporaryRedirect {
		w.ResponseWriter.WriteHeader(code)

		return
	}

	header := w.Header()
	original := header.Values("Location")

	location, ok := "", len(original) == 1
	if ok {
		location, ok = mountedLocation(original[0], w.mount, w.request)
	}

	if !ok {
		w.ResponseWriter.WriteHeader(code)

		return
	}

	header.Set("Location", location)
	w.ResponseWriter.WriteHeader(code)

	header["Location"] = original
}

func (w *mountedWriter) WriteString(s string) (int, error) {
	return io.WriteString(w.ResponseWriter, s) //nolint:wrapcheck // Transparent pass-through.
}

// ReadFrom keeps net/http's native body copy, such as sendfile, available.
func (w *mountedWriter) ReadFrom(src io.Reader) (int64, error) {
	if from, ok := w.ResponseWriter.(io.ReaderFrom); ok {
		return from.ReadFrom(src) //nolint:wrapcheck // Transparent pass-through.
	}

	return io.Copy(struct{ io.Writer }{w.ResponseWriter}, src) //nolint:wrapcheck // Pass-through.
}

func (w *mountedWriter) Flush() {
	_ = w.FlushError()
}

// FlushError reports flush failures, such as an expired write deadline.
func (w *mountedWriter) FlushError() error {
	return http.NewResponseController(w.ResponseWriter).Flush() //nolint:wrapcheck // Pass-through.
}

func (w *mountedWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return http.NewResponseController(w.ResponseWriter).Hijack() //nolint:wrapcheck // Pass-through.
}

// CloseNotify forwards the deprecated close notification some routers, such as
// Gin, still call through an unchecked type assertion.
func (w *mountedWriter) CloseNotify() <-chan bool {
	//nolint:staticcheck // Kept for routers that still use http.CloseNotifier.
	if notifier, ok := w.ResponseWriter.(http.CloseNotifier); ok {
		return notifier.CloseNotify()
	}

	return nil
}
