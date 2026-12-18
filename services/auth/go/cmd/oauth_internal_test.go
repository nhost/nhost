package cmd

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/nhost/nhost/services/auth/go/oidc"
	"github.com/nhost/nhost/services/auth/go/providers"
	"github.com/nhost/nhost/services/auth/go/providers/mock"
	"go.uber.org/mock/gomock"
	"golang.org/x/oauth2"
)

//nolint:paralleltest // The table replaces http.DefaultTransport to forbid startup requests.
func TestGetOauth2ProvidersEntraID(t *testing.T) {
	previous := http.DefaultTransport
	http.DefaultTransport = mock.NewMockEntraKeyTransport(gomock.NewController(t))
	t.Cleanup(func() { http.DefaultTransport = previous })

	tests := []struct {
		name, tenant string
		disabled     bool
	}{
		{name: "disabled by default", disabled: true},
		{name: "default tenant", tenant: "common"},
		{name: "organizations", tenant: "organizations"},
		{name: "organization pin", tenant: "ab123456-0000-4000-8000-0123456789ab"},
		{name: "consumers", tenant: "consumers"},
		{name: "personal pin", tenant: "9188040d-6c67-4c5b-b112-36a304b66dad"},
		{name: "domain alias", tenant: "example.org"},
		{name: "other authority", tenant: "common/"},
		{name: "empty tenant"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := CommandServe()

			settings := map[string]string{
				flagServerURL:           "https://auth.example.org/v1",
				flagEntraIDClientID:     "test-client",
				flagEntraIDClientSecret: rand.Text(),
			}
			if !tt.disabled {
				settings[flagEntraIDEnabled] = "true"
			}

			if tt.tenant != "common" {
				settings[flagEntraIDTenant] = tt.tenant
			}

			for name, value := range settings {
				if err := cmd.Set(name, value); err != nil {
					t.Fatalf("setting %s failed", name)
				}
			}

			configured, err := getOauth2Providers(t.Context(), cmd, slog.New(slog.DiscardHandler))
			if err != nil {
				t.Fatal(err)
			}

			provider := configured.Get("entraid")
			if tt.disabled {
				if provider != nil {
					t.Error("registered Entra without enabling it")
				}

				return
			}

			checkEntraAdapter(t, provider, tt.tenant, settings[flagEntraIDClientSecret])
		})
	}
}

func checkEntraAdapter(t *testing.T, provider *providers.Provider, tenant, secret string) {
	t.Helper()

	if provider == nil || !provider.IsOauth2() {
		t.Fatal("missing Entra OAuth2 provider")
	}

	base := "https://login.microsoftonline.com/" + tenant + "/oauth2/v2.0"

	adapter, ok := provider.Oauth2().(*providers.EntraID)
	if !ok || adapter.Endpoint.AuthURL != base+"/authorize" ||
		adapter.Endpoint.TokenURL != base+"/token" ||
		adapter.RedirectURL != "https://auth.example.org/v1/signin/provider/entraid/callback" ||
		adapter.ClientID != "test-client" || adapter.ClientSecret != secret ||
		strings.Join(adapter.Scopes, " ") != "email profile openid offline_access" {
		t.Error("unexpected Entra adapter or OAuth configuration")
	}
}

// A key refresh can outlive the callback that started it, so its failure must
// reach the service logger rather than slog.Default or a request logger.
//
//nolint:paralleltest // Replaces http.DefaultTransport to fail the key request.
func TestGetOauth2ProvidersEntraIDKeyLogger(t *testing.T) {
	transport := mock.NewMockEntraKeyTransport(gomock.NewController(t))
	transport.EXPECT().RoundTrip(gomock.Any()).Return(nil, io.ErrUnexpectedEOF)

	previous := http.DefaultTransport
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = previous })

	cmd := CommandServe()
	for name, value := range map[string]string{
		flagServerURL:           "https://auth.example.org/v1",
		flagEntraIDEnabled:      "true",
		flagEntraIDClientID:     "test-client",
		flagEntraIDClientSecret: rand.Text(),
	} {
		if err := cmd.Set(name, value); err != nil {
			t.Fatalf("setting %s failed", name)
		}
	}

	var logged bytes.Buffer

	configured, err := getOauth2Providers(
		t.Context(), cmd, slog.New(slog.NewJSONHandler(&logged, nil)),
	)
	if err != nil {
		t.Fatal(err)
	}

	adapter, ok := configured.Get("entraid").Oauth2().(*providers.EntraID)
	if !ok {
		t.Fatal("missing Entra adapter")
	}

	trusted, err := adapter.DomainTrustResolver(
		entraCandidateToken(t),
		oidc.Profile{ProviderUserID: "subject", Email: "jane@example.org"},
	)(t.Context())
	if trusted || err != nil || !strings.Contains(logged.String(), `"reason":"network"`) {
		t.Errorf("trusted=%t err=%v logged=%q; want an unverified result logged as network",
			trusted, err, logged.String())
	}
}

// entraCandidateToken passes every check before the key lookup.
func entraCandidateToken(t *testing.T) *oauth2.Token {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generating test key: %v", err)
	}

	const tenant = "ab123456-0000-4000-8000-0123456789ab"

	idToken := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"sub":      "subject",
		"email":    "jane@example.org",
		"xms_edov": true,
		"tid":      tenant,
		"iss":      "https://login.microsoftonline.com/" + tenant + "/v2.0",
		"aud":      "test-client",
		"exp":      time.Now().Add(time.Hour).Unix(),
		"iat":      time.Now().Unix(),
	})
	idToken.Header["kid"] = "key-1"

	raw, err := idToken.SignedString(key)
	if err != nil {
		t.Fatalf("signing test ID token: %v", err)
	}

	return (&oauth2.Token{AccessToken: "access"}).WithExtra(
		map[string]any{"id_token": raw},
	)
}
