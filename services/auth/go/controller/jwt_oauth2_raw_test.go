package controller_test

import (
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/uuid"
	"github.com/nhost/nhost/services/auth/go/controller"
	"github.com/nhost/nhost/services/auth/go/controller/mock"
	"github.com/nhost/nhost/services/auth/go/oauth2"
	"go.uber.org/mock/gomock"
)

func TestRawOAuth2GraphQLClaims(t *testing.T) {
	t.Parallel()

	userID, grantID := uuid.New(), uuid.New()

	tests := []struct {
		name         string
		response     string
		extra        map[string]any
		items        []any
		wantError    bool
		missingGrant bool
	}{
		{
			name:     "intersection",
			response: `{"data":{"user":{"items":[{"id":"a"},{"id":"b"}]},"grant":{"id":"grant","items":[{"id":"b"}]}}}`,
			items:    []any{"b"},
		},
		{
			name:     "empty intersection stays a JSON array",
			response: `{"data":{"user":{"items":[{"id":"a"}]},"grant":{"id":"grant","items":[]}}}`,
			items:    []any{},
		},
		{
			name:     "extra claims override",
			response: `{"data":{"user":{"items":[]},"grant":{"id":"grant","items":[]}}}`,
			extra:    map[string]any{"items": []any{"extra"}},
			items:    []any{"extra"},
		},
		{
			name:         "missing grant",
			response:     `{"data":{"user":{},"grant":null}}`,
			wantError:    true,
			missingGrant: true,
		},
		{
			name:      "query failure",
			response:  `{"errors":[{"message":"broken relationship"}]}`,
			wantError: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			server := oauth2ClaimsTestServer(t, userID, grantID, tt.response)
			defer server.Close()

			claimer, err := controller.NewOAuth2CustomClaims(
				`[{"key":"items","value":"items[*].id","grantValue":"items[*].id"}]`,
				server.Client(),
				server.URL,
			)
			if err != nil {
				t.Fatal(err)
			}

			sessionClaimer := mock.NewMockCustomClaimer(gomock.NewController(t))

			getter, err := controller.NewJWTGetter(
				jwtSecretWithClaimsNamespace,
				time.Hour,
				sessionClaimer,
				claimer,
				controller.ElevationConfig{},
				nil,
				"issuer",
				"",
			)
			if err != nil {
				t.Fatal(err)
			}

			ns, claims, err := getter.RawOAuth2GraphQLClaims(
				t.Context(),
				userID,
				grantID,
				true,
				[]string{"editor"},
				"editor",
				tt.extra,
				slog.Default(),
			)
			if tt.wantError {
				if err == nil || ns != "" || claims != nil {
					t.Fatalf("want error and no claims, got %q, %v, %v", ns, claims, err)
				}

				if errors.Is(err, oauth2.ErrGrantNotFound) != tt.missingGrant {
					t.Errorf("unexpected error: %v", err)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if ns != "some/namespace" {
				t.Errorf("namespace = %q", ns)
			}

			want := map[string]any{
				"x-hasura-allowed-roles":     []string{"editor"},
				"x-hasura-default-role":      "editor",
				"x-hasura-user-id":           userID.String(),
				"x-hasura-user-is-anonymous": true,
				"x-hasura-items":             tt.items,
			}
			if diff := cmp.Diff(want, claims); diff != "" {
				t.Errorf("claims (-want +got):\n%s", diff)
			}
		})
	}
}

func TestOAuth2ClaimsWithoutConfiguration(t *testing.T) {
	t.Parallel()

	getter, err := controller.NewJWTGetter(
		jwtSecretWithClaimsNamespace,
		time.Hour,
		nil,
		nil,
		controller.ElevationConfig{},
		nil,
		"issuer",
		"",
	)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		raw  bool
	}{
		{name: "encoded"},
		{name: "raw", raw: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			getClaims := getter.OAuth2GraphQLClaims
			if tt.raw {
				getClaims = getter.RawOAuth2GraphQLClaims
			}

			ns, claims, err := getClaims(
				t.Context(),
				uuid.New(),
				uuid.New(),
				false,
				[]string{"user"},
				"user",
				nil,
				slog.Default(),
			)
			if !errors.Is(err, controller.ErrJWTConfiguration) || ns != "" || claims != nil {
				t.Fatalf("want configuration error and no claims, got %q, %v, %v", ns, claims, err)
			}
		})
	}
}
