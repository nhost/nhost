package oauth2_test

import (
	"errors"
	"log/slog"
	"maps"
	"testing"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/go-cmp/cmp"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/nhost/nhost/services/auth/go/api"
	"github.com/nhost/nhost/services/auth/go/oauth2"
	"github.com/nhost/nhost/services/auth/go/oauth2/mock"
	"github.com/nhost/nhost/services/auth/go/sql"
	"go.uber.org/mock/gomock"
)

type userinfoGrantTest struct {
	name       string
	grant      jwt.MapClaims
	graphql    bool
	configured bool
	grantErr   error
	claimsErr  error
	wantErr    string
}

func TestUserinfoGrantClaims(t *testing.T) {
	t.Parallel()

	userID, grantID := uuid.New(), uuid.New()
	queryErr := errors.New("query failed") //nolint:err113

	tests := []userinfoGrantTest{
		{name: "legacy without grant", grant: jwt.MapClaims{}, graphql: true, configured: true},
		{
			name:       "scoped",
			grant:      jwt.MapClaims{"grant_id": grantID.String()},
			graphql:    true,
			configured: true,
		},
		{
			name:    "config disabled after mint",
			grant:   jwt.MapClaims{"grant_id": grantID.String()},
			graphql: true,
		},
		{
			name:       "identity only",
			grant:      jwt.MapClaims{"grant_id": grantID.String()},
			configured: true,
		},
		{
			name:     "deleted identity grant",
			grant:    jwt.MapClaims{"grant_id": grantID.String()},
			grantErr: pgx.ErrNoRows,
			wantErr:  "invalid_token",
		},
		{
			name:     "deleted graphql grant",
			grant:    jwt.MapClaims{"grant_id": grantID.String()},
			graphql:  true,
			grantErr: pgx.ErrNoRows,
			wantErr:  "invalid_token",
		},
		{
			name:     "grant lookup failure",
			grant:    jwt.MapClaims{"grant_id": grantID.String()},
			grantErr: queryErr,
			wantErr:  "server_error",
		},
		{
			name:       "claims query failure",
			grant:      jwt.MapClaims{"grant_id": grantID.String()},
			graphql:    true,
			configured: true,
			claimsErr:  queryErr,
			wantErr:    "server_error",
		},
		{
			name:       "grant deleted during claims query",
			grant:      jwt.MapClaims{"grant_id": grantID.String()},
			graphql:    true,
			configured: true,
			claimsErr:  oauth2.ErrGrantNotFound,
			wantErr:    "invalid_token",
		},
		{
			name:    "malformed grant",
			grant:   jwt.MapClaims{"grant_id": "bad"},
			wantErr: "invalid_token",
		},
		{name: "non-string grant", grant: jwt.MapClaims{"grant_id": 123}, wantErr: "invalid_token"},
		{name: "null grant", grant: jwt.MapClaims{"grant_id": nil}, wantErr: "invalid_token"},
		{name: "empty grant", grant: jwt.MapClaims{"grant_id": ""}, wantErr: "invalid_token"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctrl := gomock.NewController(t)
			db, signer := mock.NewMockDBClient(ctrl), mock.NewMockSigner(ctrl)

			claims := jwt.MapClaims{"sub": userID.String(), "scope": "openid"}
			maps.Copy(claims, tt.grant)

			if tt.graphql {
				claims["scope"] = "openid graphql:role:editor"
			}

			want := expectUserinfoGrantResponse(t, tt, userID, grantID, db, signer)

			provider := oauth2.NewProvider(db, signer, nil, nil, oauth2.Config{}, nil)

			resp, oauthErr := provider.GetUserinfo(
				t.Context(),
				jwt.NewWithClaims(jwt.SigningMethodHS256, claims),
				slog.Default(),
			)
			if tt.wantErr != "" {
				if oauthErr == nil || oauthErr.Err != tt.wantErr || resp != nil {
					t.Fatalf("want %s and no response, got %v, %v", tt.wantErr, resp, oauthErr)
				}

				return
			}

			if oauthErr != nil {
				t.Fatal(oauthErr)
			}

			if diff := cmp.Diff(want, resp); diff != "" {
				t.Errorf("response (-want +got):\n%s", diff)
			}
		})
	}
}

func expectUserinfoGrantResponse(
	t *testing.T,
	tt userinfoGrantTest,
	userID, grantID uuid.UUID,
	db *mock.MockDBClient,
	signer *mock.MockSigner,
) *api.OAuth2UserinfoResponse {
	t.Helper()

	validGrant := tt.grant["grant_id"] == grantID.String()
	if validGrant {
		db.EXPECT().
			GetOAuth2GrantByID(t.Context(), grantID).
			Return(sql.AuthOauth2Grant{ID: grantID}, tt.grantErr)
	}

	if (!validGrant && len(tt.grant) > 0) || tt.grantErr != nil {
		return nil
	}

	db.EXPECT().
		GetUser(t.Context(), userID).
		Return(sql.AuthUser{ID: userID, DefaultRole: "user"}, nil)

	want := &api.OAuth2UserinfoResponse{Sub: userID.String()}
	if !tt.graphql {
		return want
	}

	db.EXPECT().
		GetUserRoles(t.Context(), userID).
		Return([]sql.AuthUserRole{{Role: "user"}, {Role: "editor"}}, nil)

	custom := map[string]any{"x-hasura-items": []any{}}

	if validGrant {
		signer.EXPECT().OAuth2ClaimsConfigured().Return(tt.configured)
	}

	if validGrant && tt.configured {
		signer.EXPECT().
			RawOAuth2GraphQLClaims(t.Context(), userID, grantID, false, []string{"editor"}, "editor", nil, gomock.Any()).
			Return("claims", custom, tt.claimsErr)
	} else {
		signer.EXPECT().
			RawGraphQLClaims(t.Context(), userID, false, []string{"editor"}, "editor", nil, gomock.Any()).
			Return("claims", custom, nil)
	}

	want.AdditionalProperties = map[string]any{"claims": custom}

	return want
}
