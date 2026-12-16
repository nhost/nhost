package middleware

import (
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
)

const oidcRequestBodyLimit = 32 << 10

// RedactProviderRequestURL removes credential-bearing queries from custom and
// built-in provider request logs while keeping the route visible.
func RedactProviderRequestURL(groups []string, attr slog.Attr) slog.Attr {
	if len(groups) == 1 && groups[0] == "request" && attr.Key == "url" {
		path, _, _ := strings.Cut(attr.Value.String(), "?")

		decoded, err := url.PathUnescape(path)
		if err == nil && (strings.Contains(decoded, "/oidc/") ||
			strings.Contains(decoded, "/signin/provider/") || strings.Contains(decoded, "/signup/provider/")) {
			return slog.String(attr.Key, path)
		}
	}

	return attr
}

// OIDCRequests controls caching, referrers and request size for the OIDC routes.
func OIDCRequests(prefix string) gin.HandlerFunc {
	prefix = strings.TrimRight(prefix, "/")

	return func(ctx *gin.Context) {
		path := ctx.Request.URL.Path
		if strings.HasPrefix(path, prefix+"/signin/oidc/") ||
			strings.HasPrefix(path, prefix+"/signup/oidc/") ||
			strings.HasPrefix(path, prefix+"/link/oidc/") ||
			strings.HasPrefix(path, prefix+"/oidc/") {
			ctx.Header("Cache-Control", "no-store")
			ctx.Header("Referrer-Policy", "no-referrer")

			if ctx.Request.Method == http.MethodPost {
				ctx.Request.Body = http.MaxBytesReader(
					ctx.Writer,
					ctx.Request.Body,
					oidcRequestBodyLimit,
				)
			}
		}

		ctx.Next()
	}
}
