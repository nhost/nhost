package main

import (
	"net/http"
	"strings"

	"github.com/felixge/httpsnoop"
)

// Omit the mount from Gin's trailing-slash redirects when the caller didn't add it.
func publicSlashRedirects(prefix string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		// The ingress uses the marker below, not Gin's prefix header.
		req.Header.Del("X-Forwarded-Prefix")

		corrected, trailingSlash := strings.CutSuffix(req.URL.Path, "/")
		if !trailingSlash || !isIngressRequest(req) {
			next.ServeHTTP(w, req)

			return
		}

		redirected := false
		hooks := httpsnoop.Hooks{ //nolint:exhaustruct // Only intercept slash redirects.
			WriteHeader: func(writeHeader httpsnoop.WriteHeaderFunc) httpsnoop.WriteHeaderFunc {
				return func(code int) {
					public, ok := strings.CutPrefix(w.Header().Get("Location"), prefix+"/")

					// Gin changes the request path only for slash redirects. Never
					// expose a leading // that would send the caller to another host.
					if (code == http.StatusMovedPermanently || code == http.StatusTemporaryRedirect) &&
						req.URL.Path == corrected &&
						ok &&
						!strings.HasPrefix(public, "/") {
						redirected = true

						w.Header().Del("Content-Type")
						w.Header().Del("Content-Length")
						http.Redirect(w, req, "/"+public, code)

						return
					}

					writeHeader(code)
				}
			},
			Write: func(write httpsnoop.WriteFunc) httpsnoop.WriteFunc {
				return func(body []byte) (int, error) {
					if redirected {
						// http.Redirect already sent the body with the public link.
						return len(body), nil
					}

					return write(body)
				}
			},
		}
		next.ServeHTTP(httpsnoop.Wrap(w, hooks), req)
	})
}
