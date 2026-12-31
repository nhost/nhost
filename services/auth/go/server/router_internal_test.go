package server

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/nhost/nhost/services/auth/go/controller"
	"golang.org/x/net/http/httpguts"
)

func TestRouterExposesRetryAfter(t *testing.T) {
	t.Parallel()

	matcher, _, err := validatePrefix("", "")
	checkError(t, err)

	router, _, err := newRouter(matcher, new(controller.JWTGetter), slog.New(slog.DiscardHandler))
	checkError(t, err)

	router.POST("/throttled", func(c *gin.Context) {
		c.Header("Retry-After", "30")
		c.Status(http.StatusTooManyRequests)
	})

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/throttled", nil)
	req.Header.Set("Origin", "https://app.example.com")

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	resp := rec.Result()
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("status = %d; want 429", resp.StatusCode)
	}

	if got := resp.Header.Get("Retry-After"); got != "30" {
		t.Errorf("Retry-After = %q; want 30", got)
	}

	exposed := resp.Header.Values("Access-Control-Expose-Headers")
	if !httpguts.HeaderValuesContainsToken(exposed, "Retry-After") {
		t.Errorf("Access-Control-Expose-Headers = %q; want Retry-After", exposed)
	}
}
