package oapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/gin-gonic/gin"
	"github.com/nhost/nhost/internal/lib/oapi"
	"github.com/nhost/nhost/internal/lib/oapi/middleware"
)

// minimalSpec exercises every validator branch the unit tests below probe: a
// path with no security (validation-only), a path requiring the FakeAuth scheme
// (auth-only), a path requiring a JSON body with a required field (body-shape
// error), a secured upload, and an anonymous-allowed path.
const minimalSpec = `
openapi: 3.0.0
info:
  title: test
  version: "0"
paths:
  /ping:
    get:
      operationId: ping
      responses:
        "200": { description: ok }
  /admin:
    get:
      operationId: admin
      security:
        - FakeAuth: []
      responses:
        "200": { description: ok }
  /anon-or-admin:
    get:
      operationId: anonOrAdmin
      security:
        - FakeAuth: []
        - {}
      responses:
        "200": { description: ok }
  /echo:
    post:
      operationId: echo
      requestBody:
        required: true
        content:
          application/json:
            schema:
              type: object
              required: [name]
              properties:
                name: { type: string }
      responses:
        "200": { description: ok }
  /upload:
    post:
      operationId: upload
      security:
        - FakeAuth: []
      requestBody:
        $ref: '#/components/requestBodies/Upload'
      responses:
        "204": { description: ok }
components:
  requestBodies:
    Upload:
      required: true
      content:
        multipart/form-data:
          schema: { type: object }
  securitySchemes:
    FakeAuth:
      type: apiKey
      in: header
      name: X-Fake-Auth
`

func loadSpec(t *testing.T) *openapi3.T {
	t.Helper()

	doc, err := openapi3.NewLoader().LoadFromData([]byte(minimalSpec))
	if err != nil {
		t.Fatalf("loading spec: %v", err)
	}

	if err := doc.Validate(t.Context()); err != nil {
		t.Fatalf("validating spec: %v", err)
	}

	return doc
}

// newRouter mounts NewRouter's returned validator on every operation in the
// spec via a catch-all gin route, returning the engine and a handler that
// records that the downstream was reached. The validator runs first (engine
// middleware order), so a passing request triggers the recorder while a failing
// one short-circuits with the canonical error body before it.
func newRouter(
	t *testing.T,
	authFn openapi3filter.AuthenticationFunc,
) (*gin.Engine, *bool) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	router, validator, err := oapi.NewRouter(
		loadSpec(t),
		"",
		authFn,
		middleware.CORSOptions{
			AllowOriginFunc:                      nil,
			AllowedOrigins:                       []string{},
			AllowedMethods:                       []string{http.MethodGet, http.MethodPost},
			AllowHeadersFunc:                     nil,
			AllowedHeaders:                       nil,
			ExposedHeaders:                       nil,
			AllowCredentials:                     false,
			MaxAge:                               "",
			UnsafeAllowAllOriginsWithCredentials: false,
		},
		slog.Default(),
	)
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}

	reached := false

	router.Use(validator)
	router.NoRoute(func(c *gin.Context) {
		reached = true

		c.Status(http.StatusOK)
	})

	return router, &reached
}

func do(
	t *testing.T,
	router http.Handler,
	method, path string,
	headers http.Header,
	body string,
) *httptest.ResponseRecorder {
	t.Helper()

	var bodyReader *strings.Reader
	if body != "" {
		bodyReader = strings.NewReader(body)
	}

	var req *http.Request
	if bodyReader != nil {
		req = httptest.NewRequest(method, path, bodyReader)
	} else {
		req = httptest.NewRequest(method, path, http.NoBody)
	}

	for k, vs := range headers {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	return rec
}

// TestNewRouterValidator_AllowsValidRequest is the happy path: a spec-valid
// request passes validation and reaches the downstream handler.
func TestNewRouterValidator_AllowsValidRequest(t *testing.T) {
	t.Parallel()

	// /ping has no security block, so the AuthenticationFunc is never invoked.
	router, reached := newRouter(t, nil)

	rec := do(t, router, http.MethodGet, "/ping", nil, "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; want 200, body = %s", rec.Code, rec.Body.String())
	}

	if !*reached {
		t.Fatal("downstream handler was not reached")
	}
}

// TestNewRouterValidator_AuthErrorShape is the auth-failure shape contract:
// when the AuthenticationFunc returns an *AuthenticatorError, the response must
// be 401 with {error, reason, securityScheme}.
func TestNewRouterValidator_AuthErrorShape(t *testing.T) {
	t.Parallel()

	authFn := func(_ context.Context, input *openapi3filter.AuthenticationInput) error {
		return &oapi.AuthenticatorError{
			Scheme:  input.SecuritySchemeName,
			Code:    "bad-credentials",
			Message: "key is wrong",
		}
	}

	router, reached := newRouter(t, authFn)

	rec := do(t, router, http.MethodGet, "/admin", nil, "")

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d; want 401, body = %s", rec.Code, rec.Body.String())
	}

	if *reached {
		t.Fatal("downstream handler must not be reached on auth failure")
	}

	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decoding response: %v (body = %s)", err, rec.Body.String())
	}

	if body["error"] != "bad-credentials" {
		t.Errorf(`body["error"] = %q; want "bad-credentials"`, body["error"])
	}

	if body["reason"] != "key is wrong" {
		t.Errorf(`body["reason"] = %q; want "key is wrong"`, body["reason"])
	}

	if body["securityScheme"] != "FakeAuth" {
		t.Errorf(`body["securityScheme"] = %q; want "FakeAuth"`, body["securityScheme"])
	}
}

// TestNewRouterValidator_AuthAllows lets the AuthenticationFunc pass and
// confirms the request reaches the handler with the canonical 200.
func TestNewRouterValidator_AuthAllows(t *testing.T) {
	t.Parallel()

	authFn := func(context.Context, *openapi3filter.AuthenticationInput) error {
		return nil
	}

	router, reached := newRouter(t, authFn)

	rec := do(t, router, http.MethodGet, "/admin", nil, "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; want 200, body = %s", rec.Code, rec.Body.String())
	}

	if !*reached {
		t.Fatal("downstream handler was not reached")
	}
}

// TestNewRouterValidator_AnonymousOption verifies that an anonymous-allowed
// operation ({} in the security block) lets a request through even when the
// AuthenticationFunc would deny the named scheme.
func TestNewRouterValidator_AnonymousOption(t *testing.T) {
	t.Parallel()

	denyAll := func(_ context.Context, input *openapi3filter.AuthenticationInput) error {
		return &oapi.AuthenticatorError{
			Scheme: input.SecuritySchemeName, Code: "denied", Message: "no",
		}
	}

	router, reached := newRouter(t, denyAll)

	rec := do(t, router, http.MethodGet, "/anon-or-admin", nil, "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; want 200, body = %s", rec.Code, rec.Body.String())
	}

	if !*reached {
		t.Fatal("downstream handler was not reached for anonymous-allowed op")
	}
}

// TestNewRouterValidator_BodySchemaError is the body-validation shape contract:
// missing required field → 400 with {error: schema-validation-error, reason}.
func TestNewRouterValidator_BodySchemaError(t *testing.T) {
	t.Parallel()

	router, reached := newRouter(t, nil)

	rec := do(
		t, router, http.MethodPost, "/echo",
		http.Header{"Content-Type": {"application/json"}},
		`{}`,
	)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d; want 400, body = %s", rec.Code, rec.Body.String())
	}

	if *reached {
		t.Fatal("downstream handler must not be reached on validation failure")
	}

	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decoding response: %v (body = %s)", err, rec.Body.String())
	}

	if body["error"] != "schema-validation-error" {
		t.Errorf(`body["error"] = %q; want "schema-validation-error"`, body["error"])
	}

	if body["reason"] == "" {
		t.Error(`body["reason"] is empty; expected a schema-error reason`)
	}
}

const multipartWithBoundary = "Multipart/Form-Data; boundary=test"

func TestNewRouterValidator_MultipartContentType(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, method, path, contentType string
		wantStatus                      int
	}{
		{"JSON only", http.MethodPost, "/echo", "multipart/form-data", http.StatusBadRequest},
		{"mixed case", http.MethodPost, "/echo", multipartWithBoundary, http.StatusBadRequest},
		{"no request body declared", http.MethodGet, "/ping", "multipart/form-data", http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			router, reached := newRouter(t, nil)
			headers := http.Header{"Content-Type": {tt.contentType}}
			rec := do(t, router, tt.method, tt.path, headers, `{}`)

			if rec.Code != tt.wantStatus || *reached != (tt.wantStatus == http.StatusOK) {
				t.Fatalf("status = %d, reached = %t, body = %s", rec.Code, *reached, rec.Body)
			}

			if tt.wantStatus == http.StatusBadRequest {
				var body map[string]string
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
					t.Fatal(err)
				}

				if body["error"] != "request-validation-error" {
					t.Errorf(`body["error"] = %q; want "request-validation-error"`, body["error"])
				}
			}
		})
	}
}

func TestNewRouterValidator_MultipartUploadStreams(t *testing.T) {
	t.Parallel()

	authCalled := false
	router, _ := newRouter(t, func(context.Context, *openapi3filter.AuthenticationInput) error {
		authCalled = true

		return nil
	})

	body := strings.NewReader("--test--\r\n")
	req := httptest.NewRequest(http.MethodPost, "/upload", body)
	req.Header.Set("Content-Type", multipartWithBoundary)
	original := req.Body

	router.POST("/upload", func(c *gin.Context) {
		if c.Request.Body != original || int64(body.Len()) != body.Size() {
			t.Error("handler did not receive the original unread body")
		}

		c.Status(http.StatusNoContent)
	})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent || !authCalled {
		t.Fatalf("status = %d, auth called = %t, body = %s", rec.Code, authCalled, rec.Body)
	}
}

// TestNewRouterValidator_UnknownPathSurfacedAsError documents how the returned
// validator behaves under non-production wiring where it is mounted engine-wide
// via router.Use. In that configuration the validator runs on every request, so
// an unknown path is surfaced as a validator/router error rather than falling
// through cleanly. We assert only the response shape without locking in a
// specific status, since kin-openapi wrapping has shifted between versions.
func TestNewRouterValidator_UnknownPathSurfacedAsError(t *testing.T) {
	t.Parallel()

	denyAll := func(_ context.Context, input *openapi3filter.AuthenticationInput) error {
		return &oapi.AuthenticatorError{
			Scheme: input.SecuritySchemeName, Code: "denied", Message: "no",
		}
	}

	router, reached := newRouter(t, denyAll)

	rec := do(t, router, http.MethodGet, "/not-in-spec", nil, "")

	if rec.Code != http.StatusBadRequest && rec.Code != http.StatusNotFound {
		t.Fatalf(
			"status = %d; want 400 or 404 for unknown path, body = %s",
			rec.Code, rec.Body.String(),
		)
	}

	if rec.Code == http.StatusBadRequest && *reached {
		t.Fatal("downstream handler must not be reached when validator errored")
	}

	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decoding response: %v (body = %s)", err, rec.Body.String())
	}

	if _, ok := body["error"]; !ok {
		t.Errorf(`body has no "error" key: %s`, rec.Body.String())
	}
}

// remoteServerSpec mirrors service specs that advertise their public hosted
// server URL. NewRouter must still add the local apiPrefix server (including
// the empty prefix) so validators accept local/dev requests.
const remoteServerSpec = `
openapi: 3.0.0
info:
  title: test
  version: "0"
servers:
  - url: "https://api.example.com/v1"
paths:
  /ping:
    get:
      operationId: ping
      responses:
        "200": { description: ok }
`

func loadRemoteServerSpec(t *testing.T) *openapi3.T {
	t.Helper()

	doc, err := openapi3.NewLoader().LoadFromData([]byte(remoteServerSpec))
	if err != nil {
		t.Fatalf("loading spec: %v", err)
	}

	if err := doc.Validate(t.Context()); err != nil {
		t.Fatalf("validating spec: %v", err)
	}

	return doc
}

// TestNewRouterValidator_EmptyAPIPrefixMatchesLocalPathsWhenSpecHasServers pins
// auth's CI failure mode: generated specs may already contain a hosted server
// URL, but local services pass an empty apiPrefix and still need /path requests
// to validate against the OpenAPI operation.
func TestNewRouterValidator_EmptyAPIPrefixMatchesLocalPathsWhenSpecHasServers(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)

	router, validator, err := oapi.NewRouter(
		loadRemoteServerSpec(t),
		"",
		nil,
		middleware.CORSOptions{
			AllowOriginFunc:                      nil,
			AllowedOrigins:                       []string{},
			AllowedMethods:                       []string{http.MethodGet},
			AllowHeadersFunc:                     nil,
			AllowedHeaders:                       nil,
			ExposedHeaders:                       nil,
			AllowCredentials:                     false,
			MaxAge:                               "",
			UnsafeAllowAllOriginsWithCredentials: false,
		},
		slog.Default(),
	)
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}

	reached := false

	router.Use(validator)
	router.NoRoute(func(c *gin.Context) {
		reached = true

		c.Status(http.StatusOK)
	})

	rec := do(t, router, http.MethodGet, "/ping", nil, "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; want 200, body = %s", rec.Code, rec.Body.String())
	}

	if !reached {
		t.Fatal("downstream handler was not reached")
	}
}

// TestNewRouter_DoesNotMutateSuppliedSpecServers pins NewRouter's ownership
// boundary: it may add a local apiPrefix server to the validator document, but
// the caller-supplied OpenAPI document must remain reusable as-is.
func TestNewRouter_DoesNotMutateSuppliedSpecServers(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)

	doc := loadRemoteServerSpec(t)
	originalServers := append(openapi3.Servers(nil), doc.Servers...)

	for i := range 2 {
		_, _, err := oapi.NewRouter(
			doc,
			"",
			nil,
			middleware.CORSOptions{
				AllowOriginFunc:                      nil,
				AllowedOrigins:                       []string{},
				AllowedMethods:                       []string{http.MethodGet},
				AllowHeadersFunc:                     nil,
				AllowedHeaders:                       nil,
				ExposedHeaders:                       nil,
				AllowCredentials:                     false,
				MaxAge:                               "",
				UnsafeAllowAllOriginsWithCredentials: false,
			},
			slog.Default(),
		)
		if err != nil {
			t.Fatalf("NewRouter call %d: %v", i+1, err)
		}
	}

	if len(doc.Servers) != len(originalServers) {
		t.Fatalf("len(doc.Servers) = %d; want %d", len(doc.Servers), len(originalServers))
	}

	for i, want := range originalServers {
		if doc.Servers[i] != want {
			t.Errorf("doc.Servers[%d] = %#v; want original %#v", i, doc.Servers[i], want)
		}
	}
}

// unroutableSpec loads cleanly and passes openapi3 validation but carries a
// server URL that gorillamux's url.Parse rejects ("missing protocol scheme"),
// so it is the one input that reaches NewRouter's validator construction yet
// makes gorillamux.NewRouter fail. It pins that this surfaces as a returned
// error rather than a panic, matching NewRouter's nil-schema and CORS modes.
const unroutableSpec = `
openapi: 3.0.0
info:
  title: test
  version: "0"
servers:
  - url: "://bad"
paths:
  /ping:
    get:
      operationId: ping
      responses:
        "200": { description: ok }
`

// TestNewRouter_RouterBuildErrorReturned pins the panic→error contract: a
// loadable, openapi3-valid spec whose server URL breaks gorillamux route
// building must make NewRouter return an error, not panic during wiring.
func TestNewRouter_RouterBuildErrorReturned(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)

	doc, err := openapi3.NewLoader().LoadFromData([]byte(unroutableSpec))
	if err != nil {
		t.Fatalf("loading spec: %v", err)
	}

	if err := doc.Validate(t.Context()); err != nil {
		t.Fatalf("validating spec: %v", err)
	}

	_, _, err = oapi.NewRouter(
		doc,
		"",
		nil,
		middleware.CORSOptions{
			AllowOriginFunc:                      nil,
			AllowedOrigins:                       []string{},
			AllowedMethods:                       []string{http.MethodGet},
			AllowHeadersFunc:                     nil,
			AllowedHeaders:                       nil,
			ExposedHeaders:                       nil,
			AllowCredentials:                     false,
			MaxAge:                               "",
			UnsafeAllowAllOriginsWithCredentials: false,
		},
		slog.Default(),
	)
	if err == nil {
		t.Fatal("NewRouter returned nil error for an unroutable spec; want a build error")
	}

	if !strings.Contains(err.Error(), "building request router") {
		t.Errorf("error = %q; want it to mention %q", err.Error(), "building request router")
	}
}

var (
	errBoom    = errors.New("boom")
	errInvalid = errors.New("invalid param")
)

// surfaceRouter builds a router with the shared middleware stack (so
// surfaceErrorsMiddleWare is mounted) but without the request validator, so a
// test can register a route that records an error and observe how the shared
// stack renders it.
func surfaceRouter(t *testing.T) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)

	router, _, err := oapi.NewRouter(
		loadSpec(t),
		"",
		nil,
		middleware.CORSOptions{
			AllowOriginFunc:                      nil,
			AllowedOrigins:                       []string{},
			AllowedMethods:                       []string{http.MethodGet},
			AllowHeadersFunc:                     nil,
			AllowedHeaders:                       nil,
			ExposedHeaders:                       nil,
			AllowCredentials:                     false,
			MaxAge:                               "",
			UnsafeAllowAllOriginsWithCredentials: false,
		},
		slog.Default(),
	)
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}

	return router
}

// TestSurfaceErrors_RecordedErrorWithoutStatus is the multipart-decode quirk
// fix: an error recorded with no error status (gin defaults to 200) must be
// surfaced as a 500, never an error body under a success code.
func TestSurfaceErrors_RecordedErrorWithoutStatus(t *testing.T) {
	t.Parallel()

	router := surfaceRouter(t)
	router.GET("/boom", func(c *gin.Context) {
		_ = c.Error(errBoom)
	})

	rec := do(t, router, http.MethodGet, "/boom", nil, "")

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d; want 500, body = %s", rec.Code, rec.Body.String())
	}

	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decoding response: %v (body = %s)", err, rec.Body.String())
	}

	if body["error"] != "internal-server-error" {
		t.Errorf(`body["error"] = %q; want "internal-server-error"`, body["error"])
	}

	if body["message"] != "boom" {
		t.Errorf(`body["message"] = %q; want "boom"`, body["message"])
	}
}

// TestSurfaceErrors_RecordError is the bind-error funnel: RecordError (wired as
// the generated GinServerOptions.ErrorHandler) records the status and error,
// and surfaceErrorsMiddleWare renders the same shape used for handler errors —
// not the codegen default ({"msg": ...}).
func TestSurfaceErrors_RecordError(t *testing.T) {
	t.Parallel()

	router := surfaceRouter(t)
	router.GET("/bind", func(c *gin.Context) {
		oapi.RecordError(c, errInvalid, http.StatusBadRequest)
	})

	rec := do(t, router, http.MethodGet, "/bind", nil, "")

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d; want 400, body = %s", rec.Code, rec.Body.String())
	}

	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decoding response: %v (body = %s)", err, rec.Body.String())
	}

	if body["error"] != "bad-request" {
		t.Errorf(`body["error"] = %q; want "bad-request"`, body["error"])
	}

	if body["message"] != "invalid param" {
		t.Errorf(`body["message"] = %q; want "invalid param"`, body["message"])
	}
}

// TestSurfaceErrors_PreservesWrittenErrorResponse covers services that record
// an error for logging and also write their own response body. The shared
// surface middleware must not append a second JSON object after the handler's
// response has already been committed.
func TestSurfaceErrors_PreservesWrittenErrorResponse(t *testing.T) {
	t.Parallel()

	router := surfaceRouter(t)
	router.GET("/handled", func(c *gin.Context) {
		_ = c.Error(errInvalid)
		c.JSON(http.StatusBadRequest, gin.H{"error": "service-owned"})
	})

	rec := do(t, router, http.MethodGet, "/handled", nil, "")

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d; want 400, body = %s", rec.Code, rec.Body.String())
	}

	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decoding response: %v (body = %s)", err, rec.Body.String())
	}

	if body["error"] != "service-owned" {
		t.Errorf(`body["error"] = %q; want "service-owned"`, body["error"])
	}
}
