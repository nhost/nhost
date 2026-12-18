package oidc

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/MicahParks/jwkset"
	"github.com/golang-jwt/jwt/v5"
)

func metadataProvider(t *testing.T, transport oidcMetadataTransport) *CustomProvider {
	t.Helper()

	p, err := NewCustomProvider("first", CustomProviderConfig{
		Issuer: "https://issuer.example", ClientID: "web", ClientSecret: "test-only",
	}, &url.URL{Scheme: "https", Host: "auth.example"}, &http.Client{Transport: transport})
	if err != nil {
		t.Fatal(err)
	}

	return p
}

func signingKeyFixture(t *testing.T) jwkset.JWK {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}

	jwk, err := jwkset.NewJWKFromKey(&key.PublicKey, jwkset.JWKOptions{
		Metadata: jwkset.JWKMetadataOptions{
			KID: "key-1", USE: jwkset.UseSig, ALG: jwkset.AlgRS256,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	return jwk
}

func keySetResponse(t *testing.T, keys []jwkset.JWKMarshal) *http.Response {
	t.Helper()

	response := httptest.NewRecorder()
	if err := json.NewEncoder(response).Encode(jwkset.JWKSMarshal{Keys: keys}); err != nil {
		t.Fatal(err)
	}

	return response.Result()
}

func TestOIDCDiscoveryRetriesAfterCooldown(t *testing.T) {
	t.Parallel()

	calls := 0
	p := metadataProvider(t, func(*http.Request) (*http.Response, error) {
		calls++

		response := httptest.NewRecorder()
		if calls == 1 {
			response.WriteHeader(http.StatusServiceUnavailable)
		} else if err := json.NewEncoder(response).Encode(discoveryDocument{
			Issuer:                "https://issuer.example",
			AuthorizationEndpoint: "https://issuer.example/authorize",
			TokenEndpoint:         "https://issuer.example/token",
			JWKSURI:               "https://issuer.example/keys",
			SigningAlgorithms:     []string{"RS256"},
		}); err != nil {
			t.Fatal(err)
		}

		return response.Result(), nil
	})

	if _, err := p.discover(t.Context()); !errors.Is(err, errDiscovery) {
		t.Fatalf("expected discovery failure, got %v", err)
	}

	p.discovery.retryAfter = time.Time{}
	if _, err := p.discover(t.Context()); err != nil || calls != 2 {
		t.Fatalf("expected discovery to recover after cooldown, got %v", err)
	}
}

func TestOIDCCachesAndRefreshesKeys(t *testing.T) {
	t.Parallel()

	key := signingKeyFixture(t).Marshal()
	calls := 0
	p := metadataProvider(t, func(*http.Request) (*http.Response, error) {
		calls++

		return keySetResponse(t, []jwkset.JWKMarshal{key}), nil
	})

	lookup := func(kid string) error {
		t.Helper()

		token := jwt.New(jwt.SigningMethodRS256)
		token.Header["kid"] = kid
		doc := &discoveryDocument{JWKSURI: "https://issuer.example/keys"}
		_, err := p.signingKey(t.Context(), doc, token)

		return err
	}

	if err := lookup("key-1"); err != nil {
		t.Fatal(err)
	}

	key.KID = "key-2"

	if err := lookup("key-2"); err == nil || calls != 1 {
		t.Fatal("unknown key refresh should be rate limited")
	}

	p.keys.retryAfter = time.Time{}

	if err := lookup("key-2"); err != nil || calls != 2 {
		t.Fatalf("rotated key should be used after refresh, got %v", err)
	}

	if err := lookup("key-1"); err == nil {
		t.Fatal("retired key accepted after refresh")
	}

	p.keys.expiresAt = time.Time{}

	if err := lookup("key-2"); err == nil {
		t.Fatal("expired key set accepted during cooldown")
	}

	p.keys.retryAfter = time.Time{}

	if err := lookup("key-2"); err != nil || calls != 3 {
		t.Fatalf("expired key set should be refreshed, got %v", err)
	}
}

func TestOIDCSigningKeyCandidates(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name      string
		validKeys int
		badKeys   int
		badFirst  bool
		duplicate bool
		wantError bool
	}{
		{name: "unsupported curve before RSA", validKeys: 1, badKeys: 1, badFirst: true},
		{name: "malformed certificate after RSA with same kid", validKeys: 1, badKeys: 2},
		{name: "only unparseable keys", badKeys: 2, wantError: true},
		{name: "skipped keys do not consume cap", validKeys: maxSigningKeys, badKeys: 2},
		{name: "too many parsed keys", validKeys: maxSigningKeys + 1, badKeys: 2, wantError: true},
		{name: "duplicate usable kid", validKeys: 2, badKeys: 2, duplicate: true, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			jwk := signingKeyFixture(t)
			keys := signingKeyCandidates(jwk, tc.validKeys, tc.badKeys, tc.badFirst, tc.duplicate)
			p := metadataProvider(t, func(*http.Request) (*http.Response, error) {
				return keySetResponse(t, keys), nil
			})

			token := jwt.New(jwt.SigningMethodRS256)
			token.Header["kid"] = jwk.Marshal().KID
			doc := &discoveryDocument{JWKSURI: "https://issuer.example/keys"}

			key, err := p.signingKey(t.Context(), doc, token)
			if tc.wantError {
				if !errors.Is(err, errInvalidJWKS) {
					t.Fatalf("expected invalid key set, got %v", err)
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}

				publicKey, ok := key.(*rsa.PublicKey)
				if !ok || !publicKey.Equal(jwk.Key()) || len(p.keys.keys) != tc.validKeys {
					t.Fatal("expected RSA signing key and only parsed keys in cache")
				}
			}
		})
	}
}

func signingKeyCandidates(
	jwk jwkset.JWK,
	validKeys, badKeys int,
	badFirst, duplicate bool,
) []jwkset.JWKMarshal {
	unsupported := jwk.Marshal()
	unsupported.KTY = jwkset.KtyEC
	unsupported.CRV = "secp256k1"
	malformed := jwk.Marshal()
	malformed.X5C = []string{"not-a-certificate"}
	bad := []jwkset.JWKMarshal{unsupported, malformed}[:badKeys]

	keys := make([]jwkset.JWKMarshal, 0, validKeys+badKeys)
	if badFirst {
		keys = append(keys, bad...)
	}

	for i := range validKeys {
		key := jwk.Marshal()
		if i > 0 && !duplicate {
			key.KID = fmt.Sprintf("key-%d", i+1)
		}

		keys = append(keys, key)
	}

	if !badFirst {
		keys = append(keys, bad...)
	}

	return keys
}

type oidcMetadataTransport func(*http.Request) (*http.Response, error)

func (f oidcMetadataTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestOIDCMetadataCooldownSurvivesCancellation(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name          string
		wantDiscovery bool
		load          func(context.Context, *CustomProvider) error
	}{
		{
			name: "discovery", wantDiscovery: true,
			load: func(ctx context.Context, p *CustomProvider) error {
				_, err := p.discover(ctx)
				return err
			},
		},
		{
			name: "JWKS",
			load: func(ctx context.Context, p *CustomProvider) error {
				doc := &discoveryDocument{JWKSURI: "https://issuer.example/keys"}
				_, err := p.signingKey(ctx, doc, jwt.New(jwt.SigningMethodRS256))

				return err
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			calls := 0
			transport := func(req *http.Request) (*http.Response, error) {
				calls++

				cancel()

				if req.Context().Err() != nil {
					t.Error("cancelling the caller cancelled a shared metadata refresh")
				}

				if _, ok := req.Context().Deadline(); !ok {
					t.Error("expected a deadline for the metadata refresh")
				}

				response := httptest.NewRecorder()
				response.WriteHeader(http.StatusServiceUnavailable)

				return response.Result(), nil
			}
			p := metadataProvider(t, transport)

			err := tc.load(ctx, p)
			if !errors.Is(err, errUpstreamRequest) ||
				errors.Is(err, errDiscovery) != tc.wantDiscovery {
				t.Fatalf("unexpected metadata error classification: %v", err)
			}

			if err := tc.load(t.Context(), p); err == nil || calls != 1 {
				t.Fatalf("expected a refresh cooldown after %d requests, got %v", calls, err)
			}
		})
	}
}
