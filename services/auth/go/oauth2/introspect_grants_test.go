package oauth2_test

import (
	"bytes"
	"encoding/json"
	"fmt"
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
	"github.com/nhost/nhost/services/auth/go/tokenpurpose"
	"go.uber.org/mock/gomock"
)

func TestIntrospectAccessTokenGrant(t *testing.T) {
	t.Parallel()

	grantID := uuid.New()

	tests := []struct {
		name      string
		grant     jwt.MapClaims
		lookup    bool
		lookupErr error
		active    bool
		wantLog   bool
	}{
		{name: "legacy", grant: jwt.MapClaims{}, active: true},
		{
			name:   "existing grant",
			grant:  jwt.MapClaims{"grant_id": grantID.String()},
			lookup: true,
			active: true,
		},
		{
			name:      "deleted grant",
			grant:     jwt.MapClaims{"grant_id": grantID.String()},
			lookup:    true,
			lookupErr: pgx.ErrNoRows,
		},
		{
			name:      "wrapped no rows",
			grant:     jwt.MapClaims{"grant_id": grantID.String()},
			lookup:    true,
			lookupErr: fmt.Errorf("scanning grant: %w", pgx.ErrNoRows),
		},
		{
			name:      "lookup failure",
			grant:     jwt.MapClaims{"grant_id": grantID.String()},
			lookup:    true,
			lookupErr: pgx.ErrTxClosed,
			wantLog:   true,
		},
		{name: "malformed grant", grant: jwt.MapClaims{"grant_id": "bad"}},
		{name: "non-string grant", grant: jwt.MapClaims{"grant_id": 42}},
		{name: "null grant", grant: jwt.MapClaims{"grant_id": nil}},
		{name: "empty grant", grant: jwt.MapClaims{"grant_id": ""}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctrl := gomock.NewController(t)
			db, signer := mock.NewMockDBClient(ctrl), mock.NewMockSigner(ctrl)
			db.EXPECT().
				GetOAuth2ClientByClientID(t.Context(), "client").
				Return(sql.AuthOauth2Client{ClientID: "client"}, nil)

			claims := jwt.MapClaims{"sub": uuid.NewString(), "aud": "client", "scope": "openid"}
			maps.Copy(claims, tt.grant)

			signer.EXPECT().
				Validate("token", tokenpurpose.OAuth2AccessToken).
				Return(jwt.NewWithClaims(jwt.SigningMethodHS256, claims), nil)

			if tt.lookup {
				db.EXPECT().
					GetOAuth2GrantByID(t.Context(), grantID).
					Return(sql.AuthOauth2Grant{ID: grantID}, tt.lookupErr)
			}

			provider := oauth2.NewProvider(db, signer, nil, nil, oauth2.Config{}, nil)

			var logs bytes.Buffer

			logger := slog.New(slog.NewJSONHandler(&logs, nil))

			resp, oauthErr := provider.IntrospectToken(t.Context(), &api.OAuth2IntrospectRequest{
				ClientId: new(
					"client",
				),
				Token:         "token",
				TokenTypeHint: new(api.OAuth2IntrospectRequestTokenTypeHintAccessToken),
			}, logger)
			if oauthErr != nil {
				t.Fatal(oauthErr)
			}

			if resp.Active != tt.active {
				t.Errorf("active = %v, want %v", resp.Active, tt.active)
			}

			if tt.wantLog {
				assertIntrospectionGrantErrorLog(t, logs.Bytes(), tt.lookupErr)
			} else if logs.Len() != 0 {
				t.Error("unexpected introspection log")
			}
		})
	}
}

func assertIntrospectionGrantErrorLog(t *testing.T, logs []byte, lookupErr error) {
	t.Helper()

	var got map[string]string
	if err := json.Unmarshal(logs, &got); err != nil {
		t.Fatalf("expected one JSON log record: %v", err)
	}

	delete(got, slog.TimeKey)

	want := map[string]string{
		slog.LevelKey:   slog.LevelError.String(),
		slog.MessageKey: "error getting OAuth2 grant during introspection",
		"error":         lookupErr.Error(),
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("unexpected log attributes (-want +got):\n%s", diff)
	}
}
