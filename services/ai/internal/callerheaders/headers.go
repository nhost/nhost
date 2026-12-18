// Package callerheaders shares the caller credentials sent to Hasura by the AI service.
package callerheaders

import (
	"net/http"
	"strings"
)

// Forward copies the caller's first Authorization value and all X-Hasura-* values
// onto a fresh request. Forward the role even with an admin secret: Hasura, not
// the service, must evaluate any impersonated role's permissions.
func Forward(dst, src http.Header) {
	if auth := src.Get("Authorization"); auth != "" {
		dst.Set("Authorization", auth)
	}

	for key, values := range src {
		if !strings.HasPrefix(strings.ToLower(key), "x-hasura-") {
			continue
		}

		dst.Del(key)

		for _, value := range values {
			dst.Add(key, value)
		}
	}
}
