package controller_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/go-cmp/cmp"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/nhost/nhost/internal/lib/oapi/middleware"
	"github.com/nhost/nhost/services/auth/go/api"
	"github.com/nhost/nhost/services/auth/go/controller"
	"github.com/nhost/nhost/services/auth/go/controller/mock"
	"github.com/nhost/nhost/services/auth/go/notifications"
	"github.com/nhost/nhost/services/auth/go/oidc"
	"github.com/nhost/nhost/services/auth/go/pkce"
	"github.com/nhost/nhost/services/auth/go/providers"
	providermock "github.com/nhost/nhost/services/auth/go/providers/mock"
	"github.com/nhost/nhost/services/auth/go/sql"
	"github.com/nhost/nhost/services/auth/go/tokenpurpose"
	"go.uber.org/mock/gomock"
)

const (
	entraAccess   = "synthetic-access"
	entraEmail    = "Jane@example.org"
	entraTenant   = "ab123456-0000-4000-8000-0123456789ab"
	entraLogin    = "https://login.microsoftonline.com/"
	entraVerifier = "synthetic-test-verifier-with-at-least-43-characters"

	entraSignupEvent      = "Entra domain trust applied to signup"
	entraDomainLinkEvent  = "Entra domain trust applied to automatic link"
	entraGraphLinkEvent   = "Entra verified email applied to automatic link"
	entraRejectionEvent   = "rejecting Entra domain evidence"
	entraLinkRefusedEvent = "refusing automatic Entra link: account or identity already linked"
	entraLinkFailureEvent = "failed to link Entra account"
)

type entraFixture struct {
	authority, idToken, keys, graphVerification string

	// onKeys runs while the signing key request is in flight.
	onKeys func()
}

func trustedEntraFixture(t *testing.T) entraFixture {
	t.Helper()

	return signedEntraFixture(t, entraTenant, jwt.MapClaims{"email": entraEmail, "xms_edov": true})
}

func signedEntraFixture(t *testing.T, tenant string, optional jwt.MapClaims) entraFixture {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}

	digest := sha256.Sum256([]byte(entraAccess))
	claims := jwt.MapClaims{
		"sub": "subject", "at_hash": base64.RawURLEncoding.EncodeToString(digest[:sha256.Size/2]),
		"tid": tenant, "iss": entraLogin + tenant + "/v2.0", "aud": "test-client",
		"iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix(),
	}
	maps.Copy(claims, optional)

	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	token.Header["kid"] = "test-key"

	raw, err := token.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}

	return entraFixture{
		idToken: raw,
		keys: fmt.Sprintf(
			`{"keys":[{"kty":"RSA","kid":"test-key","use":"sig","issuer":%q,"n":%q,"e":%q}]}`,
			entraLogin+"{tenantid}/v2.0",
			base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
		),
	}
}

func (f entraFixture) responses() (string, string) {
	exchange := fmt.Sprintf(`{"access_token":%q`, entraAccess)
	if f.idToken != "" {
		exchange += fmt.Sprintf(`,"id_token":%q`, f.idToken)
	}

	graph := fmt.Sprintf(`{"sub":"subject","email":%q`, entraEmail)
	if f.graphVerification != "" {
		graph += `,"email_verified":` + f.graphVerification
	}

	return exchange + "}", graph + "}"
}

func (f entraFixture) provider(
	t *testing.T,
	ctrl *gomock.Controller,
	wantKeys int,
) *providers.Provider {
	t.Helper()

	transport := providermock.NewMockEntraKeyTransport(ctrl)
	previous := http.DefaultTransport
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = previous })

	if f.authority == "" {
		f.authority = "common"
	}

	exchange, graph := f.responses()

	var keyRequests atomic.Int32
	t.Cleanup(func() {
		if got := int(keyRequests.Load()); got != wantKeys {
			t.Errorf("signing key requests = %d, want %d", got, wantKeys)
		}
	})

	transport.EXPECT().
		RoundTrip(gomock.Any()).
		AnyTimes().
		DoAndReturn(func(req *http.Request) (*http.Response, error) {
			var body string
			switch url := req.URL.String(); {
			case req.Method == http.MethodPost && url == entraLogin+f.authority+"/oauth2/v2.0/token":
				body = exchange
			case req.Method == http.MethodGet && url == "https://graph.microsoft.com/oidc/userinfo" &&
				req.Header.Get("Authorization") == "Bearer "+entraAccess:
				body = graph
			case req.Method == http.MethodGet && url == entraLogin+"common/discovery/v2.0/keys" &&
				req.Header.Get("Authorization") == "":
				keyRequests.Add(1)

				if f.onKeys != nil {
					f.onKeys()
				}

				if f.keys == "" {
					return nil, io.ErrUnexpectedEOF
				}

				body = f.keys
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

	return providers.NewEntraIDProvider(
		"test-client",
		"",
		"https://auth.example.org/v1",
		f.authority,
		providers.DefaultEntraIDScopes,
	)
}

type entraFlow struct {
	name               string
	signup, pkce, post bool
	connect            *string
	disconnected       <-chan struct{}
}

func (flow entraFlow) callback(
	t *testing.T,
	c *controller.Controller,
	signer *controller.JWTGetter,
	injected *string,
) (url.Values, *bytes.Buffer) {
	t.Helper()

	var challenge *string
	if flow.pkce {
		challenge = new(s256Challenge(entraVerifier))
	}

	state := getStateWithSignupAndPKCE(
		t,
		signer,
		flow.connect,
		api.SignUpOptions{},
		flow.signup,
		challenge,
	)

	var (
		response any
		err      error
	)

	logs := captureEntraAudit(t, c, flow, state, injected, func(ctx *gin.Context) {
		if flow.post {
			response, err = c.SignInProviderCallbackPost(
				ctx,
				api.SignInProviderCallbackPostRequestObject{
					Provider: "entraid",
					Body: &api.SignInProviderCallbackPostFormdataRequestBody{
						State: state, Code: new("test-code"), IdToken: injected,
						User: new(`{"email_verified":true,"xms_edov":true}`),
					},
				},
			)
		} else {
			response, err = c.SignInProviderCallbackGet(
				ctx,
				api.SignInProviderCallbackGetRequestObject{
					Provider: "entraid",
					Params: api.SignInProviderCallbackGetParams{
						State:   state,
						Code:    new("test-code"),
						IdToken: injected,
					},
				},
			)
		}
	})

	if err != nil {
		t.Fatalf("callback failed: %v", err)
	}

	var location string
	switch r := response.(type) {
	case api.SignInProviderCallbackGet302Response:
		location = r.Headers.Location
	case api.SignInProviderCallbackPost302Response:
		location = r.Headers.Location
	case controller.ErrorRedirectResponse:
		location = r.Headers.Location
	default:
		t.Fatalf("unexpected callback response: %T", response)
	}

	redirect, err := url.Parse(location)
	if err != nil || redirect.Scheme != "http" || redirect.Host != "localhost:3000" ||
		redirect.Query().Get("state") != "some-random-state" {
		t.Fatal("incorrect callback redirect or state")
	}

	return redirect.Query(), logs
}

func expectSignupLookup(
	db *mock.MockDBClient,
	provider string,
	existing bool,
	providerErr, emailErr error,
) {
	lookup := db.EXPECT().GetUserByProviderID(gomock.Any(), sql.GetUserByProviderIDParams{
		ProviderID: provider, ProviderUserID: "subject",
	})
	if providerErr != nil {
		lookup.Return(sql.AuthUser{}, providerErr)
		return
	}

	lookup.Return(sql.AuthUser{}, pgx.ErrNoRows)

	email := db.EXPECT().GetUserByEmail(gomock.Any(), sql.Text(entraEmail)).After(lookup)
	switch {
	case existing:
		user := getSigninUser(uuid.New())
		user.Email = sql.Text(entraEmail)
		email.Return(user, nil)
	case emailErr != nil:
		email.Return(sql.AuthUser{}, emailErr)
	default:
		email.Return(sql.AuthUser{}, pgx.ErrNoRows)
	}
}

type signupWrite struct {
	entraSession

	params sql.InsertUserWithUserProviderParams
}

type entraSession struct {
	refreshHash pgtype.Text
	code        sql.InsertPKCEAuthorizationCodeParams
}

func (w *signupWrite) expect(t *testing.T, db *mock.MockDBClient, immediate bool, insertErr error) {
	t.Helper()

	if immediate {
		db.EXPECT().
			InsertUserWithUserProviderAndRefreshToken(gomock.Any(), gomock.Any()).
			DoAndReturn(
				func(_ context.Context, p sql.InsertUserWithUserProviderAndRefreshTokenParams) (sql.InsertUserWithUserProviderAndRefreshTokenRow, error) {
					w.params = sql.InsertUserWithUserProviderParams{
						ID:             p.ID,
						Email:          p.Email,
						EmailVerified:  p.EmailVerified,
						Ticket:         p.Ticket,
						Disabled:       p.Disabled,
						ProviderID:     p.ProviderID,
						ProviderUserID: p.ProviderUserID,
					}

					w.refreshHash = p.RefreshTokenHash
					if string(p.RefreshTokenMetadata) != testSessionMetadata {
						t.Error("missing callback session metadata")
					}

					return sql.InsertUserWithUserProviderAndRefreshTokenRow{
						ID:             p.ID,
						RefreshTokenID: uuid.New(),
					}, insertErr
				})

		return
	}

	db.EXPECT().InsertUserWithUserProvider(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, p sql.InsertUserWithUserProviderParams) (uuid.UUID, error) {
			w.params = p
			return p.ID, insertErr
		})
}

func (w *signupWrite) expectConfirmation(emailer *mock.MockEmailer) {
	emailer.EXPECT().
		SendEmail(gomock.Any(), entraEmail, "en", notifications.TemplateNameEmailVerify,
			gomock.Cond(func(data notifications.TemplateData) bool {
				return strings.HasPrefix(data.Ticket, "verifyEmail:") &&
					data.Ticket == w.params.Ticket.String
			}))
}

func (w *entraSession) expectCode(db *mock.MockDBClient) *gomock.Call {
	return db.EXPECT().InsertPKCEAuthorizationCode(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, code sql.InsertPKCEAuthorizationCodeParams) (sql.AuthPkceAuthorizationCode, error) {
			w.code = code
			return sql.AuthPkceAuthorizationCode{UserID: code.UserID}, nil
		})
}

func (w *entraSession) expectSession(db *mock.MockDBClient, userID uuid.UUID) *gomock.Call {
	roles := db.EXPECT().GetUserRoles(gomock.Any(), userID).
		Return([]sql.AuthUserRole{{UserID: userID, Role: "user"}}, nil)
	insert := db.EXPECT().
		InsertRefreshtoken(gomock.Any(), gomock.Cond(func(p sql.InsertRefreshtokenParams) bool {
			return p.UserID == userID && p.Type == sql.RefreshTokenTypeRegular &&
				string(p.Metadata) == testSessionMetadata
		})).
		Do(func(_ context.Context, p sql.InsertRefreshtokenParams) { w.refreshHash = p.RefreshTokenHash }).
		Return(uuid.New(), nil)
	gomock.InOrder(
		roles,
		insert,
		db.EXPECT().
			UpdateUserLastSeen(gomock.Any(), userID).
			Return(sql.TimestampTz(time.Now()), nil),
	)

	return roles
}

func (w *entraSession) checkRefreshToken(t *testing.T, refreshToken string) {
	t.Helper()

	digest := sha256.Sum256([]byte(refreshToken))
	if refreshToken == "" || w.refreshHash != sql.Text(fmt.Sprintf(`\x%x`, digest)) {
		t.Error("redirect does not match the stored session")
	}
}

func (w *entraSession) redeem(
	t *testing.T,
	c *controller.Controller,
	db *mock.MockDBClient,
	user sql.AuthUser,
	code string,
) {
	t.Helper()

	if code == "" || w.code.UserID != user.ID || w.code.CodeHash != pkce.HashCode(code) ||
		w.code.CodeChallenge != s256Challenge(entraVerifier) {
		t.Fatal("callback code not bound to the user and challenge")
	}

	db.EXPECT().ConsumePKCEAuthorizationCode(gomock.Any(), sql.ConsumePKCEAuthorizationCodeParams{
		CodeHash: w.code.CodeHash, CodeChallenge: w.code.CodeChallenge,
	}).Return(sql.AuthPkceAuthorizationCode{UserID: w.code.UserID}, nil)
	db.EXPECT().GetUser(gomock.Any(), user.ID).Return(user, nil)
	w.expectSession(db, user.ID)

	resp, err := c.TokenExchange(
		sessionRequestContext(t.Context(), http.MethodPost, "/token/exchange"),
		api.TokenExchangeRequestObject{
			Body: &api.TokenExchangeRequest{Code: code, CodeVerifier: entraVerifier},
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	result, ok := resp.(api.TokenExchange200JSONResponse)
	if !ok || result.Session == nil || result.Session.AccessToken == "" ||
		result.Session.RefreshToken == "" ||
		result.Session.User == nil ||
		result.Session.User.Id != user.ID.String() ||
		result.Session.User.EmailVerified != user.EmailVerified {
		t.Fatal("code did not redeem for the stored user and verification status")
	}

	w.checkRefreshToken(t, result.Session.RefreshToken)
}

func captureEntraAudit(
	t *testing.T,
	c *controller.Controller,
	flow entraFlow,
	state string,
	injected *string,
	callback gin.HandlerFunc,
) *bytes.Buffer {
	t.Helper()

	const path = "/signin/provider/entraid/callback"

	method, target := http.MethodPost, path
	if !flow.post {
		query := url.Values{"state": {state}, "code": {"test-code"}}
		if injected != nil {
			query.Set("id_token", *injected)
		}

		method, target = http.MethodGet, path+"?"+query.Encode()
	}

	ctx, disconnect := context.WithCancel(t.Context())
	defer disconnect()

	go func() {
		select {
		case <-flow.disconnected:
			disconnect()
		case <-ctx.Done():
		}
	}()

	// Exercise the real request logger, including the callback query and untrusted trace headers.
	req := sessionRequestContext(ctx, method, target).Request
	req.Header.Set("X-B3-TraceId", "untrusted-trace")

	var logs bytes.Buffer

	rec := httptest.NewRecorder()
	_, engine := gin.CreateTestContext(rec)
	engine.ContextWithFallback = true
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	c.AuditLogger = logger
	engine.Use(middleware.Logger(logger))
	engine.Handle(method, path, callback)
	engine.ServeHTTP(rec, req)

	return &logs
}

func checkEntraAudit(
	t *testing.T,
	logs *bytes.Buffer,
	userID uuid.UUID,
	event, reason string,
) {
	t.Helper()

	if bytes.Contains(logs.Bytes(), []byte("private database detail")) {
		t.Error("logged raw Entra link error")
	}

	var got, want []map[string]any
	for line := range bytes.Lines(logs.Bytes()) {
		var record map[string]any
		if err := json.Unmarshal(line, &record); err != nil {
			t.Fatal("invalid structured callback log")
		}

		switch record["msg"] {
		case entraSignupEvent, entraRejectionEvent, entraDomainLinkEvent, entraGraphLinkEvent,
			entraLinkRefusedEvent, entraLinkFailureEvent:
			delete(record, "time")
			got = append(got, record)
		}
	}

	switch event {
	case "":
	case entraRejectionEvent:
		want = append(
			want,
			map[string]any{"level": "WARN", "msg": event, "reason": reason},
		)
	case entraLinkRefusedEvent:
		want = append(
			want,
			map[string]any{"level": "WARN", "msg": event, "user_id": userID.String()},
		)
	default:
		want = append(
			want,
			map[string]any{"level": "INFO", "msg": event, "user_id": userID.String()},
		)
	}

	if event != entraRejectionEvent && reason != "" {
		want = append(want, map[string]any{
			"level": "ERROR", "msg": entraLinkFailureEvent, "reason": reason,
		})
	}

	if !cmp.Equal(got, want) {
		t.Error("missing, duplicate or unsafe Entra event in the service log")
	}
}

//nolint:paralleltest // Each callback replaces http.DefaultTransport with its own endpoints.
func TestEntraCallbackReplay(t *testing.T) {
	const personal = "9188040d-6c67-4c5b-b112-36a304b66dad"

	supported := []string{"common", "organizations", entraTenant}
	positive := trustedEntraFixture(t)

	tests := []struct {
		name        string
		fixture     entraFixture
		authorities []string
		trusted     bool
	}{
		{
			name: "capture 5 false",
			fixture: signedEntraFixture(t, entraTenant, jwt.MapClaims{
				"email": entraEmail, "xms_edov": false,
			}),
			authorities: supported,
		},
		{
			name:        "capture 6 missing both claims",
			fixture:     signedEntraFixture(t, entraTenant, nil),
			authorities: supported,
		},
		{name: "capture 8 true", fixture: positive, authorities: supported, trusted: true},
		{
			name: "direct personal account",
			fixture: signedEntraFixture(t, personal, jwt.MapClaims{
				"email": entraEmail, "xms_edov": true,
			}),
			authorities: []string{"common"},
		},
		{
			name: "unsupported authority", fixture: positive,
			authorities: []string{"consumers", personal, "example.org", "common/"},
		},
	}
	for _, tt := range tests {
		for _, authority := range tt.authorities {
			t.Run(tt.name+"/"+authority, func(t *testing.T) {
				fixture := tt.fixture
				fixture.authority = authority
				checkEntraReplay(t, fixture, tt.trusted)
			})
		}
	}
}

func checkEntraReplay(t *testing.T, fixture entraFixture, trusted bool) {
	t.Helper()

	signup := entraSignupCase{fixture: fixture, confirm: true}

	link := entraSignInCase{fixture: fixture, wantError: api.UnverifiedUser}
	if trusted {
		signup = entraSignupCase{
			fixture:  fixture,
			verified: true,
			wantKeys: 1,
			audit:    entraSignupEvent,
		}
		link = entraSignInCase{fixture: fixture, wantKeys: 1, audit: entraDomainLinkEvent}
	}

	for _, flow := range []entraFlow{{name: "session"}, {name: "PKCE", pkce: true, post: true}} {
		t.Run(flow.name+"/signup", func(t *testing.T) { signup.run(t, flow) })
		t.Run(flow.name+"/first link", func(t *testing.T) { link.run(t, flow, nil) })
	}
}

func TestEntraCallbackSignup(t *testing.T) { //nolint:paralleltest // Global transport.
	signed := trustedEntraFixture(t)
	checkEntraCreation(t, signed)
	checkEntraRefusals(t, signed)
}

type entraSignupCase struct {
	name                       string
	fixture                    entraFixture
	injected                   *string
	skipConfirmation, disabled bool
	insertErr                  error
	wantKeys                   int
	verified, confirm          bool
	audit                      string
	wantError                  api.ErrorResponseError
}

func checkEntraCreation(t *testing.T, signed entraFixture) {
	t.Helper()

	flows := []entraFlow{
		{name: "sign-in"},
		{name: "sign-in PKCE", pkce: true, post: true},
		{name: "explicit signup", signup: true, post: true},
		{name: "explicit signup PKCE", signup: true, pkce: true},
	}
	tests := []entraSignupCase{
		{
			name:     "domain",
			fixture:  signed,
			wantKeys: 1,
			verified: true,
			audit:    entraSignupEvent,
		},
		{
			name:             "domain without required confirmation",
			skipConfirmation: true,
			fixture:          signed,
			injected:         new("invalid"),
			wantKeys:         1,
			verified:         true,
			audit:            entraSignupEvent,
		},
		{name: "injected only", injected: &signed.idToken, confirm: true},
		{
			name:    "Graph false",
			fixture: entraFixture{graphVerification: "false", idToken: signed.idToken},
			confirm: true,
		},
		{
			name:             "Graph null without required confirmation",
			fixture:          entraFixture{graphVerification: "null", idToken: signed.idToken},
			skipConfirmation: true,
		},
		{
			name:     "Graph verified independently",
			fixture:  entraFixture{graphVerification: "true", idToken: "invalid"},
			verified: true,
		},
		{
			name:     "key outage",
			fixture:  entraFixture{idToken: signed.idToken},
			wantKeys: 1,
			confirm:  true,
		},
		{
			name:      "disabled new users",
			disabled:  true,
			fixture:   signed,
			wantKeys:  1,
			verified:  true,
			audit:     entraSignupEvent,
			wantError: api.DisabledUser,
		},
		{
			name:      "failed write",
			insertErr: io.ErrUnexpectedEOF,
			fixture:   signed,
			wantKeys:  1,
			verified:  true,
			wantError: api.InternalServerError,
		},
	}

	for _, flow := range flows {
		for _, tt := range tests {
			t.Run(flow.name+"/"+tt.name, func(t *testing.T) {
				tt.run(t, flow)
			})
		}
	}
}

func (tt entraSignupCase) run(t *testing.T, flow entraFlow) {
	t.Helper()

	ctrl := gomock.NewController(t)
	db := mock.NewMockDBClient(ctrl)
	emailer := mock.NewMockEmailer(ctrl)
	cfg := getConfig()
	cfg.RequireEmailVerification = !tt.skipConfirmation
	cfg.DisableAutoSignup = flow.signup
	cfg.DisableNewUsers = tt.disabled
	c, signer := getController(t, ctrl, func() *controller.Config { return cfg },
		func(*gomock.Controller) controller.DBClient { return db },
		withEmailer(func(*gomock.Controller) *mock.MockEmailer { return emailer }))

	c.Providers["entraid"] = tt.fixture.provider(t, ctrl, tt.wantKeys)

	expectSignupLookup(db, "entraid", false, nil, nil)

	var write signupWrite

	immediate := !flow.pkce && !tt.confirm && !tt.disabled
	write.expect(t, db, immediate, tt.insertErr)

	if tt.confirm {
		write.expectConfirmation(emailer)
	}

	wantCode := flow.pkce && !tt.confirm && tt.wantError == ""
	if wantCode {
		write.expectCode(db)
	}

	if tt.wantError == "" {
		expectEntraProviderSession(db)
	}

	query, logs := flow.callback(t, c, signer, tt.injected)

	tt.checkWrite(t, write.params)
	checkEntraAudit(t, logs, write.params.ID, tt.audit, "")
	checkEntraRedirect(t, query, tt.wantError, wantCode, immediate && tt.wantError == "")

	if wantCode {
		user := getSigninUser(write.params.ID)
		user.Email, user.EmailVerified = write.params.Email, write.params.EmailVerified
		write.redeem(t, c, db, user, query.Get("code"))
	}

	if query.Has("refreshToken") {
		write.checkRefreshToken(t, query.Get("refreshToken"))
	}
}

func expectEntraProviderSession(db *mock.MockDBClient) {
	db.EXPECT().
		UpdateProviderSession(gomock.Any(), gomock.Cond(func(p sql.UpdateProviderSessionParams) bool {
			return p.ProviderID == "entraid" && p.ProviderUserID == "subject" && p.AccessToken != ""
		}))
}

func (tt entraSignupCase) checkWrite(t *testing.T, p sql.InsertUserWithUserProviderParams) {
	t.Helper()

	if p.ID == uuid.Nil || p.Email != sql.Text(entraEmail) ||
		p.ProviderID != "entraid" ||
		p.ProviderUserID != "subject" {
		t.Fatal("signup did not persist the Graph identity")
	}

	if p.EmailVerified != tt.verified || p.Disabled != tt.disabled ||
		p.Ticket.Valid != tt.confirm {
		t.Errorf(
			"unexpected signup: verified=%t disabled=%t ticket=%t",
			p.EmailVerified,
			p.Disabled,
			p.Ticket.Valid,
		)
	}
}

func checkEntraRedirect(
	t *testing.T,
	query url.Values,
	wantErr api.ErrorResponseError,
	code, session bool,
) {
	t.Helper()

	if got := query.Get("error"); got != string(wantErr) {
		t.Errorf("redirect error = %q, want %q", got, wantErr)
	}

	if query.Has("code") != code || query.Has("refreshToken") != session || query.Has("id_token") {
		t.Error("unexpected credentials on redirect")
	}
}

func checkEntraRefusals(t *testing.T, signed entraFixture) {
	t.Helper()

	tests := []struct {
		name, authority, rejection  string
		signup, existing, malformed bool
		keys                        string
		disconnect                  bool
		wantKeys                    int
		configure                   func(*controller.Config)
		providerErr, emailErr       error
		wantError                   api.ErrorResponseError
	}{
		{
			name:      "signup disabled",
			signup:    true,
			configure: func(c *controller.Config) { c.DisableSignup = true },
			wantError: api.SignupDisabled,
		},
		{
			name:      "automatic signup disabled",
			configure: func(c *controller.Config) { c.DisableAutoSignup = true },
			wantError: api.InvalidEmailPassword,
		},
		{
			name:      "blocked domain",
			configure: func(c *controller.Config) { c.BlockedEmailDomains = []string{"example.org"} },
			wantError: api.InvalidEmailPassword,
		},
		{
			name:      "explicit signup existing email",
			signup:    true,
			existing:  true,
			wantError: api.UserAlreadyExists,
		},
		{
			name:      "mismatched organization pin",
			authority: "aaaabbbb-0000-4000-8000-0123456789ab",
			rejection: "claim_mismatch",
			wantError: api.OauthProfileFetchFailed,
		},
		{
			name:      "app-specific signing key",
			keys:      strings.Replace(signed.keys, "test-key", "common-key", 1),
			wantKeys:  1,
			rejection: "signing_key_mismatch",
			wantError: api.OauthProfileFetchFailed,
		},
		{
			name:       "disconnected during key fetch",
			disconnect: true,
			wantKeys:   1,
			rejection:  "canceled",
			wantError:  api.OauthProfileFetchFailed,
		},
		{
			name:       "disconnected during key fetch for first link",
			existing:   true,
			disconnect: true,
			wantKeys:   1,
			rejection:  "canceled",
			wantError:  api.OauthProfileFetchFailed,
		},
		{
			name:      "invalid exchange cannot link despite callback injection",
			existing:  true,
			malformed: true,
			rejection: "malformed_token",
			wantError: api.OauthProfileFetchFailed,
		},
		{
			name:        "provider lookup failure",
			providerErr: io.ErrUnexpectedEOF,
			wantError:   api.InternalServerError,
		},
		{
			name:      "email lookup failure",
			emailErr:  io.ErrUnexpectedEOF,
			wantError: api.InternalServerError,
		},
		{
			name:      "invalid exchange despite callback injection",
			malformed: true,
			rejection: "malformed_token",
			wantError: api.OauthProfileFetchFailed,
		},
	}

	for _, tt := range tests {
		for _, usePKCE := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/pkce=%t", tt.name, usePKCE), func(t *testing.T) {
				ctrl := gomock.NewController(t)
				db := mock.NewMockDBClient(ctrl)

				cfg := getConfig()
				if tt.configure != nil {
					tt.configure(cfg)
				}

				c, signer := getController(
					t,
					ctrl,
					func() *controller.Config { return cfg },
					func(*gomock.Controller) controller.DBClient { return db },
				)

				fixture := signed
				fixture.authority = tt.authority

				if tt.malformed {
					fixture.idToken = "invalid"
				}

				if tt.keys != "" {
					fixture.keys = tt.keys
				}

				disconnected := make(chan struct{})

				if tt.disconnect {
					// Hold the fetch open so only the disconnect can end the callback.
					release := make(chan struct{})
					defer close(release)

					fixture.onKeys = func() {
						close(disconnected)
						<-release
					}
				}

				event := ""
				if tt.rejection != "" {
					event = entraRejectionEvent
				}

				c.Providers["entraid"] = fixture.provider(t, ctrl, tt.wantKeys)

				expectSignupLookup(db, "entraid", tt.existing, tt.providerErr, tt.emailErr)

				flow := entraFlow{
					signup: tt.signup, pkce: usePKCE, post: usePKCE, disconnected: disconnected,
				}
				query, logs := flow.callback(t, c, signer, &signed.idToken)
				checkEntraRedirect(t, query, tt.wantError, false, false)
				checkEntraAudit(t, logs, uuid.Nil, event, tt.rejection)
			})
		}
	}
}

type entraSignInCase struct {
	name                           string
	fixture                        entraFixture
	returning, requireConfirmation bool
	pending, disabled, restricted  bool
	linkErr, sessionErr            error
	wantKeys                       int
	audit, linkFailure             string
	wantError                      api.ErrorResponseError
}

func entraSubjectConflict() error {
	return fmt.Errorf("connecting: %w", &pgconn.PgError{
		Code: "23505", ConstraintName: "user_providers_provider_id_provider_user_id_key",
		Message: "private database detail",
	})
}

func TestEntraCallbackSignIn(t *testing.T) { //nolint:paralleltest // Global transport.
	signed := trustedEntraFixture(t)
	checkEntraSignIn(t, signed)
	checkEntraConnect(t, signed)
}

func checkEntraSignIn(t *testing.T, signed entraFixture) {
	t.Helper()

	graph := entraFixture{graphVerification: "true", idToken: "invalid"}
	conflict := fmt.Errorf("linking: %w", sql.ErrEntraIDAlreadyLinked)
	tests := []entraSignInCase{
		{name: "first domain link", fixture: signed, wantKeys: 1, audit: entraDomainLinkEvent},
		{name: "first verified Graph link", fixture: graph, audit: entraGraphLinkEvent},
		{
			name: "first domain link with required confirmation", requireConfirmation: true,
			fixture: signed, wantKeys: 1, audit: entraDomainLinkEvent,
		},
		{
			name: "first Graph link with required confirmation", requireConfirmation: true,
			fixture: graph, audit: entraGraphLinkEvent,
		},
		{name: "no exchange evidence", wantError: api.UnverifiedUser},
		{
			name:      "Graph false",
			fixture:   entraFixture{graphVerification: "false", idToken: signed.idToken},
			wantError: api.UnverifiedUser,
		},
		{
			name:      "Graph null",
			fixture:   entraFixture{graphVerification: "null", idToken: signed.idToken},
			wantError: api.UnverifiedUser,
		},
		{
			name: "key outage", fixture: entraFixture{idToken: signed.idToken},
			wantKeys: 1, wantError: api.UnverifiedUser,
		},
		{
			name:      "pending domain target",
			pending:   true,
			fixture:   signed,
			wantError: api.UnverifiedUser,
		},
		{
			name:      "pending Graph target",
			pending:   true,
			fixture:   graph,
			wantError: api.UnverifiedUser,
		},
		{
			name: "required confirmation pending", pending: true, requireConfirmation: true,
			fixture: signed, wantError: api.UnverifiedUser,
		},
		{name: "disabled target", disabled: true, fixture: signed, wantError: api.DisabledUser},
		{
			name:       "restricted target",
			restricted: true,
			fixture:    signed,
			wantError:  api.InvalidEmailPassword,
		},
		{
			name: "target no longer eligible while waiting", fixture: signed, wantKeys: 1,
			linkErr: fmt.Errorf("locking: %w", pgx.ErrNoRows), wantError: api.UnverifiedUser,
		},
		{
			name:      "domain link lost race",
			fixture:   signed,
			wantKeys:  1,
			linkErr:   conflict,
			audit:     entraLinkRefusedEvent,
			wantError: api.ProviderAccountAlreadyLinked,
		},
		{
			name:      "Graph second link refused",
			fixture:   graph,
			linkErr:   conflict,
			audit:     entraLinkRefusedEvent,
			wantError: api.ProviderAccountAlreadyLinked,
		},
		{
			name: "subject already owned", fixture: graph,
			linkErr: entraSubjectConflict(), wantError: api.ProviderAccountAlreadyLinked,
		},
		{
			name:     "unexpected constraint",
			fixture:  signed,
			wantKeys: 1,
			linkErr: fmt.Errorf("linking: %w", &pgconn.PgError{
				Code:           "23505",
				ConstraintName: "private database detail: other constraint",
				Message:        "private database detail",
				Detail:         "private database detail: " + entraEmail,
			}),
			linkFailure: "database",
			wantError:   api.InternalServerError,
		},
		{
			name:       "committed link audited even when sign-in fails",
			fixture:    signed,
			wantKeys:   1,
			sessionErr: io.ErrUnexpectedEOF,
			audit:      entraDomainLinkEvent,
			wantError:  api.InternalServerError,
		},
		{name: "known subject changed email", returning: true, fixture: signed},
		{
			name:      "known subject ignores invalid exchange evidence",
			returning: true,
			fixture:   entraFixture{idToken: "invalid"},
		},
		{
			name:      "known subject without required confirmation",
			returning: true,
			pending:   true,
			fixture:   signed,
		},
		{
			name:      "known subject disabled",
			returning: true,
			disabled:  true,
			fixture:   signed,
			wantError: api.DisabledUser,
		},
		{
			name:       "known subject restricted",
			returning:  true,
			restricted: true,
			fixture:    signed,
			wantError:  api.InvalidEmailPassword,
		},
	}

	for _, tt := range tests {
		for _, usePKCE := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/pkce=%t", tt.name, usePKCE), func(t *testing.T) {
				tt.run(t, entraFlow{pkce: usePKCE, post: usePKCE}, &signed.idToken)
			})
		}
	}
}

func (tt entraSignInCase) expectLookup(db *mock.MockDBClient, user sql.AuthUser) *gomock.Call {
	lookup := db.EXPECT().GetUserByProviderID(gomock.Any(), sql.GetUserByProviderIDParams{
		ProviderID: "entraid", ProviderUserID: "subject",
	})
	if tt.returning {
		return lookup.Return(user, nil)
	}

	lookup.Return(sql.AuthUser{}, pgx.ErrNoRows)

	email := db.EXPECT().
		GetUserByEmail(gomock.Any(), sql.Text(entraEmail)).
		After(lookup).
		Return(user, nil)
	if tt.audit == "" && tt.linkErr == nil {
		return email
	}

	return db.EXPECT().AutoLinkEntraID(gomock.Any(), sql.AutoLinkEntraIDParams{
		UserID: user.ID, Email: entraEmail, ProviderUserID: "subject",
	}).After(email).Return(user, tt.linkErr)
}

func (tt entraSignInCase) run(t *testing.T, flow entraFlow, injected *string) {
	t.Helper()

	ctrl := gomock.NewController(t)
	db := mock.NewMockDBClient(ctrl)

	user := getSigninUser(uuid.New())
	if !tt.returning {
		// An email lookup can match a differently cased stored address.
		user.Email = sql.Text(strings.ToLower(entraEmail))
	}

	user.EmailVerified, user.Disabled = !tt.pending, tt.disabled
	cfg := getConfig()

	cfg.RequireEmailVerification = tt.requireConfirmation
	if tt.restricted {
		cfg.BlockedEmails = []string{user.Email.String}
	}

	c, signer := getController(t, ctrl, func() *controller.Config { return cfg },
		func(*gomock.Controller) controller.DBClient { return db })
	c.Providers["entraid"] = tt.fixture.provider(t, ctrl, tt.wantKeys)

	resolved := tt.expectLookup(db, user)

	var session entraSession

	success := tt.wantError == ""
	switch {
	case tt.sessionErr != nil && flow.pkce:
		db.EXPECT().InsertPKCEAuthorizationCode(gomock.Any(), gomock.Any()).After(resolved).
			Return(sql.AuthPkceAuthorizationCode{}, tt.sessionErr)
	case tt.sessionErr != nil:
		db.EXPECT().GetUserRoles(gomock.Any(), user.ID).After(resolved).Return(nil, tt.sessionErr)
	case success:
		if flow.pkce {
			session.expectCode(db).After(resolved)
		} else {
			session.expectSession(db, user.ID).After(resolved)
		}

		expectEntraProviderSession(db)
	}

	query, logs := flow.callback(t, c, signer, injected)
	checkEntraAudit(t, logs, user.ID, tt.audit, tt.linkFailure)
	checkEntraRedirect(t, query, tt.wantError, success && flow.pkce, success && !flow.pkce)

	if success && flow.pkce {
		session.redeem(t, c, db, user, query.Get("code"))
	} else if success {
		session.checkRefreshToken(t, query.Get("refreshToken"))
	}
}

func checkEntraConnect(t *testing.T, signed entraFixture) {
	t.Helper()

	tests := []struct {
		name        string
		fixture     entraFixture
		connectErr  error
		linkFailure string
		wantError   api.ErrorResponseError
	}{
		{name: "authenticated additional identity", fixture: signed},
		{name: "no email evidence needed", fixture: entraFixture{graphVerification: "false"}},
		{
			name:       "identity already linked",
			fixture:    signed,
			connectErr: entraSubjectConflict(),
			wantError:  api.ProviderAccountAlreadyLinked,
		},
		{
			name:        "connection failure",
			fixture:     signed,
			connectErr:  fmt.Errorf("private database detail: %w", io.ErrUnexpectedEOF),
			linkFailure: "other",
			wantError:   api.InternalServerError,
		},
		{
			name:        "connect canceled",
			fixture:     signed,
			connectErr:  fmt.Errorf("private database detail: %w", context.Canceled),
			linkFailure: "canceled",
			wantError:   api.InternalServerError,
		},
		{
			name:        "connect timeout",
			fixture:     signed,
			connectErr:  fmt.Errorf("private database detail: %w", context.DeadlineExceeded),
			linkFailure: "timeout",
			wantError:   api.InternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			db := mock.NewMockDBClient(ctrl)
			c, signer := getController(t, ctrl, getConfig,
				func(*gomock.Controller) controller.DBClient { return db })
			c.Providers["entraid"] = tt.fixture.provider(t, ctrl, 0)

			user := getSigninUser(uuid.New())
			connect := signTestToken(t, signer, user.ID, tokenpurpose.Session, nil)
			lookup := db.EXPECT().GetUser(gomock.Any(), user.ID).Return(user, nil)
			db.EXPECT().ConnectEntraID(gomock.Any(), sql.ConnectEntraIDParams{
				UserID: user.ID, ProviderUserID: "subject",
			}).After(lookup).Return(sql.AuthUserProvider{}, tt.connectErr)

			if tt.wantError == "" {
				expectEntraProviderSession(db)
			}

			flow := entraFlow{connect: &connect, pkce: true}
			query, logs := flow.callback(t, c, signer, nil)
			checkEntraRedirect(t, query, tt.wantError, false, false)
			checkEntraAudit(t, logs, user.ID, "", tt.linkFailure)
		})
	}
}

func TestDirectIDTokenIgnoresDomainClaim(t *testing.T) {
	t.Parallel()

	provider := oidc.FakeProvider{}

	raw, err := provider.GenerateTestIDToken(jwt.MapClaims{
		"iss": provider.GetIssuer(), "aud": "myapp.local", "sub": "subject", "email": entraEmail,
		"xms_edov": true, "iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix(),
	})
	if err != nil {
		t.Fatal(err)
	}

	validators, err := oidc.NewIDTokenValidatorProviders(
		t.Context(),
		nil,
		nil,
		[]string{"myapp.local"},
	)
	if err != nil {
		t.Fatal(err)
	}

	for _, signup := range []bool{false, true} {
		t.Run(fmt.Sprintf("signup=%t", signup), func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)
			db := mock.NewMockDBClient(ctrl)
			emailer := mock.NewMockEmailer(ctrl)

			c, _ := getController(
				t,
				ctrl,
				getConfigRequiringEmailVerification,
				func(*gomock.Controller) controller.DBClient { return db },
				withEmailer(func(*gomock.Controller) *mock.MockEmailer { return emailer }),
				withIDTokenValidatorProviders(
					func(*testing.T) *oidc.IDTokenValidatorProviders { return validators },
				),
			)

			expectSignupLookup(db, "fake", false, nil, nil)

			var write signupWrite
			write.expect(t, db, false, nil)
			write.expectConfirmation(emailer)

			if signup {
				body := &api.SignUpIdTokenRequest{Provider: api.IdTokenProviderFake, IdToken: raw}
				assertRequest(t.Context(), t, c.SignUpIdToken,
					api.SignUpIdTokenRequestObject{Body: body},
					api.SignUpIdTokenResponseObject(api.SignUpIdToken200JSONResponse{}))
			} else {
				body := &api.SignInIdTokenRequest{Provider: api.IdTokenProviderFake, IdToken: raw}
				assertRequest(t.Context(), t, c.SignInIdToken,
					api.SignInIdTokenRequestObject{Body: body},
					api.SignInIdTokenResponseObject(api.SignInIdToken200JSONResponse{}))
			}

			if write.params.EmailVerified || !write.params.Ticket.Valid {
				t.Error("direct ID token bypassed confirmation")
			}
		})
	}
}
