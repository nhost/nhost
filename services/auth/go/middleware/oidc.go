package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

const oidcRequestBodyLimit = 32 << 10

// OIDCRequests controls caching, referrers and request size for the OIDC routes.
func OIDCRequests(prefix string) gin.HandlerFunc {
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
