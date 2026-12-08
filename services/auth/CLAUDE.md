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
├── controller/            # HTTP handlers and business logic
│   ├── sign_in_*.go       # Endpoint handlers (following naming pattern)
│   ├── *_test.go          # Tests
│   ├── workflows.go       # Business logic workflows
│   ├── errors.go          # Error definitions and handling
│   ├── controller.go      # Main controller and interfaces
│   └── mock/              # Generated mocks
├── sql/                   # Database layer
│   ├── query.sql          # SQL queries
│   ├── query.sql.go       # Generated Go code
│   ├── sqlc.yaml          # sqlc configuration
│   └── models.go          # Database models
└── middleware/            # HTTP middleware
```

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

### TOTP Attempt Cap

Every endpoint that verifies a TOTP code shares one per-user throttle, across IP addresses, tickets, and Auth replicas: `POST /signin/mfa/totp`, `POST /elevate/totp`, and MFA activation and deactivation through `POST /user/mfa`. A user can make five attempts at once, then one more every three minutes, and a correct code gives all five back. The cap is a security guarantee, so keep these invariants:

- PostgreSQL holds the state in `auth.users.throttles` (migration 28), a JSON object mapping each throttle key to the time at which the user has the full budget back. The sqlc query `ConsumeThrottle` spends an attempt in one `UPDATE` that moves that time one step later; an attempt that would move it more than a window ahead updates no row and is denied. The `UPDATE` locks the user row, so concurrent attempts on any replica are counted one at a time. `ClearThrottle` removes the key. The limits are Go `throttle` values in `go/controller/workflows_throttle.go`, one per kind of check: TOTP uses `throttleTOTP` (key `totp`, three-minute step, 15-minute window). Don't move the cap to the cache-backed IP limiter: cache stores are approximate, per replica, or fail open.
- Verify every TOTP code through `ctrl.validateTOTP` (`go/controller/workflows_totp.go`), which spends an attempt, calls `ctrl.totp.Validate`, and clears the throttle after a valid code. Call it only after the endpoint's prerequisites (ticket or JWT user lookup, `ValidateUser`, the MFA type and secret checks, and secret decryption), so failed prerequisites never spend an attempt. A new endpoint that validates a TOTP code must use it too.
- Only a valid code clears the throttle. Wrong codes keep counting across tickets and endpoints, and a sign-in ticket invalidated while the check runs still costs its attempt.
- The attempt commits as its own statement before validation. Don't wrap it in a transaction that also covers validation or session creation, which would hold the row lock.
- Fail closed: a `ConsumeThrottle` error, including a stored time that doesn't parse, returns `internal-server-error`. A `ClearThrottle` error is only logged, since it leaves the user throttled for longer. Exhaustion returns HTTP 429 `otp-too-many-attempts` from `totpAttemptsExhausted`, or the generic HTTP 400 when `AUTH_CONCEAL_ERRORS` is enabled. The shared `ErrTooManyOTPAttempts` mapping keeps its HTTP 400 "request a new OTP" message for email and SMS flows.
- Never log tickets, codes, or secrets on this path.

Rollout and rollback: Auth migrates the schema to its own target at every startup, so an older build downgrades migration 28 and drops the column. Replicas with migration 28 then fail every TOTP check closed until they restart. Drain and stop every older Auth binary, including development ones, before starting a build with migration 28, let it finish migrating, then send traffic only to enforcing replicas. A mixed-version rolling deployment isn't safe. Rolling back is a coordinated stop and downgrade that discards the stored throttles and turns enforcement off.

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
