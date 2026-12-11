package controller

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/go-cmp/cmp"
)

func TestSessionMetadataJSON(t *testing.T) {
	t.Parallel()

	const (
		remoteAddr = "192.0.2.10:54321"
		wantIPOnly = `{"session":{"ip":"192.0.2.10"}}`
	)

	requestContext := func(remote, forwardedFor, userAgent string) func() context.Context {
		return func() context.Context {
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest(http.MethodPost, "/signin/anonymous", nil)

			ctx.Request.RemoteAddr = remote
			if forwardedFor != "" {
				ctx.Request.Header.Set("X-Forwarded-For", forwardedFor)
			}

			if userAgent != "" {
				ctx.Request.Header.Set("User-Agent", userAgent)
			}

			return ctx
		}
	}

	atCap := strings.Repeat("a", 1022) + "é"
	beforeSplitRune := strings.Repeat("a", 1023)

	tests := []struct {
		name string
		ctx  func() context.Context
		want []byte
	}{
		{
			name: "remote address and user agent",
			ctx:  requestContext(remoteAddr, "", "test-agent"),
			want: []byte(`{"session":{"ip":"192.0.2.10","userAgent":"test-agent"}}`),
		},
		{
			name: "forwarded IP uses Gin proxy behavior",
			ctx:  requestContext(remoteAddr, "198.51.100.10, 203.0.113.20", "test-agent"),
			want: []byte(`{"session":{"ip":"198.51.100.10","userAgent":"test-agent"}}`),
		},
		{
			name: "missing IP",
			ctx:  requestContext("", "", "test-agent"),
			want: []byte(`{"session":{"userAgent":"test-agent"}}`),
		},
		{
			name: "missing user agent",
			ctx:  requestContext(remoteAddr, "", ""),
			want: []byte(wantIPOnly),
		},
		{
			name: "neither value",
			ctx:  requestContext("", "", ""),
		},
		{
			name: "missing request",
			ctx: func() context.Context {
				ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
				return ctx
			},
		},
		{
			name: "typed nil Gin context",
			ctx:  func() context.Context { return (*gin.Context)(nil) },
		},
		{
			name: "non-Gin context",
			ctx:  t.Context,
		},
		{
			name: "user agent exactly at the byte cap",
			ctx:  requestContext("", "", atCap),
			want: []byte(`{"session":{"userAgent":"` + atCap + `"}}`),
		},
		{
			name: "user agent over the cap at a rune boundary",
			ctx:  requestContext("", "", atCap+"a"),
			want: []byte(`{"session":{"userAgent":"` + atCap + `"}}`),
		},
		{
			name: "user agent with a rune spanning the cap",
			ctx:  requestContext("", "", beforeSplitRune+"é"),
			want: []byte(`{"session":{"userAgent":"` + beforeSplitRune + `"}}`),
		},
		{
			name: "invalid UTF-8 beyond the cap drops the whole user agent",
			ctx:  requestContext(remoteAddr, "", atCap+"\xff"),
			want: []byte(wantIPOnly),
		},
		{
			name: "NUL-containing user agent",
			ctx:  requestContext(remoteAddr, "", "bad\x00agent"),
			want: []byte(wantIPOnly),
		},
		{
			name: "unusable user agent without an IP",
			ctx:  requestContext("", "", "\xff"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if diff := cmp.Diff(
				tt.want,
				sessionMetadataJSON(tt.ctx(), slog.Default()),
			); diff != "" {
				t.Errorf("unexpected session metadata (-want +got):\n%s", diff)
			}
		})
	}
}
