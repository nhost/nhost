# Nhost Hasura Auth - Go Development Guide

**Important**: Always load the root `CLAUDE.md` at the repository root for general monorepo conventions before working on this project.

**Design rules**: Repo-wide Go rules live in `.claude/docs/go-design-rules.md` — load that first. Only auth-specific patterns (OpenAPI-first endpoint workflow, sqlc queries, controller / workflow split, `APIError` returns, refresh-token hashing, JWT/optional-auth helpers) are documented below.

This document contains patterns, conventions, and workflows for implementing new endpoints and features in the Nhost Hasura Auth Go codebase.

## Core Principles

- **Always write tests** for endpoints and new use cases in existing endpoints
- **Follow existing patterns** - use other implementations as examples
- **Security first** - never expose secrets, always validate inputs, follow auth patterns
- **Database safety** - use transactions where appropriate, handle errors gracefully

## Directory Structure

```
go/
├── api/                    # OpenAPI specs and generated types
│   ├── server.cfg.yaml    # oapi-codegen server generation config
│   ├── types.cfg.yaml     # oapi-codegen types generation config
│   ├── server.gen.go      # Generated server code
│   └── types.gen.go       # Generated types
├── cmd/                   # CLI flags and standalone runner
│   ├── serve.go           # CommandServe flags and the serve.Run call
│   ├── service_config.go  # configFromCommand maps parsed flags to server.Config
│   └── testdata/          # Config mapping goldens
├── controller/            # HTTP handlers and business logic
│   ├── sign_in_*.go       # Endpoint handlers (following naming pattern)
│   ├── *_test.go          # Tests
│   ├── workflows.go       # Business logic workflows
│   ├── errors.go          # Error definitions and handling
│   ├── controller.go      # Main controller and interfaces
│   └── mock/              # Generated mocks
├── middleware/            # HTTP middleware
├── server/                # Service builders and resource ownership
│   ├── config.go          # Typed service settings (Config)
│   ├── server.go          # Definition, build, and cleanup
│   ├── prefix.go          # Auth's prefix policy over the shared internal/lib/oapi checks
│   ├── ratelimit.go       # Rate-limit interval validation
│   └── webauthn.go        # WebAuthn attestation timeout validation
└── sql/                   # Database layer
    ├── query.sql          # SQL queries
    ├── query.sql.go       # Generated Go code
    ├── sqlc.yaml          # sqlc configuration
    └── models.go          # Database models
```

## Adding a Service Flag

1. Declare the flag in `CommandServe`, add a field to `server.Config` or its relevant group, and map the flag in `configFromCommand`. Listener and logger flags stay in `go/cmd`.
2. Update `go/cmd/testdata/config_defaults.golden` and `go/cmd/testdata/config_all_flags.golden`. The second file uses distinct values for non-boolean flags and leaves booleans at their defaults. Apply the expected changes by hand; the test reports diffs but does not rewrite the files.
3. For a boolean flag, add its name and config field path to the `tests` list in `TestServiceConfigBooleans` in `go/cmd/service_config_internal_test.go`. Use an empty field path for a CLI-only boolean.

Run the mapping tests from the repository root:

```bash
nix develop .#auth -c go test ./services/auth/go/cmd -run '^TestServiceConfig(Goldens|Booleans)$'
```

## Service Lifecycle

- Before opening the pool, `Build` validates what it can without side effects: rate-limit intervals (at least one millisecond per enabled bucket), the WebAuthn attestation timeout when WebAuthn is enabled (zero for the library default, otherwise at least one millisecond) and the API prefix. Prefix validation compiles the OpenAPI request matcher once, and `Build` attaches that same matcher with JWT authentication when the controller is ready.
- `Build` uses deferred cleanup to release partially built resources. If `Build` panics, Auth's cleanup runs first. The runner then logs the panic, rolls back earlier services, and re-panics. After a successful build, `Service.Close` cancels the key-refresh context, closes the Memcached client if Auth created one, and closes the database pool. A Memcached error is returned, and the pool still closes.
- The runner owns the shutdown deadline and bounds how long it waits for `Service.Close`. `pgxpool.Pool.Close` blocks until checked-out connections return, so cleanup can continue after the runner stops waiting.
- Apple and Google ID token key refresh, including the Apple OAuth validator, uses a service-owned context. During `Build`, a cancellation bridge stops startup key fetches if the build context is canceled. A successful build disconnects the bridge so key refresh survives the first shutdown signal and continues while HTTP drains.
- Prefix checks reject known-invalid `--api-prefix` (`AUTH_API_PREFIX`) values before opening the pool. Auth applies the Gin and OpenAPI request matcher checks from `internal/lib/oapi` to the canonical prefix. Auth requires a leading slash for nonempty prefixes and rejects prefixes that resolve to `/`. `TestValidatePrefix` checks canonicalisation and matcher construction only. `TestDefinitionRoutes` sends health and version requests with `""`, `/v1`, `/v1/`, `/v1:beta`, and `/x/../v1` as the configured prefix. Separate tests check Turnstile ordering and the sign-in rate limit with `/v1` and `/v1/`.

For database-backed server and migration tests, set `AUTH_MIGRATION_TEST_DSN` and `AUTH_MIGRATION_TEST_DATABASE_REQUIRED=1`. Without a DSN, the tests skip unless the latter variable is `1`, in which case they fail. The Auth Nix check sets both.

## Implementing New Endpoints

### 1. API Specification (OpenAPI)

Add endpoint definition to `docs/openapi.yaml`:

```yaml
paths:
  /your-endpoint:
    post:
      summary: Description of what this does
      tags:
        - authentication        # Use existing tags: authentication, security, session, user, system, verification
      security:
        - BearerAuth: []        # For authenticated endpoints
        - {}                    # For optional auth
      requestBody:
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/YourRequest'
        required: true
      responses:
        '200':
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/YourResponse'
          description: Success description
        '401':
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/ErrorResponse'
          description: Error description

components:
  schemas:
    YourRequest:
      type: object
      additionalProperties: false
      properties:
        field:
          type: string
          description: Field description
      required:
        - field
```

**Important**:

- Use `additionalProperties: false` for strict validation
- Add proper descriptions and examples
- Define all possible response codes
- Use existing error response schemas

### 2. SQL Queries

Add database queries to `go/sql/query.sql`:

```sql
-- name: YourQueryName :one/:many/:exec
SELECT/UPDATE/DELETE/INSERT ...
WHERE condition = $1;
```

**Query naming conventions**:

- `:one` - returns single row
- `:many` - returns multiple rows
- `:exec` - no return value (INSERT/UPDATE/DELETE)
- Use descriptive names like `GetUserByRefreshTokenHash`

### 3. Controller Implementation

Create `go/controller/your_endpoint.go`:

```go
package controller

import (
    "context"

    "github.com/nhost/nhost/services/auth/go/api"
    oapimw "github.com/nhost/nhost/internal/lib/oapi/middleware"
)

func (ctrl *Controller) YourEndpoint( //nolint:ireturn
    ctx context.Context, request api.YourEndpointRequestObject,
) (api.YourEndpointResponseObject, error) {
    logger := oapimw.LoggerFromContext(ctx)

    // Validate inputs
    if apiErr := ctrl.wf.ValidateInput(request.Body.Field, logger); apiErr != nil {
        return ctrl.respondWithError(apiErr), nil
    }

    // Get authenticated user if needed
    user, apiErr := ctrl.wf.GetUserFromJWTInContext(ctx, logger)
    if apiErr != nil {
        return ctrl.sendError(ErrUnauthenticatedUser), nil
    }

    // Business logic
    result, apiErr := ctrl.wf.DoSomething(ctx, user.ID, request.Body.Field, logger)
    if apiErr != nil {
        return ctrl.respondWithError(apiErr), nil
    }

    return api.YourEndpoint200JSONResponse(*result), nil
}
```

**Controller patterns**:

- Always get logger from context: `middleware.LoggerFromContext(ctx)`
- Use workflows for business logic, not direct DB calls
- Handle errors with `ctrl.respondWithError(apiErr)` or `ctrl.sendError(ErrType)`
- Return appropriate HTTP status codes via generated response types

### 4. Workflow Methods

Add business logic to `go/controller/workflows.go`:

```go
func (wf *Workflows) DoSomething(
    ctx context.Context,
    userID uuid.UUID,
    input string,
    logger *slog.Logger,
) (*Result, *APIError) {
    // Validate business rules
    if !wf.ValidateBusinessRule(input) {
        logger.WarnContext(ctx, "business rule validation failed")
        return nil, ErrInvalidRequest
    }

    // Database operations
    result, err := wf.db.YourQuery(ctx, sql.YourQueryParams{
        UserID: userID,
        Input:  pgtype.Text{String: input, Valid: true},
    })
    if errors.Is(err, pgx.ErrNoRows) {
        logger.WarnContext(ctx, "resource not found")
        return nil, ErrNotFound
    }
    if err != nil {
        logger.ErrorContext(ctx, "database error", logError(err))
        return nil, ErrInternalServerError
    }

    return &result, nil
}
```

**Workflow patterns**:

- Take context, relevant IDs, inputs, and logger as parameters
- Return result and `*APIError` (not Go error)
- Log warnings for user errors, errors for system errors
- Use `pgtype.Text{String: value, Valid: true}` for nullable text fields or `sql.Text(value)` helper
- Handle `pgx.ErrNoRows` specifically for not found cases

### 5. Error Handling

Add errors to `go/controller/errors.go` if needed:

```go
var (
    ErrYourSpecificError = &APIError{api.YourErrorType}
)
```

**Error patterns**:

- Use existing error types when possible (`ErrInvalidRequest`, `ErrInternalServerError`, etc.)
- Map to appropriate HTTP status codes
- Provide meaningful error messages
- Never expose internal system details

### 6. Database Interface

If adding new database methods, update `go/controller/controller.go`:

```go
type DBClient interface {
    // ... existing composed interfaces
    YourNewMethod(ctx context.Context, params YourParams) (YourResult, error)
}
```

### 7. Testing

Create `go/controller/your_endpoint_test.go`:

```go
package controller_test

import (
    "context"
    "testing"

    "github.com/google/go-cmp/cmp"
    "github.com/google/uuid"
    "github.com/nhost/nhost/services/auth/go/api"
    "github.com/nhost/nhost/services/auth/go/controller"
    "github.com/nhost/nhost/services/auth/go/controller/mock"
    "go.uber.org/mock/gomock"
)

func TestYourEndpoint(t *testing.T) {
    t.Parallel()

    userID := uuid.MustParse("db477732-48fa-4289-b694-2886a646b6eb")

    cases := []testRequest[api.YourEndpointRequestObject, api.YourEndpointResponseObject]{
        {
            name:   "success case",
            config: getConfig,
            db: func(ctrl *gomock.Controller) controller.DBClient {
                mock := mock.NewMockDBClient(ctrl)

                mock.EXPECT().YourQuery(
                    gomock.Any(),
                    gomock.Any(),
                ).Return(expectedResult, nil)

                return mock
            },
            request: api.YourEndpointRequestObject{
                Body: &api.YourRequest{
                    Field: "test-value",
                },
            },
            expectedResponse: api.YourEndpoint200JSONResponse(expectedResponse),
            expectedJWT:      nil,
            jwtTokenFn:       nil,
            getControllerOpts: []getControllerOptsFunc{},
        },
        // Add error cases, edge cases, etc.
    }

    for _, tc := range cases {
        t.Run(tc.name, func(t *testing.T) {
            t.Parallel()

            ctrl := gomock.NewController(t)
            defer ctrl.Finish()

            c, _ := getController(t, ctrl, tc.config, tc.db, tc.getControllerOpts...)

            resp, err := c.YourEndpoint(context.Background(), tc.request)
            if err != nil {
                t.Fatalf("unexpected error: %v", err)
            }

            if diff := cmp.Diff(tc.expectedResponse, resp); diff != "" {
                t.Errorf("unexpected response (-want +got):\n%s", diff)
            }
        })
    }
}
```

**Testing patterns**:

- Use `testRequest` struct for consistent test structure
- Test success cases, error cases, edge cases, and validation
- Use `gomock.NewController(t)` and `defer ctrl.Finish()`
- Use `cmp.Diff` for response comparison
- Use `getSigninUser(userID)` helper for authenticated user scenarios

## Code Generation

After making changes, always run:

```bash
go generate ./...
```

When regenerating `go/sql/auth_schema_dump.sql`, first migrate the Auth development database configured by `build/dev/docker/docker-compose.yaml`. Both `go/sql/schema.sh` and `go/sql/sqlc.yaml` target `localhost:5432/local`; using a different PostgreSQL server version can introduce unrelated dump churn. The Auth development shell may not provide a host `pg_isready`; wait on the Compose healthcheck (`docker compose up --wait`) or run `pg_isready` inside the PostgreSQL container instead.

This generates:

- API server code from OpenAPI spec (`api/server.gen.go`, `api/types.gen.go`)
- SQL client code from queries (`sql/query.sql.go`)
- Mocks from interfaces (`controller/mock/`)

**Generation directives**:

- OpenAPI: `//go:generate oapi-codegen -config go/api/server.cfg.yaml docs/openapi.yaml`
- Mocks: `//go:generate mockgen -package mock -destination mock/controller.go --source=controller.go`

## Authentication Patterns

### JWT Authentication

```go
// Get authenticated user
user, apiErr := ctrl.wf.GetUserFromJWTInContext(ctx, logger)
if apiErr != nil {
    return ctrl.sendError(ErrUnauthenticatedUser), nil
}
```

### Token Purposes

Session tokens, OAuth2 access tokens, OIDC ID tokens and provider state tokens are all signed with the same key and issuer, so the signature alone cannot tell them apart. Each one carries its kind in the JWT `typ` header (`go/tokenpurpose`, RFC 8725 §3.11):

- Sign with `JWTGetter.SignTokenWithClaims(claims, exp, purpose)`; `GetToken` always signs `tokenpurpose.Session`.
- Validate with `JWTGetter.Validate(token, purpose)`, passing the only purpose the call site accepts. Never accept a token without checking its purpose.
- OpenAPI security schemes map to purposes in `schemePurpose` (`go/controller/jwt.go`): `BearerAuth` and `BearerAuthElevated` accept session tokens, `BearerAuthOAuth2` accepts OAuth2 access tokens (`at+jwt`, RFC 9068). A new scheme accepts no token until it is added there.
- When `AUTH_JWT_AUDIENCE` is set, session and OAuth2 access tokens use that project `aud`; provider state uses `<audience without trailing slash>/auth/provider-callback`; OIDC ID tokens retain `aud = client_id` and have no project-audience check. When unset, session/provider state omit `aud`, OAuth2 access uses `aud = client_id`, and `Validate` does not check audience. Auth never derives the project audience from Hasura's JWT secret.
- `Validate` accepts absent `aud` on the checked purposes during transition, but rejects malformed or mismatched present `aud`. OAuth2 access tokens additionally accept pre-change tokens without `client_id`, or tokens whose sole `aud` is their own string `client_id`; non-string `client_id` is rejected when audience checking is enabled. These audience exceptions and legacy `typ: JWT` support are temporary (remove in auth@0.54.0).
- Session access `sid` is `auth.refresh_tokens.id`; OAuth2 access `sid` is `auth.oauth2_refresh_tokens.id`. Both stay stable on refresh, while each issued access token has a fresh random UUID `jti`. ID and provider-state tokens do not gain these claims.
- An OAuth2 session (`auth.oauth2_refresh_tokens`) takes the ID of its approved request, so a consent page knows it before the session exists. OAuth2 access tokens with a GraphQL scope repeat it in `x-hasura-oauth2-session-id`, because permissions can't read the top-level `sid`. It is set after the custom claims, so a project can't replace it.

### Optional Authentication

```go
// Optional auth - proceed with or without user
user, _ := ctrl.wf.GetUserFromJWTInContext(ctx, logger)
// user will be empty if not authenticated
```

### Refresh Token Operations

```go
// Hash refresh tokens before database operations
hashedToken := hashRefreshToken([]byte(refreshToken))

// Use proper pgtype for database parameters
pgtype.Text{String: hashedToken, Valid: true}
// Or use helper
sql.Text(hashedToken)
```

### Session Metadata

New regular sessions record the creating request's IP and user agent in `auth.refresh_tokens.metadata` as `{"session":{"ip":"…","userAgent":"…"}}`.
`NewSession`, `SignupAnonymousUser` and `SignupUserWithSession` already collect it.
Any new flow that creates a regular session must store it too, using `sessionMetadataJSON`.

OAuth2 sessions use the same format in `auth.oauth2_refresh_tokens.metadata`.
Auth takes the IP and user agent from the `POST /oauth2/token` request with `grant_type=authorization_code`, not from the consent request.
Rotating the refresh token preserves the original metadata, including `NULL` for older sessions.

- Auth omits missing or unusable values and stores `NULL` if neither value is available.
- Use the metadata for display only. Clients can spoof both values.
- If a server signs in or exchanges the code, the metadata describes the server rather than the user's browser.
- Personal access tokens store their own metadata, so filter `auth.refresh_tokens` by `type = 'regular'`.

## Security Best Practices

1. **Input Validation**: Always validate inputs at the workflow level
2. **Authorization**: Check user permissions before operations
3. **Token Handling**: Always hash tokens before storage/comparison
4. **Error Messages**: Don't expose sensitive information in errors
5. **Logging**: Log security events appropriately (warn for user errors, error for system issues)

## Database Best Practices

1. **Use Transactions**: For multi-step operations
2. **Handle NULL**: Use `pgtype.Text` for nullable fields or `sql.Text()` helper
3. **Error Handling**: Always check for `pgx.ErrNoRows`
4. **Naming**: Use descriptive query names following existing patterns

## Common Patterns

### Refresh Token Deletion

```go
// Single token
wf.db.DeleteRefreshToken(ctx, pgtype.Text{String: hashedToken, Valid: true})

// All regular (session) tokens; PATs and OAuth2 provider refresh tokens are kept
wf.db.DeleteRefreshTokens(ctx, userID)
```

### User Validation

```go
if apiErr := wf.ValidateUser(user, logger); apiErr != nil {
    return user, apiErr
}
```

### Error Response

```go
// For client errors (400-level)
return ctrl.sendError(ErrInvalidRequest), nil

// For server errors (500-level)
return ctrl.respondWithError(apiErr), nil
```

## Development Workflow

1. **Design**: Plan the endpoint, request/response, and database changes
2. **OpenAPI**: Define the API specification
3. **SQL**: Add required database queries
4. **Generate**: Run `go generate ./...`
5. **Implement**: Write controller and workflow code
6. **Test**: Write comprehensive tests
7. Run the mandatory post-change checks from `.claude/docs/go-design-rules.md`.

## Additional Notes

When implementing new features:

1. Review existing similar implementations for business logic patterns
2. Identify required database operations and add appropriate queries
3. Follow established validation patterns in workflows
4. Ensure error codes match existing API conventions
5. Test authentication flows thoroughly
6. Verify response formats match API specifications
