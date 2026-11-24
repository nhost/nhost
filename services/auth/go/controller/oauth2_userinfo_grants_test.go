package controller_test

import (
	"net/http"
	"testing"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/nhost/nhost/services/auth/go/api"
	"github.com/nhost/nhost/services/auth/go/controller"
	"github.com/nhost/nhost/services/auth/go/controller/mock"
	"github.com/nhost/nhost/services/auth/go/sql"
	"go.uber.org/mock/gomock"
)

func TestOauth2UserinfoGrantValidation(t *testing.T) {
	t.Parallel()

	grantID := uuid.New()

	tests := []struct {
		name        string
		grant       any
		lookup      bool
		description string
	}{
		{name: "malformed", grant: "bad", description: "Invalid access token"},
		{name: "null", grant: nil, description: "Invalid access token"},
		{
			name:        "deleted identity-only grant",
			grant:       grantID.String(),
			lookup:      true,
			description: "Invalid grant",
		},
	}
	for _, tt := range tests {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			t.Run(tt.name+"/"+method, func(t *testing.T) {
				t.Parallel()
				db := mock.NewMockDBClient(gomock.NewController(t))
				ctrl, getter := getController(
					t,
					gomock.NewController(t),
					getConfigOAuth2Enabled,
					func(_ *gomock.Controller) controller.DBClient { return db },
				)

				ctx := getter.ToContext(
					t.Context(),
					jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
						"sub": uuid.NewString(), "scope": "openid", "grant_id": tt.grant,
					}),
				)
				if tt.lookup {
					db.EXPECT().
						GetOAuth2GrantByID(ctx, grantID).
						Return(sql.AuthOauth2Grant{}, pgx.ErrNoRows)
				}

				want := controller.OAuth2ErrorResponse{
					StatusCode: http.StatusUnauthorized,
					Body: api.OAuth2ErrorResponse{
						Error: "invalid_token", ErrorDescription: new(tt.description),
					},
				}
				if method == http.MethodGet {
					assertRequest(
						ctx,
						t,
						ctrl.Oauth2UserinfoGet,
						api.Oauth2UserinfoGetRequestObject{},
						api.Oauth2UserinfoGetResponseObject(want),
					)
				} else {
					assertRequest(
						ctx,
						t,
						ctrl.Oauth2UserinfoPost,
						api.Oauth2UserinfoPostRequestObject{},
						api.Oauth2UserinfoPostResponseObject(want),
					)
				}
			})
		}
	}
}
