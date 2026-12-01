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

func matchesOAuth2Completion(
	arg sql.CompleteOAuth2LoginAndInsertCodeParams,
	requestID, userID uuid.UUID,
) bool {
	return arg.GrantID.Valid && arg.GrantID != sql.UUID(uuid.Nil) &&
		arg.ID == sql.UUID(requestID) && arg.UserID == sql.UUID(userID)
}

func TestCompleteLogin(t *testing.T) { //nolint:maintidx,gocognit,cyclop
	t.Parallel()

	logger := slog.Default()
	requestID := uuid.MustParse("db477732-48fa-4289-b694-2886a646b6eb")
	userID := uuid.MustParse("a1b2c3d4-e5f6-7890-abcd-ef1234567890")
	clientID := "test-client"
	redirectURI := "https://example.com/callback"
	issuer := "https://auth.example.com"
	grantID := uuid.MustParse("6e5dba0d-8ba3-438e-a1ec-7b81b2281ebf")

	validAuthReq := sql.AuthOauth2AuthRequest{
		ID:          requestID,
		ClientID:    clientID,
		Scopes:      []string{"openid", "profile"},
		RedirectUri: redirectURI,
		ExpiresAt:   sql.TimestampTz(time.Now().Add(time.Hour)),
		Done:        false,
	}

	completionParams := gomock.Cond(func(arg sql.CompleteOAuth2LoginAndInsertCodeParams) bool {
		return matchesOAuth2Completion(arg, requestID, userID)
	})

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
				m.EXPECT().
					CompleteOAuth2LoginAndInsertCode(gomock.Any(), completionParams).
					Return(sql.CompleteOAuth2LoginAndInsertCodeRow{GrantID: grantID}, nil)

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
				m.EXPECT().
					CompleteOAuth2LoginAndInsertCode(gomock.Any(), completionParams).
					Return(sql.CompleteOAuth2LoginAndInsertCodeRow{GrantID: grantID}, nil)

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
				m.EXPECT().
					CompleteOAuth2LoginAndInsertCode(gomock.Any(), completionParams).
					Return(sql.CompleteOAuth2LoginAndInsertCodeRow{GrantID: grantID}, nil)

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
				m.EXPECT().
					CompleteOAuth2LoginAndInsertCode(gomock.Any(), completionParams).
					Return(sql.CompleteOAuth2LoginAndInsertCodeRow{GrantID: grantID}, nil)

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
				m.EXPECT().
					CompleteOAuth2LoginAndInsertCode(gomock.Any(), completionParams).
					Return(sql.CompleteOAuth2LoginAndInsertCodeRow{GrantID: grantID}, nil)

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
			name: "error - completion lost a race",
			db: func(ctrl *gomock.Controller) *mock.MockDBClient {
				m := mock.NewMockDBClient(ctrl)
				m.EXPECT().GetOAuth2AuthRequest(gomock.Any(), requestID).Return(validAuthReq, nil)
				m.EXPECT().
					CompleteOAuth2LoginAndInsertCode(gomock.Any(), gomock.Any()).
					Return(sql.CompleteOAuth2LoginAndInsertCodeRow{}, pgx.ErrNoRows)

				return m
			},
			signer: mock.NewMockSigner,
			expectedErr: &oauth2.Error{
				Err:         "invalid_request",
				Description: "Authorization request already completed",
			},
			verifyResp: assertNoOAuth2LoginResponse,
		},
		{
			name: "error - database error completing login",
			db: func(ctrl *gomock.Controller) *mock.MockDBClient {
				m := mock.NewMockDBClient(ctrl)
				m.EXPECT().GetOAuth2AuthRequest(gomock.Any(), requestID).
					Return(validAuthReq, nil)
				m.EXPECT().CompleteOAuth2LoginAndInsertCode(gomock.Any(), gomock.Any()).
					Return(
						sql.CompleteOAuth2LoginAndInsertCodeRow{},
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
				context.Background(), requestID, userID, logger,
			)

			if diff := cmp.Diff(tc.expectedErr, gotErr); diff != "" {
				t.Errorf("error mismatch (-want +got):\n%s", diff)
			}

			tc.verifyResp(t, gotResp)

			assertOAuth2LoginGrant(t, gotResp, grantID)
		})
	}
}

func assertNoOAuth2LoginResponse(t *testing.T, resp *api.OAuth2LoginCompleteResponse) {
	t.Helper()

	if resp != nil {
		t.Errorf("expected nil response, got %v", resp)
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
		grantScoped   bool
	}{
		{name: "without state", state: pgtype.Text{}, expectedState: nil},
		{name: "with grant-scoped claims", grantScoped: true},
		{
			name:          "with state",
			state:         sql.Text("opaque-state &?=value"),
			expectedState: new("opaque-state &?=value"),
		},
		{name: "with empty state", state: sql.Text(""), expectedState: new("")},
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
			signer.EXPECT().OAuth2GrantScopedClaims().Return(tc.grantScoped)
			provider := oauth2.NewProvider(db, signer, nil, nil, oauth2.Config{}, nil)

			response, oauthErr := provider.GetLoginRequest(t.Context(), requestID, slog.Default())
			if oauthErr != nil {
				t.Fatalf("unexpected error: %v", oauthErr)
			}

			expected := &api.OAuth2LoginResponse{
				RequestId:         requestID,
				ClientId:          authReq.ClientID,
				ClientType:        api.Registered,
				Scopes:            authReq.Scopes,
				RedirectUri:       authReq.RedirectUri,
				GrantScopedClaims: tc.grantScoped,
				State:             tc.expectedState,
				Issuer:            issuer,
			}
			if diff := cmp.Diff(expected, response); diff != "" {
				t.Errorf("response mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestGetLoginRequestClientType(t *testing.T) {
	t.Parallel()

	requestID := uuid.MustParse("db477732-48fa-4289-b694-2886a646b6eb")
	documentURL := "https://app.example.com/oauth/client-metadata.json"

	cases := []struct {
		name     string
		client   sql.AuthOauth2Client
		config   oauth2.Config
		expected api.OAuth2LoginResponseClientType
	}{
		{
			name: "registered client",
			client: sql.AuthOauth2Client{
				ClientID: "nhoa_0c992eeef5cf349a",
				Type:     sql.OAuth2ClientTypeRegistered,
			},
			config:   oauth2.Config{CIMDEnabled: true},
			expected: api.Registered,
		},
		{
			name:     "client stored from a metadata document",
			client:   sql.AuthOauth2Client{ClientID: documentURL, Type: sql.OAuth2ClientTypeCIMD},
			config:   oauth2.Config{CIMDEnabled: true},
			expected: api.ClientIdMetadataDocument,
		},
		{
			name:     "client stored from a metadata document after CIMD is disabled",
			client:   sql.AuthOauth2Client{ClientID: documentURL, Type: sql.OAuth2ClientTypeCIMD},
			config:   oauth2.Config{CIMDEnabled: false},
			expected: api.ClientIdMetadataDocument,
		},
		{
			name: "registered client with a URL client ID while CIMD is enabled",
			client: sql.AuthOauth2Client{
				ClientID: documentURL,
				Type:     sql.OAuth2ClientTypeRegistered,
			},
			config:   oauth2.Config{CIMDEnabled: true},
			expected: api.ClientIdMetadataDocument,
		},
		{
			name: "registered client with a URL client ID while CIMD is disabled",
			client: sql.AuthOauth2Client{
				ClientID: documentURL,
				Type:     sql.OAuth2ClientTypeRegistered,
			},
			config:   oauth2.Config{CIMDEnabled: false},
			expected: api.Registered,
		},
		{
			name: "dot-segment URL path that auth resolves through CIMD",
			client: sql.AuthOauth2Client{
				ClientID: "https://app.example.com/.",
				Type:     sql.OAuth2ClientTypeRegistered,
			},
			config:   oauth2.Config{CIMDEnabled: true},
			expected: api.ClientIdMetadataDocument,
		},
		{
			name: "HTTP client ID without insecure transport",
			client: sql.AuthOauth2Client{
				ClientID: "http://app.example.com/oauth/client-metadata.json",
				Type:     sql.OAuth2ClientTypeRegistered,
			},
			config:   oauth2.Config{CIMDEnabled: true},
			expected: api.Registered,
		},
		{
			name: "HTTP client ID with insecure transport",
			client: sql.AuthOauth2Client{
				ClientID: "http://app.example.com/oauth/client-metadata.json",
				Type:     sql.OAuth2ClientTypeRegistered,
			},
			config:   oauth2.Config{CIMDEnabled: true, CIMDAllowInsecureTransport: true},
			expected: api.ClientIdMetadataDocument,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)
			db := mock.NewMockDBClient(ctrl)
			signer := mock.NewMockSigner(ctrl)

			db.EXPECT().GetOAuth2AuthRequest(gomock.Any(), requestID).Return(
				sql.AuthOauth2AuthRequest{
					ID:          requestID,
					ClientID:    tc.client.ClientID,
					Scopes:      []string{"openid"},
					RedirectUri: "https://example.com/callback",
					ExpiresAt:   sql.TimestampTz(time.Now().Add(time.Hour)),
				},
				nil,
			)
			db.EXPECT().GetOAuth2ClientByClientID(gomock.Any(), tc.client.ClientID).
				Return(tc.client, nil)
			signer.EXPECT().Issuer().Return("https://auth.example.com")
			signer.EXPECT().OAuth2GrantScopedClaims().Return(false)
			provider := oauth2.NewProvider(db, signer, nil, nil, tc.config, nil)

			response, oauthErr := provider.GetLoginRequest(t.Context(), requestID, slog.Default())
			if oauthErr != nil {
				t.Fatalf("unexpected error: %v", oauthErr)
			}

			if response.ClientType != tc.expected {
				t.Errorf("client type = %q, want %q", response.ClientType, tc.expected)
			}
		})
	}
}

func assertOAuth2LoginGrant(
	t *testing.T,
	resp *api.OAuth2LoginCompleteResponse,
	grantID uuid.UUID,
) {
	t.Helper()

	if resp != nil && resp.GrantId != grantID {
		t.Errorf("expected stored grant ID %s, got %s", grantID, resp.GrantId)
	}
}
