package oapi_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/gin-gonic/gin"
	"github.com/nhost/nhost/internal/lib/oapi"
	"github.com/nhost/nhost/internal/lib/oapi/middleware"
)

func recoverPanic(f func()) (recovered any) { //nolint:nonamedreturns // recover needs it.
	defer func() { recovered = recover() }()

	f()

	return nil
}

// TestCheckGinPrefixMatchesGin pins CheckGinPrefix to the panics of Gin's real
// route tree. Gin cleans each route before registering it, so the check is
// given the cleaned prefix.
func TestCheckGinPrefixMatchesGin(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)

	for _, prefix := range []string{
		"", "/v1", "/v1:beta", "/v1/:id", `/v1\:beta`, `/a\:b\:c`, "/a:b/c:d", `/a:\b`,
		`/bad\prefix`, `/a\`, `/a\/b`, "/a:", "/a:/b", "/a:b:c", "/a:b*c", "/*prefix", "/a*",
		"/a:x:y/../v1", "/v1/./x", "/v1//x",
	} {
		t.Run(prefix, func(t *testing.T) {
			t.Parallel()

			ginPanic := recoverPanic(func() {
				router := gin.New()
				router.GET("/healthz", func(*gin.Context) {})
				router.GET(prefix+"/files", func(*gin.Context) {})
				router.POST(prefix+"/files/:id", func(*gin.Context) {})
			})

			cleaned := prefix
			if cleaned != "" {
				cleaned = path.Clean(prefix)
			}

			if err := oapi.CheckGinPrefix(cleaned); (err != nil) != (ginPanic != nil) {
				t.Errorf("CheckGinPrefix(%q) = %v, but Gin registration panic = %v",
					cleaned, err, fmt.Sprint(ginPanic))
			}
		})
	}
}

// captureGroupSpec has a route variable whose pattern is a capture group, so
// building its request router fails because of the schema, not the prefix.
const captureGroupSpec = `
openapi: 3.0.0
info:
  title: test
  version: "0"
paths:
  /files/{id:(a|b)}:
    get:
      operationId: file
      responses:
        "200": { description: ok }
`

func TestNewRequestRouterAttributesErrors(t *testing.T) {
	t.Parallel()

	spec := loadSpec(t)

	for _, tc := range []struct {
		prefix string
		want   error // nil: builds; otherwise errors.Is target of an *APIPrefixError
		text   string
	}{
		{"", nil, ""},
		{"/v1", nil, ""},
		{"/v1:beta", nil, ""},
		{"/v1{p}", nil, ""},
		{"/v1{x:[a-z]+}", nil, ""},
		{"/v1:{p}", oapi.ErrPrefixVariable, ""},
		{"/v1:{p", oapi.ErrPrefixVariable, ""},
		{"/v1:{p}x", oapi.ErrPrefixVariable, ""},
		{"{p}", oapi.ErrPrefixVariable, ""},
		{"/v1{x:(y)}", oapi.ErrPrefixCaptureGroup, ""},
		{"/bad%", nil, `building request router: parse "/bad%"`},
		{"v1", nil, "building request router: mux: path must start with a slash"},
		{"/v1}", nil, "unbalanced braces"},
	} {
		t.Run(tc.prefix, func(t *testing.T) {
			t.Parallel()

			router, err := oapi.NewRequestRouter(spec, tc.prefix)

			if tc.want == nil && tc.text == "" {
				if err != nil || router == nil {
					t.Fatalf("NewRequestRouter(%q) = %v, %v; want a router", tc.prefix, router, err)
				}

				return
			}

			var prefixErr *oapi.APIPrefixError
			if router != nil || !errors.As(err, &prefixErr) {
				t.Fatalf(
					"NewRequestRouter(%q) = %v, %v; want an *APIPrefixError",
					tc.prefix,
					router,
					err,
				)
			}

			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Errorf("error = %v; want %v", err, tc.want)
			}

			if !strings.Contains(err.Error(), tc.text) {
				t.Errorf("error = %q; want it to contain %q", err, tc.text)
			}
		})
	}
}

// TestNewRequestRouterSchemaErrors checks that build failures caused by the
// schema are not reported as prefix errors, so services don't blame operators.
func TestNewRequestRouterSchemaErrors(t *testing.T) {
	t.Parallel()

	for name, raw := range map[string]string{
		"server URL":    unroutableSpec,
		"capture group": captureGroupSpec,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			doc, err := openapi3.NewLoader().LoadFromData([]byte(raw))
			if err != nil {
				t.Fatal(err)
			}

			_, err = oapi.NewRequestRouter(doc, "/v1")

			var prefixErr *oapi.APIPrefixError
			if err == nil || errors.As(err, &prefixErr) ||
				!strings.Contains(err.Error(), "building request router") {
				t.Errorf(
					"NewRequestRouter error = %v; want a schema error, not a prefix error",
					err,
				)
			}
		})
	}

	if _, err := oapi.NewRequestRouter(nil, ""); err == nil {
		t.Error("NewRequestRouter(nil) returned no error")
	}
}

func TestNewRequestRouterKeepsSchemaServers(t *testing.T) {
	t.Parallel()

	doc := loadRemoteServerSpec(t)
	original := append(openapi3.Servers(nil), doc.Servers...)

	requestRouter, err := oapi.NewRequestRouter(doc, "/local")
	if err != nil {
		t.Fatal(err)
	}

	router, validator, err := requestRouter.NewRouter(
		nil,
		middleware.CORSOptions{AllowedMethods: []string{http.MethodGet}},
		slog.New(slog.DiscardHandler),
	)
	if err != nil {
		t.Fatal(err)
	}

	router.GET("/v1/ping", validator, func(c *gin.Context) { c.Status(http.StatusNoContent) })

	for _, tc := range []struct {
		host   string
		status int
	}{
		{"api.example.com", http.StatusNoContent},
		{"other.example.com", http.StatusBadRequest},
	} {
		target := "https://" + tc.host + "/v1/ping"
		if rec := do(t, router, http.MethodGet, target, nil, ""); rec.Code != tc.status {
			t.Errorf("GET %s = %d %s; want %d", target, rec.Code, rec.Body.String(), tc.status)
		}
	}

	if len(doc.Servers) != len(original) {
		t.Fatalf("len(doc.Servers) = %d; want %d", len(doc.Servers), len(original))
	}

	for i := range original {
		if doc.Servers[i] != original[i] {
			t.Errorf("doc.Servers[%d] changed", i)
		}
	}
}

// TestRequestRouterNewRouter compiles once and builds two engines from the same
// matcher, each with its own authentication callback, as a service does when
// its dependencies are ready only after validation.
func TestRequestRouterNewRouter(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)

	requestRouter, err := oapi.NewRequestRouter(loadSpec(t), "/v1")
	if err != nil {
		t.Fatal(err)
	}

	for _, allow := range []bool{true, false} {
		authFn := func(context.Context, *openapi3filter.AuthenticationInput) error {
			if allow {
				return nil
			}

			return &oapi.AuthenticatorError{Scheme: "FakeAuth", Code: "denied", Message: "no"}
		}

		router, validator, err := requestRouter.NewRouter(
			authFn,
			middleware.CORSOptions{
				AllowedOrigins: []string{},
				AllowedMethods: []string{http.MethodGet},
			},
			slog.New(slog.DiscardHandler),
		)
		if err != nil {
			t.Fatal(err)
		}

		router.Use(validator)
		router.NoRoute(func(c *gin.Context) { c.Status(http.StatusOK) })

		want := http.StatusUnauthorized
		if allow {
			want = http.StatusOK
		}

		if got := do(t, router, http.MethodGet, "/v1/admin", nil, "").Code; got != want {
			t.Errorf("allow=%t: GET /v1/admin = %d; want %d", allow, got, want)
		}

		if got := do(t, router, http.MethodGet, "/v1/ping", nil, "").Code; got != http.StatusOK {
			t.Errorf("allow=%t: GET /v1/ping = %d; want 200", allow, got)
		}
	}
}

// routeVariableSpec has a real route variable, as Storage's /files/{id} and
// Auth's /signin/provider/{provider} do.
const routeVariableSpec = `
openapi: 3.0.0
info:
  title: test
  version: "0"
paths:
  /files/{id}:
    get:
      operationId: file
      parameters:
        - { name: id, in: path, required: true, schema: { type: string } }
      responses:
        "200": { description: ok }
`

// TestNewRequestRouterRouteVariables covers prefixes next to a real route
// variable. A path prefix variable may reuse the route's name; a host variable
// may not. A prefix that only
// conflicts with the real route is blamed on the prefix, and a broken schema is
// blamed on the schema even when the prefix is bad too.
func TestNewRequestRouterRouteVariables(t *testing.T) {
	t.Parallel()

	doc, err := openapi3.NewLoader().LoadFromData([]byte(routeVariableSpec))
	if err != nil {
		t.Fatal(err)
	}

	for _, prefix := range []string{"/v1", "/v1{p}", "/v1{id}"} {
		if _, err := oapi.NewRequestRouter(doc, prefix); err != nil {
			t.Errorf("NewRequestRouter(%q) = %v; want a router", prefix, err)
		}
	}

	var prefixErr *oapi.APIPrefixError
	if _, err := oapi.NewRequestRouter(doc, "/bad%"); !errors.As(err, &prefixErr) {
		t.Errorf("NewRequestRouter(/bad%%) = %v; want an *APIPrefixError", err)
	}

	// "//{id}/v1" is read as host "{id}" with path "/v1". It compiles next to
	// the dummy "/" route that the previous check used, and the /files/{id}
	// schema compiles with an empty prefix. Together the host variable and the
	// route variable share the name "id" and fail, so the prefix is at fault.
	const conflicting = "//{id}/v1"

	dummy, err := openapi3.NewLoader().LoadFromData([]byte(minimalSpec))
	if err != nil {
		t.Fatal(err)
	}

	dummy.Paths = openapi3.NewPaths(openapi3.WithPath("/", dummy.Paths.Value("/ping")))
	if _, err := oapi.NewRequestRouter(dummy, conflicting); err != nil {
		t.Errorf("NewRequestRouter(dummy \"/\", %q) = %v; want a router", conflicting, err)
	}

	if _, err := oapi.NewRequestRouter(doc, ""); err != nil {
		t.Errorf("NewRequestRouter(/files/{id}, \"\") = %v; want a router", err)
	}

	if _, err := oapi.NewRequestRouter(doc, conflicting); !errors.As(err, &prefixErr) {
		t.Errorf("NewRequestRouter(/files/{id}, %q) = %v; want an *APIPrefixError",
			conflicting, err)
	}

	broken, err := openapi3.NewLoader().LoadFromData([]byte(captureGroupSpec))
	if err != nil {
		t.Fatal(err)
	}

	_, err = oapi.NewRequestRouter(broken, "/bad%")
	if err == nil || errors.As(err, &prefixErr) {
		t.Errorf("broken schema with a bad prefix = %v; want a schema error", err)
	}
}

func TestCanonicalPrefix(t *testing.T) {
	t.Parallel()

	for prefix, want := range map[string]string{
		"":              "",
		"/":             "",
		"/v1":           "/v1",
		"/v1/":          "/v1",
		"/old:/../v1":   "/v1",
		"/a:/..":        "",
		"/v1//x/./y":    "/v1/x/y",
		"/v1:beta":      "/v1:beta",
		"/a%2Fb/":       "/a%2Fb",
		"v1/":           "v1",
		`/v1\:beta`:     `/v1\:beta`,
		"/v1{x:[a-z]+}": "/v1{x:[a-z]+}",
	} {
		if got := oapi.CanonicalPrefix(prefix); got != want {
			t.Errorf("CanonicalPrefix(%q) = %q; want %q", prefix, got, want)
		}
	}
}
