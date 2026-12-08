package controller_test

import (
	"errors"
	"testing"
	"time"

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

const (
	signInMfaTotpTicket    = "mfaTotp:123456"
	signInMfaTotpValidCode = "373186"
	signInMfaTotpWrongCode = "123456"
)

var errDatabaseUnavailable = errors.New("connection refused")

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

func getConfigConcealErrors() *controller.Config {
	config := getConfig()
	config.ConcealErrors = true

	return config
}

// signInMfaTotpPrerequisiteFailure expects only the non-consuming ticket lookup,
// so the strict mock fails the test if a failed prerequisite spends an attempt
// or consumes the ticket.
func signInMfaTotpPrerequisiteFailure(
	user sql.AuthUser, err error,
) func(*gomock.Controller) controller.DBClient {
	return func(ctrl *gomock.Controller) controller.DBClient {
		mock := mock.NewMockDBClient(ctrl)

		mock.EXPECT().GetUserByActiveTicket(
			gomock.Any(), sql.Text(signInMfaTotpTicket),
		).Return(user, err)

		return mock
	}
}

// totpThrottleParams is the attempt every TOTP check spends: up to five at once,
// then one more every three minutes.
func totpThrottleParams(userID uuid.UUID) sql.ConsumeThrottleParams {
	return sql.ConsumeThrottleParams{
		ID:            userID,
		Key:           "totp",
		StepSeconds:   180,
		WindowSeconds: 900,
	}
}

// clearTOTPThrottleParams gives the user back the full TOTP budget after a
// valid code.
func clearTOTPThrottleParams(userID uuid.UUID) sql.ClearThrottleParams {
	return sql.ClearThrottleParams{ID: userID, Key: "totp"}
}

// signInMfaTotpAttempt expects the ticket lookup followed by one TOTP attempt,
// granted when ConsumeThrottle returns one row, and nothing else, so the
// throttle is never cleared and the ticket never consumed.
func signInMfaTotpAttempt(
	user sql.AuthUser, rows int64, err error,
) func(*gomock.Controller) controller.DBClient {
	return func(ctrl *gomock.Controller) controller.DBClient {
		mock := mock.NewMockDBClient(ctrl)

		gomock.InOrder(
			mock.EXPECT().GetUserByActiveTicket(
				gomock.Any(), sql.Text(signInMfaTotpTicket),
			).Return(user, nil),
			mock.EXPECT().ConsumeThrottle(
				gomock.Any(), totpThrottleParams(user.ID),
			).Return(rows, err),
		)

		return mock
	}
}

type verifySignInMfaTotpTestCase struct {
	name   string
	config func() *controller.Config
	db     func(ctrl *gomock.Controller) controller.DBClient
	otp    string
	// validatesCode reports whether the TOTP code is checked, observed through
	// the clock injected into controller.Totp.
	validatesCode    bool
	expectedResponse api.VerifySignInMfaTotpResponseObject
}

func TestVerifySignInMfaTotp(t *testing.T) { //nolint:maintidx
	t.Parallel()

	refreshTokenID := uuid.MustParse("c3b747ef-76a9-4c56-8091-ed3e6b8afb2c")
	userID := uuid.MustParse("DB477732-48FA-4289-B694-2886A646B6EB")

	concealed := controller.ErrorResponse{
		Error:   "invalid-request",
		Message: "The request payload is incorrect",
		Status:  400,
	}
	exhausted := controller.ErrorResponse{
		Error:   "otp-too-many-attempts",
		Message: "Too many TOTP attempts. Please try again later.",
		Status:  429,
	}
	internal := controller.ErrorResponse{
		Error:   "internal-server-error",
		Message: "Internal server error",
		Status:  500,
	}
	invalidTicket := controller.ErrorResponse{
		Error:   "invalid-ticket",
		Message: "Invalid ticket",
		Status:  401,
	}
	invalidTotp := controller.ErrorResponse{
		Error:   "invalid-totp",
		Message: "Invalid TOTP code",
		Status:  401,
	}

	withUser := func(modify func(*sql.AuthUser)) sql.AuthUser {
		user := getUserSigninMfaTotp(userID)
		modify(&user)

		return user
	}

	// signIn expects a valid code to spend an attempt and then clear the
	// throttle, which returns clearErr, before the ticket is consumed.
	signIn := func(clearErr error) func(*gomock.Controller) controller.DBClient {
		return func(ctrl *gomock.Controller) controller.DBClient {
			mock := mock.NewMockDBClient(ctrl)

			gomock.InOrder(
				mock.EXPECT().GetUserByActiveTicket(
					gomock.Any(), sql.Text(signInMfaTotpTicket),
				).Return(getUserSigninMfaTotp(userID), nil),
				mock.EXPECT().ConsumeThrottle(
					gomock.Any(), totpThrottleParams(userID),
				).Return(int64(1), nil),
				mock.EXPECT().ClearThrottle(
					gomock.Any(), clearTOTPThrottleParams(userID),
				).Return(clearErr),
				mock.EXPECT().GetUserByTicket(
					gomock.Any(), sql.Text(signInMfaTotpTicket),
				).Return(getUserSigninMfaTotp(userID), nil),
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
		}
	}

	session := api.VerifySignInMfaTotp200JSONResponse{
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
	}

	cases := []verifySignInMfaTotpTestCase{
		{
			name:             "success spends an attempt and clears the throttle before consuming the ticket",
			config:           getConfig,
			db:               signIn(nil),
			otp:              signInMfaTotpValidCode,
			validatesCode:    true,
			expectedResponse: session,
		},
		{
			name:             "throttle clear failure still signs in",
			config:           getConfig,
			db:               signIn(errDatabaseUnavailable),
			otp:              signInMfaTotpValidCode,
			validatesCode:    true,
			expectedResponse: session,
		},
		{
			name:             "wrong code spends an attempt and keeps the ticket for a retry",
			config:           getConfig,
			db:               signInMfaTotpAttempt(getUserSigninMfaTotp(userID), 1, nil),
			otp:              signInMfaTotpWrongCode,
			validatesCode:    true,
			expectedResponse: invalidTotp,
		},
		{
			name:             "wrong code with concealed errors",
			config:           getConfigConcealErrors,
			db:               signInMfaTotpAttempt(getUserSigninMfaTotp(userID), 1, nil),
			otp:              signInMfaTotpWrongCode,
			validatesCode:    true,
			expectedResponse: concealed,
		},
		{
			name:   "ticket consumed by a concurrent request after the attempt",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				gomock.InOrder(
					mock.EXPECT().GetUserByActiveTicket(
						gomock.Any(), sql.Text(signInMfaTotpTicket),
					).Return(getUserSigninMfaTotp(userID), nil),
					mock.EXPECT().ConsumeThrottle(
						gomock.Any(), totpThrottleParams(userID),
					).Return(int64(1), nil),
					mock.EXPECT().ClearThrottle(
						gomock.Any(), clearTOTPThrottleParams(userID),
					).Return(nil),
					mock.EXPECT().GetUserByTicket(
						gomock.Any(), sql.Text(signInMfaTotpTicket),
					).Return(sql.AuthUser{}, pgx.ErrNoRows),
				)

				return mock
			},
			otp:              signInMfaTotpValidCode,
			validatesCode:    true,
			expectedResponse: invalidTicket,
		},
		{
			name:             "exhausted budget blocks a valid code without consuming the ticket",
			config:           getConfig,
			db:               signInMfaTotpAttempt(getUserSigninMfaTotp(userID), 0, nil),
			otp:              signInMfaTotpValidCode,
			validatesCode:    false,
			expectedResponse: exhausted,
		},
		{
			name:             "exhausted budget with concealed errors",
			config:           getConfigConcealErrors,
			db:               signInMfaTotpAttempt(getUserSigninMfaTotp(userID), 0, nil),
			otp:              signInMfaTotpValidCode,
			validatesCode:    false,
			expectedResponse: concealed,
		},
		{
			name:   "throttle storage failure fails closed",
			config: getConfig,
			db: signInMfaTotpAttempt(
				getUserSigninMfaTotp(userID), 0, errDatabaseUnavailable,
			),
			otp:              signInMfaTotpValidCode,
			validatesCode:    false,
			expectedResponse: internal,
		},
		{
			name:   "throttle storage failure with concealed errors",
			config: getConfigConcealErrors,
			db: signInMfaTotpAttempt(
				getUserSigninMfaTotp(userID), 0, errDatabaseUnavailable,
			),
			otp:              signInMfaTotpValidCode,
			validatesCode:    false,
			expectedResponse: internal,
		},
		{
			name: "totp disabled",
			config: func() *controller.Config {
				c := getConfig()
				c.TOTPEnabled = false

				return c
			},
			db: func(ctrl *gomock.Controller) controller.DBClient {
				return mock.NewMockDBClient(ctrl)
			},
			otp:           signInMfaTotpValidCode,
			validatesCode: false,
			expectedResponse: controller.ErrorResponse{
				Error:   "disabled-endpoint",
				Message: "This endpoint is disabled",
				Status:  409,
			},
		},
		{
			name:             "ticket not found",
			config:           getConfig,
			db:               signInMfaTotpPrerequisiteFailure(sql.AuthUser{}, pgx.ErrNoRows),
			otp:              signInMfaTotpValidCode,
			validatesCode:    false,
			expectedResponse: invalidTicket,
		},
		{
			name:   "ticket lookup failure",
			config: getConfig,
			db: signInMfaTotpPrerequisiteFailure(
				sql.AuthUser{}, errDatabaseUnavailable,
			),
			otp:              signInMfaTotpValidCode,
			validatesCode:    false,
			expectedResponse: internal,
		},
		{
			name: "user email not allowed",
			config: func() *controller.Config {
				c := getConfig()
				c.BlockedEmails = []string{"jane@acme.com"}

				return c
			},
			db:            signInMfaTotpPrerequisiteFailure(getUserSigninMfaTotp(userID), nil),
			otp:           signInMfaTotpValidCode,
			validatesCode: false,
			expectedResponse: controller.ErrorResponse{
				Error:   "invalid-email-password",
				Message: "Incorrect email or password",
				Status:  401,
			},
		},
		{
			name:   "user disabled",
			config: getConfig,
			db: signInMfaTotpPrerequisiteFailure(
				withUser(func(u *sql.AuthUser) { u.Disabled = true }), nil,
			),
			otp:           signInMfaTotpValidCode,
			validatesCode: false,
			expectedResponse: controller.ErrorResponse{
				Error:   "disabled-user",
				Message: "User is disabled",
				Status:  401,
			},
		},
		{
			name:   "user disabled with concealed errors",
			config: getConfigConcealErrors,
			db: signInMfaTotpPrerequisiteFailure(
				withUser(func(u *sql.AuthUser) { u.Disabled = true }), nil,
			),
			otp:              signInMfaTotpValidCode,
			validatesCode:    false,
			expectedResponse: concealed,
		},
		{
			name:   "user unverified",
			config: getConfigRequiringEmailVerification,
			db: signInMfaTotpPrerequisiteFailure(
				withUser(func(u *sql.AuthUser) { u.EmailVerified = false }), nil,
			),
			otp:           signInMfaTotpValidCode,
			validatesCode: false,
			expectedResponse: controller.ErrorResponse{
				Error:   "unverified-user",
				Message: "User is not verified.",
				Status:  401,
			},
		},
		{
			name:   "user anonymous",
			config: getConfig,
			db: signInMfaTotpPrerequisiteFailure(
				withUser(func(u *sql.AuthUser) { u.IsAnonymous = true }), nil,
			),
			otp:           signInMfaTotpValidCode,
			validatesCode: false,
			expectedResponse: controller.ErrorResponse{
				Error:   "forbidden-anonymous",
				Message: "Forbidden, user is anonymous.",
				Status:  403,
			},
		},
		{
			name:   "mfa other than totp method",
			config: getConfig,
			db: signInMfaTotpPrerequisiteFailure(
				withUser(func(u *sql.AuthUser) { u.ActiveMfaType = sql.Text("sms") }), nil,
			),
			otp:           signInMfaTotpValidCode,
			validatesCode: false,
			expectedResponse: controller.ErrorResponse{
				Error:   "disabled-mfa-totp",
				Message: "User does not have TOTP MFA enabled",
				Status:  401,
			},
		},
		{
			name:   "mfa inactive",
			config: getConfig,
			db: signInMfaTotpPrerequisiteFailure(
				withUser(func(u *sql.AuthUser) { u.ActiveMfaType = pgtype.Text{} }), nil,
			),
			otp:           signInMfaTotpValidCode,
			validatesCode: false,
			expectedResponse: controller.ErrorResponse{
				Error:   "disabled-mfa-totp",
				Message: "User does not have TOTP MFA enabled",
				Status:  401,
			},
		},
		{
			name:   "mfa secret missing",
			config: getConfig,
			db: signInMfaTotpPrerequisiteFailure(
				withUser(func(u *sql.AuthUser) { u.TotpSecret = sql.Text("") }), nil,
			),
			otp:           signInMfaTotpValidCode,
			validatesCode: false,
			expectedResponse: controller.ErrorResponse{
				Error:   "no-totp-secret",
				Message: "User does not have a TOTP secret",
				Status:  400,
			},
		},
		{
			name:   "mfa secret cannot be decrypted",
			config: getConfig,
			db: signInMfaTotpPrerequisiteFailure(
				withUser(func(u *sql.AuthUser) { u.TotpSecret = sql.Text("not-hex") }), nil,
			),
			otp:              signInMfaTotpValidCode,
			validatesCode:    false,
			expectedResponse: internal,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)

			validations := 0
			now := fakeNow(time.Date(2025, 3, 29, 14, 50, 0o0, 0, time.UTC))
			clock := func() time.Time {
				validations++
				return now()
			}

			c, _ := getController(
				t, ctrl, tc.config, tc.db,
				withTotp(controller.NewTotp("auth-test", clock)),
			)

			assertRequest(
				t.Context(),
				t,
				c.VerifySignInMfaTotp,
				api.VerifySignInMfaTotpRequestObject{
					Body: &api.VerifySignInMfaTotpJSONRequestBody{
						Otp:    tc.otp,
						Ticket: signInMfaTotpTicket,
					},
				},
				tc.expectedResponse,
			)

			wantValidations := 0
			if tc.validatesCode {
				wantValidations = 1
			}

			if validations != wantValidations {
				t.Errorf("TOTP code validated %d times, want %d", validations, wantValidations)
			}
		})
	}
}
