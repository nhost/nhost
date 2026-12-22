package controller_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/nhost/nhost/services/auth/go/api"
	"github.com/nhost/nhost/services/auth/go/controller"
	"github.com/nhost/nhost/services/auth/go/controller/mock"
	"github.com/nhost/nhost/services/auth/go/sql"
	"go.uber.org/mock/gomock"
)

func TestSignInAnonymous(t *testing.T) { //nolint:maintidx
	t.Parallel()

	refreshTokenID := uuid.MustParse("c3b747ef-76a9-4c56-8091-ed3e6b8afb2c")
	userID := uuid.MustParse("db477732-48fa-4289-b694-2886a646b6eb")

	insertResponse := sql.InsertUserWithRefreshTokenRow{
		ID:             userID,
		RefreshTokenID: refreshTokenID,
	}

	cases := []testRequest[api.SignInAnonymousRequestObject, api.SignInAnonymousResponseObject]{
		{
			name: "no body",
			config: func() *controller.Config {
				cfg := getConfig()
				cfg.AnonymousUsersEnabled = true

				return cfg
			},
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().InsertUserWithRefreshToken(
					gomock.Any(),
					cmpDBParams(sql.InsertUserWithRefreshTokenParams{
						Disabled:              false,
						DisplayName:           "Anonymous User",
						AvatarUrl:             "",
						Email:                 sql.Text(""),
						PasswordHash:          pgtype.Text{},
						Ticket:                pgtype.Text{},
						TicketExpiresAt:       sql.TimestampTz(time.Now()),
						EmailVerified:         false,
						Locale:                "en",
						DefaultRole:           "anonymous",
						Metadata:              []byte("null"),
						Roles:                 []string{"anonymous"},
						IsAnonymous:           true,
						RefreshTokenHash:      pgtype.Text{},
						RefreshTokenExpiresAt: sql.TimestampTz(time.Now().Add(30 * 24 * time.Hour)),
					}),
				).Return(insertResponse, nil)

				return mock
			},
			request: api.SignInAnonymousRequestObject{
				Body: nil,
			},
			expectedResponse: api.SignInAnonymous200JSONResponse{
				Session: &api.Session{
					AccessToken:          "",
					AccessTokenExpiresIn: 900,
					RefreshTokenId:       "c3b747ef-76a9-4c56-8091-ed3e6b8afb2c",
					RefreshToken:         "1fb17604-86c7-444e-b337-09a644465f2d",
					User: &api.User{
						AvatarUrl:           "",
						CreatedAt:           time.Now(),
						DefaultRole:         "anonymous",
						DisplayName:         "Anonymous User",
						Email:               nil,
						EmailVerified:       false,
						Id:                  "db477732-48fa-4289-b694-2886a646b6eb",
						IsAnonymous:         true,
						Locale:              "en",
						Metadata:            nil,
						PhoneNumber:         nil,
						PhoneNumberVerified: false,
						Roles:               []string{"anonymous"},
						ActiveMfaType:       nil,
					},
				},
			},
			expectedJWT: &jwt.Token{
				Raw:    "",
				Method: jwt.SigningMethodHS256,
				Header: map[string]any{
					"alg": "HS256",
					"typ": "nhost-session+jwt",
				},
				Claims: jwt.MapClaims{
					"exp": float64(time.Now().Add(900 * time.Second).Unix()),
					"https://hasura.io/jwt/claims": map[string]any{
						"x-hasura-allowed-roles":     []any{"anonymous"},
						"x-hasura-default-role":      "anonymous",
						"x-hasura-user-id":           "db477732-48fa-4289-b694-2886a646b6eb",
						"x-hasura-user-is-anonymous": "true",
					},
					"iat": float64(time.Now().Unix()),
					"iss": "hasura-auth",
					"sub": "db477732-48fa-4289-b694-2886a646b6eb",
				},
				Signature: []byte{},
				Valid:     true,
			},
			jwtTokenFn: nil,
			getControllerOpts: []getControllerOptsFunc{
				withHIBP(mock.NewMockHIBPClient),
				withEmailer(mock.NewMockEmailer),
			},
		},

		{
			name: "empty body",
			config: func() *controller.Config {
				cfg := getConfig()
				cfg.AnonymousUsersEnabled = true

				return cfg
			},
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().InsertUserWithRefreshToken(
					gomock.Any(),
					cmpDBParams(sql.InsertUserWithRefreshTokenParams{
						Disabled:              false,
						DisplayName:           "Anonymous User",
						AvatarUrl:             "",
						Email:                 sql.Text(""),
						PasswordHash:          pgtype.Text{},
						Ticket:                pgtype.Text{},
						TicketExpiresAt:       sql.TimestampTz(time.Now()),
						EmailVerified:         false,
						Locale:                "en",
						DefaultRole:           "anonymous",
						Metadata:              []byte("null"),
						Roles:                 []string{"anonymous"},
						IsAnonymous:           true,
						RefreshTokenHash:      pgtype.Text{},
						RefreshTokenExpiresAt: sql.TimestampTz(time.Now().Add(30 * 24 * time.Hour)),
					}),
				).Return(insertResponse, nil)

				return mock
			},
			request: api.SignInAnonymousRequestObject{
				Body: &api.SignInAnonymousJSONRequestBody{},
			},
			expectedResponse: api.SignInAnonymous200JSONResponse{
				Session: &api.Session{
					AccessToken:          "",
					AccessTokenExpiresIn: 900,
					RefreshTokenId:       "c3b747ef-76a9-4c56-8091-ed3e6b8afb2c",
					RefreshToken:         "1fb17604-86c7-444e-b337-09a644465f2d",
					User: &api.User{
						AvatarUrl:           "",
						CreatedAt:           time.Now(),
						DefaultRole:         "anonymous",
						DisplayName:         "Anonymous User",
						Email:               nil,
						EmailVerified:       false,
						Id:                  "db477732-48fa-4289-b694-2886a646b6eb",
						IsAnonymous:         true,
						Locale:              "en",
						Metadata:            nil,
						PhoneNumber:         nil,
						PhoneNumberVerified: false,
						Roles:               []string{"anonymous"},
						ActiveMfaType:       nil,
					},
				},
			},
			expectedJWT: &jwt.Token{
				Raw:    "",
				Method: jwt.SigningMethodHS256,
				Header: map[string]any{
					"alg": "HS256",
					"typ": "nhost-session+jwt",
				},
				Claims: jwt.MapClaims{
					"exp": float64(time.Now().Add(900 * time.Second).Unix()),
					"https://hasura.io/jwt/claims": map[string]any{
						"x-hasura-allowed-roles":     []any{"anonymous"},
						"x-hasura-default-role":      "anonymous",
						"x-hasura-user-id":           "db477732-48fa-4289-b694-2886a646b6eb",
						"x-hasura-user-is-anonymous": "true",
					},
					"iat": float64(time.Now().Unix()),
					"iss": "hasura-auth",
					"sub": "db477732-48fa-4289-b694-2886a646b6eb",
				},
				Signature: []byte{},
				Valid:     true,
			},
			jwtTokenFn: nil,
			getControllerOpts: []getControllerOptsFunc{
				withHIBP(mock.NewMockHIBPClient),
				withEmailer(mock.NewMockEmailer),
			},
		},

		{
			name:               "with body",
			sessionRequestPath: "/signin/anonymous",
			config: func() *controller.Config {
				cfg := getConfig()
				cfg.AnonymousUsersEnabled = true

				return cfg
			},
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().InsertUserWithRefreshToken(
					gomock.Any(),
					cmpDBParams(sql.InsertUserWithRefreshTokenParams{
						Disabled:              false,
						DisplayName:           "J. Doe",
						AvatarUrl:             "",
						Email:                 sql.Text(""),
						PasswordHash:          pgtype.Text{},
						Ticket:                pgtype.Text{},
						TicketExpiresAt:       sql.TimestampTz(time.Now()),
						EmailVerified:         false,
						Locale:                "es",
						DefaultRole:           "anonymous",
						Metadata:              []byte(`{"key":"value","key2":"value2"}`),
						Roles:                 []string{"anonymous"},
						IsAnonymous:           true,
						RefreshTokenHash:      pgtype.Text{},
						RefreshTokenExpiresAt: sql.TimestampTz(time.Now().Add(30 * 24 * time.Hour)),
						RefreshTokenMetadata:  []byte(testSessionMetadata),
					}),
				).Return(insertResponse, nil)

				return mock
			},
			request: api.SignInAnonymousRequestObject{
				Body: &api.SignInAnonymousJSONRequestBody{
					DisplayName: new("J. Doe"),
					Locale:      new("es"),
					Metadata: &map[string]any{
						"key":  "value",
						"key2": "value2",
					},
				},
			},
			expectedResponse: api.SignInAnonymous200JSONResponse{
				Session: &api.Session{
					AccessToken:          "",
					AccessTokenExpiresIn: 900,
					RefreshTokenId:       "c3b747ef-76a9-4c56-8091-ed3e6b8afb2c",
					RefreshToken:         "1fb17604-86c7-444e-b337-09a644465f2d",
					User: &api.User{
						AvatarUrl:     "",
						CreatedAt:     time.Now(),
						DefaultRole:   "anonymous",
						DisplayName:   "J. Doe",
						Email:         nil,
						EmailVerified: false,
						Id:            "db477732-48fa-4289-b694-2886a646b6eb",
						IsAnonymous:   true,
						Locale:        "es",
						Metadata: map[string]any{
							"key":  "value",
							"key2": "value2",
						},
						PhoneNumber:         nil,
						PhoneNumberVerified: false,
						Roles:               []string{"anonymous"},
						ActiveMfaType:       nil,
					},
				},
			},
			expectedJWT: &jwt.Token{
				Raw:    "",
				Method: jwt.SigningMethodHS256,
				Header: map[string]any{
					"alg": "HS256",
					"typ": "nhost-session+jwt",
				},
				Claims: jwt.MapClaims{
					"exp": float64(time.Now().Add(900 * time.Second).Unix()),
					"https://hasura.io/jwt/claims": map[string]any{
						"x-hasura-allowed-roles":     []any{"anonymous"},
						"x-hasura-default-role":      "anonymous",
						"x-hasura-user-id":           "db477732-48fa-4289-b694-2886a646b6eb",
						"x-hasura-user-is-anonymous": "true",
					},
					"iat": float64(time.Now().Unix()),
					"iss": "hasura-auth",
					"sub": "db477732-48fa-4289-b694-2886a646b6eb",
				},
				Signature: []byte{},
				Valid:     true,
			},
			jwtTokenFn: nil,
			getControllerOpts: []getControllerOptsFunc{
				withHIBP(mock.NewMockHIBPClient),
				withEmailer(mock.NewMockEmailer),
			},
		},

		{ //nolint:dupl
			name: "signup disabled",
			config: func() *controller.Config {
				cfg := getConfig()
				cfg.DisableSignup = true
				cfg.AnonymousUsersEnabled = true

				return cfg
			},
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				return mock
			},
			request: api.SignInAnonymousRequestObject{
				Body: &api.SignInAnonymousJSONRequestBody{},
			},
			expectedResponse: controller.ErrorResponse{
				Error:   "signup-disabled",
				Message: "Sign up is disabled.",
				Status:  403,
			},
			expectedJWT: &jwt.Token{
				Raw:    "",
				Method: jwt.SigningMethodHS256,
				Header: map[string]any{
					"alg": "HS256",
					"typ": "nhost-session+jwt",
				},
				Claims: jwt.MapClaims{
					"exp": float64(time.Now().Add(900 * time.Second).Unix()),
					"https://hasura.io/jwt/claims": map[string]any{
						"x-hasura-allowed-roles":     []any{"anonymous"},
						"x-hasura-default-role":      "anonymous",
						"x-hasura-user-id":           "db477732-48fa-4289-b694-2886a646b6eb",
						"x-hasura-user-is-anonymous": "true",
					},
					"iat": float64(time.Now().Unix()),
					"iss": "hasura-auth",
					"sub": "db477732-48fa-4289-b694-2886a646b6eb",
				},
				Signature: []byte{},
				Valid:     true,
			},
			jwtTokenFn: nil,
			getControllerOpts: []getControllerOptsFunc{
				withHIBP(mock.NewMockHIBPClient),
				withEmailer(mock.NewMockEmailer),
			},
		},

		{ //nolint:dupl
			name: "anonymous users disabled",
			config: func() *controller.Config {
				cfg := getConfig()
				cfg.DisableSignup = false
				cfg.AnonymousUsersEnabled = false

				return cfg
			},
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				return mock
			},
			request: api.SignInAnonymousRequestObject{
				Body: &api.SignInAnonymousJSONRequestBody{},
			},
			expectedResponse: controller.ErrorResponse{
				Error:   "disabled-endpoint",
				Message: "This endpoint is disabled",
				Status:  409,
			},
			expectedJWT: &jwt.Token{
				Raw:    "",
				Method: jwt.SigningMethodHS256,
				Header: map[string]any{
					"alg": "HS256",
					"typ": "nhost-session+jwt",
				},
				Claims: jwt.MapClaims{
					"exp": float64(time.Now().Add(900 * time.Second).Unix()),
					"https://hasura.io/jwt/claims": map[string]any{
						"x-hasura-allowed-roles":     []any{"anonymous"},
						"x-hasura-default-role":      "anonymous",
						"x-hasura-user-id":           "db477732-48fa-4289-b694-2886a646b6eb",
						"x-hasura-user-is-anonymous": "true",
					},
					"iat": float64(time.Now().Unix()),
					"iss": "hasura-auth",
					"sub": "db477732-48fa-4289-b694-2886a646b6eb",
				},
				Signature: []byte{},
				Valid:     true,
			},
			jwtTokenFn: nil,
			getControllerOpts: []getControllerOptsFunc{
				withHIBP(mock.NewMockHIBPClient),
				withEmailer(mock.NewMockEmailer),
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)

			c, jwtGetter := getController(t, ctrl, tc.config, tc.db, tc.getControllerOpts...)

			resp := assertRequest(
				tc.sessionRequestContext(
					t.Context(),
					http.MethodPost,
				),
				t,
				c.SignInAnonymous,
				tc.request,
				tc.expectedResponse,
			)

			resp200, ok := resp.(api.SignInAnonymous200JSONResponse)
			if ok {
				assertSession(t, jwtGetter, resp200.Session, tc.expectedJWT)
			}
		})
	}
}
