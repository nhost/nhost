package controller_test

import (
	"testing"

	"github.com/nhost/nhost/services/auth/go/api"
	"github.com/nhost/nhost/services/auth/go/controller"
	"github.com/nhost/nhost/services/auth/go/controller/mock"
	"github.com/nhost/nhost/services/auth/go/providers"
	"github.com/nhost/nhost/services/auth/go/testhelpers"
	"go.uber.org/mock/gomock"
)

func TestSignUpProviderStateAudience(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name, audience, expected string
	}{
		{"configured", "https://local.nhost.run", "https://local.nhost.run/auth/provider-callback"},
		{"unset", "", ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			c, getter := getController(
				t, gomock.NewController(t), getConfig,
				func(ctrl *gomock.Controller) controller.DBClient {
					return mock.NewMockDBClient(ctrl)
				},
				withAudience(tc.audience),
			)

			resp, err := c.SignUpProvider(t.Context(), api.SignUpProviderRequestObject{
				Params: api.SignUpProviderParams{}, Provider: "fake",
			})
			if err != nil {
				t.Fatal(err)
			}

			redirect, ok := resp.(api.SignUpProvider302Response)
			if !ok {
				t.Fatalf("expected provider redirect, got %T", resp)
			}

			assertProviderStateRedirectAudience(t, redirect.Headers.Location, getter, tc.expected)
		})
	}
}

func TestSignUpProvider(t *testing.T) {
	t.Parallel()

	cases := []testRequest[api.SignUpProviderRequestObject, api.SignUpProviderResponseObject]{
		{
			name:   "success",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				return mock
			},
			request: api.SignUpProviderRequestObject{
				Params:   api.SignUpProviderParams{},
				Provider: "fake",
			},
			expectedResponse: api.SignUpProvider302Response{
				Headers: api.SignUpProvider302ResponseHeaders{
					Location: `^https://accounts.fake.com/o/oauth2/auth\?client_id=client-id&redirect_uri=https%3A%2F%2Fauth.nhost.dev%2Fsignin%2Fprovider%2Ffake%2Fcallback&response_type=code&scope=openid\+email\+profile&state=.*$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			name:   "success with options and state",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				return mock
			},
			request: api.SignUpProviderRequestObject{
				Params: api.SignUpProviderParams{
					AllowedRoles:           &[]string{"admin", "user"},
					DefaultRole:            new("admin"),
					DisplayName:            new("Test User"),
					Locale:                 new("es"),
					Metadata:               new(map[string]any{"key": "value"}),
					RedirectTo:             new("http://localhost:3000/redirect"),
					State:                  new("custom-state"),
					ProviderSpecificParams: nil,
				},
				Provider: "fake",
			},
			expectedResponse: api.SignUpProvider302Response{
				Headers: api.SignUpProvider302ResponseHeaders{
					Location: `^https://accounts.fake.com/o/oauth2/auth\?client_id=client-id&redirect_uri=https%3A%2F%2Fauth.nhost.dev%2Fsignin%2Fprovider%2Ffake%2Fcallback&response_type=code&scope=openid\+email\+profile&state=.*$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			name:   "success with code challenge",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				return mock
			},
			request: api.SignUpProviderRequestObject{
				Params: api.SignUpProviderParams{
					CodeChallenge: ptr("E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"),
				},
				Provider: "fake",
			},
			expectedResponse: api.SignUpProvider302Response{
				Headers: api.SignUpProvider302ResponseHeaders{
					Location: `^https://accounts.fake.com/o/oauth2/auth\?client_id=client-id&redirect_uri=https%3A%2F%2Fauth.nhost.dev%2Fsignin%2Fprovider%2Ffake%2Fcallback&response_type=code&scope=openid\+email\+profile&state=.*$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			name:   "invalid code challenge format",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				return mock
			},
			request: api.SignUpProviderRequestObject{
				Params: api.SignUpProviderParams{
					CodeChallenge: ptr("too-short"),
				},
				Provider: "fake",
			},
			expectedResponse: controller.ErrorResponse{
				Error:   "invalid-request",
				Message: "The request payload is incorrect",
				Status:  400,
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			name:   "redirectTo not allowed",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				return mock
			},
			request: api.SignUpProviderRequestObject{
				Params: api.SignUpProviderParams{
					RedirectTo: new("http://not.allowed.com"),
				},
				Provider: "not-enabled",
			},
			expectedResponse: controller.ErrorResponse{
				Error:   "redirectTo-not-allowed",
				Message: `The value of "options.redirectTo" is not allowed.`,
				Status:  400,
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			name:   "provider not enabled",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				return mock
			},
			request: api.SignUpProviderRequestObject{
				Params:   api.SignUpProviderParams{},
				Provider: "not-enabled",
			},
			expectedResponse: controller.ErrorRedirectResponse{
				Headers: struct {
					Location string
				}{
					Location: `http://localhost:3000?error=disabled-endpoint&errorDescription=This+endpoint+is+disabled`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			name: "signup disabled",
			config: func() *controller.Config {
				c := getConfig()
				c.DisableSignup = true

				return c
			},
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				return mock
			},
			request: api.SignUpProviderRequestObject{
				Params:   api.SignUpProviderParams{},
				Provider: "fake",
			},
			expectedResponse: controller.ErrorResponse{
				Error:   "signup-disabled",
				Message: "Sign up is disabled.",
				Status:  403,
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			name:   "success with upstreamParams forwarded to provider",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				return mock
			},
			request: api.SignUpProviderRequestObject{
				Params: api.SignUpProviderParams{
					UpstreamParams: &api.UpstreamAuthParams{
						"prompt":     "select_account",
						"login_hint": "user@example.com",
					},
				},
				Provider: "fake",
			},
			expectedResponse: api.SignUpProvider302Response{
				Headers: api.SignUpProvider302ResponseHeaders{
					Location: `^https://accounts.fake.com/o/oauth2/auth\?client_id=client-id&login_hint=user%40example.com&prompt=select_account&redirect_uri=https%3A%2F%2Fauth.nhost.dev%2Fsignin%2Fprovider%2Ffake%2Fcallback&response_type=code&scope=openid\+email\+profile&state=.*$`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},

		{
			name:   "reserved upstreamParams key is rejected",
			config: getConfig,
			db: func(ctrl *gomock.Controller) controller.DBClient {
				mock := mock.NewMockDBClient(ctrl)

				return mock
			},
			request: api.SignUpProviderRequestObject{
				Params: api.SignUpProviderParams{
					UpstreamParams: &api.UpstreamAuthParams{
						"redirect_uri": "https://evil.example.com",
					},
				},
				Provider: "fake",
			},
			expectedResponse: controller.ErrorRedirectResponse{
				Headers: struct {
					Location string
				}{
					Location: `http://localhost:3000?error=invalid-request&errorDescription=The+request+payload+is+incorrect`,
				},
			},
			expectedJWT:       nil,
			jwtTokenFn:        nil,
			getControllerOpts: nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)

			c, jwtGetter := getController(t, ctrl, tc.config, tc.db, tc.getControllerOpts...)

			response := assertRequest(
				t.Context(),
				t,
				c.SignUpProvider,
				tc.request,
				tc.expectedResponse,
				testhelpers.FilterPathLast([]string{".Location"}, RegexpComparer()),
				testhelpers.FilterPathLast([]string{".SetCookie"}, RegexpComparer()),
			)

			assertSignUpProviderState(
				t, jwtGetter, response, tc.request.Params, tc.config().ClientURL.String(),
			)
		})
	}
}

func assertSignUpProviderState(
	t *testing.T,
	jwtGetter *controller.JWTGetter,
	response api.SignUpProviderResponseObject,
	params api.SignUpProviderParams,
	defaultRedirectTo string,
) {
	t.Helper()

	redirect, ok := response.(api.SignUpProvider302Response)
	if !ok {
		return
	}

	assertProviderRedirectState(
		t, jwtGetter, redirect.Headers.Location, defaultRedirectTo,
		providers.State{
			Connect: nil,
			Options: &api.SignUpOptions{
				AllowedRoles: params.AllowedRoles,
				DefaultRole:  params.DefaultRole,
				DisplayName:  params.DisplayName,
				Locale:       params.Locale,
				Metadata:     params.Metadata,
				RedirectTo:   params.RedirectTo,
			},
			State:         params.State,
			Flow:          providers.FlowSignup,
			CodeChallenge: params.CodeChallenge,
		},
	)
}
