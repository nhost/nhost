package providers_test

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"math/big"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/nhost/nhost/services/auth/go/oidc"
	"github.com/nhost/nhost/services/auth/go/providers"
	"github.com/nhost/nhost/services/auth/go/providers/mock"
	"go.uber.org/mock/gomock"
	"golang.org/x/oauth2"
)

const (
	organization = "ab123456-0000-4000-8000-0123456789ab"
	personal     = "9188040d-6c67-4c5b-b112-36a304b66dad"
	loginHost    = "https://login.microsoftonline.com/"
	keysURL      = loginHost + "common/discovery/v2.0/keys"
	graphURL     = "https://graph.microsoft.com/oidc/userinfo"
	graphEmail   = "Jane@example.org"
	clientID     = "test-client"
	accessToken  = "synthetic-access"
)

func entraTestClaims() jwt.MapClaims {
	return jwt.MapClaims{
		"sub":      "subject",
		"email":    graphEmail,
		"xms_edov": true,
		"tid":      organization,
		"iss":      loginHost + organization + "/v2.0",
		"aud":      clientID,
		"exp":      time.Now().Add(time.Hour).Unix(),
		"iat":      time.Now().Add(-time.Minute).Unix(),
	}
}

func signEntraToken(
	t *testing.T,
	key *rsa.PrivateKey,
	claims jwt.MapClaims,
	header map[string]any,
) string {
	t.Helper()

	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	token.Header["kid"] = "key-1"
	maps.Copy(token.Header, header)

	raw, err := token.SignedString(key)
	if err != nil {
		t.Fatalf("signing test ID token: %v", err)
	}

	return raw
}

func entraJSON(t *testing.T, data any) string {
	t.Helper()

	body, err := json.Marshal(data)
	if err != nil {
		t.Fatalf("encoding fixture: %v", err)
	}

	return string(body)
}

func entraTestKey(key *rsa.PrivateKey) map[string]any {
	return map[string]any{
		"kty": "RSA", "kid": "key-1", "use": "sig",
		"issuer": loginHost + "{tenantid}/v2.0",
		"n":      base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
		"e":      base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
	}
}

func entraTestSet(t *testing.T, keys ...map[string]any) string {
	t.Helper()
	return entraJSON(t, map[string]any{"keys": keys})
}

type entraFixture struct {
	graph, exchange, keys string
	requests              atomic.Int32
}

func (f *entraFixture) provider(t *testing.T, tenant string) *providers.EntraID {
	t.Helper()

	base := loginHost + tenant + "/oauth2/v2.0"
	transport := mock.NewMockEntraKeyTransport(gomock.NewController(t))
	transport.EXPECT().
		RoundTrip(gomock.Any()).
		AnyTimes().
		DoAndReturn(func(req *http.Request) (*http.Response, error) {
			var body string
			switch url := req.URL.String(); {
			case url == keysURL && req.Method == http.MethodGet && req.Header.Get("Authorization") == "":
				f.requests.Add(1)

				if f.keys == "" {
					return nil, io.ErrUnexpectedEOF
				}

				body = f.keys
			case url == graphURL && req.Method == http.MethodGet && req.Header.Get("Authorization") == "Bearer "+accessToken:
				body = f.graph
			case url == base+"/token" && req.Method == http.MethodPost:
				body = f.exchange
			default:
				t.Error("unexpected outbound request")
				return nil, io.ErrUnexpectedEOF
			}

			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {"application/json"}},
				Body:       io.NopCloser(strings.NewReader(body)),
			}, nil
		})

	previous := http.DefaultTransport
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = previous })

	provider := providers.NewEntraIDProvider(
		clientID,
		"",
		"https://auth.example.org",
		tenant,
		providers.DefaultEntraIDScopes,
	)

	adapter, ok := provider.Oauth2().(*providers.EntraID)
	if !ok || !strings.HasPrefix(adapter.AuthCodeURL("state", nil), base+"/authorize?") ||
		adapter.Endpoint.TokenURL != base+"/token" {
		t.Fatal("unexpected Entra provider or OAuth endpoint")
	}

	if f.requests.Load() != 0 {
		t.Fatal("provider construction fetched keys")
	}

	return adapter
}

func (f *entraFixture) check(
	t *testing.T,
	resolve providers.EntraDomainResolver,
	trust, reject bool,
	requests int32,
	causes ...error,
) {
	t.Helper()

	if f.requests.Load() != 0 {
		t.Fatal("fetched keys before resolving domain evidence")
	}

	got, err := resolve(t.Context())
	if got != trust || (err != nil) != reject || f.requests.Load() != requests {
		t.Errorf(
			"got trust=%t rejection=%t key requests=%d; want %t, %t, %d",
			got,
			err != nil,
			f.requests.Load(),
			trust,
			reject,
			requests,
		)
	}

	for _, cause := range causes {
		if !errors.Is(err, cause) {
			t.Errorf("got error %v, want %v", err, cause)
		}
	}
}

// The ordinary constructor and Graph both use http.DefaultTransport. Keep the
// fixture serial so every outbound request is intercepted, including startup.
func TestEntraDomainTrust(t *testing.T) { //nolint:paralleltest // Replaces http.DefaultTransport.
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generating test key: %v", err)
	}

	checkEntraGraph(t, key)
	checkEntraClaims(t, key)
	checkEntraMismatches(t, key)
	checkEntraExchange(t, key)
	checkEntraKeys(t, key)
}

func checkEntraGraph(t *testing.T, key *rsa.PrivateKey) {
	t.Helper()

	digest := sha256.Sum256([]byte(accessToken))
	claims := entraTestClaims()
	claims["at_hash"] = base64.RawURLEncoding.EncodeToString(digest[:16])
	claims["aud"] = []string{clientID}
	claims["azp"] = clientID
	claims["nbf"] = time.Now().Add(time.Minute).Unix()
	claims["idp"] = "live.com" // A guest in the issuing organization.
	raw := signEntraToken(
		t,
		key,
		claims,
		map[string]any{"jku": "https://unexpected.invalid", "x5u": "https://unexpected.invalid"},
	)

	tests := []struct {
		name, authority, verification string
		status                        oidc.EmailVerificationStatus
		invalidGraph, trust, reject   bool
		requests                      int32
	}{
		{name: "common guest", authority: "common", trust: true, requests: 1},
		{name: "organizations guest", authority: "organizations", trust: true, requests: 1},
		{name: "matching pin", authority: organization, trust: true, requests: 1},
		{
			name:      "mixed case pin",
			authority: strings.ToUpper(organization),
			trust:     true,
			requests:  1,
		},
		{name: "other pin", authority: "aaaabbbb-0000-4000-8000-0123456789ab", reject: true},
		{name: "consumers", authority: "consumers"},
		{name: "personal pin", authority: personal},
		{name: "alias", authority: "example.org"},
		{name: "other authority", authority: "common/"},
		{name: "no authority", authority: ""},
		{
			name:         "malformed Graph verification",
			authority:    "common",
			verification: `"true"`,
			invalidGraph: true,
		},
		{
			name:         "false",
			authority:    "common",
			verification: "false",
			status:       oidc.EmailVerificationStatusUnverified,
		},
		{
			name:         "null",
			authority:    "common",
			verification: "null",
			status:       oidc.EmailVerificationStatusUnverified,
		},
		{
			name:         "independent proof",
			authority:    "common",
			verification: "true",
			status:       oidc.EmailVerificationStatusVerified,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			graph := `{"sub":"subject","email":"Jane@example.org","givenname":"Jane","familyname":"Doe"`
			if tt.verification != "" {
				graph += `,"email_verified":` + tt.verification
			}

			f := &entraFixture{
				graph: graph + "}",
				exchange: entraJSON(
					t,
					map[string]any{"access_token": accessToken, "id_token": raw},
				),
				keys: entraTestSet(t, entraTestKey(key)),
			}
			adapter := f.provider(t, tt.authority)

			token, err := adapter.Exchange(t.Context(), "synthetic-code")
			if err != nil {
				t.Fatal("synthetic exchange failed")
			}

			profile, err := adapter.GetProfile(
				t.Context(),
				token.AccessToken,
				new("untrusted"),
				map[string]any{"id_token": "untrusted"},
			)
			if tt.invalidGraph {
				if err == nil || f.requests.Load() != 0 {
					t.Fatal("expected profile decoding to fail without fetching keys")
				}

				return
			}

			if err != nil || profile.ProviderUserID != "subject" || profile.Email != graphEmail ||
				profile.Name != "Jane Doe" ||
				profile.EmailVerified != tt.status {
				t.Fatal("unexpected Graph profile or verification status")
			}

			resolve := adapter.DomainTrustResolver(token, profile)
			token.AccessToken = "other"

			// A second resolver with a mismatched access token never borrows
			// the first exchange's proof or changes the first resolver's result.
			other := adapter.DomainTrustResolver(token, profile)
			f.check(t, other, false, tt.reject || tt.trust, 0)
			f.check(t, resolve, tt.trust, tt.reject, tt.requests)
		})
	}
}

func checkEntraClaims(t *testing.T, key *rsa.PrivateKey) {
	t.Helper()

	now := time.Now()
	person := jwt.MapClaims{"tid": personal, "iss": loginHost + personal + "/v2.0"}
	futurePerson := maps.Clone(person)
	futurePerson["iat"] = now.Add(3 * time.Minute).Unix()
	expired := jwt.MapClaims{
		"iat": now.Add(-time.Hour).Unix(),
		"exp": now.Add(-3 * time.Minute).Unix(),
	}
	keys := entraTestSet(t, entraTestKey(key))

	tests := []struct {
		name, omit, authority string
		claims                jwt.MapClaims
		header                map[string]any
		keys                  string
		trust, reject         bool
		requests              int32
	}{
		{name: "member", keys: keys, trust: true, requests: 1},
		{
			name: "within leeway",
			claims: jwt.MapClaims{
				"exp": now.Add(-time.Minute).Unix(),
				"iat": now.Add(-time.Hour).Unix(),
			},
			keys:     keys,
			trust:    true,
			requests: 1,
		},
		{name: "personal", claims: person},
		{name: "personal under common with future issued at", claims: futurePerson},
		{
			name:      "personal under organizations",
			authority: "organizations",
			claims:    person,
			reject:    true,
		},
		{name: "personal under pin", authority: organization, claims: person, reject: true},
		{name: "missing domain proof", omit: "xms_edov"},
		{name: "wrong claim case", omit: "xms_edov", claims: jwt.MapClaims{"XMS_EDOV": true}},
		{name: "negative proof", claims: jwt.MapClaims{"xms_edov": false}},
		{name: "null proof", claims: jwt.MapClaims{"xms_edov": nil}},
		{name: "string true", claims: jwt.MapClaims{"xms_edov": "true"}},
		{name: "string one", claims: jwt.MapClaims{"xms_edov": "1"}},
		{name: "numeric one", claims: jwt.MapClaims{"xms_edov": 1}},
		{name: "array", claims: jwt.MapClaims{"xms_edov": []bool{true}}},
		{
			name: "no email substitutes",
			omit: "email",
			claims: jwt.MapClaims{
				"preferred_username": graphEmail,
				"upn":                graphEmail,
				"emails":             []string{graphEmail},
			},
		},
		{name: "empty email", claims: jwt.MapClaims{"email": ""}},
		{
			name:   "non-string email",
			claims: jwt.MapClaims{"email": []string{graphEmail}},
			reject: true,
		},
		{
			name:   "email differs by case even without evidence",
			omit:   "xms_edov",
			claims: jwt.MapClaims{"email": strings.ToLower(graphEmail)},
			reject: true,
		},
		{name: "missing subject", omit: "sub", reject: true},
		{name: "subject case", claims: jwt.MapClaims{"sub": "Subject"}, reject: true},
		{
			name:   "subject conflict despite false proof",
			claims: jwt.MapClaims{"sub": "different", "xms_edov": false},
			reject: true,
		},
		{name: "missing tenant", omit: "tid", reject: true},
		{
			name: "noncanonical tenant",
			claims: jwt.MapClaims{
				"tid": strings.ToUpper(organization),
				"iss": loginHost + strings.ToUpper(organization) + "/v2.0",
			},
			reject: true,
		},
		{
			name:   "alias tenant",
			claims: jwt.MapClaims{"tid": "example.org", "iss": loginHost + "example.org/v2.0"},
			reject: true,
		},
		{name: "missing issuer", omit: "iss", reject: true},
		{
			name:   "issuer mismatch",
			claims: jwt.MapClaims{"iss": loginHost + personal + "/v2.0"},
			reject: true,
		},
		{
			name:   "issuer slash",
			claims: jwt.MapClaims{"iss": loginHost + organization + "/v2.0/"},
			reject: true,
		},
		{name: "no audience", omit: "aud", reject: true},
		{name: "wrong audience", claims: jwt.MapClaims{"aud": "other"}, reject: true},
		{
			name:   "wrong audience without proof",
			omit:   "xms_edov",
			claims: jwt.MapClaims{"aud": "other"},
			reject: true,
		},
		{
			name:   "two audiences",
			claims: jwt.MapClaims{"aud": []string{clientID, "other"}},
			reject: true,
		},
		{
			name:   "duplicate audience",
			claims: jwt.MapClaims{"aud": []string{clientID, clientID}},
			reject: true,
		},
		{name: "other authorized party", claims: jwt.MapClaims{"azp": "other"}, reject: true},
		{name: "null authorized party", claims: jwt.MapClaims{"azp": nil}, reject: true},
		{name: "bad hash", claims: jwt.MapClaims{"at_hash": "other"}, reject: true},
		{name: "null hash", claims: jwt.MapClaims{"at_hash": nil}, reject: true},
		{name: "missing expiration", omit: "exp", reject: true},
		{
			name:   "invalid expiration without proof",
			omit:   "xms_edov",
			claims: jwt.MapClaims{"exp": "yesterday"},
			reject: true,
		},
		{name: "expired without proof", omit: "xms_edov", claims: expired},
		{name: "expired during key outage", claims: expired, requests: 1},
		{name: "expired", claims: expired, keys: keys, reject: true, requests: 1},
		{name: "missing issued at", omit: "iat", reject: true},
		{name: "invalid issued at", claims: jwt.MapClaims{"iat": "yesterday"}, reject: true},
		{
			name:     "issued too late",
			claims:   jwt.MapClaims{"iat": now.Add(3 * time.Minute).Unix()},
			keys:     keys,
			reject:   true,
			requests: 1,
		},
		{
			name:     "not yet valid",
			claims:   jwt.MapClaims{"nbf": now.Add(3 * time.Minute).Unix()},
			keys:     keys,
			reject:   true,
			requests: 1,
		},
		{name: "invalid not before", claims: jwt.MapClaims{"nbf": nil}, reject: true},
		{name: "empty key ID", header: map[string]any{"kid": ""}, reject: true},
		{name: "numeric key ID", header: map[string]any{"kid": 42}, reject: true},
		{name: "other algorithm", header: map[string]any{"alg": "PS256"}, reject: true},
		{name: "unencoded payload", header: map[string]any{"b64": false}, reject: true},
		{
			name:   "unsupported critical header",
			header: map[string]any{"crit": []string{"extra"}},
			reject: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			claims := entraTestClaims()
			delete(claims, tt.omit)
			maps.Copy(claims, tt.claims)
			raw := signEntraToken(t, key, claims, tt.header)
			f := &entraFixture{keys: tt.keys}

			authority := tt.authority
			if authority == "" {
				authority = "common"
			}

			adapter := f.provider(t, authority)
			token := (&oauth2.Token{AccessToken: accessToken}).WithExtra(
				map[string]any{"id_token": raw},
			)
			profile := oidc.Profile{ProviderUserID: "subject", Email: graphEmail}
			f.check(
				t,
				adapter.DomainTrustResolver(token, profile),
				tt.trust,
				tt.reject,
				tt.requests,
			)
		})
	}
}

func checkEntraMismatches(t *testing.T, key *rsa.PrivateKey) {
	t.Helper()

	tests := []struct {
		name   string
		claims jwt.MapClaims
	}{
		{name: "app", claims: jwt.MapClaims{"aud": "other"}},
		{name: "access token", claims: jwt.MapClaims{"at_hash": "other"}},
		{name: "tenant", claims: jwt.MapClaims{"tid": "example.org"}},
		{name: "issuer", claims: jwt.MapClaims{"iss": loginHost + personal + "/v2.0"}},
		{name: "subject", claims: jwt.MapClaims{"sub": "other"}},
		{name: "email", claims: jwt.MapClaims{"email": "other@example.org"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			claims := entraTestClaims()
			maps.Copy(claims, tt.claims)

			token := (&oauth2.Token{AccessToken: accessToken}).WithExtra(
				map[string]any{"id_token": signEntraToken(t, key, claims, nil)},
			)
			profile := oidc.Profile{ProviderUserID: "subject", Email: graphEmail}

			f := &entraFixture{}
			resolve := f.provider(t, "common").DomainTrustResolver(token, profile)
			f.check(t, resolve, false, true, 0, providers.ErrEntraClaimMismatch)
		})
	}
}

func checkEntraExchange(t *testing.T, key *rsa.PrivateKey) {
	t.Helper()

	raw := signEntraToken(t, key, entraTestClaims(), nil)
	parts := strings.Split(raw, ".")
	ambiguous := `{"xms_edov":false,` + entraJSON(t, entraTestClaims())[1:]

	unavailable := `{"level":"WARN",` +
		`"msg":"Entra signing keys unavailable, treating email domains as unverified",` +
		`"reason":"network"}` + "\n"

	tests := []struct {
		name                 string
		value                any
		missingEmail, reject bool
		requests             int32
		wantLogged           string
	}{
		{name: "omitted"},
		{name: "wrong type", value: false, reject: true},
		{name: "empty", value: "", reject: true},
		{name: "malformed", value: "not a JWT", reject: true},
		{name: "empty signature", value: parts[0] + "." + parts[1] + ".", reject: true},
		{name: "truncated signature", value: parts[0] + "." + parts[1] + ".AQ", reject: true},
		{name: "invalid encoding", value: parts[0] + "." + parts[1] + ".***", reject: true},
		{
			name: "duplicate claim",
			value: fmt.Sprintf(
				"%s.%s.%s",
				parts[0],
				base64.RawURLEncoding.EncodeToString([]byte(ambiguous)),
				parts[2],
			),
			reject: true,
		},
		{name: "Graph email absent", value: raw, missingEmail: true},
		{name: "keys unavailable", value: raw, requests: 1, wantLogged: unavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &entraFixture{}
			adapter := f.provider(t, "common")

			var logged bytes.Buffer
			adapter.SetLogger(slog.New(slog.NewJSONHandler(&logged, &slog.HandlerOptions{
				ReplaceAttr: func(_ []string, attr slog.Attr) slog.Attr {
					if attr.Key == slog.TimeKey {
						return slog.Attr{}
					}

					return attr
				},
			})))

			token := &oauth2.Token{AccessToken: accessToken}
			if tt.value != nil {
				token = token.WithExtra(map[string]any{"id_token": tt.value})
			}

			profile := oidc.Profile{ProviderUserID: "subject", Email: graphEmail}
			if tt.missingEmail {
				profile.Email = ""
			}

			f.check(t, adapter.DomainTrustResolver(token, profile), false, tt.reject, tt.requests)

			// Only a failed key refresh logs, and never with token or email data.
			if logged.String() != tt.wantLogged {
				t.Errorf("logged %q, want %q", logged.String(), tt.wantLogged)
			}
		})
	}
}

func checkEntraKeys(t *testing.T, key *rsa.PrivateKey) {
	t.Helper()

	raw := signEntraToken(t, key, entraTestClaims(), nil)

	other, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generating alternate key: %v", err)
	}

	mismatch := providers.ErrEntraSigningKeyMismatch

	tests := []struct {
		name      string
		changes   map[string]any
		duplicate bool
		wantErr   error
	}{
		{
			name: "tenant issuer",
			changes: map[string]any{
				"issuer":  loginHost + organization + "/v2.0",
				"alg":     "RS256",
				"key_ops": []string{"verify"},
			},
		},
		{
			name:    "other issuer",
			changes: map[string]any{"issuer": loginHost + personal + "/v2.0"},
			wantErr: mismatch,
		},
		{
			name:      "one compatible key",
			changes:   map[string]any{"issuer": loginHost + personal + "/v2.0"},
			duplicate: true,
		},
		{name: "ambiguous keys", duplicate: true, wantErr: mismatch},
		{
			name:    "wrong template",
			changes: map[string]any{"issuer": loginHost + "{tenant}/v2.0"},
			wantErr: mismatch,
		},
		{name: "no issuer", changes: map[string]any{"issuer": nil}, wantErr: mismatch},
		{name: "unknown key", changes: map[string]any{"kid": "other"}, wantErr: mismatch},
		{
			name:    "wrong signature",
			changes: entraTestKey(other),
			wantErr: jwt.ErrTokenSignatureInvalid,
		},
		{name: "short modulus", changes: map[string]any{"n": "AQAB"}, wantErr: mismatch},
		{name: "bad exponent", changes: map[string]any{"e": "AQ"}, wantErr: mismatch},
		{name: "other type", changes: map[string]any{"kty": "EC"}, wantErr: mismatch},
		{name: "other algorithm", changes: map[string]any{"alg": "PS256"}, wantErr: mismatch},
		{name: "encryption", changes: map[string]any{"use": "enc"}, wantErr: mismatch},
		{
			name:    "other operations",
			changes: map[string]any{"key_ops": []string{"sign"}},
			wantErr: mismatch,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			jwk := entraTestKey(key)
			maps.Copy(jwk, tt.changes)

			keys := []map[string]any{jwk}
			if tt.duplicate {
				keys = append(keys, entraTestKey(key))
			}

			f := &entraFixture{keys: entraTestSet(t, keys...)}
			adapter := f.provider(t, "common")
			token := (&oauth2.Token{AccessToken: accessToken}).WithExtra(
				map[string]any{"id_token": raw},
			)
			profile := oidc.Profile{ProviderUserID: "subject", Email: graphEmail}
			resolve := adapter.DomainTrustResolver(token, profile)
			f.check(t, resolve, tt.wantErr == nil, tt.wantErr != nil, 1, tt.wantErr)
		})
	}
}
