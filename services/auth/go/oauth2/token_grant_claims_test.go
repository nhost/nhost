package oauth2_test

import (
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/nhost/nhost/services/auth/go/api"
	"github.com/nhost/nhost/services/auth/go/oauth2"
	"github.com/nhost/nhost/services/auth/go/oauth2/mock"
	"github.com/nhost/nhost/services/auth/go/sql"
	"github.com/nhost/nhost/services/auth/go/tokenpurpose"
	"go.uber.org/mock/gomock"
)

type grantTokenPath struct {
	name    string
	issue   func(*oauth2.Provider, pgtype.UUID, []string) (*api.OAuth2TokenResponse, *oauth2.Error)
	consume func(*mock.MockDBClient) *gomock.Call
	// signsBeforeConsume is true when the access token is signed before the
	// refresh token is rotated; the code path signs after inserting the refresh
	// token, because the access token's sid is that row's ID.
	signsBeforeConsume bool
}

// grantTokenPaths returns the code and refresh paths. refreshTokenID is the
// OAuth2 refresh-token row that becomes the access token's sid.
func grantTokenPaths(t *testing.T, userID, refreshTokenID uuid.UUID) []grantTokenPath {
	t.Helper()

	return []grantTokenPath{
		{
			name: "code",
			issue: func(p *oauth2.Provider, grantID pgtype.UUID, scopes []string) (*api.OAuth2TokenResponse, *oauth2.Error) {
				return p.IssueTokensFromCode(t.Context(), &oauth2.ValidatedCodeExchange{
					UserID:   userID,
					CodeHash: "code-hash",
					AuthReq: sql.AuthOauth2AuthRequest{
						ClientID: "client",
						GrantID:  grantID,
						Scopes:   scopes,
					},
				}, slog.Default())
			},
			consume: func(db *mock.MockDBClient) *gomock.Call {
				return db.EXPECT().
					ConsumeOAuth2CodeAndInsertRefreshToken(gomock.Any(), gomock.Any()).
					Return(sql.AuthOauth2RefreshToken{ID: refreshTokenID}, nil)
			},
			signsBeforeConsume: false,
		},
		{
			name: "refresh",
			issue: func(p *oauth2.Provider, grantID pgtype.UUID, scopes []string) (*api.OAuth2TokenResponse, *oauth2.Error) {
				return p.IssueTokensFromRefresh(t.Context(), &oauth2.ValidatedRefreshGrant{
					UserID:    userID,
					TokenHash: "refresh-hash",
					RefreshToken: sql.AuthOauth2RefreshToken{
						ID:       refreshTokenID,
						UserID:   userID,
						ClientID: "client",
						GrantID:  grantID,
						Scopes:   scopes,
					},
				}, slog.Default())
			},
			consume: func(db *mock.MockDBClient) *gomock.Call {
				return db.EXPECT().
					UpdateOAuth2RefreshToken(gomock.Any(), gomock.Any()).
					Return(sql.AuthOauth2RefreshToken{}, nil)
			},
			signsBeforeConsume: true,
		},
	}
}

func TestGrantScopedAccessTokens(t *testing.T) {
	t.Parallel()

	userID, grantID, refreshTokenID := uuid.New(), uuid.New(), uuid.New()

	tests := []struct {
		name       string
		configured bool
		hasGrant   bool
	}{
		{name: "unset legacy"},
		{name: "configured legacy", configured: true},
		{name: "unset grant", hasGrant: true},
		{name: "configured grant", hasGrant: true, configured: true},
	}
	for _, path := range grantTokenPaths(t, userID, refreshTokenID) {
		for _, tt := range tests {
			for _, graphQLScope := range []string{"", "graphql", "graphql:role:user"} {
				t.Run(path.name+"/"+tt.name+"/"+graphQLScope, func(t *testing.T) {
					t.Parallel()

					testGrantScopedAccessToken(
						t,
						path,
						userID,
						grantID,
						refreshTokenID,
						tt.configured,
						tt.hasGrant,
						graphQLScope,
					)
				})
			}
		}
	}
}

func testGrantScopedAccessToken(
	t *testing.T,
	path grantTokenPath,
	userID, grantID, refreshTokenID uuid.UUID,
	configured, hasGrant bool,
	graphQLScope string,
) {
	t.Helper()

	ctrl := gomock.NewController(t)
	db, signer := mock.NewMockDBClient(ctrl), mock.NewMockSigner(ctrl)
	p := oauth2.NewProvider(
		db,
		signer,
		nil,
		nil,
		oauth2.Config{AccessTokenTTL: 300, RefreshTokenTTL: 3600},
		nil,
	)
	scopes := []string{"openid"}

	var allowedRoles []string

	defaultRole := ""

	scoped := configured && hasGrant
	if hasGrant {
		signer.EXPECT().OAuth2ClaimsConfigured().Return(configured)
	}

	if graphQLScope != "" {
		scopes = append(scopes, graphQLScope)

		allowedRoles, defaultRole = []string{"user"}, "user"
		if graphQLScope == "graphql" {
			allowedRoles = append(allowedRoles, "editor")
		}

		db.EXPECT().
			GetUser(gomock.Any(), userID).
			Return(sql.AuthUser{DefaultRole: "user"}, nil)
		db.EXPECT().
			GetUserRoles(gomock.Any(), userID).
			Return([]sql.AuthUserRole{{Role: "user"}, {Role: "editor"}}, nil)
	}

	claimsCall, custom := expectAccessTokenClaims(
		signer, userID, grantID, scoped, graphQLScope != "", allowedRoles, defaultRole,
	)

	wantAccess := jwt.MapClaims{
		"sub":       userID.String(),
		"aud":       "client",
		"client_id": "client",
		"sid":       refreshTokenID.String(),
		"scope":     "openid",
	}
	if scoped {
		wantAccess["grant_id"] = grantID.String()
	}

	if graphQLScope != "" {
		wantAccess["scope"] = "openid " + graphQLScope
		wantAccess["hasura"] = custom
	}

	accessCall := signer.EXPECT().
		SignTokenWithClaims(gomock.Any(), gomock.Any(), tokenpurpose.OAuth2AccessToken).
		DoAndReturn(func(claims jwt.MapClaims, _ time.Time, _ tokenpurpose.Purpose) (string, error) {
			if diff := cmp.Diff(
				wantAccess,
				claims,
				cmpopts.IgnoreMapEntries(func(key string, _ any) bool { return key == "jti" }),
			); diff != "" {
				t.Errorf("access claims (-want +got):\n%s", diff)
			}

			if jti, ok := claims["jti"].(string); !ok || jti == "" {
				t.Errorf("access token jti = %v", claims["jti"])
			}

			return "access-token", nil
		})

	expectConsumeOrder(path, db, claimsCall, accessCall)

	signer.EXPECT().
		SignTokenWithClaims(gomock.Any(), gomock.Any(), tokenpurpose.OIDCIDToken).
		After(accessCall).
		DoAndReturn(func(claims jwt.MapClaims, _ time.Time, _ tokenpurpose.Purpose) (string, error) {
			assertIDTokenWithoutGrant(t, claims)

			return "id-token", nil
		})

	response, oauthErr := path.issue(
		p,
		pgtype.UUID{Bytes: grantID, Valid: hasGrant},
		scopes,
	)
	if oauthErr != nil {
		t.Fatal(oauthErr)
	}

	if response.AccessToken != "access-token" || response.IdToken == nil ||
		*response.IdToken != "id-token" {
		t.Error("missing issued access or ID token")
	}
}

// expectAccessTokenClaims registers the claims query the access token should
// use: the grant's OAuth2 claims when scoped, the session claims when the token
// has a GraphQL scope, and none otherwise.
func expectAccessTokenClaims(
	signer *mock.MockSigner,
	userID, grantID uuid.UUID,
	scoped, hasGraphQL bool,
	allowedRoles []string,
	defaultRole string,
) (*gomock.Call, map[string]any) {
	if scoped {
		custom := map[string]any{"x-hasura-items": "{scoped}"}

		return signer.EXPECT().
			OAuth2GraphQLClaims(gomock.Any(), userID, grantID, false, allowedRoles, defaultRole, nil, gomock.Any()).
			Return("hasura", custom, nil), custom
	}

	if hasGraphQL {
		custom := map[string]any{"x-hasura-items": "{session}"}

		return signer.EXPECT().
			GraphQLClaims(gomock.Any(), userID, false, allowedRoles, defaultRole, nil, gomock.Any()).
			Return("hasura", custom, nil), custom
	}

	return nil, nil
}

type grantFailureCase struct {
	name      string
	claimsErr error
	signErr   error
	wantError string
	// onlyPath limits a case to one path. Signing failures can only leave the
	// grant usable on the refresh path: the code path consumes the code before
	// signing, because the access token's sid is the new refresh-token row.
	onlyPath string
}

func TestGrantScopedTokenFailureRetry(t *testing.T) {
	t.Parallel()

	userID, grantID, refreshTokenID := uuid.New(), uuid.New(), uuid.New()

	tests := []grantFailureCase{
		{
			name:      "missing grant",
			claimsErr: fmt.Errorf("query: %w", oauth2.ErrGrantNotFound),
			wantError: "invalid_grant",
		},
		{
			name:      "query failure",
			claimsErr: fmt.Errorf("query: %w", errors.ErrUnsupported),
			wantError: "server_error",
		},
		{
			name:      "signing failure",
			signErr:   fmt.Errorf("signing: %w", errors.ErrUnsupported),
			wantError: "server_error",
			onlyPath:  "refresh",
		},
	}
	for _, path := range grantTokenPaths(t, userID, refreshTokenID) {
		for _, tt := range tests {
			if tt.onlyPath != "" && tt.onlyPath != path.name {
				continue
			}

			for _, hasGraphQL := range []bool{false, true} {
				t.Run(
					fmt.Sprintf("%s/%s/graphql=%v", path.name, tt.name, hasGraphQL),
					func(t *testing.T) {
						t.Parallel()

						testGrantScopedTokenFailureRetry(t, path, tt, userID, grantID, hasGraphQL)
					},
				)
			}
		}
	}
}

// testGrantScopedTokenFailureRetry checks that a failed issue returns no token
// and leaves the code or refresh token usable for a retry.
func testGrantScopedTokenFailureRetry(
	t *testing.T,
	path grantTokenPath,
	tt grantFailureCase,
	userID, grantID uuid.UUID,
	hasGraphQL bool,
) {
	t.Helper()

	ctrl := gomock.NewController(t)
	db, signer := mock.NewMockDBClient(ctrl), mock.NewMockSigner(ctrl)
	p := oauth2.NewProvider(
		db,
		signer,
		nil,
		nil,
		oauth2.Config{AccessTokenTTL: 300, RefreshTokenTTL: 3600},
		nil,
	)

	scopes := []string{"offline_access"}
	if hasGraphQL {
		scopes = append(scopes, "graphql")

		db.EXPECT().
			GetUser(gomock.Any(), userID).
			Return(sql.AuthUser{DefaultRole: "user"}, nil).
			Times(2)
		db.EXPECT().GetUserRoles(gomock.Any(), userID).Return(nil, nil).Times(2)
	}

	signer.EXPECT().OAuth2ClaimsConfigured().Return(true).Times(2)

	failed := signer.EXPECT().
		OAuth2GraphQLClaims(gomock.Any(), userID, grantID, false, gomock.Any(), gomock.Any(), nil, gomock.Any()).
		Return("hasura", map[string]any{}, tt.claimsErr)
	if tt.signErr != nil {
		failed = signer.EXPECT().
			SignTokenWithClaims(gomock.Any(), gomock.Any(), tokenpurpose.OAuth2AccessToken).
			After(failed).
			Return("", tt.signErr)
	}

	grant := pgtype.UUID{Bytes: grantID, Valid: true}

	response, oauthErr := path.issue(p, grant, scopes)
	if response != nil || oauthErr == nil || oauthErr.Err != tt.wantError {
		t.Fatalf("expected no response and %s, got %v, %v", tt.wantError, response, oauthErr)
	}

	retry := signer.EXPECT().
		OAuth2GraphQLClaims(gomock.Any(), userID, grantID, false, gomock.Any(), gomock.Any(), nil, gomock.Any()).
		After(failed).
		Return("hasura", map[string]any{}, nil)
	signed := signer.EXPECT().
		SignTokenWithClaims(gomock.Any(), gomock.Any(), tokenpurpose.OAuth2AccessToken).
		After(retry).
		Return("retry-token", nil)
	expectConsumeOrder(path, db, retry, signed)

	response, oauthErr = path.issue(p, grant, scopes)
	if oauthErr != nil || response == nil || response.AccessToken != "retry-token" {
		t.Fatalf("retry failed: %v", oauthErr)
	}
}

// expectConsumeOrder registers the path's consume call. The claims query always
// runs before the code or refresh token is used up; the access token is signed
// before a refresh token is rotated, but after the code path inserts its row.
func expectConsumeOrder(
	path grantTokenPath,
	db *mock.MockDBClient,
	claimsCall, accessCall *gomock.Call,
) {
	consumed := path.consume(db)
	if claimsCall != nil {
		consumed.After(claimsCall)
	}

	if path.signsBeforeConsume {
		consumed.After(accessCall)
	} else {
		accessCall.After(consumed)
	}
}

func assertIDTokenWithoutGrant(t *testing.T, claims jwt.MapClaims) {
	t.Helper()

	if _, exists := claims["grant_id"]; exists {
		t.Error("ID token carries grant_id")
	}

	if _, exists := claims["hasura"]; exists {
		t.Error("ID token carries Hasura claims")
	}
}
