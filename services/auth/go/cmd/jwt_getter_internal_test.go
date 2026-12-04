package cmd

import (
	"context"
	"strings"
	"testing"

	"github.com/urfave/cli/v3"
)

func TestGetJWTGetterOAuth2CustomClaims(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, raw, url, wantError string
		configured, scoped        bool
	}{
		{name: "unset"},
		{name: "empty", raw: "[]"},
		{name: "null", raw: "null"},
		{
			name:       "user only",
			raw:        `[{"key":"name","value":"displayName"}]`,
			url:        "http://graphql",
			configured: true,
		},
		{
			name:       "grant only",
			raw:        `[{"key":"grant-id","grantValue":"id"}]`,
			url:        "http://graphql",
			configured: true,
			scoped:     true,
		},
		{
			name:       "intersection",
			raw:        `[{"key":"items","value":"items[*].id","grantValue":"items[*].id"}]`,
			url:        "http://graphql",
			configured: true,
			scoped:     true,
		},
		{
			name:      "invalid",
			raw:       `[{"key":"items"}]`,
			url:       "http://graphql",
			wantError: "requires value or grantValue",
		},
		{
			name:      "no URL",
			raw:       `[{"key":"grant-id","grantValue":"id"}]`,
			wantError: "require a GraphQL URL",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			command := CommandServe()
			command.Action = func(_ context.Context, c *cli.Command) error {
				config, err := getConfig(c)
				if err != nil {
					t.Fatal(err)
				}

				if config.OAuth2ProviderAccessTokenCustomClaims != tt.raw {
					t.Fatal("claims block not propagated to config")
				}

				getter, err := getJWTGetter(c, nil)
				if tt.wantError != "" {
					if err == nil || !strings.Contains(err.Error(), tt.wantError) {
						t.Fatalf("error = %v; want %q", err, tt.wantError)
					}

					return nil
				}

				if err != nil {
					t.Fatal(err)
				}

				gotFlags := [2]bool{
					getter.OAuth2ClaimsConfigured(),
					getter.OAuth2GrantScopedClaims(),
				}
				if gotFlags != [2]bool{tt.configured, tt.scoped} {
					t.Fatal("unexpected OAuth2 claims configuration")
				}

				return nil
			}

			err := command.Run(
				t.Context(),
				[]string{
					"serve",
					"--encryption-key",
					"test-encryption-key",
					"--hasura-graphql-jwt-secret",
					`{"type":"HS256","key":"test-signing-key"}`,
					"--oauth2-provider-access-token-custom-claims",
					tt.raw,
					"--graphql-url",
					tt.url,
				},
			)
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}
