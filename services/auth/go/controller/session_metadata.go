package controller

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
)

const maxSessionUserAgentBytes = 1024

type sessionMetadata struct {
	IP        string `json:"ip,omitempty"`
	UserAgent string `json:"userAgent,omitempty"`
}

// sessionMetadataJSON returns the request's client IP and user agent as
// {"session":{"ip":...,"userAgent":...}} for a new regular or OAuth2 session.
// Empty values are omitted, user agents with invalid UTF-8 or NUL bytes are
// dropped and longer ones are capped at 1 KiB. It returns nil, stored as SQL
// NULL, when ctx is not a request context or no value remains.
func sessionMetadataJSON(ctx context.Context, logger *slog.Logger) []byte {
	ginCtx, ok := ctx.(*gin.Context)
	if !ok || ginCtx == nil || ginCtx.Request == nil {
		return nil
	}

	ip := ginCtx.ClientIP()

	userAgent := ginCtx.Request.UserAgent()
	if !utf8.ValidString(userAgent) || strings.ContainsRune(userAgent, 0) {
		userAgent = ""
	} else if len(userAgent) > maxSessionUserAgentBytes {
		end := maxSessionUserAgentBytes
		for !utf8.RuneStart(userAgent[end]) {
			end--
		}

		userAgent = userAgent[:end]
	}

	if ip == "" && userAgent == "" {
		return nil
	}

	metadata, err := json.Marshal(struct {
		Session sessionMetadata `json:"session"`
	}{Session: sessionMetadata{IP: ip, UserAgent: userAgent}})
	if err != nil {
		logger.ErrorContext(ctx, "error encoding session metadata")
		return nil
	}

	return metadata
}
