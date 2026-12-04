package controller_test

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/nhost/nhost/services/auth/go/api"
	"github.com/nhost/nhost/services/auth/go/controller"
	"github.com/nhost/nhost/services/auth/go/controller/mock"
	"github.com/nhost/nhost/services/auth/go/oidc"
	"github.com/nhost/nhost/services/auth/go/sql"
	"github.com/oapi-codegen/runtime/types"
	"go.uber.org/mock/gomock"
)

func getTestIDTokenValidatorProviders() func(t *testing.T) *oidc.IDTokenValidatorProviders {
	return func(t *testing.T) *oidc.IDTokenValidatorProviders {
		t.Helper()

		idtokenValidators, err := oidc.NewIDTokenValidatorProviders(
			t.Context(),
			[]string{"appleid"},
			[]string{"googleid"},
			[]string{"myapp.local"},
		)
		if err != nil {
			t.Fatal("failed to create id token validator providers")
		}

		return idtokenValidators
	}
}

func TestSignInIdToken(t *testing.T) { //nolint:maintidx
	t.Parallel()

	getConfig := func() *controller.Config {
		config := getConfig()
		config.EmailPasswordlessEnabled = true

		return config
	}

	nonce := "4laVSZd0rNanAE0TS5iouQ=="
	token := testToken(t, nonce)

	userID := uuid.MustParse("DB477732-48FA-4289-B694-2886A646B6EB")
	refreshTokenID := uuid.MustParse("DB477732-48FA-4289-B694-2886A646B6EB")

	insertResponse := sql.InsertUserWithUserProviderAndRefreshTokenRow{
		ID:             userID,
		RefreshTokenID: refreshTokenID,
	}

	cases := []testRequest[api.SignInIdTokenRequestObject, api.SignInIdTokenResponseObject]{
		{
			name:   "signin - email found - OIDC-bound account refuses linking",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient { //nolint:dupl // Keep each refusal case self-contained across session and PKCE paths.
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUserByProviderID(gomock.Any(), sql.GetUserByProviderIDParams{
					ProviderID: "fake", ProviderUserID: "106964149809169421082",
				}).Return(sql.AuthUser{}, pgx.ErrNoRows)
				mock.EXPECT().GetUserByEmail(gomock.Any(), sql.Text("jane@myapp.local")).
					Return(getSigninUser(userID), nil)
				mock.EXPECT().
					InsertUserProviderByEmail(gomock.Any(), sql.InsertUserProviderByEmailParams{
						UserID: userID, ProviderID: "fake", ProviderUserID: "106964149809169421082",
					}).
					Return(uuid.Nil, pgx.ErrNoRows)

				// Refusal must not create a session or an authorization code.
				mock.EXPECT().GetUserRoles(gomock.Any(), gomock.Any()).Times(0)
				mock.EXPECT().InsertRefreshtoken(gomock.Any(), gomock.Any()).Times(0)
				mock.EXPECT().UpdateUserLastSeen(gomock.Any(), gomock.Any()).Times(0)
				mock.EXPECT().InsertPKCEAuthorizationCode(gomock.Any(), gomock.Any()).Times(0)

				return mock
			},
			getControllerOpts: []getControllerOptsFunc{
				withIDTokenValidatorProviders(getTestIDTokenValidatorProviders()),
			},
			request: api.SignInIdTokenRequestObject{
				Body: &api.SignInIdTokenRequest{
					IdToken: token, Nonce: ptr(nonce), Options: nil, Provider: "fake",
				},
			},
			expectedResponse: controller.ErrorResponse{
				Error:   "invalid-email-password",
				Message: "Incorrect email or password",
				Status:  401,
			},
			expectedJWT: nil,
			jwtTokenFn:  nil,
		},
		{ //nolint:dupl
			name:   "signup - simple",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUserByProviderID(
					gomock.Any(),
					sql.GetUserByProviderIDParams{
						ProviderID:     "fake",
						ProviderUserID: "106964149809169421082",
					},
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().GetUserByEmail(
					gomock.Any(),
					sql.Text("jane@myapp.local"),
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().InsertUserWithUserProviderAndRefreshToken(
					gomock.Any(),
					cmpDBParams(
						sql.InsertUserWithUserProviderAndRefreshTokenParams{
							ID:               userID,
							Disabled:         false,
							DisplayName:      "Jane",
							AvatarUrl:        "https://myapp.local/jane.jpg",
							Email:            sql.Text("jane@myapp.local"),
							Ticket:           sql.Text(""),
							TicketExpiresAt:  sql.TimestampTz(time.Now()),
							EmailVerified:    true,
							Locale:           "en",
							DefaultRole:      "user",
							Metadata:         []byte("null"),
							Roles:            []string{"user", "me"},
							RefreshTokenHash: sql.Text("asdadasdasdasd"),
							RefreshTokenExpiresAt: sql.TimestampTz(
								time.Now().Add(30 * 24 * time.Hour),
							),
							ProviderID:     "fake",
							ProviderUserID: "106964149809169421082",
						},
						cmpopts.IgnoreFields(
							sql.InsertUserWithUserProviderAndRefreshTokenParams{},
							"ID",
						),
					),
				).Return(insertResponse, nil)

				return mock
			},
			getControllerOpts: []getControllerOptsFunc{
				withIDTokenValidatorProviders(getTestIDTokenValidatorProviders()),
			},
			request: api.SignInIdTokenRequestObject{
				Body: &api.SignInIdTokenRequest{
					IdToken:  token,
					Nonce:    new(nonce),
					Options:  nil,
					Provider: "fake",
				},
			},
			expectedResponse: api.SignInIdToken200JSONResponse{
				Session: &api.Session{
					AccessToken:          "",
					AccessTokenExpiresIn: 900,
					RefreshTokenId:       "db477732-48fa-4289-b694-2886a646b6eb",
					RefreshToken:         "1fb17604-86c7-444e-b337-09a644465f2d",
					User: &api.User{
						AvatarUrl:           "https://myapp.local/jane.jpg",
						CreatedAt:           time.Now(),
						DefaultRole:         "user",
						DisplayName:         "Jane",
						Email:               ptr(types.Email("jane@myapp.local")),
						EmailVerified:       true,
						Id:                  "db477732-48fa-4289-b694-2886a646b6eb",
						IsAnonymous:         false,
						Locale:              "en",
						Metadata:            nil,
						PhoneNumber:         nil,
						PhoneNumberVerified: false,
						Roles:               []string{"user", "me"},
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
			jwtTokenFn: nil,
		},

		{
			name:   "signup - with options",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUserByProviderID(
					gomock.Any(),
					sql.GetUserByProviderIDParams{
						ProviderID:     "fake",
						ProviderUserID: "106964149809169421082",
					},
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().GetUserByEmail(
					gomock.Any(),
					sql.Text("jane@myapp.local"),
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().InsertUserWithUserProviderAndRefreshToken(
					gomock.Any(),
					cmpDBParams(
						sql.InsertUserWithUserProviderAndRefreshTokenParams{
							ID:               userID,
							Disabled:         false,
							DisplayName:      "Some other name",
							AvatarUrl:        "https://myapp.local/jane.jpg",
							Email:            sql.Text("jane@myapp.local"),
							Ticket:           sql.Text(""),
							TicketExpiresAt:  sql.TimestampTz(time.Now()),
							EmailVerified:    true,
							Locale:           "se",
							DefaultRole:      "me",
							Metadata:         []byte(`{"key":"value"}`),
							Roles:            []string{"me"},
							RefreshTokenHash: sql.Text("asdadasdasdasd"),
							RefreshTokenExpiresAt: sql.TimestampTz(
								time.Now().Add(30 * 24 * time.Hour),
							),
							ProviderID:     "fake",
							ProviderUserID: "106964149809169421082",
						},
						cmpopts.IgnoreFields(
							sql.InsertUserWithUserProviderAndRefreshTokenParams{},
							"ID",
						),
					),
				).Return(insertResponse, nil)

				return mock
			},
			request: api.SignInIdTokenRequestObject{
				Body: &api.SignInIdTokenRequest{
					IdToken: token,
					Nonce:   new(nonce),
					Options: &api.SignUpOptions{
						AllowedRoles: &[]string{"me"},
						DefaultRole:  new("me"),
						DisplayName:  new("Some other name"),
						Locale:       new("se"),
						Metadata: &map[string]any{
							"key": "value",
						},
						RedirectTo: nil,
					},
					Provider: "fake",
				},
			},
			expectedResponse: api.SignInIdToken200JSONResponse{
				Session: &api.Session{
					AccessToken:          "",
					AccessTokenExpiresIn: 900,
					RefreshTokenId:       "db477732-48fa-4289-b694-2886a646b6eb",
					RefreshToken:         "1fb17604-86c7-444e-b337-09a644465f2d",
					User: &api.User{
						AvatarUrl:           "https://myapp.local/jane.jpg",
						CreatedAt:           time.Now(),
						DefaultRole:         "me",
						DisplayName:         "Some other name",
						Email:               ptr(types.Email("jane@myapp.local")),
						EmailVerified:       true,
						Id:                  "db477732-48fa-4289-b694-2886a646b6eb",
						IsAnonymous:         false,
						Locale:              "se",
						Metadata:            map[string]any{"key": "value"},
						PhoneNumber:         nil,
						PhoneNumberVerified: false,
						Roles:               []string{"me"},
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
						"x-hasura-allowed-roles":     []any{"me"},
						"x-hasura-default-role":      "me",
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
				withIDTokenValidatorProviders(getTestIDTokenValidatorProviders()),
			},
			jwtTokenFn: nil,
		},

		{ //nolint:dupl
			name: "signup - disabled",
			config: func() *controller.Config {
				c := getConfig()
				c.DisableSignup = true

				return c
			},
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUserByProviderID(
					gomock.Any(),
					sql.GetUserByProviderIDParams{
						ProviderID:     "fake",
						ProviderUserID: "106964149809169421082",
					},
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().GetUserByEmail(
					gomock.Any(),
					sql.Text("jane@myapp.local"),
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				return mock
			},
			request: api.SignInIdTokenRequestObject{
				Body: &api.SignInIdTokenRequest{
					IdToken:  token,
					Nonce:    new(nonce),
					Options:  nil,
					Provider: "fake",
				},
			},
			expectedResponse: controller.ErrorResponse{
				Error:   "signup-disabled",
				Message: "Sign up is disabled.",
				Status:  403,
			},
			jwtTokenFn:  nil,
			expectedJWT: nil,
			getControllerOpts: []getControllerOptsFunc{
				withIDTokenValidatorProviders(getTestIDTokenValidatorProviders()),
			},
		},

		{ //nolint:dupl
			name: "signup - auto-signup disabled",
			config: func() *controller.Config {
				c := getConfig()
				c.DisableAutoSignup = true

				return c
			},
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUserByProviderID(
					gomock.Any(),
					sql.GetUserByProviderIDParams{
						ProviderID:     "fake",
						ProviderUserID: "106964149809169421082",
					},
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().GetUserByEmail(
					gomock.Any(),
					sql.Text("jane@myapp.local"),
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				return mock
			},
			request: api.SignInIdTokenRequestObject{
				Body: &api.SignInIdTokenRequest{
					IdToken:  token,
					Nonce:    ptr(nonce),
					Options:  nil,
					Provider: "fake",
				},
			},
			// Returns generic error to prevent account enumeration
			expectedResponse: controller.ErrorResponse{
				Error:   "invalid-email-password",
				Message: "Incorrect email or password",
				Status:  401,
			},
			jwtTokenFn:  nil,
			expectedJWT: nil,
			getControllerOpts: []getControllerOptsFunc{
				withIDTokenValidatorProviders(getTestIDTokenValidatorProviders()),
			},
		},

		{
			name: "signup - disable new users",
			config: func() *controller.Config {
				c := getConfig()
				c.DisableNewUsers = true

				return c
			},
			db: func(ctrl *gomock.Controller) controller.DBClient { //nolint:dupl
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUserByProviderID(
					gomock.Any(),
					sql.GetUserByProviderIDParams{
						ProviderID:     "fake",
						ProviderUserID: "106964149809169421082",
					},
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().GetUserByEmail(
					gomock.Any(),
					sql.Text("jane@myapp.local"),
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().InsertUserWithUserProvider(
					gomock.Any(),
					cmpDBParams(
						sql.InsertUserWithUserProviderParams{
							ID:              userID,
							Disabled:        true,
							DisplayName:     "Jane",
							AvatarUrl:       "https://myapp.local/jane.jpg",
							Email:           sql.Text("jane@myapp.local"),
							Ticket:          sql.Text(""),
							TicketExpiresAt: sql.TimestampTz(time.Now()),
							EmailVerified:   true,
							Locale:          "en",
							DefaultRole:     "user",
							Metadata:        []byte("null"),
							Roles:           []string{"user", "me"},
							ProviderID:      "fake",
							ProviderUserID:  "106964149809169421082",
						},
						cmpopts.IgnoreFields(
							sql.InsertUserWithUserProviderParams{},
							"ID",
						),
					),
				).Return(userID, nil)

				return mock
			},
			request: api.SignInIdTokenRequestObject{
				Body: &api.SignInIdTokenRequest{
					IdToken:  token,
					Nonce:    new(nonce),
					Options:  nil,
					Provider: "fake",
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
				withIDTokenValidatorProviders(getTestIDTokenValidatorProviders()),
			},
		},

		{
			name: "signup - email not allowed",
			config: func() *controller.Config {
				c := getConfig()
				c.AllowedEmails = []string{"not@anemail.blah"}

				return c
			},
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				return mock
			},
			request: api.SignInIdTokenRequestObject{
				Body: &api.SignInIdTokenRequest{
					IdToken:  token,
					Nonce:    new(nonce),
					Options:  nil,
					Provider: "fake",
				},
			},
			expectedResponse: controller.ErrorResponse{
				Error:   "invalid-email-password",
				Message: "Incorrect email or password",
				Status:  401,
			},
			jwtTokenFn:  nil,
			expectedJWT: nil,
			getControllerOpts: []getControllerOptsFunc{
				withIDTokenValidatorProviders(getTestIDTokenValidatorProviders()),
			},
		},

		{
			name:   "signin - simple - provider id found",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUserByProviderID( //nolint:dupl
					gomock.Any(),
					sql.GetUserByProviderIDParams{
						ProviderID:     "fake",
						ProviderUserID: "106964149809169421082",
					},
				).Return(

					sql.AuthUser{
						ID: userID,
						CreatedAt: pgtype.Timestamptz{
							Time: time.Now(),
						},
						UpdatedAt:   pgtype.Timestamptz{},
						LastSeen:    pgtype.Timestamptz{},
						Disabled:    false,
						DisplayName: "Jane",
						AvatarUrl:   "https://myapp.local/jane.jpg",
						Locale:      "en",
						Email:       sql.Text("jane@myapp.local"),
						PhoneNumber: pgtype.Text{},
						PasswordHash: sql.Text(
							"$2a$10$pyv7eu9ioQcFnLSz7u/enex22P3ORdh6z6116Vj5a3vSjo0oxFa1u",
						),
						EmailVerified:            true,
						PhoneNumberVerified:      false,
						NewEmail:                 pgtype.Text{},
						OtpMethodLastUsed:        pgtype.Text{},
						OtpHash:                  pgtype.Text{},
						OtpHashExpiresAt:         pgtype.Timestamptz{},
						DefaultRole:              "user",
						IsAnonymous:              false,
						TotpSecret:               pgtype.Text{},
						ActiveMfaType:            pgtype.Text{},
						Ticket:                   pgtype.Text{},
						TicketExpiresAt:          sql.TimestampTz(time.Now()),
						Metadata:                 []byte{},
						WebauthnCurrentChallenge: pgtype.Text{},
					}, nil,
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
			getControllerOpts: []getControllerOptsFunc{
				withIDTokenValidatorProviders(getTestIDTokenValidatorProviders()),
			},
			request: api.SignInIdTokenRequestObject{
				Body: &api.SignInIdTokenRequest{
					IdToken:  token,
					Nonce:    new(nonce),
					Options:  nil,
					Provider: "fake",
				},
			},
			expectedResponse: api.SignInIdToken200JSONResponse{
				Session: &api.Session{
					AccessToken:          "",
					AccessTokenExpiresIn: 900,
					RefreshTokenId:       "db477732-48fa-4289-b694-2886a646b6eb",
					RefreshToken:         "1fb17604-86c7-444e-b337-09a644465f2d",
					User: &api.User{
						AvatarUrl:           "https://myapp.local/jane.jpg",
						CreatedAt:           time.Now(),
						DefaultRole:         "user",
						DisplayName:         "Jane",
						Email:               ptr(types.Email("jane@myapp.local")),
						EmailVerified:       true,
						Id:                  "db477732-48fa-4289-b694-2886a646b6eb",
						IsAnonymous:         false,
						Locale:              "en",
						Metadata:            nil,
						PhoneNumber:         nil,
						PhoneNumberVerified: false,
						Roles:               []string{"user", "me"},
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
			jwtTokenFn: nil,
		},

		{
			name:   "signin - simple - user id found",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUserByProviderID(
					gomock.Any(),
					sql.GetUserByProviderIDParams{
						ProviderID:     "fake",
						ProviderUserID: "106964149809169421082",
					},
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().GetUserByEmail(
					gomock.Any(),
					sql.Text("jane@myapp.local"),
				).Return(

					sql.AuthUser{
						ID: userID,
						CreatedAt: pgtype.Timestamptz{
							Time: time.Now(),
						},
						UpdatedAt:   pgtype.Timestamptz{},
						LastSeen:    pgtype.Timestamptz{},
						Disabled:    false,
						DisplayName: "Jane",
						AvatarUrl:   "https://myapp.local/jane.jpg",
						Locale:      "en",
						Email:       sql.Text("jane@myapp.local"),
						PhoneNumber: pgtype.Text{},
						PasswordHash: sql.Text(
							"$2a$10$pyv7eu9ioQcFnLSz7u/enex22P3ORdh6z6116Vj5a3vSjo0oxFa1u",
						),
						EmailVerified:            true,
						PhoneNumberVerified:      false,
						NewEmail:                 pgtype.Text{},
						OtpMethodLastUsed:        pgtype.Text{},
						OtpHash:                  pgtype.Text{},
						OtpHashExpiresAt:         pgtype.Timestamptz{},
						DefaultRole:              "user",
						IsAnonymous:              false,
						TotpSecret:               pgtype.Text{},
						ActiveMfaType:            pgtype.Text{},
						Ticket:                   pgtype.Text{},
						TicketExpiresAt:          sql.TimestampTz(time.Now()),
						Metadata:                 []byte{},
						WebauthnCurrentChallenge: pgtype.Text{},
					}, nil,
				)

				mock.EXPECT().InsertUserProviderByEmail(gomock.Any(),
					sql.InsertUserProviderByEmailParams{
						UserID:         userID,
						ProviderID:     "fake",
						ProviderUserID: "106964149809169421082",
					},
				).Return(userID, nil)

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
			getControllerOpts: []getControllerOptsFunc{
				withIDTokenValidatorProviders(getTestIDTokenValidatorProviders()),
			},
			request: api.SignInIdTokenRequestObject{
				Body: &api.SignInIdTokenRequest{
					IdToken:  token,
					Nonce:    new(nonce),
					Options:  nil,
					Provider: "fake",
				},
			},
			expectedResponse: api.SignInIdToken200JSONResponse{
				Session: &api.Session{
					AccessToken:          "",
					AccessTokenExpiresIn: 900,
					RefreshTokenId:       "db477732-48fa-4289-b694-2886a646b6eb",
					RefreshToken:         "1fb17604-86c7-444e-b337-09a644465f2d",
					User: &api.User{
						AvatarUrl:           "https://myapp.local/jane.jpg",
						CreatedAt:           time.Now(),
						DefaultRole:         "user",
						DisplayName:         "Jane",
						Email:               ptr(types.Email("jane@myapp.local")),
						EmailVerified:       true,
						Id:                  "db477732-48fa-4289-b694-2886a646b6eb",
						IsAnonymous:         false,
						Locale:              "en",
						Metadata:            nil,
						PhoneNumber:         nil,
						PhoneNumberVerified: false,
						Roles:               []string{"user", "me"},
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
			jwtTokenFn: nil,
		},

		{
			name:   "signin - simple - user disabled",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUserByProviderID( //nolint:dupl
					gomock.Any(),
					sql.GetUserByProviderIDParams{
						ProviderID:     "fake",
						ProviderUserID: "106964149809169421082",
					},
				).Return(

					sql.AuthUser{
						ID: userID,
						CreatedAt: pgtype.Timestamptz{
							Time: time.Now(),
						},
						UpdatedAt:   pgtype.Timestamptz{},
						LastSeen:    pgtype.Timestamptz{},
						Disabled:    true,
						DisplayName: "Jane",
						AvatarUrl:   "https://myapp.local/jane.jpg",
						Locale:      "en",
						Email:       sql.Text("jane@myapp.local"),
						PhoneNumber: pgtype.Text{},
						PasswordHash: sql.Text(
							"$2a$10$pyv7eu9ioQcFnLSz7u/enex22P3ORdh6z6116Vj5a3vSjo0oxFa1u",
						),
						EmailVerified:            true,
						PhoneNumberVerified:      false,
						NewEmail:                 pgtype.Text{},
						OtpMethodLastUsed:        pgtype.Text{},
						OtpHash:                  pgtype.Text{},
						OtpHashExpiresAt:         pgtype.Timestamptz{},
						DefaultRole:              "user",
						IsAnonymous:              false,
						TotpSecret:               pgtype.Text{},
						ActiveMfaType:            pgtype.Text{},
						Ticket:                   pgtype.Text{},
						TicketExpiresAt:          sql.TimestampTz(time.Now()),
						Metadata:                 []byte{},
						WebauthnCurrentChallenge: pgtype.Text{},
					}, nil,
				)

				return mock
			},
			getControllerOpts: []getControllerOptsFunc{
				withIDTokenValidatorProviders(getTestIDTokenValidatorProviders()),
			},
			request: api.SignInIdTokenRequestObject{
				Body: &api.SignInIdTokenRequest{
					IdToken:  token,
					Nonce:    new(nonce),
					Options:  nil,
					Provider: "fake",
				},
			},
			expectedResponse: controller.ErrorResponse{
				Error:   "disabled-user",
				Message: "User is disabled",
				Status:  401,
			},
			expectedJWT: nil,
			jwtTokenFn:  nil,
		},

		{
			name:   "signin - existing account - email not verified - refuses to link",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUserByProviderID(
					gomock.Any(),
					sql.GetUserByProviderIDParams{
						ProviderID:     "fake",
						ProviderUserID: "106964149809169421082",
					},
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().GetUserByEmail(
					gomock.Any(),
					sql.Text("jane@myapp.local"),
				).Return(

					sql.AuthUser{
						ID: userID,
						CreatedAt: pgtype.Timestamptz{
							Time: time.Now(),
						},
						Disabled:      false,
						DisplayName:   "Jane",
						Email:         sql.Text("jane@myapp.local"),
						EmailVerified: true,
						DefaultRole:   "user",
					}, nil,
				)

				return mock
			},
			getControllerOpts: []getControllerOptsFunc{
				withIDTokenValidatorProviders(getTestIDTokenValidatorProviders()),
			},
			request: api.SignInIdTokenRequestObject{
				Body: &api.SignInIdTokenRequest{
					IdToken:  testTokenWithEmailVerified(t, nonce, false),
					Nonce:    new(nonce),
					Options:  nil,
					Provider: "fake",
				},
			},
			expectedResponse: controller.ErrorResponse{
				Error:   "unverified-user",
				Message: "User is not verified.",
				Status:  401,
			},
			expectedJWT: nil,
			jwtTokenFn:  nil,
		},

		{
			name:   "signin - email found - user disabled",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUserByProviderID(
					gomock.Any(),
					sql.GetUserByProviderIDParams{
						ProviderID:     "fake",
						ProviderUserID: "106964149809169421082",
					},
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().GetUserByEmail(
					gomock.Any(),
					sql.Text("jane@myapp.local"),
				).Return(

					sql.AuthUser{
						ID: userID,
						CreatedAt: pgtype.Timestamptz{
							Time: time.Now(),
						},
						Disabled:      true,
						DisplayName:   "Jane",
						Email:         sql.Text("jane@myapp.local"),
						EmailVerified: true,
						DefaultRole:   "user",
					}, nil,
				)

				return mock
			},
			getControllerOpts: []getControllerOptsFunc{
				withIDTokenValidatorProviders(getTestIDTokenValidatorProviders()),
			},
			request: api.SignInIdTokenRequestObject{
				Body: &api.SignInIdTokenRequest{
					IdToken:  token,
					Nonce:    new(nonce),
					Options:  nil,
					Provider: "fake",
				},
			},
			expectedResponse: controller.ErrorResponse{
				Error:   "disabled-user",
				Message: "User is disabled",
				Status:  401,
			},
			expectedJWT: nil,
			jwtTokenFn:  nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)

			c, jwtGetter := getController(t, ctrl, tc.config, tc.db, tc.getControllerOpts...)

			resp := assertRequest(
				t.Context(),
				t,
				c.SignInIdToken,
				tc.request,
				tc.expectedResponse,
			)

			resp200, ok := resp.(api.SignInIdToken200JSONResponse)
			if ok {
				assertSession(t, jwtGetter, resp200.Session, tc.expectedJWT)
			}
		})
	}
}
