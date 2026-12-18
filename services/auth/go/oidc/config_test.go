package oidc_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/nhost/nhost/services/auth/go/oidc"
)

func TestIdentityKey(t *testing.T) {
	t.Parallel()

	// These keys are persisted in auth.user_providers and must survive upgrades.
	for _, tc := range []struct{ issuer, want string }{
		{"https://issuer.example", "d0c1e6aaa26b1226a7b0a1a3e4c6800ddbed666f783b7b7ea091754bb1502198"},
		{"https://other.example", "509ec462c23976abb7786c02a2169c29c623da01851cbe03196f52a55949668e"},
		{"https://issuer.example/", "23963ab867f54f0f04d06c704b10e7acef9f35cbb75c50b7c7c61e6f93f5b9f1"},
	} {
		provider, err := oidc.NewCustomProvider("example", oidc.CustomProviderConfig{
			Issuer: tc.issuer, ClientID: "web", ClientSecret: "test-only",
		}, &url.URL{Scheme: "https", Host: "auth.example"}, http.DefaultClient)
		if err != nil {
			t.Fatal(err)
		}

		if got := provider.IdentityKey("alice"); got != tc.want {
			t.Errorf("identity key for issuer %q = %s, want %s", tc.issuer, got, tc.want)
		}
	}
}

func TestValidProviderSlug(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		slug  string
		valid bool
	}{
		{name: "minimum", slug: "ab", valid: true},
		{name: "hyphen and digits", slug: "idp-01", valid: true},
		{name: "maximum", slug: strings.Repeat("a", 40), valid: true},
		{name: "empty", slug: "", valid: false},
		{name: "too short", slug: "a", valid: false},
		{name: "too long", slug: strings.Repeat("a", 41), valid: false},
		{name: "uppercase", slug: "OIDC", valid: false},
		{name: "leading hyphen", slug: "-idp", valid: false},
		{name: "trailing hyphen", slug: "idp-", valid: false},
		{name: "slash", slug: "idp/", valid: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := oidc.ValidProviderSlug(tt.slug); got != tt.valid {
				t.Errorf("ValidProviderSlug() = %t, want %t", got, tt.valid)
			}
		})
	}
}
