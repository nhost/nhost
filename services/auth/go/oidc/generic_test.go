package oidc_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MicahParks/jwkset"
	"github.com/golang-jwt/jwt/v5"
	"github.com/nhost/nhost/services/auth/go/oidc"
	"github.com/nhost/nhost/services/auth/go/safehttp"
	"golang.org/x/oauth2"
)

const (
	fixtureCode    = "upstream-code"
	fixtureNonce   = "browser-nonce"
	fixtureEmail   = "person@example.com"
	fixtureSubject = "stable-subject"
)

var errOIDCFixtureTransport = errors.New("request failed with fixture-secret")

type oidcFixture struct {
	issuer         string
	client         *http.Client
	key            *rsa.PrivateKey
	discoveryCalls atomic.Int32
	keyCalls       atomic.Int32
	tokenCalls     atomic.Int32
	userInfoCalls  atomic.Int32
	discoveryURL   string
	disableNonce   bool
	verifier       string
}

type oidcFixtureOptions struct {
	browserClaims        jwt.MapClaims
	omitUserInfo         bool
	wrongUserInfoSubject bool
}

func newOIDCFixture(t *testing.T, opts oidcFixtureOptions) *oidcFixture {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}

	f := &oidcFixture{
		key:      key,
		verifier: oauth2.GenerateVerifier(),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /application/o/test/.well-known/openid-configuration", func(
		w http.ResponseWriter, _ *http.Request,
	) {
		f.discoveryCalls.Add(1)

		doc := map[string]any{
			"issuer":                                f.issuer,
			"authorization_endpoint":                f.issuer + "authorize/",
			"token_endpoint":                        f.issuer + "token/",
			"jwks_uri":                              f.issuer + "jwks/",
			"id_token_signing_alg_values_supported": []string{"RS256", "HS256", "none"},
			"authorization_response_iss_parameter_supported": true,
		}
		if !opts.omitUserInfo {
			doc["userinfo_endpoint"] = f.issuer + "userinfo/"
		}

		writeFixtureJSON(t, w, doc)
	})
	mux.HandleFunc("GET /application/o/test/jwks/", func(w http.ResponseWriter, _ *http.Request) {
		f.keyCalls.Add(1)

		jwk, err := jwkset.NewJWKFromKey(&f.key.PublicKey, jwkset.JWKOptions{
			Metadata: jwkset.JWKMetadataOptions{
				KID: "key-1", USE: jwkset.UseSig, ALG: jwkset.AlgRS256,
			},
		})
		if err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusInternalServerError)

			return
		}

		writeFixtureJSON(t, w, jwkset.JWKSMarshal{Keys: []jwkset.JWKMarshal{jwk.Marshal()}})
	})
	mux.HandleFunc("POST /application/o/test/token/", func(w http.ResponseWriter, r *http.Request) {
		f.tokenCalls.Add(1)

		clientID, secret, _ := r.BasicAuth()
		if err := r.ParseForm(); err != nil || clientID != "web" || secret != "fixture-secret" ||
			r.PostForm.Get(
				"code",
			) != fixtureCode || r.PostForm.Get("code_verifier") != f.verifier ||
			r.PostForm.Get(
				"redirect_uri",
			) != "https://auth.example.com/v1/oidc/first/callback" {
			t.Error("invalid token request")
			w.WriteHeader(http.StatusBadRequest)

			return
		}

		claims := f.claims("web", hashNonce(fixtureNonce))
		delete(claims, "email")
		maps.Copy(claims, opts.browserClaims)

		idToken, err := f.sign(claims)
		if err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusInternalServerError)

			return
		}

		writeFixtureJSON(t, w, map[string]string{
			"access_token": "fixture-access-token", "token_type": "Bearer", "id_token": idToken,
		})
	})
	mux.HandleFunc(
		"GET /application/o/test/userinfo/",
		func(w http.ResponseWriter, r *http.Request) {
			f.userInfoCalls.Add(1)

			if r.Header.Get("Authorization") != "Bearer fixture-access-token" {
				t.Error("invalid UserInfo authorization header")
				w.WriteHeader(http.StatusUnauthorized)

				return
			}

			subject := fixtureSubject
			if opts.wrongUserInfoSubject {
				subject = "another-subject"
			}

			writeFixtureJSON(t, w, map[string]any{
				"sub": subject, "email": fixtureEmail, "email_verified": true,
			})
		},
	)

	server := httptest.NewTLSServer(mux)
	t.Cleanup(server.Close)
	f.issuer = server.URL + "/application/o/test/"
	f.client = server.Client()

	return f
}

func writeFixtureJSON(t *testing.T, w http.ResponseWriter, body any) {
	t.Helper()

	w.Header().Set("Content-Type", "application/json")

	if err := json.NewEncoder(w).Encode(body); err != nil {
		t.Error(err)
	}
}

func hashNonce(nonce string) string {
	digest := sha256.Sum256([]byte(nonce))

	return hex.EncodeToString(digest[:])
}

func (f *oidcFixture) claims(audience, nonce string) jwt.MapClaims {
	now := time.Now()

	return jwt.MapClaims{
		"iss": f.issuer, "sub": fixtureSubject, "aud": audience,
		"iat": now.Unix(), "exp": now.Add(time.Minute).Unix(),
		"email": fixtureEmail, "email_verified": true, "nonce": nonce,
	}
}

func (f *oidcFixture) sign(claims jwt.MapClaims) (string, error) {
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	token.Header["kid"] = "key-1"

	signed, err := token.SignedString(f.key)
	if err != nil {
		return "", fmt.Errorf("signing fixture token: %w", err)
	}

	return signed, nil
}

func (f *oidcFixture) provider(t *testing.T) *oidc.CustomProvider {
	t.Helper()

	serverURL, err := url.Parse("https://auth.example.com/v1")
	if err != nil {
		t.Fatal(err)
	}

	provider, err := oidc.NewCustomProvider("first", oidc.CustomProviderConfig{
		Issuer:       f.issuer,
		DiscoveryURL: f.discoveryURL,
		ClientID:     "web",
		ClientSecret: "fixture-secret",
		Scopes:       nil,
		Audiences:    []string{"mobile", "desktop"},
		DisableNonce: f.disableNonce,
	}, serverURL, f.client)
	if err != nil {
		t.Fatal(err)
	}

	return provider
}

func TestOIDCBrowserProtocol(t *testing.T) {
	t.Parallel()

	f := newOIDCFixture(t, oidcFixtureOptions{})
	p := f.provider(t)

	location, err := p.AuthorizationURL(t.Context(), "signed-state", fixtureNonce, f.verifier)
	if err != nil {
		t.Fatal(err)
	}

	assertAuthorizationURL(t, location, f.verifier)

	for _, issuer := range []*string{nil, new("https://another.example")} {
		if _, err := p.Exchange(
			t.Context(),
			fixtureCode,
			f.verifier,
			fixtureNonce,
			issuer,
		); err == nil {
			t.Error("exchange accepted a missing or incorrect response issuer")
		}
	}

	profile, err := p.Exchange(t.Context(), fixtureCode, f.verifier, fixtureNonce, &f.issuer)
	if err != nil {
		t.Fatal(err)
	}

	if profile.Email != fixtureEmail || !profile.EmailVerified.IsVerified() ||
		profile.ProviderUserID != fixtureSubject {
		t.Errorf("unexpected profile: %+v", profile)
	}

	if f.discoveryCalls.Load() != 1 || f.tokenCalls.Load() != 1 || f.keyCalls.Load() != 1 {
		t.Error("discovery should be reused and invalid issuers should not be exchanged")
	}
}

func TestOIDCExchangeIdentity(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		opts       oidcFixtureOptions
		wantEmail  string
		wantLoader bool
	}{
		{
			name:      "email in token",
			opts:      oidcFixtureOptions{browserClaims: jwt.MapClaims{"email": fixtureEmail}},
			wantEmail: fixtureEmail,
		},
		{name: "no UserInfo endpoint", opts: oidcFixtureOptions{omitUserInfo: true}},
		{name: "defer UserInfo", wantLoader: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			f := newOIDCFixture(t, tt.opts)

			profile, load, err := f.provider(t).ExchangeIdentity(
				t.Context(), fixtureCode, f.verifier, fixtureNonce, &f.issuer,
			)
			if err != nil {
				t.Fatal(err)
			}

			if profile.ProviderUserID != fixtureSubject || profile.Email != tt.wantEmail ||
				(load != nil) != tt.wantLoader || f.userInfoCalls.Load() != 0 {
				t.Fatalf("unexpected identity or eager UserInfo request: %+v", profile)
			}

			if load == nil {
				return
			}

			enriched, err := load(t.Context())
			if err != nil || enriched.ProviderUserID != profile.ProviderUserID ||
				enriched.Email != fixtureEmail || !enriched.EmailVerified.IsVerified() || f.userInfoCalls.Load() != 1 {
				t.Fatalf("unexpected UserInfo result: %+v, %v", enriched, err)
			}
		})
	}
}

func TestProviderErrorCode(t *testing.T) {
	t.Parallel()

	tests := []struct{ name, code, want string }{
		{"authorization", "access_denied", "access_denied"},
		{"token", "invalid_grant", "invalid_grant"},
		{"unknown", "custom_error", "unknown"},
		{"control character", "invalid_client\nfixture-secret", "unknown"},
		{"empty", "", "unknown"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := oidc.ProviderErrorCode(tt.code); got != tt.want {
				t.Errorf("ProviderErrorCode() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestOIDCTokenExchangeDiagnostics(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name         string
		errorCode    string
		requestFails bool
		want         string
	}{
		{
			name: "unauthorized client", errorCode: "invalid_client",
			want: `OIDC token exchange failed: status 401, error "invalid_client"`,
		},
		{
			name: "invalid error code", errorCode: "invalid_client\nsecret=fixture-secret",
			want: `OIDC token exchange failed: status 401, error "unknown"`,
		},
		{
			name: "oversized error code", errorCode: strings.Repeat("x", 129),
			want: `OIDC token exchange failed: status 401, error "unknown"`,
		},
		{
			name: "missing error code",
			want: `OIDC token exchange failed: status 401, error "unknown"`,
		},
		{
			name: "transport failure", requestFails: true,
			want: "OIDC token exchange failed: DNS lookup failed",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			fixture := newOIDCFixture(t, oidcFixtureOptions{})
			transport := fixture.client.Transport
			fixture.client.Transport = oidcMetadataTransport(
				func(req *http.Request) (*http.Response, error) {
					if !strings.HasSuffix(req.URL.Path, "/token/") {
						return transport.RoundTrip(req)
					}

					if tc.requestFails {
						return nil, &net.DNSError{
							Err:  errOIDCFixtureTransport.Error(),
							Name: "fixture-secret",
						}
					}

					response := httptest.NewRecorder()
					response.Header().Set("Content-Type", "application/json")
					response.WriteHeader(http.StatusUnauthorized)
					writeFixtureJSON(t, response, map[string]string{
						"error": tc.errorCode, "error_description": "secret=fixture-secret",
					})

					return response.Result(), nil
				},
			)
			provider := fixture.provider(t)

			_, err := provider.Exchange(
				t.Context(), fixtureCode, fixture.verifier, fixtureNonce, &fixture.issuer,
			)
			// Exact matching also rejects any leaked body, description, secret, or URL.
			if err == nil || err.Error() != tc.want {
				t.Error("unexpected or unsafe token exchange diagnostic")
			}
		})
	}
}

func TestOIDCUpstreamDiagnostics(t *testing.T) {
	t.Parallel()

	tests := []struct {
		path   string
		status int
		want   string
	}{
		{
			"/jwks/",
			http.StatusServiceUnavailable,
			"loading OIDC signing keys: OIDC upstream error: unexpected HTTP status 503",
		},
		{
			"/userinfo/",
			http.StatusUnauthorized,
			"loading OIDC UserInfo: OIDC upstream error: unexpected HTTP status 401",
		},
		{"/userinfo/", 0, "loading OIDC UserInfo: OIDC upstream error: request failed"},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("%s%d", tt.path, tt.status), func(t *testing.T) {
			t.Parallel()

			f := newOIDCFixture(t, oidcFixtureOptions{})
			transport := f.client.Transport
			f.client.Transport = oidcMetadataTransport(
				func(req *http.Request) (*http.Response, error) {
					if !strings.HasSuffix(req.URL.Path, tt.path) {
						return transport.RoundTrip(req)
					}

					if tt.status == 0 {
						return nil, errOIDCFixtureTransport
					}

					response := httptest.NewRecorder()
					http.Error(response, "fixture-secret", tt.status)

					return response.Result(), nil
				},
			)

			provider := f.provider(t)

			_, err := provider.Exchange(
				t.Context(),
				fixtureCode,
				f.verifier,
				fixtureNonce,
				&f.issuer,
			)
			if err == nil || !strings.HasSuffix(err.Error(), tt.want) ||
				strings.Contains(err.Error(), "discovery") ||
				strings.Contains(err.Error(), "fixture-") ||
				strings.Contains(err.Error(), f.issuer) {
				t.Fatalf("expected only a safe endpoint diagnostic ending in %q", tt.want)
			}
		})
	}
}

func TestOIDCBrowserAudiences(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		claims    jwt.MapClaims
		wantError string
	}{
		{name: "client only", claims: jwt.MapClaims{"aud": "web"}},
		{
			name:   "trusted extra",
			claims: jwt.MapClaims{"aud": []string{"mobile", "web"}, "azp": "web"},
		},
		{
			name:      "native only",
			claims:    jwt.MapClaims{"aud": "mobile"},
			wantError: "missing client audience",
		},
		{
			name:      "untrusted extra",
			claims:    jwt.MapClaims{"aud": []string{"web", "other"}, "azp": "web"},
			wantError: "untrusted audience",
		},
		{
			name:      "missing party",
			claims:    jwt.MapClaims{"aud": []string{"web", "mobile"}},
			wantError: "missing authorized party",
		},
		{
			name:      "native party",
			claims:    jwt.MapClaims{"aud": []string{"web", "mobile"}, "azp": "mobile"},
			wantError: "untrusted authorized party",
		},
		{
			name:      "wrong party",
			claims:    jwt.MapClaims{"azp": "mobile"},
			wantError: "untrusted authorized party",
		},
		{
			name:      "empty party",
			claims:    jwt.MapClaims{"azp": ""},
			wantError: "untrusted authorized party",
		},
		{
			name:      "null party",
			claims:    jwt.MapClaims{"azp": nil},
			wantError: "untrusted authorized party",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			f := newOIDCFixture(t, oidcFixtureOptions{browserClaims: tt.claims})
			provider := f.provider(t)

			profile, err := provider.Exchange(
				t.Context(), fixtureCode, f.verifier, fixtureNonce, &f.issuer,
			)
			if tt.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantError) {
					t.Fatalf("expected %q, got %v", tt.wantError, err)
				}

				return
			}

			if err != nil || profile.ProviderUserID != fixtureSubject {
				t.Fatalf("expected verified browser profile, got %+v, %v", profile, err)
			}
		})
	}
}

func assertAuthorizationURL(t *testing.T, location, verifier string) {
	t.Helper()

	authorizationURL, err := url.Parse(location)
	if err != nil {
		t.Fatal(err)
	}

	for key, want := range map[string]string{
		"client_id": "web", "state": "signed-state", "nonce": hashNonce(fixtureNonce),
		"response_type": "code", "scope": "openid email profile", "code_challenge_method": "S256",
		"code_challenge": oauth2.S256ChallengeFromVerifier(verifier),
	} {
		if got := authorizationURL.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
}

func TestOIDCRejectsDifferentUserInfoSubject(t *testing.T) {
	t.Parallel()

	f := newOIDCFixture(t, oidcFixtureOptions{wrongUserInfoSubject: true})
	if _, err := f.provider(t).Exchange(
		t.Context(), fixtureCode, f.verifier, fixtureNonce, &f.issuer,
	); err == nil || !strings.Contains(err.Error(), "UserInfo subject mismatch") {
		t.Fatalf("expected UserInfo subject rejection, got %v", err)
	}
}

func TestOIDCNativeDiscoveryFailure(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		raw   string
		nonce string
		want  string
	}{
		{name: "empty token", nonce: fixtureNonce, want: "invalid OIDC ID token"},
		{name: "empty nonce", raw: "token", want: "invalid OIDC ID token"},
		{
			name:  "discovery unavailable",
			raw:   "token",
			nonce: fixtureNonce,
			want:  "invalid OIDC discovery document",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			f := &oidcFixture{
				issuer: "https://issuer.example",
				client: &http.Client{
					Transport: oidcMetadataTransport(func(*http.Request) (*http.Response, error) {
						if tt.raw == "" || tt.nonce == "" {
							t.Error("invalid input should not trigger discovery")
						}

						return nil, errOIDCFixtureTransport
					}),
				},
			}

			_, err := f.provider(t).VerifyNative(t.Context(), tt.raw, tt.nonce)
			if err == nil || !strings.HasPrefix(err.Error(), tt.want) {
				t.Fatalf("expected %q, got %v", tt.want, err)
			}
		})
	}
}

func TestOIDCNativeClaims(t *testing.T) {
	t.Parallel()

	f := newOIDCFixture(t, oidcFixtureOptions{})
	p := f.provider(t)
	nonce := "native-nonce"
	digest := hashNonce(nonce)

	for _, tc := range []struct {
		name   string
		mutate func(jwt.MapClaims)
	}{
		{name: "wrong issuer", mutate: func(c jwt.MapClaims) { c["iss"] = strings.TrimSuffix(f.issuer, "/") }},
		{name: "wrong audience", mutate: func(c jwt.MapClaims) { c["aud"] = "unconfigured" }},
		{name: "extra untrusted audience", mutate: func(c jwt.MapClaims) { c["aud"] = []string{"mobile", "other"}; c["azp"] = "mobile" }},
		{name: "missing authorized party", mutate: func(c jwt.MapClaims) { c["aud"] = []string{"mobile", "desktop"} }},
		{name: "wrong authorized party", mutate: func(c jwt.MapClaims) { c["azp"] = "desktop" }},
		{name: "missing nonce", mutate: func(c jwt.MapClaims) { delete(c, "nonce") }},
		{name: "wrong nonce", mutate: func(c jwt.MapClaims) { c["nonce"] = nonce }},
		{name: "missing subject", mutate: func(c jwt.MapClaims) { delete(c, "sub") }},
		{name: "missing issue time", mutate: func(c jwt.MapClaims) { delete(c, "iat") }},
		{name: "future issue time", mutate: func(c jwt.MapClaims) { c["iat"] = time.Now().Add(time.Minute).Unix() }},
		{name: "future not before", mutate: func(c jwt.MapClaims) { c["nbf"] = time.Now().Add(time.Minute).Unix() }},
		{name: "missing expiration", mutate: func(c jwt.MapClaims) { delete(c, "exp") }},
		{name: "expired", mutate: func(c jwt.MapClaims) {
			c["iat"] = time.Now().Add(-time.Hour).Unix()
			c["exp"] = time.Now().Add(-time.Minute).Unix()
		}},
		{name: "string verification", mutate: func(c jwt.MapClaims) { c["email_verified"] = "true" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			claims := f.claims("mobile", digest)
			tc.mutate(claims)

			token, err := f.sign(claims)
			if err != nil {
				t.Fatal(err)
			}

			_, err = p.VerifyNative(t.Context(), token, nonce)
			if err == nil || !strings.Contains(err.Error(), "invalid OIDC ID token") {
				t.Fatalf("expected invalid token, got %v", err)
			}
		})
	}

	claims := f.claims("mobile", digest)
	delete(claims, "email_verified")

	token, err := f.sign(claims)
	if err != nil {
		t.Fatal(err)
	}

	profile, err := p.VerifyNative(t.Context(), token, nonce)
	if err != nil || profile.EmailVerified != oidc.EmailVerificationStatusUnknown ||
		profile.ProviderUserID != fixtureSubject {
		t.Fatalf(
			"expected validated profile with unknown email verification, got %+v, %v",
			profile,
			err,
		)
	}

	parts := strings.Split(token, ".")
	if _, err := p.VerifyNative(t.Context(), parts[0]+"."+parts[1]+".AAAA", nonce); err == nil {
		t.Error("accepted an invalid signature")
	}

	hmac := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)

	signed, err := hmac.SignedString([]byte("fixture-not-a-signing-key"))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := p.VerifyNative(t.Context(), signed, nonce); err == nil {
		t.Error("accepted a symmetric signature advertised in discovery")
	}
}

func TestOIDCNativeClockSkew(t *testing.T) {
	t.Parallel()

	fixture := newOIDCFixture(t, oidcFixtureOptions{})
	provider := fixture.provider(t)

	for _, claim := range []string{"iat", "nbf"} {
		t.Run(claim, func(t *testing.T) {
			t.Parallel()

			claims := fixture.claims("mobile", hashNonce(fixtureNonce))
			claims[claim] = time.Now().Add(5 * time.Second).Unix()

			token, err := fixture.sign(claims)
			if err != nil {
				t.Fatal(err)
			}

			if _, err := provider.VerifyNative(t.Context(), token, fixtureNonce); err != nil {
				t.Fatalf("valid token with small clock skew rejected: %v", err)
			}
		})
	}
}

func TestOIDCNativeDefaultAndAdditionalAudiences(t *testing.T) {
	t.Parallel()

	fixture := newOIDCFixture(t, oidcFixtureOptions{})

	provider := fixture.provider(t)
	tests := []struct {
		name   string
		claims jwt.MapClaims
	}{
		{name: "client ID", claims: jwt.MapClaims{"aud": "web"}},
		{name: "mobile", claims: jwt.MapClaims{"aud": "mobile"}},
		{name: "desktop", claims: jwt.MapClaims{"aud": "desktop"}},
		{
			name:   "multiple native audiences",
			claims: jwt.MapClaims{"aud": []string{"mobile", "desktop"}, "azp": "mobile"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			claims := fixture.claims("web", hashNonce(fixtureNonce))
			maps.Copy(claims, tt.claims)

			token, err := fixture.sign(claims)
			if err != nil {
				t.Fatal(err)
			}

			if _, err := provider.VerifyNative(t.Context(), token, fixtureNonce); err != nil {
				t.Errorf("valid audience rejected: %v", err)
			}
		})
	}
}

func TestOIDCNonceDisabled(t *testing.T) {
	t.Parallel()

	fixture := newOIDCFixture(t, oidcFixtureOptions{})
	fixture.disableNonce = true
	provider := fixture.provider(t)

	rawURL, err := provider.AuthorizationURL(t.Context(), "state", fixtureNonce, fixture.verifier)
	if err != nil {
		t.Fatal(err)
	}

	authURL, err := url.Parse(rawURL)
	if err != nil {
		t.Fatal(err)
	}

	if authURL.Query().Has("nonce") {
		t.Fatal("authorization URL sent a nonce with nonce checks disabled")
	}

	claims := fixture.claims("web", "")
	delete(claims, "nonce")

	token, err := fixture.sign(claims)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := provider.VerifyNative(t.Context(), token, ""); err != nil {
		t.Fatalf("verified token without a nonce was rejected: %v", err)
	}
}

func TestOIDCDiscoveryOverride(t *testing.T) {
	t.Parallel()

	const overridePath = "/metadata"

	metadata := httptest.NewTLSServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != overridePath {
				w.WriteHeader(http.StatusNotFound)
				return
			}

			issuer := "https://" + r.Host + "/issuer"
			writeFixtureJSON(t, w, map[string]any{
				"issuer": issuer, "authorization_endpoint": issuer + "/authorize",
				"token_endpoint": issuer + "/token", "jwks_uri": issuer + "/jwks",
				"id_token_signing_alg_values_supported": []string{"RS256"},
			})
		}),
	)
	t.Cleanup(metadata.Close)

	fixture := &oidcFixture{
		issuer:       metadata.URL + "/issuer",
		client:       metadata.Client(),
		discoveryURL: metadata.URL + overridePath,
	}
	provider := fixture.provider(t)

	if _, err := provider.AuthorizationURL(
		t.Context(), "state", fixtureNonce, oauth2.GenerateVerifier(),
	); err != nil {
		t.Fatal(err)
	}
}

type oidcMetadataTransport func(*http.Request) (*http.Response, error)

func (f oidcMetadataTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestOIDCDiscoveryUsesHardenedClient(t *testing.T) {
	t.Parallel()

	f := newOIDCFixture(t, oidcFixtureOptions{})
	f.client = safehttp.New(safehttp.Config{})

	p := f.provider(t)
	if _, err := p.AuthorizationURL(t.Context(), "state", fixtureNonce, f.verifier); err == nil {
		t.Fatal("hardened client allowed a request to a loopback issuer")
	}

	if f.discoveryCalls.Load() != 0 {
		t.Fatal("request reached the loopback fixture")
	}
}

func TestOIDCDiscoveryTransportErrorOmitsCredentials(t *testing.T) {
	t.Parallel()

	const credential = "fixture-secret"

	for _, tc := range []struct {
		cause error
		want  string
	}{
		{&net.DNSError{Name: credential}, "DNS lookup failed"},
		{&tls.CertificateVerificationError{Err: errOIDCFixtureTransport}, "TLS certificate verification failed"},
		{context.DeadlineExceeded, "request timed out"},
		{fmt.Errorf("%s: %w", credential, os.ErrDeadlineExceeded), "request timed out"},
		{errors.Join(errOIDCFixtureTransport, os.ErrDeadlineExceeded), "request timed out"},
		{context.Canceled, "request canceled"},
		{safehttp.ErrBlockedAddress, "address blocked by policy"},
		{errOIDCFixtureTransport, "request failed"},
	} {
		f := &oidcFixture{
			issuer: "https://issuer.example",
			client: &http.Client{Transport: oidcMetadataTransport(
				func(*http.Request) (*http.Response, error) { return nil, tc.cause },
			)},
		}
		f.discoveryURL = "https://issuer.example/metadata?token=" + credential
		p := f.provider(t)

		_, err := p.AuthorizationURL(t.Context(), "state", fixtureNonce, oauth2.GenerateVerifier())
		if err == nil ||
			err.Error() != "invalid OIDC discovery document: OIDC upstream error: "+tc.want {
			t.Errorf("expected safe discovery category %q", tc.want)
		}
	}
}

func TestOIDCDiscoveryRejectsInvalidMetadata(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name  string
		field string
		value any
	}{
		{name: "missing issuer", field: "issuer", value: ""},
		{name: "wrong issuer", field: "issuer", value: "https://other.example"},
		{name: "non-HTTPS authorization", field: "authorization_endpoint", value: "http://idp.example/authorize"},
		{name: "authorization parameter collision", field: "authorization_endpoint", value: "https://idp.example/authorize?nonce=unexpected"},
		{name: "relative token endpoint", field: "token_endpoint", value: "/token"},
		{name: "credential in JWKS URL", field: "jwks_uri", value: "https://user@idp.example/jwks"},
		{name: "fragment in UserInfo URL", field: "userinfo_endpoint", value: "https://idp.example/userinfo#fragment"},
		{name: "symmetric signing only", field: "id_token_signing_alg_values_supported", value: []string{"HS256"}},
		{name: "unsupported token auth", field: "token_endpoint_auth_methods_supported", value: []string{"none"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			server := httptest.NewTLSServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					issuer := "https://" + r.Host
					doc := map[string]any{
						"issuer": issuer, "authorization_endpoint": issuer + "/authorize",
						"token_endpoint": issuer + "/token", "jwks_uri": issuer + "/jwks",
						"id_token_signing_alg_values_supported": []string{"RS256"},
					}
					doc[tc.field] = tc.value
					writeFixtureJSON(t, w, doc)
				}),
			)
			t.Cleanup(server.Close)

			f := &oidcFixture{issuer: server.URL, client: server.Client()}

			p := f.provider(t)
			if _, err := p.AuthorizationURL(
				t.Context(), "signed-state", fixtureNonce, oauth2.GenerateVerifier(),
			); err == nil || !strings.Contains(err.Error(), "invalid OIDC discovery document") {
				t.Fatalf("expected invalid metadata error, got %v", err)
			}
		})
	}
}
