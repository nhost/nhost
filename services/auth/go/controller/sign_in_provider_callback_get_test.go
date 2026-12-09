package controller_test

import (
	"errors"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/nhost/nhost/services/auth/go/api"
	"github.com/nhost/nhost/services/auth/go/controller"
	"github.com/nhost/nhost/services/auth/go/controller/mock"
	"github.com/nhost/nhost/services/auth/go/providers"
	"github.com/nhost/nhost/services/auth/go/sql"
	"github.com/nhost/nhost/services/auth/go/tokenpurpose"
	"go.uber.org/mock/gomock"
)

func getState(
	t *testing.T,
	jwtGetter *controller.JWTGetter,
	connect *string,
	options api.SignUpOptions,
) string {
	t.Helper()

	return getStateWithPKCE(t, jwtGetter, connect, options, nil)
}

func getStateWithPKCE(
	t *testing.T,
	jwtGetter *controller.JWTGetter,
	connect *string,
	options api.SignUpOptions,
	codeChallenge *string,
) string {
	t.Helper()

	return getStateWithSignupAndPKCE(t, jwtGetter, connect, options, false, codeChallenge)
}

func getStateWithSignupAndPKCE(
	t *testing.T,
	jwtGetter *controller.JWTGetter,
	connect *string,
	options api.SignUpOptions,
	signupIntent bool,
	codeChallenge *string,
) string {
	t.Helper()

	flow := providers.FlowSignin
	if signupIntent {
		flow = providers.FlowSignup
	}

	return getStateWithFlowAndPKCE(t, jwtGetter, connect, options, flow, codeChallenge)
}

func getStateWithFlowAndPKCE(
	t *testing.T,
	jwtGetter *controller.JWTGetter,
	connect *string,
	options api.SignUpOptions,
	flow string,
	codeChallenge *string,
) string {
	t.Helper()

	state, err := jwtGetter.SignTokenWithClaims(
		jwt.MapClaims{
			"connect": connect,
			"options": api.SignUpOptions{
				AllowedRoles: options.AllowedRoles,
				DefaultRole:  options.DefaultRole,
				DisplayName:  options.DisplayName,
				Locale:       options.Locale,
				Metadata:     options.Metadata,
				RedirectTo:   options.RedirectTo,
			},
			"state":         "some-random-state",
			"flow":          flow,
			"codeChallenge": codeChallenge,
		},
		time.Now().Add(time.Minute),
		tokenpurpose.ProviderState,
	)
	if err != nil {
		t.Fatalf("failed to sign state: %v", err)
	}

	return state
}

func TestProviderCallbackStateAudience(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name, stateAudience, wantError string
	}{
		{"correct", "https://local.nhost.run", "oauth-provider-error"},
		{"missing legacy audience", "", "oauth-provider-error"},
		{"wrong audience", "https://other.example", "invalid-state"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			newDB := func(ctrl *gomock.Controller) controller.DBClient {
				return mock.NewMockDBClient(ctrl)
			}
			_, signer := getController(
				t, gomock.NewController(t), getConfig, newDB, withAudience(tc.stateAudience),
			)
			callback, _ := getController(
				t, gomock.NewController(t), getConfig, newDB,
				withAudience("https://local.nhost.run"),
			)

			resp, err := callback.SignInProviderCallbackGet(
				t.Context(), api.SignInProviderCallbackGetRequestObject{
					Provider: "fake",
					Params: api.SignInProviderCallbackGetParams{
						State: getState(t, signer, nil, api.SignUpOptions{}),
						Error: new("upstream-denied"),
					},
				},
			)
			if err != nil {
				t.Fatal(err)
			}

			redirect, ok := resp.(controller.ErrorRedirectResponse)
			if !ok {
				t.Fatalf("expected callback error redirect, got %T", resp)
			}

			location, err := url.Parse(redirect.Headers.Location)
			if err != nil {
				t.Fatalf("parsing callback redirect: %v", err)
			}

			if got := location.Query().Get("error"); got != tc.wantError {
				t.Errorf("callback error = %q, want %q", got, tc.wantError)
			}

			if tc.wantError == "oauth-provider-error" {
				if got := location.Query().Get("state"); got != "some-random-state" {
					t.Errorf("decoded callback state = %q", got)
				}
			}
		})
	}
}

func TestSignInProviderCallback(t *testing.T) { //nolint:maintidx
	t.Parallel()

	jwtGetter, err := controller.NewJWTGetter(
		jwtSecret,
		time.Minute,
		nil,
		controller.ElevationConfig{},
		nil,
		"hasura-auth",
		"",
	)
	if err != nil {
		t.Fatalf("failed to create jwt getter: %v", err)
	}

	userID := uuid.MustParse("DB477732-48FA-4289-B694-2886A646B6EB")
	refreshTokenID := uuid.MustParse("DB477732-48FA-4289-B694-2886A646B6EB")
	userIDConnect := uuid.MustParse("f90782de-f0a3-41fe-b778-01e4f80c2413")

	insertResponse := sql.InsertUserWithUserProviderAndRefreshTokenRow{
		ID:             userID,
		RefreshTokenID: refreshTokenID,
	}

	// Create JWT token for connect tests
	jwtToken := "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJleHAiOjEwNzExMTE4MDI0LCJodHRwczovL2hhc3VyYS5pby9qd3QvY2xhaW1zIjp7IngtaGFzdXJhLWFsbG93ZWQtcm9sZXMiOlsibWUiLCJ1c2VyIiwiZWRpdG9yIl0sIngtaGFzdXJhLWRlZmF1bHQtcm9sZSI6InVzZXIiLCJ4LWhhc3VyYS11c2VyLWlkIjoiZjkwNzgyZGUtZjBhMy00MWZlLWI3NzgtMDFlNGY4MGMyNDEzIiwieC1oYXN1cmEtdXNlci1pcy1hbm9ueW1vdXMiOiJmYWxzZSJ9LCJpYXQiOjE3MTExMTgwMjQsImlzcyI6Imhhc3VyYS1hdXRoIiwic3ViIjoiZjkwNzgyZGUtZjBhMy00MWZlLWI3NzgtMDFlNGY4MGMyNDEzIn0.wms_3kNeVVeqxQvSMcM2l7By1BTz4uteKSAGmVgafYY"

	const signupRedirect = `^http://localhost:3000\?refreshToken=[\w+-]+&state=some-random-state$`

	signup := testRequest[api.SignInProviderCallbackGetRequestObject, api.SignInProviderCallbackGetResponseObject]{
		name:               "signup",
		sessionRequestPath: "/signin/provider/fake/callback",
		config:             getConfig,
		db: func(ctrl *gomock.Controller) controller.DBClient {
			mock := mock.NewMockDBClient(ctrl)

			mock.EXPECT().GetUserByProviderID(
				gomock.Any(),
				sql.GetUserByProviderIDParams{
					ProviderID:     "fake",
					ProviderUserID: "1234567890",
				},
			).Return(sql.AuthUser{}, pgx.ErrNoRows)

			mock.EXPECT().GetUserByEmail(
				gomock.Any(),
				sql.Text("user1@fake.com"),
			).Return(sql.AuthUser{}, pgx.ErrNoRows)

			mock.EXPECT().InsertUserWithUserProviderAndRefreshToken(
				gomock.Any(),
				cmpDBParams(
					sql.InsertUserWithUserProviderAndRefreshTokenParams{
						ID:               userID,
						Disabled:         false,
						DisplayName:      "User One",
						AvatarUrl:        "https://fake.com/images/profile/user1.jpg",
						Email:            sql.Text("user1@fake.com"),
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
						RefreshTokenMetadata: []byte(testSessionMetadata),
						ProviderID:           "fake",
						ProviderUserID:       "1234567890",
					},
					cmpopts.IgnoreFields(
						sql.InsertUserWithUserProviderAndRefreshTokenParams{},
						"ID",
					),
				),
			).Return(insertResponse, nil)

			mock.EXPECT().UpdateProviderSession(
				gomock.Any(),
				gomock.Any(),
			).Return(nil)

			return mock
		},
		request: api.SignInProviderCallbackGetRequestObject{
			Params: api.SignInProviderCallbackGetParams{
				Code:  new("valid-code-1"),
				State: getState(t, jwtGetter, nil, api.SignUpOptions{}),
			},
			Provider: "fake",
		},
		expectedResponse: api.SignInProviderCallbackGet302Response{
			Headers: api.SignInProviderCallbackGet302ResponseHeaders{
				Location: signupRedirect,
			},
		},
		expectedJWT:       nil,
		jwtTokenFn:        nil,
		getControllerOpts: nil,
	}

	cases := []testRequest[api.SignInProviderCallbackGetRequestObject, api.SignInProviderCallbackGetResponseObject]{
		{
			name:   "pkce - signin - email found - OIDC-bound account refuses linking",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient { //nolint:dupl // Keep each refusal case self-contained across session and PKCE paths.
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUserByProviderID(gomock.Any(), sql.GetUserByProviderIDParams{
					ProviderID: "fake", ProviderUserID: "1234567890",
				}).Return(sql.AuthUser{}, pgx.ErrNoRows)
				mock.EXPECT().GetUserByEmail(gomock.Any(), sql.Text("user1@fake.com")).
					Return(getSigninUser(userID), nil)
				mock.EXPECT().
					InsertUserProviderByEmail(gomock.Any(), sql.InsertUserProviderByEmailParams{
						UserID: userID, ProviderID: "fake", ProviderUserID: "1234567890",
					}).
					Return(uuid.Nil, pgx.ErrNoRows)

				// Refusal must not create a session or an authorization code.
				mock.EXPECT().GetUserRoles(gomock.Any(), gomock.Any()).Times(0)
				mock.EXPECT().InsertRefreshtoken(gomock.Any(), gomock.Any()).Times(0)
				mock.EXPECT().UpdateUserLastSeen(gomock.Any(), gomock.Any()).Times(0)
				mock.EXPECT().InsertPKCEAuthorizationCode(gomock.Any(), gomock.Any()).Times(0)

				return mock
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code: new("valid-code-1"),
					State: getStateWithPKCE(
						t,
						jwtGetter,
						nil,
						api.SignUpOptions{},
						ptr("E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"),
					),
				},
				Provider: "fake",
			},
			expectedResponse: controller.ErrorRedirectResponse{
				Headers: struct{ Location string }{
					Location: `^http://localhost:3000\?error=invalid-email-password&errorDescription=Incorrect\+email\+or\+password&state=some-random-state$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},
		{
			name:   "signin - simple - email found - OIDC-bound account refuses linking",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient { //nolint:dupl // Keep each refusal case self-contained across session and PKCE paths.
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUserByProviderID(gomock.Any(), sql.GetUserByProviderIDParams{
					ProviderID: "fake", ProviderUserID: "1234567890",
				}).Return(sql.AuthUser{}, pgx.ErrNoRows)
				mock.EXPECT().GetUserByEmail(gomock.Any(), sql.Text("user1@fake.com")).
					Return(getSigninUser(userID), nil)
				mock.EXPECT().
					InsertUserProviderByEmail(gomock.Any(), sql.InsertUserProviderByEmailParams{
						UserID: userID, ProviderID: "fake", ProviderUserID: "1234567890",
					}).
					Return(uuid.Nil, pgx.ErrNoRows)

				// Refusal must not create a session or an authorization code.
				mock.EXPECT().GetUserRoles(gomock.Any(), gomock.Any()).Times(0)
				mock.EXPECT().InsertRefreshtoken(gomock.Any(), gomock.Any()).Times(0)
				mock.EXPECT().UpdateUserLastSeen(gomock.Any(), gomock.Any()).Times(0)
				mock.EXPECT().InsertPKCEAuthorizationCode(gomock.Any(), gomock.Any()).Times(0)

				return mock
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code:  new("valid-code-1"),
					State: getState(t, jwtGetter, nil, api.SignUpOptions{}),
				},
				Provider: "fake",
			},
			expectedResponse: controller.ErrorRedirectResponse{
				Headers: struct{ Location string }{
					Location: `^http://localhost:3000\?error=invalid-email-password&errorDescription=Incorrect\+email\+or\+password&state=some-random-state$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},
		signup,

		{
			name:   "signup - with options",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUserByProviderID(
					gomock.Any(),
					sql.GetUserByProviderIDParams{
						ProviderID:     "fake",
						ProviderUserID: "1234567890",
					},
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().GetUserByEmail(
					gomock.Any(),
					sql.Text("user1@fake.com"),
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().InsertUserWithUserProviderAndRefreshToken(
					gomock.Any(),
					cmpDBParams(
						sql.InsertUserWithUserProviderAndRefreshTokenParams{
							ID:               userID,
							Disabled:         false,
							DisplayName:      "My Name",
							AvatarUrl:        "https://fake.com/images/profile/user1.jpg",
							Email:            sql.Text("user1@fake.com"),
							Ticket:           sql.Text(""),
							TicketExpiresAt:  sql.TimestampTz(time.Now()),
							EmailVerified:    true,
							Locale:           "es",
							DefaultRole:      "me",
							Metadata:         []byte(`{"key":"value"}`),
							Roles:            []string{"me"},
							RefreshTokenHash: sql.Text("asdadasdasdasd"),
							RefreshTokenExpiresAt: sql.TimestampTz(
								time.Now().Add(30 * 24 * time.Hour),
							),
							ProviderID:     "fake",
							ProviderUserID: "1234567890",
						},
						cmpopts.IgnoreFields(
							sql.InsertUserWithUserProviderAndRefreshTokenParams{},
							"ID",
						),
					),
				).Return(insertResponse, nil)

				mock.EXPECT().UpdateProviderSession(
					gomock.Any(),
					gomock.Any(),
				).Return(nil)

				return mock
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code: new("valid-code-1"),
					State: getState(t, jwtGetter, nil, api.SignUpOptions{
						AllowedRoles: &[]string{"me"},
						DefaultRole:  new("me"),
						DisplayName:  new("My Name"),
						Locale:       new("es"),
						Metadata: &map[string]any{
							"key": "value",
						},
						RedirectTo: new("http://localhost:3000/redirect/me/here"),
					}),
				},
				Provider: "fake",
			},
			expectedResponse: api.SignInProviderCallbackGet302Response{
				Headers: api.SignInProviderCallbackGet302ResponseHeaders{
					Location: `^http://localhost:3000/redirect/me/here\?refreshToken=[\w+-]+&state=some-random-state$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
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
						ProviderUserID: "1234567890",
					},
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().GetUserByEmail(
					gomock.Any(),
					sql.Text("user1@fake.com"),
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				return mock
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code:  new("valid-code-1"),
					State: getState(t, jwtGetter, nil, api.SignUpOptions{}),
				},
				Provider: "fake",
			},
			expectedResponse: controller.ErrorRedirectResponse{
				Headers: struct{ Location string }{
					Location: `^http://localhost:3000\?error=signup-disabled&errorDescription=Sign\+up\+is\+disabled.&state=some-random-state$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			name: "signup - new users disabled",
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
						ProviderUserID: "1234567890",
					},
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().GetUserByEmail(
					gomock.Any(),
					sql.Text("user1@fake.com"),
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().InsertUserWithUserProvider(
					gomock.Any(),
					cmpDBParams(
						sql.InsertUserWithUserProviderParams{
							ID:              userID,
							Disabled:        true,
							DisplayName:     "User One",
							AvatarUrl:       "https://fake.com/images/profile/user1.jpg",
							Email:           sql.Text("user1@fake.com"),
							Ticket:          sql.Text(""),
							TicketExpiresAt: sql.TimestampTz(time.Now()),
							EmailVerified:   true,
							Locale:          "en",
							DefaultRole:     "user",
							Metadata:        []byte("null"),
							Roles:           []string{"user", "me"},
							ProviderID:      "fake",
							ProviderUserID:  "1234567890",
						},
						cmpopts.IgnoreFields(
							sql.InsertUserWithUserProviderParams{},
							"ID",
						),
					),
				).Return(userID, nil)

				return mock
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code:  new("valid-code-1"),
					State: getState(t, jwtGetter, nil, api.SignUpOptions{}),
				},
				Provider: "fake",
			},
			expectedResponse: controller.ErrorRedirectResponse{
				Headers: struct{ Location string }{
					Location: `^http://localhost:3000\?error=disabled-user&errorDescription=User\+is\+disabled&state=some-random-state$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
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

				mock.EXPECT().GetUserByProviderID(
					gomock.Any(),
					sql.GetUserByProviderIDParams{
						ProviderID:     "fake",
						ProviderUserID: "1234567890",
					},
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().GetUserByEmail(
					gomock.Any(),
					sql.Text("user1@fake.com"),
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				return mock
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code:  new("valid-code-1"),
					State: getState(t, jwtGetter, nil, api.SignUpOptions{}),
				},
				Provider: "fake",
			},
			expectedResponse: controller.ErrorRedirectResponse{
				Headers: struct{ Location string }{
					Location: `^http://localhost:3000\?error=invalid-email-password&errorDescription=Incorrect\+email\+or\+password&state=some-random-state$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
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
						ProviderUserID: "1234567890",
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
						NewPhoneNumber:           pgtype.Text{},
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

				mock.EXPECT().UpdateProviderSession(
					gomock.Any(),
					gomock.Any(),
				).Return(nil)

				return mock
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code:  new("valid-code-1"),
					State: getState(t, jwtGetter, nil, api.SignUpOptions{}),
				},
				Provider: "fake",
			},
			expectedResponse: api.SignInProviderCallbackGet302Response{
				Headers: api.SignInProviderCallbackGet302ResponseHeaders{
					Location: `^http://localhost:3000\?refreshToken=[\w+-]+&state=some-random-state$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			name:   "signin - simple - email found",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUserByProviderID(
					gomock.Any(),
					sql.GetUserByProviderIDParams{
						ProviderID:     "fake",
						ProviderUserID: "1234567890",
					},
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().GetUserByEmail( //nolint:dupl
					gomock.Any(),
					sql.Text("user1@fake.com"),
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
						NewPhoneNumber:           pgtype.Text{},
					}, nil,
				)

				mock.EXPECT().InsertUserProviderByEmail(gomock.Any(),
					sql.InsertUserProviderByEmailParams{
						UserID:         userID,
						ProviderID:     "fake",
						ProviderUserID: "1234567890",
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

				mock.EXPECT().UpdateProviderSession(
					gomock.Any(),
					gomock.Any(),
				).Return(nil)

				return mock
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code:  new("valid-code-1"),
					State: getState(t, jwtGetter, nil, api.SignUpOptions{}),
				},
				Provider: "fake",
			},
			expectedResponse: api.SignInProviderCallbackGet302Response{
				Headers: api.SignInProviderCallbackGet302ResponseHeaders{
					Location: `^http://localhost:3000\?refreshToken=[\w+-]+&state=some-random-state$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{ //nolint:dupl // Table-driven OAuth error cases share the same mock setup.
			name:   "signin - simple - email found - email not verified - refuses to link",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUserByProviderID(
					gomock.Any(),
					sql.GetUserByProviderIDParams{
						ProviderID:     "fake",
						ProviderUserID: "1234567890",
					},
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().GetUserByEmail(
					gomock.Any(),
					sql.Text("user1@fake.com"),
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
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code:  new("valid-code-unverified-email"),
					State: getState(t, jwtGetter, nil, api.SignUpOptions{}),
				},
				Provider: "fake",
			},
			expectedResponse: controller.ErrorRedirectResponse{
				Headers: struct{ Location string }{
					Location: `^http://localhost:3000\?error=unverified-user&errorDescription=User\+is\+not\+verified.&state=some-random-state$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			name: "signin - email found - email not allowed",
			config: func() *controller.Config {
				c := getConfig()
				c.AllowedEmails = []string{"not@anemail.blah"}

				return c
			},
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUserByProviderID(
					gomock.Any(),
					sql.GetUserByProviderIDParams{
						ProviderID:     "fake",
						ProviderUserID: "1234567890",
					},
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().GetUserByEmail(
					gomock.Any(),
					sql.Text("user1@fake.com"),
				).Return(

					sql.AuthUser{
						ID: userID,
						CreatedAt: pgtype.Timestamptz{
							Time: time.Now(),
						},
						Disabled:      false,
						DisplayName:   "Jane",
						Email:         sql.Text("user1@fake.com"),
						EmailVerified: true,
						DefaultRole:   "user",
					}, nil,
				)

				return mock
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code:  new("valid-code-1"),
					State: getState(t, jwtGetter, nil, api.SignUpOptions{}),
				},
				Provider: "fake",
			},
			expectedResponse: controller.ErrorRedirectResponse{
				Headers: struct{ Location string }{
					Location: `^http://localhost:3000\?error=invalid-email-password&errorDescription=Incorrect\+email\+or\+password&state=some-random-state$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{ //nolint:dupl // Table-driven OAuth error cases share the same mock setup.
			name:   "signin - email found - user disabled",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUserByProviderID(
					gomock.Any(),
					sql.GetUserByProviderIDParams{
						ProviderID:     "fake",
						ProviderUserID: "1234567890",
					},
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().GetUserByEmail(
					gomock.Any(),
					sql.Text("user1@fake.com"),
				).Return(

					sql.AuthUser{
						ID: userID,
						CreatedAt: pgtype.Timestamptz{
							Time: time.Now(),
						},
						Disabled:      true,
						DisplayName:   "Jane",
						Email:         sql.Text("user1@fake.com"),
						EmailVerified: true,
						DefaultRole:   "user",
					}, nil,
				)

				return mock
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code:  new("valid-code-1"),
					State: getState(t, jwtGetter, nil, api.SignUpOptions{}),
				},
				Provider: "fake",
			},
			expectedResponse: controller.ErrorRedirectResponse{
				Headers: struct{ Location string }{
					Location: `^http://localhost:3000\?error=disabled-user&errorDescription=User\+is\+disabled&state=some-random-state$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			name:   "signin - user disabled",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUserByProviderID( //nolint:dupl
					gomock.Any(),
					sql.GetUserByProviderIDParams{
						ProviderID:     "fake",
						ProviderUserID: "1234567890",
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
						NewPhoneNumber:           pgtype.Text{},
					}, nil,
				)

				return mock
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code:  new("valid-code-1"),
					State: getState(t, jwtGetter, nil, api.SignUpOptions{}),
				},
				Provider: "fake",
			},
			expectedResponse: controller.ErrorRedirectResponse{
				Headers: struct{ Location string }{
					Location: `^http://localhost:3000\?error=disabled-user&errorDescription=User\+is\+disabled&state=some-random-state$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			name:   "wrong state",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				return mock
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code:  new("valid-code-1"),
					State: "wrong-state",
				},
				Provider: "fake",
			},
			expectedResponse: controller.ErrorRedirectResponse{
				Headers: struct{ Location string }{
					Location: `^http://localhost:3000\?error=invalid-state&errorDescription=Invalid\+state&provider_state=wrong-state$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			// A signed state JWT carrying an unknown `flow` claim must be
			// rejected. This guards against future code minting state with a
			// new flow value that the callback isn't ready to handle, and
			// against a tampered claim being treated as the safe default.
			name:   "invalid flow claim",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				return mock
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code: new("valid-code-1"),
					State: getStateWithFlowAndPKCE(
						t, jwtGetter, nil, api.SignUpOptions{},
						"junk", nil,
					),
				},
				Provider: "fake",
			},
			expectedResponse: controller.ErrorRedirectResponse{
				Headers: struct{ Location string }{
					Location: `^http://localhost:3000\?error=invalid-state&errorDescription=Invalid\+state&provider_state=[\w.-]+$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			name:   "wrong redirect",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				return mock
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code: new("valid-code-1"),
					State: getState(t, jwtGetter, nil, api.SignUpOptions{
						RedirectTo: new("http://now.allowed/redirect/me/here"),
					}),
				},
				Provider: "fake",
			},
			expectedResponse: controller.ErrorRedirectResponse{
				Headers: struct{ Location string }{
					Location: `http://localhost:3000?error=redirectTo-not-allowed&errorDescription=The+value+of+%22options.redirectTo%22+is+not+allowed.`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			name:   "wrong provider",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				return mock
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code:  new("valid-code-1"),
					State: getState(t, jwtGetter, nil, api.SignUpOptions{}),
				},
				Provider: "idontexist",
			},
			expectedResponse: controller.ErrorRedirectResponse{
				Headers: struct{ Location string }{
					Location: `^http://localhost:3000\?error=disabled-endpoint&errorDescription=This\+endpoint\+is\+disabled&state=some-random-state$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			name:   "provider errors",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				return mock
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					State: getState(
						t, jwtGetter, nil, api.SignUpOptions{},
					),
					Error:            new("error-coming-from-provider"),
					ErrorDescription: new("This is an error coming from the provider"),
					ErrorUri:         new("https://example.com/error"),
				},
				Provider: "fake",
			},
			expectedResponse: controller.ErrorRedirectResponse{
				Headers: struct{ Location string }{
					Location: `^http://localhost:3000\?error=oauth-provider-error&errorDescription=Provider\+returned\+an\+error&provider_error=error-coming-from-provider&provider_error_description=This\+is\+an\+error\+coming\+from\+the\+provider&provider_error_url=https%3A%2F%2Fexample.com%2Ferror&state=some-random-state$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			name:   "connect - success",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUser( //nolint:dupl
					gomock.Any(),
					userIDConnect,
				).Return(sql.AuthUser{
					ID: userID,
					CreatedAt: pgtype.Timestamptz{
						Time: time.Now(),
					},
					UpdatedAt:   pgtype.Timestamptz{},
					LastSeen:    pgtype.Timestamptz{},
					Disabled:    false,
					DisplayName: "John",
					AvatarUrl:   "",
					Locale:      "en",
					Email:       sql.Text("fake@gmail.com"),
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
					NewPhoneNumber:           pgtype.Text{},
				}, nil)

				mock.EXPECT().InsertUserProvider(
					gomock.Any(),
					sql.InsertUserProviderParams{
						UserID:         userIDConnect,
						ProviderID:     "fake",
						ProviderUserID: "1234567890",
					},
				).Return(

					sql.AuthUserProvider{
						ID:             userIDConnect,
						CreatedAt:      pgtype.Timestamptz{},
						UpdatedAt:      pgtype.Timestamptz{},
						UserID:         userID,
						AccessToken:    "unset",
						RefreshToken:   pgtype.Text{},
						ProviderID:     "fake",
						ProviderUserID: "1234567890",
					}, nil,
				)

				mock.EXPECT().UpdateProviderSession(
					gomock.Any(),
					gomock.Any(),
				).Return(nil)

				return mock
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code: new("valid-code-1"),
					State: getState(t, jwtGetter, &jwtToken, api.SignUpOptions{
						RedirectTo: new("http://localhost:3000/connect-success"),
					}),
				},
				Provider: "fake",
			},
			expectedResponse: api.SignInProviderCallbackGet302Response{
				Headers: api.SignInProviderCallbackGet302ResponseHeaders{
					Location: `^http://localhost:3000/connect-success\?state=some-random-state$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			// Locks in that the OAuth callback's connect branch ignores the
			// provider's email verification status: the Nhost account is
			// identified by the connect JWT embedded in the state, not by the
			// OAuth email, so an unverified (or unknown) email from the
			// provider must not block linking.
			name:   "connect - success - unverified provider email still links",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUser( //nolint:dupl
					gomock.Any(),
					userIDConnect,
				).Return(sql.AuthUser{
					ID: userID,
					CreatedAt: pgtype.Timestamptz{
						Time: time.Now(),
					},
					UpdatedAt:   pgtype.Timestamptz{},
					LastSeen:    pgtype.Timestamptz{},
					Disabled:    false,
					DisplayName: "John",
					AvatarUrl:   "",
					Locale:      "en",
					Email:       sql.Text("fake@gmail.com"),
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
					NewPhoneNumber:           pgtype.Text{},
				}, nil)

				mock.EXPECT().InsertUserProvider(
					gomock.Any(),
					sql.InsertUserProviderParams{
						UserID:         userIDConnect,
						ProviderID:     "fake",
						ProviderUserID: "1234567890",
					},
				).Return(

					sql.AuthUserProvider{
						ID:             userIDConnect,
						CreatedAt:      pgtype.Timestamptz{},
						UpdatedAt:      pgtype.Timestamptz{},
						UserID:         userID,
						AccessToken:    "unset",
						RefreshToken:   pgtype.Text{},
						ProviderID:     "fake",
						ProviderUserID: "1234567890",
					}, nil,
				)

				mock.EXPECT().UpdateProviderSession(
					gomock.Any(),
					gomock.Any(),
				).Return(nil)

				return mock
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code: new("valid-code-unverified-email"),
					State: getState(t, jwtGetter, &jwtToken, api.SignUpOptions{
						RedirectTo: new("http://localhost:3000/connect-success"),
					}),
				},
				Provider: "fake",
			},
			expectedResponse: api.SignInProviderCallbackGet302Response{
				Headers: api.SignInProviderCallbackGet302ResponseHeaders{
					Location: `^http://localhost:3000/connect-success\?state=some-random-state$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			name:   "connect - user disabled",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUser( //nolint:dupl
					gomock.Any(),
					userIDConnect,
				).Return(sql.AuthUser{
					ID: userIDConnect,
					CreatedAt: pgtype.Timestamptz{
						Time: time.Now(),
					},
					UpdatedAt:   pgtype.Timestamptz{},
					LastSeen:    pgtype.Timestamptz{},
					Disabled:    true,
					DisplayName: "John",
					AvatarUrl:   "",
					Locale:      "en",
					Email:       sql.Text("fake@gmail.com"),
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
					NewPhoneNumber:           pgtype.Text{},
				}, nil)

				return mock
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code: new("valid-code-1"),
					State: getState(t, jwtGetter, &jwtToken, api.SignUpOptions{
						RedirectTo: new("http://localhost:3000/connect-success"),
					}),
				},
				Provider: "fake",
			},
			expectedResponse: controller.ErrorRedirectResponse{
				Headers: struct{ Location string }{
					Location: `^http://localhost:3000/connect-success\?error=disabled-user&errorDescription=User\+is\+disabled&state=some-random-state$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			// Linking a provider identity to the user named by the connect
			// token takes over the account, so the connect token must be the
			// user's own session, never a token issued to an OAuth2 client.
			name:   "connect - rejects an OAuth2 access token",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				return mock.NewMockDBClient(ctrl)
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code: new("valid-code-1"),
					State: getState(
						t,
						jwtGetter,
						new(signTestToken(
							t, jwtGetter, userIDConnect, tokenpurpose.OAuth2AccessToken,
							map[string]any{"aud": "some-client", "scope": "openid"},
						)),
						api.SignUpOptions{
							RedirectTo: new("http://localhost:3000/connect-success"),
						},
					),
				},
				Provider: "fake",
			},
			expectedResponse: controller.ErrorRedirectResponse{
				Headers: struct{ Location string }{
					Location: `^http://localhost:3000/connect-success\?error=invalid-request&errorDescription=The\+request\+payload\+is\+incorrect&state=some-random-state$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			name:   "connect - rejects session with wrong audience",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				return mock.NewMockDBClient(ctrl)
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code: new("valid-code-1"),
					State: getState(t, jwtGetter, new(signTestToken(
						t, jwtGetter, userIDConnect, tokenpurpose.Session,
						map[string]any{"aud": "another-project"},
					)), api.SignUpOptions{RedirectTo: new("http://localhost:3000/connect-success")}),
				},
				Provider: "fake",
			},
			expectedResponse: controller.ErrorRedirectResponse{
				Headers: struct{ Location string }{
					Location: `^http://localhost:3000/connect-success\?error=invalid-request&errorDescription=The\+request\+payload\+is\+incorrect&state=some-random-state$`,
				},
			},
			getControllerOpts: []getControllerOptsFunc{withAudience("project")},
		},
		{
			name:   "connect - user not found",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUser(
					gomock.Any(),
					userIDConnect,
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				return mock
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code: new("valid-code-1"),
					State: getState(t, jwtGetter, &jwtToken, api.SignUpOptions{
						RedirectTo: new("http://localhost:3000/connect-success"),
					}),
				},
				Provider: "fake",
			},
			expectedResponse: controller.ErrorRedirectResponse{
				Headers: struct{ Location string }{
					Location: `^http://localhost:3000/connect-success\?error=invalid-email-password&errorDescription=Incorrect\+email\+or\+password&state=some-random-state$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			name:   "connect - provider already linked",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUser( //nolint:dupl
					gomock.Any(),
					userIDConnect,
				).Return(sql.AuthUser{
					ID: userIDConnect,
					CreatedAt: pgtype.Timestamptz{
						Time: time.Now(),
					},
					UpdatedAt:   pgtype.Timestamptz{},
					LastSeen:    pgtype.Timestamptz{},
					Disabled:    false,
					DisplayName: "John",
					AvatarUrl:   "",
					Locale:      "en",
					Email:       sql.Text("fake@gmail.com"),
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
					NewPhoneNumber:           pgtype.Text{},
				}, nil)

				mock.EXPECT().InsertUserProvider(
					gomock.Any(),
					sql.InsertUserProviderParams{
						UserID:         userIDConnect,
						ProviderID:     "fake",
						ProviderUserID: "1234567890",
					},
				).Return(
					sql.AuthUserProvider{},
					errors.New(`ERROR: duplicate key value violates unique constraint "user_providers_provider_id_provider_user_id_key" (SQLSTATE 23505)`), //nolint:err113
				)

				return mock
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code: new("valid-code-1"),
					State: getState(t, jwtGetter, &jwtToken, api.SignUpOptions{
						RedirectTo: new("http://localhost:3000/connect-success"),
					}),
				},
				Provider: "fake",
			},
			expectedResponse: controller.ErrorRedirectResponse{
				Headers: struct{ Location string }{
					Location: `^http://localhost:3000/connect-success\?error=provider-account-already-linked&errorDescription=This\+provider\+account\+is\+already\+linked\+to\+a\+user&state=some-random-state$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			name:   "connect - invalid JWT",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)
				return mock
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code: new("valid-code-1"),
					State: getState(
						t, jwtGetter, new("invalid-jwt-token"),
						api.SignUpOptions{
							RedirectTo: new("http://localhost:3000/connect-success"),
						},
					),
				},
				Provider: "fake",
			},
			expectedResponse: controller.ErrorRedirectResponse{
				Headers: struct{ Location string }{
					Location: `^http://localhost:3000/connect-success\?error=invalid-request&errorDescription=The\+request\+payload\+is\+incorrect&state=some-random-state$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			name:   "signup - empty email",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUserByProviderID(
					gomock.Any(),
					sql.GetUserByProviderIDParams{
						ProviderID:     "fake",
						ProviderUserID: "9876543210",
					},
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().GetUserByEmail(
					gomock.Any(),
					sql.Text(""),
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().InsertUserWithUserProviderAndRefreshToken(
					gomock.Any(),
					cmpDBParams(
						sql.InsertUserWithUserProviderAndRefreshTokenParams{
							ID:               userID,
							Disabled:         false,
							DisplayName:      "User No Email",
							AvatarUrl:        "https://fake.com/images/profile/user2.jpg",
							Email:            sql.Text(""),
							Ticket:           sql.Text(""),
							TicketExpiresAt:  sql.TimestampTz(time.Now()),
							EmailVerified:    false,
							Locale:           "en",
							DefaultRole:      "user",
							Metadata:         []byte("null"),
							Roles:            []string{"user", "me"},
							RefreshTokenHash: sql.Text("asdadasdasdasd"),
							RefreshTokenExpiresAt: sql.TimestampTz(
								time.Now().Add(30 * 24 * time.Hour),
							),
							ProviderID:     "fake",
							ProviderUserID: "9876543210",
						},
						cmpopts.IgnoreFields(
							sql.InsertUserWithUserProviderAndRefreshTokenParams{},
							"ID",
						),
					),
				).Return(insertResponse, nil)

				mock.EXPECT().UpdateProviderSession(
					gomock.Any(),
					gomock.Any(),
				).Return(nil)

				return mock
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code:  new("valid-code-empty-email"),
					State: getState(t, jwtGetter, nil, api.SignUpOptions{}),
				},
				Provider: "fake",
			},
			expectedResponse: api.SignInProviderCallbackGet302Response{
				Headers: api.SignInProviderCallbackGet302ResponseHeaders{
					Location: `^http://localhost:3000\?refreshToken=[\w+-]+&state=some-random-state$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{ //nolint:dupl
			name: "signup - empty email with signup disabled",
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
						ProviderUserID: "9876543210",
					},
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().GetUserByEmail(
					gomock.Any(),
					sql.Text(""),
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				return mock
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code:  new("valid-code-empty-email"),
					State: getState(t, jwtGetter, nil, api.SignUpOptions{}),
				},
				Provider: "fake",
			},
			expectedResponse: controller.ErrorRedirectResponse{
				Headers: struct{ Location string }{
					Location: `^http://localhost:3000\?error=signup-disabled&errorDescription=Sign\+up\+is\+disabled.&state=some-random-state$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			name: "signup - empty email with new users disabled",
			config: func() *controller.Config {
				c := getConfig()
				c.DisableNewUsers = true

				return c
			},
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUserByProviderID(
					gomock.Any(),
					sql.GetUserByProviderIDParams{
						ProviderID:     "fake",
						ProviderUserID: "9876543210",
					},
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().GetUserByEmail(
					gomock.Any(),
					sql.Text(""),
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().InsertUserWithUserProvider(
					gomock.Any(),
					cmpDBParams(
						sql.InsertUserWithUserProviderParams{
							ID:              userID,
							Disabled:        true,
							DisplayName:     "User No Email",
							AvatarUrl:       "https://fake.com/images/profile/user2.jpg",
							Email:           pgtype.Text{},
							Ticket:          sql.Text(""),
							TicketExpiresAt: sql.TimestampTz(time.Now()),
							EmailVerified:   false,
							Locale:          "en",
							DefaultRole:     "user",
							Metadata:        []byte("null"),
							Roles:           []string{"user", "me"},
							ProviderID:      "fake",
							ProviderUserID:  "9876543210",
						},
						cmpopts.IgnoreFields(
							sql.InsertUserWithUserProviderParams{},
							"ID",
						),
					),
				).Return(userID, nil)

				return mock
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code:  new("valid-code-empty-email"),
					State: getState(t, jwtGetter, nil, api.SignUpOptions{}),
				},
				Provider: "fake",
			},
			expectedResponse: controller.ErrorRedirectResponse{
				Headers: struct{ Location string }{
					Location: `^http://localhost:3000\?error=disabled-user&errorDescription=User\+is\+disabled&state=some-random-state$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			name:   "pkce - signin - existing user - no session created",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUserByProviderID( //nolint:dupl
					gomock.Any(),
					sql.GetUserByProviderIDParams{
						ProviderID:     "fake",
						ProviderUserID: "1234567890",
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
						NewPhoneNumber:           pgtype.Text{},
					}, nil,
				)

				// PKCE: no InsertRefreshtoken, no GetUserRoles, no UpdateUserLastSeen
				mock.EXPECT().InsertPKCEAuthorizationCode(
					gomock.Any(),
					gomock.Any(),
				).Return(sql.AuthPkceAuthorizationCode{}, nil)

				mock.EXPECT().UpdateProviderSession(
					gomock.Any(),
					gomock.Any(),
				).Return(nil)

				return mock
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code: new("valid-code-1"),
					State: getStateWithPKCE(
						t, jwtGetter, nil, api.SignUpOptions{},
						ptr("E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"),
					),
				},
				Provider: "fake",
			},
			expectedResponse: api.SignInProviderCallbackGet302Response{
				Headers: api.SignInProviderCallbackGet302ResponseHeaders{
					Location: `^http://localhost:3000\?code=[\w-]+&state=some-random-state$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			name:   "pkce - signup - new user - no session created",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient { //nolint:dupl
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUserByProviderID(
					gomock.Any(),
					sql.GetUserByProviderIDParams{
						ProviderID:     "fake",
						ProviderUserID: "1234567890",
					},
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().GetUserByEmail(
					gomock.Any(),
					sql.Text("user1@fake.com"),
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				// PKCE signup: InsertUserWithUserProvider (no refresh token)
				mock.EXPECT().InsertUserWithUserProvider(
					gomock.Any(),
					cmpDBParams(
						sql.InsertUserWithUserProviderParams{
							ID:              userID,
							Disabled:        false,
							DisplayName:     "User One",
							AvatarUrl:       "https://fake.com/images/profile/user1.jpg",
							Email:           sql.Text("user1@fake.com"),
							Ticket:          pgtype.Text{},
							TicketExpiresAt: sql.TimestampTz(time.Now()),
							EmailVerified:   true,
							Locale:          "en",
							DefaultRole:     "user",
							Metadata:        []byte("null"),
							Roles:           []string{"user", "me"},
							ProviderID:      "fake",
							ProviderUserID:  "1234567890",
						},
						cmpopts.IgnoreFields(
							sql.InsertUserWithUserProviderParams{},
							"ID",
						),
					),
				).Return(userID, nil)

				// PKCE: no InsertRefreshtoken, no GetUserRoles, no UpdateUserLastSeen
				mock.EXPECT().InsertPKCEAuthorizationCode(
					gomock.Any(),
					gomock.Any(),
				).Return(sql.AuthPkceAuthorizationCode{}, nil)

				mock.EXPECT().UpdateProviderSession(
					gomock.Any(),
					gomock.Any(),
				).Return(nil)

				return mock
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code: new("valid-code-1"),
					State: getStateWithPKCE(
						t, jwtGetter, nil, api.SignUpOptions{},
						ptr("E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"),
					),
				},
				Provider: "fake",
			},
			expectedResponse: api.SignInProviderCallbackGet302Response{
				Headers: api.SignInProviderCallbackGet302ResponseHeaders{
					Location: `^http://localhost:3000\?code=[\w-]+&state=some-random-state$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			name: "pkce - signin - auto-signup disabled - user not found",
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
						ProviderUserID: "1234567890",
					},
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().GetUserByEmail(
					gomock.Any(),
					sql.Text("user1@fake.com"),
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				return mock
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code: new("valid-code-1"),
					State: getStateWithPKCE(
						t, jwtGetter, nil, api.SignUpOptions{},
						ptr("E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"),
					),
				},
				Provider: "fake",
			},
			expectedResponse: controller.ErrorRedirectResponse{
				Headers: struct{ Location string }{
					Location: `^http://localhost:3000\?error=invalid-email-password&errorDescription=Incorrect\+email\+or\+password&state=some-random-state$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			name: "pkce - signup - auto-signup disabled - new user",
			config: func() *controller.Config {
				c := getConfig()
				c.DisableAutoSignup = true

				return c
			},
			db: func(ctrl *gomock.Controller) controller.DBClient { //nolint:dupl
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUserByProviderID(
					gomock.Any(),
					sql.GetUserByProviderIDParams{
						ProviderID:     "fake",
						ProviderUserID: "1234567890",
					},
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().GetUserByEmail(
					gomock.Any(),
					sql.Text("user1@fake.com"),
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().InsertUserWithUserProvider(
					gomock.Any(),
					cmpDBParams(
						sql.InsertUserWithUserProviderParams{
							ID:              userID,
							Disabled:        false,
							DisplayName:     "User One",
							AvatarUrl:       "https://fake.com/images/profile/user1.jpg",
							Email:           sql.Text("user1@fake.com"),
							Ticket:          pgtype.Text{},
							TicketExpiresAt: sql.TimestampTz(time.Now()),
							EmailVerified:   true,
							Locale:          "en",
							DefaultRole:     "user",
							Metadata:        []byte("null"),
							Roles:           []string{"user", "me"},
							ProviderID:      "fake",
							ProviderUserID:  "1234567890",
						},
						cmpopts.IgnoreFields(
							sql.InsertUserWithUserProviderParams{},
							"ID",
						),
					),
				).Return(userID, nil)

				mock.EXPECT().InsertPKCEAuthorizationCode(
					gomock.Any(),
					gomock.Any(),
				).Return(sql.AuthPkceAuthorizationCode{}, nil)

				mock.EXPECT().UpdateProviderSession(
					gomock.Any(),
					gomock.Any(),
				).Return(nil)

				return mock
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code: new("valid-code-1"),
					State: getStateWithSignupAndPKCE(
						t, jwtGetter, nil, api.SignUpOptions{},
						true, ptr("E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"),
					),
				},
				Provider: "fake",
			},
			expectedResponse: api.SignInProviderCallbackGet302Response{
				Headers: api.SignInProviderCallbackGet302ResponseHeaders{
					Location: `^http://localhost:3000\?code=[\w-]+&state=some-random-state$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			name:   "pkce - signup - existing user - user-already-exists",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUserByProviderID(
					gomock.Any(),
					sql.GetUserByProviderIDParams{
						ProviderID:     "fake",
						ProviderUserID: "1234567890",
					},
				).Return(sql.AuthUser{
					ID:          userID,
					DisplayName: "Jane",
					Email:       sql.Text("user1@fake.com"),
				}, nil)

				return mock
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code: new("valid-code-1"),
					State: getStateWithSignupAndPKCE(
						t, jwtGetter, nil, api.SignUpOptions{},
						true, ptr("E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"),
					),
				},
				Provider: "fake",
			},
			expectedResponse: controller.ErrorRedirectResponse{
				Headers: struct{ Location string }{
					Location: `^http://localhost:3000\?error=user-already-exists&errorDescription=User\+already\+exists&state=some-random-state$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			name:   "pkce - signin - email found - provider linked",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUserByProviderID(
					gomock.Any(),
					sql.GetUserByProviderIDParams{
						ProviderID:     "fake",
						ProviderUserID: "1234567890",
					},
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().GetUserByEmail( //nolint:dupl
					gomock.Any(),
					sql.Text("user1@fake.com"),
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
						NewPhoneNumber:           pgtype.Text{},
					}, nil,
				)

				// Provider not found by ID, so it should be linked
				mock.EXPECT().InsertUserProviderByEmail(gomock.Any(),
					sql.InsertUserProviderByEmailParams{
						UserID:         userID,
						ProviderID:     "fake",
						ProviderUserID: "1234567890",
					},
				).Return(userID, nil)

				// PKCE: no InsertRefreshtoken, no GetUserRoles, no UpdateUserLastSeen
				mock.EXPECT().InsertPKCEAuthorizationCode(
					gomock.Any(),
					gomock.Any(),
				).Return(sql.AuthPkceAuthorizationCode{}, nil)

				mock.EXPECT().UpdateProviderSession(
					gomock.Any(),
					gomock.Any(),
				).Return(nil)

				return mock
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code: new("valid-code-1"),
					State: getStateWithPKCE(
						t, jwtGetter, nil, api.SignUpOptions{},
						ptr("E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"),
					),
				},
				Provider: "fake",
			},
			expectedResponse: api.SignInProviderCallbackGet302Response{
				Headers: api.SignInProviderCallbackGet302ResponseHeaders{
					Location: `^http://localhost:3000\?code=[\w-]+&state=some-random-state$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			name:   "pkce - signin - email found - email not verified - refuses to link",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUserByProviderID(
					gomock.Any(),
					sql.GetUserByProviderIDParams{
						ProviderID:     "fake",
						ProviderUserID: "1234567890",
					},
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().GetUserByEmail(
					gomock.Any(),
					sql.Text("user1@fake.com"),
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
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code: new("valid-code-unverified-email"),
					State: getStateWithPKCE(
						t, jwtGetter, nil, api.SignUpOptions{},
						ptr("E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"),
					),
				},
				Provider: "fake",
			},
			expectedResponse: controller.ErrorRedirectResponse{
				Headers: struct{ Location string }{
					Location: `^http://localhost:3000\?error=unverified-user&errorDescription=User\+is\+not\+verified.&state=some-random-state$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			name: "pkce - signup - disable new users",
			config: func() *controller.Config {
				c := getConfig()
				c.DisableNewUsers = true

				return c
			},
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUserByProviderID(
					gomock.Any(),
					sql.GetUserByProviderIDParams{
						ProviderID:     "fake",
						ProviderUserID: "1234567890",
					},
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().GetUserByEmail(
					gomock.Any(),
					sql.Text("user1@fake.com"),
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().InsertUserWithUserProvider(
					gomock.Any(),
					cmpDBParams(
						sql.InsertUserWithUserProviderParams{
							ID:              userID,
							Disabled:        true,
							DisplayName:     "User One",
							AvatarUrl:       "https://fake.com/images/profile/user1.jpg",
							Email:           sql.Text("user1@fake.com"),
							Ticket:          pgtype.Text{},
							TicketExpiresAt: sql.TimestampTz(time.Now()),
							EmailVerified:   true,
							Locale:          "en",
							DefaultRole:     "user",
							Metadata:        []byte("null"),
							Roles:           []string{"user", "me"},
							ProviderID:      "fake",
							ProviderUserID:  "1234567890",
						},
						cmpopts.IgnoreFields(
							sql.InsertUserWithUserProviderParams{},
							"ID",
						),
					),
				).Return(userID, nil)

				return mock
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code: new("valid-code-1"),
					State: getStateWithPKCE(
						t, jwtGetter, nil, api.SignUpOptions{},
						ptr("E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"),
					),
				},
				Provider: "fake",
			},
			expectedResponse: controller.ErrorRedirectResponse{
				Headers: struct{ Location string }{
					Location: `^http://localhost:3000\?error=disabled-user&errorDescription=User\+is\+disabled&state=some-random-state$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			name: "pkce - signup - disable new users - empty email",
			config: func() *controller.Config {
				c := getConfig()
				c.DisableNewUsers = true

				return c
			},
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				mock.EXPECT().GetUserByProviderID(
					gomock.Any(),
					sql.GetUserByProviderIDParams{
						ProviderID:     "fake",
						ProviderUserID: "9876543210",
					},
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().GetUserByEmail(
					gomock.Any(),
					sql.Text(""),
				).Return(sql.AuthUser{}, pgx.ErrNoRows)

				mock.EXPECT().InsertUserWithUserProvider(
					gomock.Any(),
					cmpDBParams(
						sql.InsertUserWithUserProviderParams{
							ID:              userID,
							Disabled:        true,
							DisplayName:     "User No Email",
							AvatarUrl:       "https://fake.com/images/profile/user2.jpg",
							Email:           pgtype.Text{},
							Ticket:          pgtype.Text{},
							TicketExpiresAt: sql.TimestampTz(time.Now()),
							EmailVerified:   false,
							Locale:          "en",
							DefaultRole:     "user",
							Metadata:        []byte("null"),
							Roles:           []string{"user", "me"},
							ProviderID:      "fake",
							ProviderUserID:  "9876543210",
						},
						cmpopts.IgnoreFields(
							sql.InsertUserWithUserProviderParams{},
							"ID",
						),
					),
				).Return(userID, nil)

				return mock
			},
			request: api.SignInProviderCallbackGetRequestObject{
				Params: api.SignInProviderCallbackGetParams{
					Code: new("valid-code-empty-email"),
					State: getStateWithPKCE(
						t, jwtGetter, nil, api.SignUpOptions{},
						ptr("E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"),
					),
				},
				Provider: "fake",
			},
			expectedResponse: controller.ErrorRedirectResponse{
				Headers: struct{ Location string }{
					Location: `^http://localhost:3000\?error=disabled-user&errorDescription=User\+is\+disabled&state=some-random-state$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},
	}

	locationPattern := cmp.FilterPath(func(p cmp.Path) bool {
		if last := p.Last(); last != nil {
			return last.String() == ".Location"
		}

		return false
	}, RegexpComparer())

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)

			c, _ := getController(t, ctrl, tc.config, tc.db, tc.getControllerOpts...)

			assertRequest(
				tc.sessionRequestContext(t.Context(), http.MethodGet),
				t,
				c.SignInProviderCallbackGet,
				tc.request,
				tc.expectedResponse,
				locationPattern,
			)
		})
	}

	t.Run("signup POST", func(t *testing.T) {
		t.Parallel()

		c, _ := getController(t, gomock.NewController(t), signup.config, signup.db)

		assertRequest[api.SignInProviderCallbackPostRequestObject, api.SignInProviderCallbackPostResponseObject](
			signup.sessionRequestContext(t.Context(), http.MethodPost),
			t,
			c.SignInProviderCallbackPost,
			api.SignInProviderCallbackPostRequestObject{
				Provider: api.SignInProviderCallbackPostParamsProvider(signup.request.Provider),
				Body: &api.SignInProviderCallbackPostFormdataRequestBody{
					Code:  signup.request.Params.Code,
					State: signup.request.Params.State,
				},
			},
			api.SignInProviderCallbackPost302Response{
				Headers: api.SignInProviderCallbackPost302ResponseHeaders{Location: signupRedirect},
			},
			locationPattern,
		)
	})
}
