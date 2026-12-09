package controller_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/nhost/nhost/services/auth/go/api"
	"github.com/nhost/nhost/services/auth/go/controller"
	"github.com/nhost/nhost/services/auth/go/controller/mock"
	crypto "github.com/nhost/nhost/services/auth/go/cryto"
	"github.com/nhost/nhost/services/auth/go/oidc"
	"github.com/nhost/nhost/services/auth/go/providers"
	"github.com/nhost/nhost/services/auth/go/sql"
	"github.com/nhost/nhost/services/auth/go/testhelpers"
	"github.com/nhost/nhost/services/auth/go/tokenpurpose"
	"go.uber.org/mock/gomock"
	"golang.org/x/crypto/bcrypt"
)

func cmpHashedPassword(password string) func(x, y string) bool {
	return func(x, y string) bool {
		if x != "" {
			if err := bcrypt.CompareHashAndPassword([]byte(x), []byte(password)); err != nil {
				return false
			}

			return true
		}

		if y != "" {
			if err := bcrypt.CompareHashAndPassword([]byte(y), []byte(password)); err != nil {
				return false
			}

			return true
		}

		if x == "" && y == "" {
			return true
		}

		return false
	}
}

func cmpTicket(x, y string) bool {
	if x == "" && y == "" {
		return true
	}

	px := strings.Split(x, ":")
	if len(px) == 2 {
		py := strings.Split(y, ":")
		if len(py) != 2 {
			return false
		}

		return px[0] == py[0]
	}

	if len(px) == 1 {
		py := strings.Split(y, ":")
		if len(py) == 1 {
			return true
		}
	}

	return false
}

func cmpLink(x, y string) bool {
	if x == y {
		return true
	}

	ux, err := url.Parse(x)
	if err != nil {
		return false
	}

	uy, err := url.Parse(y)
	if err != nil {
		return false
	}

	if ux.Scheme != uy.Scheme {
		return false
	}

	if ux.Host != uy.Host {
		return false
	}

	if ux.Path != uy.Path {
		return false
	}

	if len(ux.Query()) != len(uy.Query()) {
		return false
	}

	for k, v := range ux.Query() {
		if k == "ticket" {
			continue
		}

		if uy.Query().Get(k) != v[0] {
			return false
		}
	}

	return true
}

func cmpDBParams(
	i any,
	options ...cmp.Option,
) any {
	opts := append([]cmp.Option{
		testhelpers.FilterPathLast(
			[]string{".PasswordHash", "text()"},
			cmp.Comparer(cmpHashedPassword("password")),
		),
		testhelpers.FilterPathLast(
			[]string{".Ticket", "text()"},
			cmp.Comparer(cmpTicket),
		),
		testhelpers.FilterPathLast(
			[]string{".Otp"},
			cmp.Comparer(cmpTicket),
		),
		cmp.Transformer("time", func(x pgtype.Timestamptz) time.Time {
			return x.Time
		}),
		cmp.Transformer("text", func(x pgtype.Text) string {
			return x.String
		}),
		testhelpers.FilterPathLast(
			[]string{".TicketExpiresAt", "time()"}, cmpopts.EquateApproxTime(time.Minute),
		),
		testhelpers.FilterPathLast(
			[]string{".RefreshTokenExpiresAt", "time()"}, cmpopts.EquateApproxTime(time.Minute),
		),
		testhelpers.FilterPathLast(
			[]string{".ExpiresAt", "time()"}, cmpopts.EquateApproxTime(time.Minute),
		),
		testhelpers.FilterPathLast(
			[]string{".RefreshTokenHash", "text()"},
			cmp.Comparer(func(x, y string) bool {
				return x != "" || y != ""
			}),
		),
		testhelpers.FilterPathLast(
			[]string{".NewRefreshTokenHash", "text()"},
			cmp.Comparer(func(x, y string) bool { return x != "" || y != "" }),
		),
	}, options...)

	return testhelpers.GomockCmpOpts(
		i, opts...,
	)
}

type testRequest[T, U any] struct {
	name               string
	config             func() *controller.Config
	db                 func(ctrl *gomock.Controller) controller.DBClient
	jwtTokenFn         func() *jwt.Token
	request            T
	expectedResponse   U
	expectedJWT        *jwt.Token
	getControllerOpts  []getControllerOptsFunc
	sessionRequestPath string
}

const testSessionMetadata = `{"session":{"ip":"192.0.2.10","userAgent":"auth-controller-test/1.0"}}`

func sessionRequestContext(ctx context.Context, method, path string) *gin.Context {
	ginCtx, engine := gin.CreateTestContext(httptest.NewRecorder())
	engine.ContextWithFallback = true
	ginCtx.Request = httptest.NewRequestWithContext(ctx, method, path, nil)
	ginCtx.Request.RemoteAddr = "192.0.2.10:54321"
	ginCtx.Request.Header.Set("User-Agent", "auth-controller-test/1.0")

	return ginCtx
}

func (tc testRequest[T, U]) sessionRequestContext(
	ctx context.Context,
	method string,
) context.Context {
	if tc.sessionRequestPath == "" {
		return ctx
	}

	return sessionRequestContext(ctx, method, tc.sessionRequestPath)
}

type getControllerOpts struct {
	customClaimer             func(*gomock.Controller) controller.CustomClaimer
	emailer                   func(*gomock.Controller) *mock.MockEmailer
	sms                       func(*gomock.Controller) *mock.MockSMSer
	hibp                      func(*gomock.Controller) *mock.MockHIBPClient
	idTokenValidatorProviders func(t *testing.T) *oidc.IDTokenValidatorProviders
	oidcProviders             *providers.OIDCRegistry
	totp                      *controller.Totp
	encrypter                 controller.Encrypter
	audience                  string
	elevationMode             string
}

type getControllerOptsFunc func(*getControllerOpts)

func withCusomClaimer(cc func(*gomock.Controller) controller.CustomClaimer) getControllerOptsFunc {
	return func(o *getControllerOpts) {
		o.customClaimer = cc
	}
}

func withEmailer(emailer func(*gomock.Controller) *mock.MockEmailer) getControllerOptsFunc {
	return func(o *getControllerOpts) {
		o.emailer = emailer
	}
}

func withSMS(sms func(*gomock.Controller) *mock.MockSMSer) getControllerOptsFunc {
	return func(o *getControllerOpts) {
		o.sms = sms
	}
}

func withHIBP(hibp func(*gomock.Controller) *mock.MockHIBPClient) getControllerOptsFunc {
	return func(o *getControllerOpts) {
		o.hibp = hibp
	}
}

func withIDTokenValidatorProviders(
	idTokenValidatorProviders func(t *testing.T) *oidc.IDTokenValidatorProviders,
) getControllerOptsFunc {
	return func(o *getControllerOpts) {
		o.idTokenValidatorProviders = idTokenValidatorProviders
	}
}

func withTotp(totp *controller.Totp) getControllerOptsFunc {
	return func(o *getControllerOpts) {
		o.totp = totp
	}
}

func withElevationMode(mode string) getControllerOptsFunc {
	return func(o *getControllerOpts) {
		o.elevationMode = mode
	}
}

func withEncrypter(encrypter controller.Encrypter) getControllerOptsFunc {
	return func(o *getControllerOpts) {
		o.encrypter = encrypter
	}
}

func withAudience(audience string) getControllerOptsFunc {
	return func(o *getControllerOpts) {
		o.audience = audience
	}
}

func getController(
	t *testing.T,
	ctrl *gomock.Controller,
	configFn func() *controller.Config,
	db func(ctrl *gomock.Controller) controller.DBClient,
	opts ...getControllerOptsFunc,
) (*controller.Controller, *controller.JWTGetter) {
	t.Helper()

	config := *configFn()

	var controllerOpts getControllerOpts
	for _, o := range opts {
		o(&controllerOpts)
	}

	var cc controller.CustomClaimer
	if controllerOpts.customClaimer != nil {
		cc = controllerOpts.customClaimer(ctrl)
	}

	dbClient := db(ctrl)

	jwtGetter, err := controller.NewJWTGetter(
		[]byte(config.JWTSecret),
		time.Second*time.Duration(config.AccessTokenExpiresIn),
		cc,
		controller.ElevationConfig{
			Mode:            controllerOpts.elevationMode,
			TOTPEnabled:     config.TOTPEnabled,
			WebauthnEnabled: config.WebauthnEnabled,
			OTPEmailEnabled: config.OTPEmailEnabled,
			OTPSmsEnabled:   config.OTPSmsEnabled,
		},
		dbClient,
		config.ServerURL.String(),
		controllerOpts.audience,
	)
	if err != nil {
		t.Fatalf("failed to create jwt getter: %v", err)
	}

	var emailer controller.Emailer
	if controllerOpts.emailer != nil {
		emailer = controllerOpts.emailer(ctrl)
	}

	var sms *mock.MockSMSer
	if controllerOpts.sms != nil {
		sms = controllerOpts.sms(ctrl)
	}

	var hibp controller.HIBPClient
	if controllerOpts.hibp != nil {
		hibp = controllerOpts.hibp(ctrl)
	}

	var idTokenValidator *oidc.IDTokenValidatorProviders
	if controllerOpts.idTokenValidatorProviders != nil {
		idTokenValidator = controllerOpts.idTokenValidatorProviders(t)
	}

	if controllerOpts.totp == nil {
		controllerOpts.totp = controller.NewTotp("auth", time.Now)
	}

	if controllerOpts.encrypter == nil {
		encrypter, err := crypto.NewEncrypterFromString(
			"41e7109ea7cfff9e4100d29bbd58bacab0258d0fc4c0495746ed0cf166650f9d",
		)
		if err != nil {
			t.Fatalf("failed to create encrypter: %v", err)
		}

		controllerOpts.encrypter = encrypter
	}

	c, err := controller.New(
		dbClient,
		config,
		jwtGetter,
		emailer,
		sms,
		hibp,
		providers.Map{
			"fake": providers.NewFakeProvider(
				"client-id",
				"client-secret",
				"https://auth.nhost.dev",
				[]string{"openid", "email", "profile"},
			),
		},
		controllerOpts.oidcProviders,
		idTokenValidator,
		controllerOpts.totp,
		controllerOpts.encrypter,
		"dev",
	)
	if err != nil {
		t.Fatalf("failed to create controller: %v", err)
	}

	return c, jwtGetter
}

func assertRequest[T any, U any](
	ctx context.Context,
	t *testing.T,
	fn func(context.Context, T) (U, error),
	request T,
	expectedResponse U,
	options ...cmp.Option,
) U {
	t.Helper()

	resp, err := fn(ctx, request)
	if err != nil {
		t.Fatalf("failed to post signup email password: %v", err)
	}

	cmpopts := append([]cmp.Option{
		testhelpers.FilterPathLast(
			[]string{".CreatedAt"}, cmpopts.EquateApproxTime(time.Minute),
		),
		cmp.Transformer("floatify", func(x int64) float64 {
			return float64(x)
		}),
		cmpopts.EquateApprox(0, 10),
		testhelpers.FilterPathLast(
			[]string{".Ticket"}, cmp.Comparer(cmpTicket),
		),
		cmpopts.IgnoreFields(api.Session{}, "RefreshToken", "AccessToken"),
	}, options...)

	if _, err := json.Marshal(resp); err != nil {
		t.Fatalf("failed to marshal response: %v", err)
	}

	if diff := cmp.Diff(
		resp, expectedResponse,
		cmpopts...,
	); diff != "" {
		t.Fatalf("unexpected response: %s", diff)
	}

	return resp
}

func assertOAuth2DualCredentials[T, U any](
	t *testing.T,
	path string,
	handler func(*controller.Controller, context.Context, T) (U, error),
	request T,
) {
	t.Helper()

	ctrl := gomock.NewController(t)

	c, _ := getController(
		t,
		ctrl,
		getConfigOAuth2Enabled,
		func(ctrl *gomock.Controller) controller.DBClient {
			return mock.NewMockDBClient(ctrl)
		},
	)

	w := httptest.NewRecorder()
	ginCtx, _ := gin.CreateTestContext(w)
	ginCtx.Request = httptest.NewRequest(http.MethodPost, path, nil)
	ginCtx.Request.SetBasicAuth("header-client-id", "header-client-secret")

	// U is the handler's response interface; the concrete error value must be
	// asserted to it because a type parameter has no implicit interface conversion.
	want, ok := any(controller.OAuth2ErrorResponse{
		StatusCode: http.StatusBadRequest,
		Body: api.OAuth2ErrorResponse{
			Error: "invalid_request",
			ErrorDescription: ptr(
				"client credentials MUST NOT be provided in " +
					"both the Authorization header and the request body",
			),
		},
	}).(U)
	if !ok {
		t.Fatalf("OAuth2ErrorResponse does not implement the handler response type")
	}

	assertRequest[T, U](
		ginCtx, t,
		func(ctx context.Context, req T) (U, error) {
			return handler(c, ctx, req)
		},
		request,
		want,
	)
}

func assertSessionIdentifiers(
	t *testing.T,
	token, expectedJWT *jwt.Token,
	expectedSession *api.Session,
) {
	t.Helper()

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		t.Fatal("session claims are not MapClaims")
	}

	if got, ok := claims["sid"].(string); !ok || got != expectedSession.RefreshTokenId {
		t.Errorf(
			"session sid = %q, want refresh token row id %q",
			got,
			expectedSession.RefreshTokenId,
		)
	}

	jti, ok := claims["jti"].(string)
	if !ok {
		t.Fatal("session jti is not a string")
	}

	id, err := uuid.Parse(jti)
	if err != nil || id.Version() != 4 {
		t.Errorf("session jti is not a UUID v4: %v", err)
	}

	delete(claims, "jti")
	// Each session golden uses its expected refresh-row ID as the stable sid.
	expectedClaims, ok := expectedJWT.Claims.(jwt.MapClaims)
	if !ok {
		t.Fatal("golden session claims are not MapClaims")
	}

	expectedClaims["sid"] = expectedSession.RefreshTokenId
}

func assertSession(
	t *testing.T,
	jwtGetter *controller.JWTGetter,
	expectedSession *api.Session,
	expectedJWT *jwt.Token,
) {
	t.Helper()

	var (
		token *jwt.Token
		err   error
	)

	if expectedSession == nil {
		token = nil
	} else {
		token, err = jwtGetter.Validate(expectedSession.AccessToken, tokenpurpose.Session)
		if err != nil {
			t.Fatalf("failed to get claims: %v", err)
		}
	}

	if token != nil && expectedJWT != nil {
		assertSessionIdentifiers(t, token, expectedJWT, expectedSession)
	}

	if diff := cmp.Diff(
		token,
		expectedJWT,
		cmpopts.IgnoreFields(jwt.Token{}, "Raw", "Signature"),
		cmpopts.EquateApprox(0, 10),
	); diff != "" {
		t.Fatalf("unexpected jwt: %s", diff)
	}
}

func testOAuth2Client() sql.AuthOauth2Client {
	now := time.Now()

	return sql.AuthOauth2Client{
		ClientID:                  "nhost_abc123def456",
		ClientSecretHash:          pgtype.Text{String: "", Valid: false},
		RedirectUris:              []string{"https://example.com/callback"},
		Scopes:                    []string{"openid", "profile", "email"},
		CreatedBy:                 pgtype.UUID{},
		CreatedAt:                 pgtype.Timestamptz{Time: now, Valid: true},
		UpdatedAt:                 pgtype.Timestamptz{Time: now, Valid: true},
		Type:                      sql.OAuth2ClientTypeRegistered,
		MetadataDocumentFetchedAt: pgtype.Timestamptz{},
		Metadata:                  nil,
	}
}
