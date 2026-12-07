package main

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/felixge/httpsnoop"
	"github.com/nhost/nhost/internal/lib/serve"
)

const ingressHeader = "X-Nhost-Engine-Ingress"

func engineRoute(path string, def serve.Definition) serve.Definition {
	// The service owns the bare path as well as its subtree.
	def.Patterns = []string{path, path + "/"}
	build := def.Build
	def.Build = func(ctx context.Context, logger *slog.Logger) (*serve.Service, error) {
		service, err := build(ctx, logger)
		if err == nil && service != nil && service.Handler != nil {
			service.Handler = publicSlashRedirects(path, service.Handler)
		}

		return service, err
	}

	return def
}

// The example ingress prepends the service path. Use the public path in Gin's
// trailing-slash redirects so clients can follow them through the same ingress.
func publicSlashRedirects(prefix string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		// The example ingress uses the marker below, not Gin's prefix header.
		req.Header.Del("X-Forwarded-Prefix")

		corrected, trailingSlash := strings.CutSuffix(req.URL.Path, "/")
		if !trailingSlash || req.Header.Get(ingressHeader) != "1" {
			next.ServeHTTP(w, req)

			return
		}

		query := req.URL.RawQuery
		redirected := false
		hooks := httpsnoop.Hooks{ //nolint:exhaustruct // Only intercept slash redirects.
			WriteHeader: func(writeHeader httpsnoop.WriteHeaderFunc) httpsnoop.WriteHeaderFunc {
				return func(code int) {
					location := w.Header().Get("Location")
					public, ok := strings.CutPrefix(location, prefix)

					if (code == http.StatusMovedPermanently || code == http.StatusTemporaryRedirect) &&
						req.URL.Path == corrected &&
						ok &&
						validPublicRedirect(public, prefix, corrected, query) {
						redirected = true

						w.Header().Del("Content-Type")
						w.Header().Del("Content-Length")
						http.Redirect(w, req, public, code)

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

func validPublicRedirect(location, prefix, corrected, query string) bool {
	if !strings.HasPrefix(location, "/") || strings.HasPrefix(location, "//") {
		return false
	}

	target, err := url.Parse(location)

	return err == nil && target.Fragment == "" && target.RawQuery == query &&
		!strings.HasPrefix(target.Path, "//") && !strings.Contains(target.Path, "\\") &&
		prefix+target.Path == corrected
}
