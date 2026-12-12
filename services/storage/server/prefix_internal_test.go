package server

import (
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/nhost/nhost/internal/lib/oapi"
)

// registrationPanics registers the real Storage routes under prefix on a bare
// Gin router, bypassing newRouter's own prefix check, and reports Gin's panic,
// if any. As in production, /healthz is registered first.
func registrationPanics(prefix string) any {
	router := gin.New()
	router.GET("/healthz", func(*gin.Context) {})

	return recoverPanic(func() { registerHandlers(router, nil, prefix, func(*gin.Context) {}) })
}

func recoverPanic(f func()) (recovered any) { //nolint:nonamedreturns // recover needs it.
	defer func() { recovered = recover() }()

	f()

	return nil
}

// TestCheckGinPrefixMatchesGin checks that the shared Gin rules, applied to
// the canonical prefix, agree with what Gin actually panics on while
// registering the Storage routes under the prefix as configured.
func TestCheckGinPrefixMatchesGin(t *testing.T) {
	t.Parallel()

	for _, prefix := range []string{
		"", "/v1", "/v1:beta", "/v1/:id", `/v1\:beta`, `/a\:b\:c`, "/a:b/c:d", `/a:\b`,
		`/bad\prefix`, `/a\`, `/a\/b`, "/a:", "/a:/b", "/a:b:c", "/a:b*c", "/*prefix", "/a*",
		// Gin cleans routes before registering them.
		"/", "/old:/../v1", "/a:/..", "/a:x:y/../v1", "/v1/./x", "/v1//x",
	} {
		t.Run(prefix, func(t *testing.T) {
			t.Parallel()

			ginPanic := registrationPanics(prefix)
			checkErr := oapi.CheckGinPrefix(oapi.CanonicalPrefix(prefix))

			if (ginPanic != nil) != (checkErr != nil) {
				t.Errorf(
					"CheckGinPrefix(CanonicalPrefix(%q)) = %v, but Gin registration panic = %v",
					prefix,
					checkErr,
					fmt.Sprint(ginPanic),
				)
			}
		})
	}
}

// TestNewRouterPrefixes checks that each prefix either builds a router and
// reports the canonical prefix it registers routes under, or returns a prefix
// error without panicking. Registration does not mean a path is reachable.
func TestNewRouterPrefixes(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		prefix string
		served string
		valid  bool
	}{
		{"", "", true},
		{"/", "", true},
		{"/v1", "/v1", true},
		{"/v1/", "/v1", true},
		{"/v1:beta", "/v1:beta", true},
		{`/v1\:beta`, `/v1\:beta`, true},
		{"/v1{p}", "/v1{p}", true},
		{"/{p}", "/{p}", true},
		{"/v1/{p}", "/v1/{p}", true},
		{"/a{b}c", "/a{b}c", true},
		{"/v1{x:[a-z]+}", "/v1{x:[a-z]+}", true},
		// GET /a%20b/version returns 404, as it did before the runner
		// migration (inherited Gin behavior).
		{"/a%20b", "/a%20b", true},
		{"/old:/../v1", "/v1", true},
		{"/v1/./x", "/v1/x", true},
		// Prefix variables named like the real route variable in /files/{id}.
		{"/v1{id}", "/v1{id}", true},
		{"/{id}", "/{id}", true},
		{"/v1:{p}", "", false},
		{"/v1:{p", "", false},
		{"/v1:{p}x", "", false},
		{"/v1/:{p}/x", "", false},
		{"{p}", "", false},
		{"/v1}", "", false},
		{"/{}", "", false},
		{":{p}", "", false},
		{"/v1{x:(y)}", "", false},
		{"/bad%", "", false},
		{"v1", "", false},
		{"/*prefix", "", false},
	} {
		t.Run(tc.prefix, func(t *testing.T) {
			t.Parallel()

			var cfg Config

			cfg.APIRootPrefix = tc.prefix
			cfg.CORSAllowOrigins = []string{}

			var (
				router *gin.Engine
				served string
				err    error
			)

			if recovered := recoverPanic(func() {
				router, _, served, err = newRouter(t.Context(), cfg, slog.New(slog.DiscardHandler))
			}); recovered != nil {
				t.Fatalf("newRouter(%q) panicked: %v", tc.prefix, recovered)
			}

			want := fmt.Sprintf("invalid APIRootPrefix (--api-root-prefix) %q", tc.prefix)

			switch {
			case tc.valid && (err != nil || router == nil || served != tc.served):
				t.Errorf("newRouter(%q) = (%v, %q); want a router at %q",
					tc.prefix, err, served, tc.served)
			case !tc.valid && (err == nil || !strings.Contains(err.Error(), want)):
				t.Errorf("newRouter(%q) = %v; want an error containing %q", tc.prefix, err, want)
			}
		})
	}
}
