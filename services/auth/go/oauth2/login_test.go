package oauth2_test

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/nhost/nhost/services/auth/go/api"
	"github.com/nhost/nhost/services/auth/go/oauth2"
	"github.com/nhost/nhost/services/auth/go/oauth2/mock"
	"github.com/nhost/nhost/services/auth/go/sql"
	"go.uber.org/mock/gomock"
)

func TestGetLoginRequest(t *testing.T) {
	t.Parallel()

	logger := slog.Default()
	requestID := uuid.MustParse("db477732-48fa-4289-b694-2886a646b6eb")
	clientID := "test-client"
	redirectURI := "https://example.com/callback"

	validAuthReq := sql.AuthOauth2AuthRequest{
		ID:          requestID,
		ClientID:    clientID,
		Scopes:      []string{"openid", "profile"},
		RedirectUri: redirectURI,
		ExpiresAt:   sql.TimestampTz(time.Now().Add(time.Hour)),
	}

	cases := []struct {
		name             string
		db               func(ctrl *gomock.Controller) *mock.MockDBClient
		signer           func(ctrl *gomock.Controller) *mock.MockSigner
		expectedResponse *api.OAuth2LoginResponse
		expectedErr      *oauth2.Error
	}{
		{
			name: "error - auth request not found",
			db: func(ctrl *gomock.Controller) *mock.MockDBClient {
				m := mock.NewMockDBClient(ctrl)
				m.EXPECT().GetOAuth2AuthRequest(gomock.Any(), requestID).
					Return(sql.AuthOauth2AuthRequest{}, pgx.ErrNoRows)

				return m
			},
			signer: func(ctrl *gomock.Controller) *mock.MockSigner {
				m := mock.NewMockSigner(ctrl)
				return m
			},
			expectedResponse: nil,
			expectedErr: &oauth2.Error{
				Err:         "invalid_request",
				Description: "Unknown authorization request",
			},
		},
		{
			name: "error - database error getting auth request",
			db: func(ctrl *gomock.Controller) *mock.MockDBClient {
				m := mock.NewMockDBClient(ctrl)
				m.EXPECT().GetOAuth2AuthRequest(gomock.Any(), requestID).
					Return(
						sql.AuthOauth2AuthRequest{},
						errors.New("connection refused"), //nolint:err113
					)

				return m
			},
			signer: func(ctrl *gomock.Controller) *mock.MockSigner {
				m := mock.NewMockSigner(ctrl)
				return m
			},
			expectedResponse: nil,
			expectedErr: &oauth2.Error{
				Err:         "server_error",
				Description: "Internal server error",
			},
		},
		{
			name: "error - auth request expired",
			db: func(ctrl *gomock.Controller) *mock.MockDBClient {
				m := mock.NewMockDBClient(ctrl)

				expiredAuthReq := validAuthReq
				expiredAuthReq.ExpiresAt = sql.TimestampTz(time.Now().Add(-time.Hour))

				m.EXPECT().GetOAuth2AuthRequest(gomock.Any(), requestID).
					Return(expiredAuthReq, nil)

				return m
			},
			signer: func(ctrl *gomock.Controller) *mock.MockSigner {
				m := mock.NewMockSigner(ctrl)
				return m
			},
			expectedResponse: nil,
			expectedErr: &oauth2.Error{
				Err:         "invalid_request",
				Description: "Authorization request expired",
			},
		},
		{
			name: "error - auth request already completed",
			db: func(ctrl *gomock.Controller) *mock.MockDBClient {
				m := mock.NewMockDBClient(ctrl)

				completedAuthReq := validAuthReq
				completedAuthReq.Done = true

				m.EXPECT().GetOAuth2AuthRequest(gomock.Any(), requestID).
					Return(completedAuthReq, nil)

				return m
			},
			signer:           mock.NewMockSigner,
			expectedResponse: nil,
			expectedErr: &oauth2.Error{
				Err:         "invalid_request",
				Description: "Authorization request already completed",
			},
		},
		{
			name: "error - database error getting client",
			db: func(ctrl *gomock.Controller) *mock.MockDBClient {
				m := mock.NewMockDBClient(ctrl)
				m.EXPECT().GetOAuth2AuthRequest(gomock.Any(), requestID).
					Return(validAuthReq, nil)
				m.EXPECT().GetOAuth2ClientByClientID(gomock.Any(), clientID).
					Return(
						sql.AuthOauth2Client{},
						errors.New("connection refused"), //nolint:err113
					)

				return m
			},
			signer: func(ctrl *gomock.Controller) *mock.MockSigner {
				m := mock.NewMockSigner(ctrl)
				return m
			},
			expectedResponse: nil,
			expectedErr: &oauth2.Error{
				Err:         "server_error",
				Description: "Internal server error",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)

			mockDB := tc.db(ctrl)
			mockSigner := tc.signer(ctrl)

			provider := oauth2.NewProvider(
				mockDB, mockSigner, nil, nil,
				oauth2.Config{},
				nil,
			)

			gotResp, gotErr := provider.GetLoginRequest(
				context.Background(), requestID, logger,
			)

			if diff := cmp.Diff(tc.expectedErr, gotErr); diff != "" {
				t.Errorf("error mismatch (-want +got):\n%s", diff)
			}

			if diff := cmp.Diff(tc.expectedResponse, gotResp); diff != "" {
				t.Errorf("response mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestCompleteLogin(t *testing.T) { //nolint:maintidx,gocognit,cyclop
	t.Parallel()

	logger := slog.Default()
	requestID := uuid.MustParse("db477732-48fa-4289-b694-2886a646b6eb")
	userID := uuid.MustParse("a1b2c3d4-e5f6-7890-abcd-ef1234567890")
	clientID := "test-client"
	redirectURI := "https://example.com/callback"
	issuer := "https://auth.example.com"

	validAuthReq := sql.AuthOauth2AuthRequest{
		ID:          requestID,
		ClientID:    clientID,
		Scopes:      []string{"openid", "profile"},
		RedirectUri: redirectURI,
		ExpiresAt:   sql.TimestampTz(time.Now().Add(time.Hour)),
		Done:        false,
	}

	cases := []struct {
		name        string
		db          func(ctrl *gomock.Controller) *mock.MockDBClient
		signer      func(ctrl *gomock.Controller) *mock.MockSigner
		expectedErr *oauth2.Error
		verifyResp  func(t *testing.T, resp *api.OAuth2LoginCompleteResponse)
	}{
		{
			name: "success - without state",
			db: func(ctrl *gomock.Controller) *mock.MockDBClient {
				m := mock.NewMockDBClient(ctrl)
				m.EXPECT().GetOAuth2AuthRequest(gomock.Any(), requestID).
					Return(validAuthReq, nil)
				m.EXPECT().CompleteOAuth2LoginAndInsertCode(gomock.Any(), gomock.Any()).
					Return(sql.AuthOauth2AuthorizationCode{}, nil)

				return m
			},
			signer: func(ctrl *gomock.Controller) *mock.MockSigner {
				m := mock.NewMockSigner(ctrl)
				m.EXPECT().Issuer().Return(issuer)

				return m
			},
			expectedErr: nil,
			verifyResp: func(t *testing.T, resp *api.OAuth2LoginCompleteResponse) {
				t.Helper()

				if resp == nil {
					t.Fatal("expected non-nil response")
				}

				parsed, err := url.Parse(resp.RedirectUri)
				if err != nil {
					t.Fatalf("failed to parse redirect URI: %v", err)
				}

				if parsed.Scheme+"://"+parsed.Host+parsed.Path != redirectURI {
					t.Errorf(
						"expected base URI %q, got %q",
						redirectURI,
						parsed.Scheme+"://"+parsed.Host+parsed.Path,
					)
				}

				q := parsed.Query()

				if q.Get("code") == "" {
					t.Error("expected code query parameter to be set")
				}

				if q.Get("iss") != issuer {
					t.Errorf("expected iss %q, got %q", issuer, q.Get("iss"))
				}

				if q.Has("state") {
					t.Error("expected state query parameter to be absent")
				}
			},
		},
		{
			name: "success - with state",
			db: func(ctrl *gomock.Controller) *mock.MockDBClient {
				m := mock.NewMockDBClient(ctrl)

				authReqWithState := validAuthReq
				authReqWithState.State = pgtype.Text{String: "some-state", Valid: true}

				m.EXPECT().GetOAuth2AuthRequest(gomock.Any(), requestID).
					Return(authReqWithState, nil)
				m.EXPECT().CompleteOAuth2LoginAndInsertCode(gomock.Any(), gomock.Any()).
					Return(sql.AuthOauth2AuthorizationCode{}, nil)

				return m
			},
			signer: func(ctrl *gomock.Controller) *mock.MockSigner {
				m := mock.NewMockSigner(ctrl)
				m.EXPECT().Issuer().Return(issuer)

				return m
			},
			expectedErr: nil,
			verifyResp: func(t *testing.T, resp *api.OAuth2LoginCompleteResponse) {
				t.Helper()

				if resp == nil {
					t.Fatal("expected non-nil response")
				}

				parsed, err := url.Parse(resp.RedirectUri)
				if err != nil {
					t.Fatalf("failed to parse redirect URI: %v", err)
				}

				q := parsed.Query()

				if q.Get("code") == "" {
					t.Error("expected code query parameter to be set")
				}

				if q.Get("iss") != issuer {
					t.Errorf("expected iss %q, got %q", issuer, q.Get("iss"))
				}

				if q.Get("state") != "some-state" {
					t.Errorf("expected state 'some-state', got %q", q.Get("state"))
				}
			},
		},
		{
			name: "success - with empty state (not included in redirect)",
			db: func(ctrl *gomock.Controller) *mock.MockDBClient {
				m := mock.NewMockDBClient(ctrl)

				authReqEmptyState := validAuthReq
				authReqEmptyState.State = pgtype.Text{String: "", Valid: true}

				m.EXPECT().GetOAuth2AuthRequest(gomock.Any(), requestID).
					Return(authReqEmptyState, nil)
				m.EXPECT().CompleteOAuth2LoginAndInsertCode(gomock.Any(), gomock.Any()).
					Return(sql.AuthOauth2AuthorizationCode{}, nil)

				return m
			},
			signer: func(ctrl *gomock.Controller) *mock.MockSigner {
				m := mock.NewMockSigner(ctrl)
				m.EXPECT().Issuer().Return(issuer)

				return m
			},
			expectedErr: nil,
			verifyResp: func(t *testing.T, resp *api.OAuth2LoginCompleteResponse) {
				t.Helper()

				if resp == nil {
					t.Fatal("expected non-nil response")
				}

				parsed, err := url.Parse(resp.RedirectUri)
				if err != nil {
					t.Fatalf("failed to parse redirect URI: %v", err)
				}

				if parsed.Query().Has("state") {
					t.Error("expected state query parameter to be absent for empty state")
				}
			},
		},
		{
			name: "success - with invalid state (Valid=false, not included in redirect)",
			db: func(ctrl *gomock.Controller) *mock.MockDBClient {
				m := mock.NewMockDBClient(ctrl)

				authReqInvalidState := validAuthReq
				authReqInvalidState.State = pgtype.Text{}

				m.EXPECT().GetOAuth2AuthRequest(gomock.Any(), requestID).
					Return(authReqInvalidState, nil)
				m.EXPECT().CompleteOAuth2LoginAndInsertCode(gomock.Any(), gomock.Any()).
					Return(sql.AuthOauth2AuthorizationCode{}, nil)

				return m
			},
			signer: func(ctrl *gomock.Controller) *mock.MockSigner {
				m := mock.NewMockSigner(ctrl)
				m.EXPECT().Issuer().Return(issuer)

				return m
			},
			expectedErr: nil,
			verifyResp: func(t *testing.T, resp *api.OAuth2LoginCompleteResponse) {
				t.Helper()

				if resp == nil {
					t.Fatal("expected non-nil response")
				}

				parsed, err := url.Parse(resp.RedirectUri)
				if err != nil {
					t.Fatalf("failed to parse redirect URI: %v", err)
				}

				if parsed.Query().Has("state") {
					t.Error("expected state query parameter to be absent for invalid state")
				}
			},
		},
		{
			name: "success - redirect URI with existing query params",
			db: func(ctrl *gomock.Controller) *mock.MockDBClient {
				m := mock.NewMockDBClient(ctrl)

				authReqWithParams := validAuthReq
				authReqWithParams.RedirectUri = "https://example.com/callback?foo=bar"

				m.EXPECT().GetOAuth2AuthRequest(gomock.Any(), requestID).
					Return(authReqWithParams, nil)
				m.EXPECT().CompleteOAuth2LoginAndInsertCode(gomock.Any(), gomock.Any()).
					Return(sql.AuthOauth2AuthorizationCode{}, nil)

				return m
			},
			signer: func(ctrl *gomock.Controller) *mock.MockSigner {
				m := mock.NewMockSigner(ctrl)
				m.EXPECT().Issuer().Return(issuer)

				return m
			},
			expectedErr: nil,
			verifyResp: func(t *testing.T, resp *api.OAuth2LoginCompleteResponse) {
				t.Helper()

				if resp == nil {
					t.Fatal("expected non-nil response")
				}

				parsed, err := url.Parse(resp.RedirectUri)
				if err != nil {
					t.Fatalf("failed to parse redirect URI: %v", err)
				}

				q := parsed.Query()

				if q.Get("foo") != "bar" {
					t.Errorf("expected existing param foo=bar, got %q", q.Get("foo"))
				}

				if q.Get("code") == "" {
					t.Error("expected code query parameter to be set")
				}

				if q.Get("iss") != issuer {
					t.Errorf("expected iss %q, got %q", issuer, q.Get("iss"))
				}
			},
		},
		{
			name: "error - auth request not found",
			db: func(ctrl *gomock.Controller) *mock.MockDBClient {
				m := mock.NewMockDBClient(ctrl)
				m.EXPECT().GetOAuth2AuthRequest(gomock.Any(), requestID).
					Return(sql.AuthOauth2AuthRequest{}, pgx.ErrNoRows)

				return m
			},
			signer: func(ctrl *gomock.Controller) *mock.MockSigner {
				m := mock.NewMockSigner(ctrl)
				return m
			},
			expectedErr: &oauth2.Error{
				Err:         "invalid_request",
				Description: "Unknown authorization request",
			},
			verifyResp: func(t *testing.T, resp *api.OAuth2LoginCompleteResponse) {
				t.Helper()

				if resp != nil {
					t.Errorf("expected nil response, got %v", resp)
				}
			},
		},
		{
			name: "error - database error getting auth request",
			db: func(ctrl *gomock.Controller) *mock.MockDBClient {
				m := mock.NewMockDBClient(ctrl)
				m.EXPECT().GetOAuth2AuthRequest(gomock.Any(), requestID).
					Return(
						sql.AuthOauth2AuthRequest{},
						errors.New("connection refused"), //nolint:err113
					)

				return m
			},
			signer: func(ctrl *gomock.Controller) *mock.MockSigner {
				m := mock.NewMockSigner(ctrl)
				return m
			},
			expectedErr: &oauth2.Error{
				Err:         "server_error",
				Description: "Internal server error",
			},
			verifyResp: func(t *testing.T, resp *api.OAuth2LoginCompleteResponse) {
				t.Helper()

				if resp != nil {
					t.Errorf("expected nil response, got %v", resp)
				}
			},
		},
		{
			name: "error - auth request expired",
			db: func(ctrl *gomock.Controller) *mock.MockDBClient {
				m := mock.NewMockDBClient(ctrl)

				expiredAuthReq := validAuthReq
				expiredAuthReq.ExpiresAt = sql.TimestampTz(time.Now().Add(-time.Hour))

				m.EXPECT().GetOAuth2AuthRequest(gomock.Any(), requestID).
					Return(expiredAuthReq, nil)

				return m
			},
			signer: func(ctrl *gomock.Controller) *mock.MockSigner {
				m := mock.NewMockSigner(ctrl)
				return m
			},
			expectedErr: &oauth2.Error{
				Err:         "invalid_request",
				Description: "Authorization request expired",
			},
			verifyResp: func(t *testing.T, resp *api.OAuth2LoginCompleteResponse) {
				t.Helper()

				if resp != nil {
					t.Errorf("expected nil response, got %v", resp)
				}
			},
		},
		{
			name: "error - auth request already completed",
			db: func(ctrl *gomock.Controller) *mock.MockDBClient {
				m := mock.NewMockDBClient(ctrl)

				doneAuthReq := validAuthReq
				doneAuthReq.Done = true

				m.EXPECT().GetOAuth2AuthRequest(gomock.Any(), requestID).
					Return(doneAuthReq, nil)

				return m
			},
			signer: func(ctrl *gomock.Controller) *mock.MockSigner {
				m := mock.NewMockSigner(ctrl)
				return m
			},
			expectedErr: &oauth2.Error{
				Err:         "invalid_request",
				Description: "Authorization request already completed",
			},
			verifyResp: func(t *testing.T, resp *api.OAuth2LoginCompleteResponse) {
				t.Helper()

				if resp != nil {
					t.Errorf("expected nil response, got %v", resp)
				}
			},
		},
		{
			name: "error - database error completing login",
			db: func(ctrl *gomock.Controller) *mock.MockDBClient {
				m := mock.NewMockDBClient(ctrl)
				m.EXPECT().GetOAuth2AuthRequest(gomock.Any(), requestID).
					Return(validAuthReq, nil)
				m.EXPECT().CompleteOAuth2LoginAndInsertCode(gomock.Any(), gomock.Any()).
					Return(
						sql.AuthOauth2AuthorizationCode{},
						errors.New("db error"), //nolint:err113
					)

				return m
			},
			signer: func(ctrl *gomock.Controller) *mock.MockSigner {
				m := mock.NewMockSigner(ctrl)
				return m
			},
			expectedErr: &oauth2.Error{
				Err:         "server_error",
				Description: "Internal server error",
			},
			verifyResp: func(t *testing.T, resp *api.OAuth2LoginCompleteResponse) {
				t.Helper()

				if resp != nil {
					t.Errorf("expected nil response, got %v", resp)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)

			mockDB := tc.db(ctrl)
			mockSigner := tc.signer(ctrl)

			provider := oauth2.NewProvider(
				mockDB, mockSigner, nil, nil,
				oauth2.Config{},
				nil,
			)

			gotResp, gotErr := provider.CompleteLogin(
				context.Background(), requestID, userID, nil, logger,
			)

			if diff := cmp.Diff(tc.expectedErr, gotErr); diff != "" {
				t.Errorf("error mismatch (-want +got):\n%s", diff)
			}

			tc.verifyResp(t, gotResp)
		})
	}
}

func TestGetLoginRequestConsentDetails(t *testing.T) {
	t.Parallel()

	requestID := uuid.MustParse("db477732-48fa-4289-b694-2886a646b6eb")
	issuer := "https://auth.example.com"

	cases := []struct {
		name          string
		state         pgtype.Text
		expectedState *string
	}{
		{name: "without state", state: pgtype.Text{}, expectedState: nil},
		{
			name:          "with state",
			state:         sql.Text("opaque-state &?=value"),
			expectedState: new("opaque-state &?=value"),
		},
		{name: "with empty state", state: pgtype.Text{String: "", Valid: true}, expectedState: nil},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)
			db := mock.NewMockDBClient(ctrl)
			signer := mock.NewMockSigner(ctrl)
			authReq := sql.AuthOauth2AuthRequest{
				ID:          requestID,
				ClientID:    "test-client",
				Scopes:      []string{"openid", "profile"},
				RedirectUri: "https://example.com/callback",
				ExpiresAt:   sql.TimestampTz(time.Now().Add(time.Hour)),
				State:       tc.state,
			}
			db.EXPECT().GetOAuth2AuthRequest(gomock.Any(), requestID).Return(authReq, nil)
			db.EXPECT().GetOAuth2ClientByClientID(gomock.Any(), authReq.ClientID).
				Return(sql.AuthOauth2Client{ClientID: authReq.ClientID}, nil)
			signer.EXPECT().Issuer().Return(issuer)
			provider := oauth2.NewProvider(db, signer, nil, nil, oauth2.Config{}, nil)

			response, oauthErr := provider.GetLoginRequest(t.Context(), requestID, slog.Default())
			if oauthErr != nil {
				t.Fatalf("unexpected error: %v", oauthErr)
			}

			expected := &api.OAuth2LoginResponse{
				RequestId:   requestID,
				ClientId:    authReq.ClientID,
				Scopes:      authReq.Scopes,
				RedirectUri: authReq.RedirectUri,
				State:       tc.expectedState,
				Issuer:      issuer,
			}
			if diff := cmp.Diff(expected, response); diff != "" {
				t.Errorf("response mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestCompleteLoginScopes(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name          string
		requested     []string
		selected      []string
		granted       []string
		completionErr error
		expectedErr   *oauth2.Error
	}{
		{
			name:      "omitted",
			requested: []string{"openid", "profile"},
			granted:   []string{"openid", "profile"},
		},
		{
			name:      "equal",
			requested: []string{"openid", "profile"},
			selected:  []string{"openid", "profile"},
			granted:   []string{"openid", "profile"},
		},
		{
			name:      "subset",
			requested: []string{"openid", "profile", "email"},
			selected:  []string{"openid", "email"},
			granted:   []string{"openid", "email"},
		},
		{
			name:      "request order",
			requested: []string{"openid", "graphql:role:user", "graphql:role:me"},
			selected:  []string{"graphql:role:me", "graphql:role:user"},
			granted:   []string{"graphql:role:user", "graphql:role:me"},
		},
		{
			name:      "duplicate in request",
			requested: []string{"openid", "openid", "email"},
			selected:  []string{"openid"},
			granted:   []string{"openid"},
		},
		{
			name:      "empty selection",
			requested: []string{"openid"},
			selected:  []string{},
			expectedErr: &oauth2.Error{
				Err:         "invalid_request",
				Description: "Scope selection must not be empty: []",
			},
		},
		{
			name:      "duplicate selection",
			requested: []string{"openid"},
			selected:  []string{"openid", "openid"},
			expectedErr: &oauth2.Error{
				Err:         "invalid_request",
				Description: `Duplicate scope "openid"`,
			},
		},
		{
			name:      "not requested",
			requested: []string{"openid"},
			selected:  []string{"email"},
			expectedErr: &oauth2.Error{
				Err:         "invalid_request",
				Description: `Scope "email" was not requested`,
			},
		},
		{
			name:      "unknown scope",
			requested: []string{"openid"},
			selected:  []string{"unknown"},
			expectedErr: &oauth2.Error{
				Err:         "invalid_request",
				Description: `Scope "unknown" was not requested`,
			},
		},
		{
			name:      "empty scope",
			requested: []string{"openid"},
			selected:  []string{""},
			expectedErr: &oauth2.Error{
				Err:         "invalid_request",
				Description: `Scope "" was not requested`,
			},
		},
		{
			name:          "completion race",
			requested:     []string{"openid"},
			selected:      []string{"openid"},
			granted:       []string{"openid"},
			completionErr: pgx.ErrNoRows,
			expectedErr: &oauth2.Error{
				Err:         "invalid_request",
				Description: "Authorization request already completed",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)
			db := mock.NewMockDBClient(ctrl)
			signer := mock.NewMockSigner(ctrl)
			requestID, userID := uuid.New(), uuid.New()
			db.EXPECT().
				GetOAuth2AuthRequest(gomock.Any(), requestID).
				Return(sql.AuthOauth2AuthRequest{
					ID:          requestID,
					Scopes:      tc.requested,
					RedirectUri: "https://example.com/callback",
					ExpiresAt:   sql.TimestampTz(time.Now().Add(time.Hour)),
				}, nil)

			if tc.granted != nil {
				db.EXPECT().CompleteOAuth2LoginAndInsertCode(gomock.Any(), gomock.Any()).
					DoAndReturn(func(_ context.Context, params sql.CompleteOAuth2LoginAndInsertCodeParams) (sql.AuthOauth2AuthorizationCode, error) {
						if diff := cmp.Diff(tc.granted, params.Scopes); diff != "" {
							t.Errorf("scopes mismatch (-want +got):\n%s", diff)
						}

						if params.ID != sql.UUID(requestID) || params.UserID != sql.UUID(userID) ||
							params.CodeHash.String == "" {
							t.Errorf("unexpected completion parameters: %v", params)
						}

						return sql.AuthOauth2AuthorizationCode{}, tc.completionErr
					})
			}

			if tc.expectedErr == nil {
				signer.EXPECT().Issuer().Return("https://auth.example.com")
			}

			provider := oauth2.NewProvider(db, signer, nil, nil, oauth2.Config{}, nil)

			resp, oauthErr := provider.CompleteLogin(
				t.Context(),
				requestID,
				userID,
				tc.selected,
				slog.Default(),
			)
			if diff := cmp.Diff(tc.expectedErr, oauthErr); diff != "" {
				t.Errorf("error mismatch (-want +got):\n%s", diff)
			}

			if tc.expectedErr != nil && resp != nil {
				t.Errorf("expected no response, got %v", resp)
			}

			if tc.expectedErr == nil && (resp == nil || resp.RedirectUri == "") {
				t.Fatal("expected redirect URI")
			}
		})
	}
}
