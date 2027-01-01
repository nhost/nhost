package controller_test

import (
	"errors"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/nhost/nhost/services/auth/go/api"
	"github.com/nhost/nhost/services/auth/go/controller"
	"github.com/nhost/nhost/services/auth/go/controller/mock"
	"github.com/nhost/nhost/services/auth/go/sql"
	"github.com/oapi-codegen/runtime/types"
	"go.uber.org/mock/gomock"
)

const encryptedTotpSecret = "fcceaa61a188729ca5e57108030cd5fde120365a986d3f4e1af1fafa598e8e99092128318cfb8fc1facbb870cbd2c90c5714b2914170bd69c868e906576f2a516da9e48c4237d87432342b6cf45392a2"

func fakeNow(t time.Time) func() time.Time {
	return func() time.Time {
		return t
	}
}

func getUserSigninMfaTotp(userID uuid.UUID) sql.AuthUser {
	return sql.AuthUser{
		ID: userID,
		CreatedAt: pgtype.Timestamptz{
			Time: time.Now(),
		},
		Disabled:    false,
		DisplayName: "Jane Doe",
		DefaultRole: "user",
		Metadata:    []byte("{}"),
		AvatarUrl:   "",
		Locale:      "en",
		Email:       sql.Text("jane@acme.com"),
		PasswordHash: sql.Text(
			"$2a$10$pyv7eu9ioQcFnLSz7u/enex22P3ORdh6z6116Vj5a3vSjo0oxFa1u",
		),
		EmailVerified: true,
		TotpSecret:    sql.Text(encryptedTotpSecret),
		ActiveMfaType: sql.Text("totp"),
	}
}

// totpThrottleParams is the attempt a throttled TOTP check spends: up to five
// at once, then one more every three minutes.
func totpThrottleParams(userID uuid.UUID) sql.ConsumeThrottleParams {
	return sql.ConsumeThrottleParams{
		StepSeconds:   180,
		WindowSeconds: 900,
		UserID:        userID,
		Key:           "totp",
	}
}

// totpAttemptsExhausted is the response to a TOTP check that the throttle
// refused for retryAfter.
func totpAttemptsExhausted(retryAfter time.Duration) controller.TooManyAttemptsResponse {
	return controller.TooManyAttemptsResponse{
		Body: controller.ErrorResponse{
			Error:   "otp-too-many-attempts",
			Message: "Too many TOTP attempts. Please try again later.",
			Status:  429,
		},
		RetryAfter: retryAfter,
	}
}

// clearTOTPThrottleParams gives the user back the full TOTP budget.
func clearTOTPThrottleParams(userID uuid.UUID) sql.ClearThrottleParams {
	return sql.ClearThrottleParams{UserID: userID, Key: "totp"}
}

func TestVerifySignInMfaTotp(t *testing.T) { //nolint:maintidx
	t.Parallel()

	refreshTokenID := uuid.MustParse("c3b747ef-76a9-4c56-8091-ed3e6b8afb2c")
	userID := uuid.MustParse("DB477732-48FA-4289-B694-2886A646B6EB")

	// attempt expects the ticket lookup and one TOTP attempt, granted when
	// retryAfterSeconds is 0 and err is nil, and nothing else, so the throttle is
	// never cleared and the ticket never consumed.
	attempt := func(
		retryAfterSeconds int32, err error,
	) func(*gomock.Controller) controller.DBClient {
		return func(ctrl *gomock.Controller) controller.DBClient {
			mock := mock.NewMockDBClient(ctrl)

			mock.EXPECT().GetUserByActiveTicket(
				gomock.Any(), sql.Text("mfaTotp:123456"),
			).Return(getUserSigninMfaTotp(userID), nil)

			mock.EXPECT().ConsumeThrottle(
				gomock.Any(), totpThrottleParams(userID),
			).Return(retryAfterSeconds, err)

			return mock
		}
	}

	validCode := api.VerifySignInMfaTotpRequestObject{
		Body: &api.VerifySignInMfaTotpJSONRequestBody{
			Otp:    "373186",
			Ticket: "mfaTotp:123456",
		},
	}

	totpOpts := []getControllerOptsFunc{
		withTotp(controller.NewTotp(
			"auth-test",
			fakeNow(time.Date(2025, 3, 29, 14, 50, 0o0, 0, time.UTC)),
		)),
	}

	cases := []testRequest[api.VerifySignInMfaTotpRequestObject, api.VerifySignInMfaTotpResponseObject]{
		{
			name:   "success",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUserByActiveTicket(
					gomock.Any(),
					sql.Text("mfaTotp:123456"),
				).Return(
					getUserSigninMfaTotp(userID),
					nil,
				)

				mock.EXPECT().ConsumeThrottle(
					gomock.Any(), totpThrottleParams(userID),
				).Return(int32(0), nil)

				mock.EXPECT().ClearThrottle(
					gomock.Any(), clearTOTPThrottleParams(userID),
				).Return(nil)

				mock.EXPECT().GetUserByTicket(
					gomock.Any(),
					sql.Text("mfaTotp:123456"),
				).Return(
					getUserSigninMfaTotp(userID),
					nil,
				)

				mock.EXPECT().GetUserRoles(
					gomock.Any(), userID,
				).Return([]sql.AuthUserRole{
					{UserID: userID, Role: "user"},
					{UserID: userID, Role: "me"},
				}, nil)

				mock.EXPECT().InsertRefreshtoken(
					gomock.Any(),
					cmpDBParams(sql.InsertRefreshtokenParams{
						UserID:           userID,
						RefreshTokenHash: pgtype.Text{},
						ExpiresAt:        sql.TimestampTz(time.Now().Add(30 * 24 * time.Hour)),
						Type:             sql.RefreshTokenTypeRegular,
						Metadata:         nil,
					}),
				).Return(refreshTokenID, nil)

				mock.EXPECT().UpdateUserLastSeen(
					gomock.Any(), userID,
				).Return(sql.TimestampTz(time.Now()), nil)

				return mock
			},
			request: api.VerifySignInMfaTotpRequestObject{
				Body: &api.VerifySignInMfaTotpJSONRequestBody{
					Otp:    "373186",
					Ticket: "mfaTotp:123456",
				},
			},
			expectedResponse: api.VerifySignInMfaTotp200JSONResponse{
				Session: &api.Session{
					AccessToken:          "",
					AccessTokenExpiresIn: 900,
					RefreshTokenId:       "c3b747ef-76a9-4c56-8091-ed3e6b8afb2c",
					RefreshToken:         "1fb17604-86c7-444e-b337-09a644465f2d",
					User: &api.User{
						AvatarUrl:           "",
						CreatedAt:           time.Now(),
						DefaultRole:         "user",
						DisplayName:         "Jane Doe",
						Email:               ptr(types.Email("jane@acme.com")),
						EmailVerified:       true,
						Id:                  "db477732-48fa-4289-b694-2886a646b6eb",
						IsAnonymous:         false,
						Locale:              "en",
						Metadata:            map[string]any{},
						PhoneNumber:         nil,
						PhoneNumberVerified: false,
						Roles:               []string{"user", "me"},
						ActiveMfaType:       nil,
					},
				},
			},
			jwtTokenFn: nil,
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
						"x-hasura-allowed-roles":     []any{"user", "me"},
						"x-hasura-default-role":      "user",
						"x-hasura-user-id":           "db477732-48fa-4289-b694-2886a646b6eb",
						"x-hasura-user-is-anonymous": "false",
					},
					"iat": float64(time.Now().Unix()),
					"iss": "hasura-auth",
					"sub": "db477732-48fa-4289-b694-2886a646b6eb",
				},
				Signature: []byte{},
				Valid:     true,
			},
			getControllerOpts: []getControllerOptsFunc{
				withTotp(controller.NewTotp(
					"auth-test",
					fakeNow(time.Date(2025, 3, 29, 14, 50, 0o0, 0, time.UTC)),
				)),
			},
		},

		{
			name:   "wrong totp",
			config: getConfig,
			db:     attempt(0, nil),
			request: api.VerifySignInMfaTotpRequestObject{
				Body: &api.VerifySignInMfaTotpJSONRequestBody{
					Otp:    "123456",
					Ticket: "mfaTotp:123456",
				},
			},
			expectedResponse: controller.ErrorResponse{
				Error:   "invalid-totp",
				Message: "Invalid TOTP code",
				Status:  401,
			},
			jwtTokenFn:  nil,
			expectedJWT: nil,
			getControllerOpts: []getControllerOptsFunc{
				withTotp(controller.NewTotp(
					"auth-test",
					fakeNow(time.Date(2025, 3, 29, 14, 50, 0o0, 0, time.UTC)),
				)),
			},
		},

		{
			name:              "too many totp attempts block a valid code",
			config:            getConfig,
			db:                attempt(42, nil),
			request:           validCode,
			expectedResponse:  totpAttemptsExhausted(42 * time.Second),
			jwtTokenFn:        nil,
			expectedJWT:       nil,
			getControllerOpts: totpOpts,
		},

		{
			name: "too many totp attempts with concealed errors",
			config: func() *controller.Config {
				c := getConfig()
				c.ConcealErrors = true

				return c
			},
			db:      attempt(42, nil),
			request: validCode,
			expectedResponse: controller.ErrorResponse{
				Error:   "invalid-request",
				Message: "The request payload is incorrect",
				Status:  400,
			},
			jwtTokenFn:        nil,
			expectedJWT:       nil,
			getControllerOpts: totpOpts,
		},

		{
			name:    "throttle storage failure fails closed",
			config:  getConfig,
			db:      attempt(0, errors.New("database error")), //nolint:err113
			request: validCode,
			expectedResponse: controller.ErrorResponse{
				Error:   "internal-server-error",
				Message: "Internal server error",
				Status:  500,
			},
			jwtTokenFn:        nil,
			expectedJWT:       nil,
			getControllerOpts: totpOpts,
		},

		{
			name:   "ticket consumed by a concurrent request",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUserByActiveTicket(
					gomock.Any(),
					sql.Text("mfaTotp:123456"),
				).Return(
					getUserSigninMfaTotp(userID),
					nil,
				)

				mock.EXPECT().ConsumeThrottle(
					gomock.Any(), totpThrottleParams(userID),
				).Return(int32(0), nil)

				mock.EXPECT().ClearThrottle(
					gomock.Any(), clearTOTPThrottleParams(userID),
				).Return(nil)

				mock.EXPECT().GetUserByTicket(
					gomock.Any(),
					sql.Text("mfaTotp:123456"),
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				return mock
			},
			request: api.VerifySignInMfaTotpRequestObject{
				Body: &api.VerifySignInMfaTotpJSONRequestBody{
					Otp:    "373186",
					Ticket: "mfaTotp:123456",
				},
			},
			expectedResponse: controller.ErrorResponse{
				Error:   "invalid-ticket",
				Message: "Invalid ticket",
				Status:  401,
			},
			jwtTokenFn:  nil,
			expectedJWT: nil,
			getControllerOpts: []getControllerOptsFunc{
				withTotp(controller.NewTotp(
					"auth-test",
					fakeNow(time.Date(2025, 3, 29, 14, 50, 0o0, 0, time.UTC)),
				)),
			},
		},

		{
			name: "mfa disabled",
			config: func() *controller.Config {
				c := getConfig()
				c.TOTPEnabled = false

				return c
			},
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				return mock
			},
			request: api.VerifySignInMfaTotpRequestObject{
				Body: &api.VerifySignInMfaTotpJSONRequestBody{
					Otp:    "123456",
					Ticket: "mfaTotp:123456",
				},
			},
			expectedResponse: controller.ErrorResponse{
				Error:   "disabled-endpoint",
				Message: "This endpoint is disabled",
				Status:  409,
			},
			jwtTokenFn:        nil,
			expectedJWT:       nil,
			getControllerOpts: []getControllerOptsFunc{},
		},

		{
			name:   "wrong ticket type",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				return mock.NewMockDBClient(ctrl)
			},
			request: api.VerifySignInMfaTotpRequestObject{
				Body: &api.VerifySignInMfaTotpJSONRequestBody{
					Otp:    "123456",
					Ticket: "passwordReset:ticket",
				},
			},
			expectedResponse: controller.ErrorResponse{
				Error:   "invalid-ticket",
				Message: "Invalid ticket",
				Status:  401,
			},
			jwtTokenFn:        nil,
			expectedJWT:       nil,
			getControllerOpts: []getControllerOptsFunc{},
		},

		{
			name:   "user not found",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUserByActiveTicket(
					gomock.Any(),
					sql.Text("mfaTotp:123456"),
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				return mock
			},

			request: api.VerifySignInMfaTotpRequestObject{
				Body: &api.VerifySignInMfaTotpJSONRequestBody{
					Otp:    "123456",
					Ticket: "mfaTotp:123456",
				},
			},
			expectedResponse: controller.ErrorResponse{
				Error:   "invalid-ticket",
				Message: "Invalid ticket",
				Status:  401,
			},
			jwtTokenFn:        nil,
			expectedJWT:       nil,
			getControllerOpts: []getControllerOptsFunc{},
		},

		{
			name:   "user disabled",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				user := getUserSigninMfaTotp(userID)
				user.Disabled = true

				mock.EXPECT().GetUserByActiveTicket(
					gomock.Any(),
					sql.Text("mfaTotp:123456"),
				).Return(user, nil)

				return mock
			},

			request: api.VerifySignInMfaTotpRequestObject{
				Body: &api.VerifySignInMfaTotpJSONRequestBody{
					Otp:    "373186",
					Ticket: "mfaTotp:123456",
				},
			},
			expectedResponse: controller.ErrorResponse{
				Error:   "disabled-user",
				Message: "User is disabled",
				Status:  401,
			},
			jwtTokenFn:  nil,
			expectedJWT: nil,
			getControllerOpts: []getControllerOptsFunc{
				withTotp(controller.NewTotp(
					"auth-test",
					fakeNow(time.Date(2025, 3, 29, 14, 50, 0o0, 0, time.UTC)),
				)),
			},
		},

		{
			name:   "mfa other than totp method",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				user := getUserSigninMfaTotp(userID)
				user.ActiveMfaType = sql.Text("sms")

				mock.EXPECT().GetUserByActiveTicket(
					gomock.Any(),
					sql.Text("mfaTotp:123456"),
				).Return(user, nil)

				return mock
			},

			request: api.VerifySignInMfaTotpRequestObject{
				Body: &api.VerifySignInMfaTotpJSONRequestBody{
					Otp:    "373186",
					Ticket: "mfaTotp:123456",
				},
			},
			expectedResponse: controller.ErrorResponse{
				Error:   "disabled-mfa-totp",
				Message: "User does not have TOTP MFA enabled",
				Status:  401,
			},
			jwtTokenFn:  nil,
			expectedJWT: nil,
			getControllerOpts: []getControllerOptsFunc{
				withTotp(controller.NewTotp(
					"auth-test",
					fakeNow(time.Date(2025, 3, 29, 14, 50, 0o0, 0, time.UTC)),
				)),
			},
		},

		{
			name:   "mfa secret missing",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				user := getUserSigninMfaTotp(userID)
				user.TotpSecret = sql.Text("")

				mock.EXPECT().GetUserByActiveTicket(
					gomock.Any(),
					sql.Text("mfaTotp:123456"),
				).Return(user, nil)

				return mock
			},

			request: api.VerifySignInMfaTotpRequestObject{
				Body: &api.VerifySignInMfaTotpJSONRequestBody{
					Otp:    "373186",
					Ticket: "mfaTotp:123456",
				},
			},
			expectedResponse: controller.ErrorResponse{
				Error:   "no-totp-secret",
				Message: "User does not have a TOTP secret",
				Status:  400,
			},
			jwtTokenFn:  nil,
			expectedJWT: nil,
			getControllerOpts: []getControllerOptsFunc{
				withTotp(controller.NewTotp(
					"auth-test",
					fakeNow(time.Date(2025, 3, 29, 14, 50, 0o0, 0, time.UTC)),
				)),
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)

			c, _ := getController(t, ctrl, tc.config, tc.db, tc.getControllerOpts...)

			assertRequest(
				t.Context(),
				t,
				c.VerifySignInMfaTotp,
				tc.request,
				tc.expectedResponse,
			)
		})
	}
}
