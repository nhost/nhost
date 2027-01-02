package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/go-cmp/cmp"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/nhost/nhost/services/constellation/controller/middleware"
	"github.com/nhost/nhost/services/constellation/controller/websocket"
	constellationjwt "github.com/nhost/nhost/services/constellation/internal/jwt"
)

type staticRoleJWTAuth struct {
	role string
}

func (a staticRoleJWTAuth) Authenticate(
	_ http.Header, _ string,
) (*constellationjwt.SessionResult, error) {
	return &constellationjwt.SessionResult{
		Role:      a.role,
		Variables: map[string]any{"x-hasura-role": a.role},
	}, nil
}

func (a staticRoleJWTAuth) AuthenticateWithExpiration(
	_ http.Header, _ string,
) (*constellationjwt.SessionResult, *time.Time, error) {
	res, err := a.Authenticate(nil, "")

	return res, nil, err
}

func sessionContextForTest(
	t *testing.T,
	headers http.Header,
	jwtAuth middleware.JWTAuthenticator,
) context.Context {
	t.Helper()

	gin.SetMode(gin.TestMode)

	capturedCh := make(chan context.Context, 1)

	router := gin.New()
	router.Use(middleware.Session(testAdminSecret, jwtAuth))
	router.GET("/probe", func(ctx *gin.Context) {
		capturedCh <- ctx.Request.Context()
	})

	req := httptest.NewRequest(http.MethodGet, "/probe", nil)
	for k, vs := range headers {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	select {
	case captured := <-capturedCh:
		return captured
	default:
		t.Fatal("session middleware did not invoke probe handler")

		return nil
	}
}

func TestClassifyConnectorError_PostgresErrors(t *testing.T) {
	t.Parallel()

	publicCtx := sessionContextForTest(t, nil, middleware.NewNoOpJWTAuthenticator())
	jwtAdminRoleCtx := sessionContextForTest(t, nil, staticRoleJWTAuth{role: "admin"})
	adminSecretCtx := sessionContextForTest(
		t,
		http.Header{"X-Hasura-Admin-Secret": {testAdminSecret}},
		middleware.NewNoOpJWTAuthenticator(),
	)

	uniqueErr := &pgconn.PgError{
		Code:           "23505",
		Message:        `duplicate key value violates unique constraint "users_email_key"`,
		Detail:         "Key (email)=(alice@example.com) already exists.",
		ConstraintName: "users_email_key",
	}
	fkErr := &pgconn.PgError{
		Code:           "23503",
		Message:        `insert or update on table "orders" violates foreign key constraint "orders_user_id_fkey"`,
		Detail:         "Key (user_id)=(00000000-0000-0000-0000-000000000001) is not present in table \"users\".",
		ConstraintName: "orders_user_id_fkey",
	}
	checkErr := &pgconn.PgError{
		Code:           "23514",
		Message:        `new row for relation "products" violates check constraint "positive_price"`,
		Detail:         "Failing row contains (1, -5).",
		ConstraintName: "positive_price",
	}
	notNullErr := &pgconn.PgError{
		Code:       "23502",
		Message:    `null value in column "email" of relation "users" violates not-null constraint`,
		ColumnName: "email",
	}
	raiseErr := &pgconn.PgError{
		Code:    "P0001",
		Message: "Permission denied: not a manager of department 42",
		Hint:    "Check x-hasura-department-manager session variable",
	}
	castErr := &pgconn.PgError{
		Code:    "22P02",
		Message: `invalid input syntax for type integer: "secret_val"`,
	}

	tests := []struct {
		name           string
		ctx            context.Context
		devMode        bool
		pgErr          *pgconn.PgError
		wantSanitized  bool
		wantEnvelope   map[string]any
		forbiddenParts []string
		loggedParts    []string
	}{
		{
			name:    "non-admin unique constraint returns code and constraint without PII",
			ctx:     publicCtx,
			devMode: false,
			pgErr:   uniqueErr,
			wantEnvelope: map[string]any{
				"message": "constraint violation: users_email_key",
				"extensions": map[string]any{
					"code":       "constraint-violation",
					"sqlstate":   "23505",
					"constraint": "users_email_key",
				},
			},
			forbiddenParts: []string{"alice@example.com", "duplicate key"},
			loggedParts:    []string{"users_email_key", "23505"},
		},
		{
			name:    "non-admin foreign key violation returns code and constraint without detail",
			ctx:     publicCtx,
			devMode: false,
			pgErr:   fkErr,
			wantEnvelope: map[string]any{
				"message": "constraint violation: orders_user_id_fkey",
				"extensions": map[string]any{
					"code":       "constraint-violation",
					"sqlstate":   "23503",
					"constraint": "orders_user_id_fkey",
				},
			},
			forbiddenParts: []string{"00000000-0000-0000-0000-000000000001"},
			loggedParts:    []string{"orders_user_id_fkey", "23503"},
		},
		{
			name:    "non-admin check violation returns code and constraint without detail",
			ctx:     publicCtx,
			devMode: false,
			pgErr:   checkErr,
			wantEnvelope: map[string]any{
				"message": "constraint violation: positive_price",
				"extensions": map[string]any{
					"code":       "constraint-violation",
					"sqlstate":   "23514",
					"constraint": "positive_price",
				},
			},
			forbiddenParts: []string{"Failing row"},
			loggedParts:    []string{"positive_price", "23514"},
		},
		{
			name:    "non-admin not-null violation omits empty constraint and column name",
			ctx:     publicCtx,
			devMode: false,
			pgErr:   notNullErr,
			wantEnvelope: map[string]any{
				"message": "constraint violation",
				"extensions": map[string]any{
					"code":     "constraint-violation",
					"sqlstate": "23502",
				},
			},
			forbiddenParts: []string{"email"},
			loggedParts:    []string{"23502"},
		},
		{
			name:           "non-admin raise exception stays sanitized",
			ctx:            publicCtx,
			devMode:        false,
			pgErr:          raiseErr,
			wantSanitized:  true,
			forbiddenParts: []string{"Permission denied", "P0001", "department 42"},
			loggedParts:    []string{"Permission denied", "P0001"},
		},
		{
			name:           "non-admin invalid cast stays sanitized",
			ctx:            publicCtx,
			devMode:        false,
			pgErr:          castErr,
			wantSanitized:  true,
			forbiddenParts: []string{"secret_val", "22P02"},
			loggedParts:    []string{"secret_val", "22P02"},
		},
		{
			name:           "jwt with admin role does not receive admin-secret trigger message",
			ctx:            jwtAdminRoleCtx,
			devMode:        false,
			pgErr:          raiseErr,
			wantSanitized:  true,
			forbiddenParts: []string{"Permission denied", "P0001", "department 42"},
			loggedParts:    []string{"Permission denied", "P0001"},
		},
		{
			name:    "admin-secret raise exception returns trigger message and hint",
			ctx:     adminSecretCtx,
			devMode: false,
			pgErr:   raiseErr,
			wantEnvelope: map[string]any{
				"message": "Permission denied: not a manager of department 42",
				"extensions": map[string]any{
					"code":     "postgres-error",
					"sqlstate": "P0001",
					"hint":     "Check x-hasura-department-manager session variable",
				},
			},
			loggedParts: []string{"Permission denied", "P0001"},
		},
		{
			name:    "admin-secret unique constraint returns full details",
			ctx:     adminSecretCtx,
			devMode: false,
			pgErr:   uniqueErr,
			wantEnvelope: map[string]any{
				"message": `duplicate key value violates unique constraint "users_email_key"`,
				"extensions": map[string]any{
					"code":       "constraint-violation",
					"sqlstate":   "23505",
					"constraint": "users_email_key",
					"detail":     "Key (email)=(alice@example.com) already exists.",
				},
			},
			loggedParts: []string{"users_email_key", "23505"},
		},
		{
			name:    "admin-secret data exception returns message and data-exception code",
			ctx:     adminSecretCtx,
			devMode: false,
			pgErr:   castErr,
			wantEnvelope: map[string]any{
				"message": `invalid input syntax for type integer: "secret_val"`,
				"extensions": map[string]any{
					"code":     "data-exception",
					"sqlstate": "22P02",
				},
			},
			loggedParts: []string{"22P02"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var logBuf bytes.Buffer

			logger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{
				AddSource:   false,
				Level:       slog.LevelDebug,
				ReplaceAttr: nil,
			}))

			c := &Controller{devMode: tt.devMode}
			wrapped := fmt.Errorf("failed to execute operations: %w", tt.pgErr)
			got := c.classifyConnectorError(tt.ctx, logger, wrapped)

			if len(got) != 1 {
				t.Fatalf("expected 1 error, got %d: %#v", len(got), got)
			}

			if tt.wantSanitized {
				msg, _ := got[0]["message"].(string)
				if !strings.HasPrefix(msg, "internal server error (trace id: ") {
					t.Fatalf("expected sanitized message with trace id, got %#v", got[0])
				}

				if _, hasExt := got[0]["extensions"]; hasExt {
					t.Fatalf("sanitized error must not include extensions: %#v", got[0])
				}
			} else {
				if diff := cmp.Diff(tt.wantEnvelope, got[0]); diff != "" {
					t.Fatalf("classifyConnectorError mismatch (-want +got):\n%s", diff)
				}
			}

			serialized := fmt.Sprint(got[0])
			for _, forbidden := range tt.forbiddenParts {
				if strings.Contains(serialized, forbidden) {
					t.Fatalf("response %q leaked forbidden detail %q", serialized, forbidden)
				}
			}

			logged := logBuf.String()
			for _, part := range tt.loggedParts {
				if !strings.Contains(logged, part) {
					t.Fatalf("server log %q missing expected detail %q", logged, part)
				}
			}
		})
	}
}

func TestClassifyConnectorError_DevModePreservesRawPgError(t *testing.T) {
	t.Parallel()

	pgErr := &pgconn.PgError{
		Code:           "23505",
		Message:        `duplicate key value violates unique constraint "users_email_key"`,
		ConstraintName: "users_email_key",
	}
	wrapped := fmt.Errorf("failed to execute operations: %w", pgErr)

	c := &Controller{devMode: true}
	got := c.classifyConnectorError(context.Background(), slog.New(slog.DiscardHandler), wrapped)

	want := []map[string]any{{"message": wrapped.Error()}}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("devMode should preserve raw error string (-want +got):\n%s", diff)
	}
}

func TestWebSocketSendSubscriptionRuntimeError_PostgresErrors(t *testing.T) {
	t.Parallel()

	uniqueErr := fmt.Errorf("failed to execute: %w", &pgconn.PgError{
		Code:           "23505",
		Message:        `duplicate key value violates unique constraint "users_email_key"`,
		Detail:         "Key (email)=(alice@example.com) already exists.",
		ConstraintName: "users_email_key",
	})
	raiseErr := fmt.Errorf("failed to execute: %w", &pgconn.PgError{
		Code:    "P0001",
		Message: "Permission denied: trigger failure",
	})

	tests := []struct {
		name          string
		isAdminSecret bool
		err           error
		wantSanitized bool
		wantEnvelope  map[string]any
	}{
		{
			name:          "non-admin constraint violation sends structured error",
			isAdminSecret: false,
			err:           uniqueErr,
			wantEnvelope: map[string]any{
				"message": "constraint violation: users_email_key",
				"extensions": map[string]any{
					"code":       "constraint-violation",
					"sqlstate":   "23505",
					"constraint": "users_email_key",
				},
			},
		},
		{
			name:          "non-admin raise exception stays sanitized",
			isAdminSecret: false,
			err:           raiseErr,
			wantSanitized: true,
		},
		{
			name:          "admin-secret raise exception sends trigger message",
			isAdminSecret: true,
			err:           raiseErr,
			wantEnvelope: map[string]any{
				"message": "Permission denied: trigger failure",
				"extensions": map[string]any{
					"code":     "postgres-error",
					"sqlstate": "P0001",
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			sendCh := make(chan *websocket.Message, 1)
			h := &webSocketHandler{
				devMode: false,
				session: &middleware.SessionVariables{
					Role:          "user",
					Variables:     map[string]any{"x-hasura-role": "user"},
					ExpiresAt:     nil,
					IsAdminSecret: tt.isAdminSecret,
				},
				sendCh: sendCh,
				logger: slog.New(slog.DiscardHandler),
			}

			h.sendSubscriptionRuntimeError(
				context.Background(),
				"sub-1",
				slog.New(slog.DiscardHandler),
				tt.err,
			)

			msg := <-sendCh

			var errs []map[string]any
			if err := json.Unmarshal(msg.Payload, &errs); err != nil {
				t.Fatalf("failed to decode websocket error payload: %v", err)
			}

			if len(errs) != 1 {
				t.Fatalf("expected 1 error, got %d: %#v", len(errs), errs)
			}

			if tt.wantSanitized {
				gotMsg, _ := errs[0]["message"].(string)
				if !strings.HasPrefix(gotMsg, "internal server error (trace id: ") {
					t.Fatalf("expected sanitized message, got %#v", errs[0])
				}

				if _, hasExt := errs[0]["extensions"]; hasExt {
					t.Fatalf("sanitized websocket error must not include extensions: %#v", errs[0])
				}

				return
			}

			if diff := cmp.Diff(tt.wantEnvelope, errs[0]); diff != "" {
				t.Fatalf("websocket error mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
