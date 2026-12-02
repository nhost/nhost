package serve

import (
	"bufio"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"
)

// firstChunkSize bounds the read that decides whether ReadFrom commits.
const firstChunkSize = 32 * 1024

// mountedHandler serves handler under mount. mount is the decoded path and
// escapedMount its canonical escaped form, which is also the ServeMux pattern.
//
// The request reaches handler with the mount removed from URL.Path, and from
// URL.RawPath when the request has one. RawPath must start with the canonical
// escaped mount, so /a%25b/x%2Fy reaches a handler mounted at /a%b as Path
// /x/y and RawPath /x%2Fy. Other spellings of the mount, such as /%61 for /a,
// get a 404. The exact mount path reaches the handler as "/".
//
// A 301 or 307 self-redirect that the handler emits for its own request path,
// such as a router's trailing-slash or case correction, gets the escaped mount
// prepended to its Location. Other redirects pass through unchanged.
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
			committed: false,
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
// is a self-redirect for request. A self-redirect is path-absolute (one
// leading "/", no scheme, host, fragment or backslash), keeps the request's
// query, differs from the request path, is clean apart from an optional
// trailing slash, and names the same path as the request once both are
// cleaned, comparing each unescaped segment case-insensitively. An encoded
// "/" stays inside its segment, so it never matches a path separator.
func mountedLocation(location, escapedMount string, request requestTarget) (string, bool) {
	// A backslash in the path could be read as a separator by some clients; one
	// in the unchanged query is harmless.
	locationPath, _, _ := strings.Cut(location, "?")
	if !strings.HasPrefix(location, "/") || strings.HasPrefix(location, "//") ||
		strings.Contains(location, "#") || strings.Contains(locationPath, "\\") {
		return "", false
	}

	target, err := url.Parse(location)
	if err != nil || target.Scheme != "" || target.Host != "" || target.Opaque != "" ||
		target.RawQuery != request.rawQuery || target.ForceQuery != request.forceQuery {
		return "", false
	}

	targetPath := target.EscapedPath()
	if targetPath == request.path || !cleanExceptTrailingSlash(targetPath) ||
		!sameSegments(path.Clean(targetPath), path.Clean(request.path)) {
		return "", false
	}

	return escapedMount + location, true
}

func cleanExceptTrailingSlash(p string) bool {
	if len(p) > 1 {
		p = strings.TrimSuffix(p, "/")
	}

	return path.Clean(p) == p
}

func sameSegments(a, b string) bool {
	aSegments, bSegments := strings.Split(a, "/"), strings.Split(b, "/")
	if len(aSegments) != len(bSegments) {
		return false
	}

	for i := range aSegments {
		aSegment, aErr := url.PathUnescape(aSegments[i])
		bSegment, bErr := url.PathUnescape(bSegments[i])

		if aErr != nil || bErr != nil || !strings.EqualFold(aSegment, bSegment) {
			return false
		}
	}

	return true
}

// mountedWriter rebases self-redirects for a mounted handler. It forwards
// flushing, hijacking, body copies and the legacy close notification to the
// underlying writer, and exposes it through Unwrap so http.ResponseController
// can still set deadlines and enable full duplex.
type mountedWriter struct {
	http.ResponseWriter

	mount     string // escaped
	request   requestTarget
	committed bool
}

func (w *mountedWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (w *mountedWriter) WriteHeader(code int) {
	if !w.committed {
		// Informational responses other than 101 do not commit the response.
		if code >= 100 && code < 200 && code != http.StatusSwitchingProtocols {
			w.ResponseWriter.WriteHeader(code)

			return
		}

		w.committed = true

		if code == http.StatusMovedPermanently || code == http.StatusTemporaryRedirect {
			w.rebaseSelfRedirect()
		}
	}

	w.ResponseWriter.WriteHeader(code)
}

func (w *mountedWriter) rebaseSelfRedirect() {
	header := w.Header()

	locations := header.Values("Location")
	if len(locations) != 1 {
		return
	}

	if location, ok := mountedLocation(locations[0], w.mount, w.request); ok {
		header.Set("Location", location)
	}
}

func (w *mountedWriter) Write(b []byte) (int, error) {
	w.committed = true

	return w.ResponseWriter.Write(b) //nolint:wrapcheck // Transparent pass-through.
}

func (w *mountedWriter) WriteString(s string) (int, error) {
	w.committed = true

	return io.WriteString(w.ResponseWriter, s) //nolint:wrapcheck // Transparent pass-through.
}

// ReadFrom keeps net/http's native body copy, such as sendfile, available.
// Like net/http, it commits the response only once a byte is written: an
// empty source, or one that fails before yielding data, leaves a later
// redirect eligible for mount correction.
func (w *mountedWriter) ReadFrom(src io.Reader) (int64, error) {
	var written int64

	if !w.committed {
		n, err := w.copyFirstChunk(src)
		written += n

		if err != nil || !w.committed {
			return written, err
		}
	}

	var (
		n   int64
		err error
	)

	if from, ok := w.ResponseWriter.(io.ReaderFrom); ok {
		n, err = from.ReadFrom(src)
	} else {
		n, err = io.Copy(struct{ io.Writer }{w.ResponseWriter}, src)
	}

	return written + n, err //nolint:wrapcheck // Transparent pass-through.
}

// copyFirstChunk reads until src yields data or ends, and writes that data
// through Write, which commits the response. At end of input it returns nil.
func (w *mountedWriter) copyFirstChunk(src io.Reader) (int64, error) {
	buf := make([]byte, firstChunkSize)

	for {
		n, err := src.Read(buf)
		if n > 0 {
			m, writeErr := w.Write(buf[:n])
			if writeErr != nil {
				return int64(m), writeErr
			}

			if errors.Is(err, io.EOF) {
				err = nil
			}

			return int64(m), err
		}

		switch {
		case errors.Is(err, io.EOF):
			return 0, nil
		case err != nil:
			return 0, err
		}
	}
}

func (w *mountedWriter) Flush() {
	_ = w.FlushError()
}

// FlushError reports flush failures, such as an expired write deadline.
func (w *mountedWriter) FlushError() error {
	w.committed = true

	return http.NewResponseController(w.ResponseWriter).Flush() //nolint:wrapcheck // Pass-through.
}

func (w *mountedWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.committed = true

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
