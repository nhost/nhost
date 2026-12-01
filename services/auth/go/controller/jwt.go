//go:generate mockgen -package mock -destination mock/jwt.go --source=jwt.go
package controller

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/nhost/nhost/internal/lib/oapi"
	oapimw "github.com/nhost/nhost/internal/lib/oapi/middleware"
	"github.com/nhost/nhost/services/auth/go/api"
	"github.com/nhost/nhost/services/auth/go/tokenpurpose"
)

const JWTContextKey = "nhost/auth/jwt"

type JWTSecret struct {
	KeyID           string `json:"kid"`
	Key             any    `json:"key"`
	SigningKey      any    `json:"signing_key"`
	Type            string `json:"type"`
	Issuer          string `json:"issuer"`
	ClaimsNamespace string `json:"claims_namespace"`
}

func decodeJWTSecretForRSA(jwtSecret JWTSecret) (JWTSecret, []api.JWK, error) {
	if jwtSecret.Key == nil {
		return JWTSecret{}, nil,
			fmt.Errorf("%w: key is required for RS256, RS384, and RS512", ErrJWTConfiguration)
	}

	privateKeyS, ok := jwtSecret.SigningKey.(string)
	if !ok {
		return JWTSecret{}, nil,
			fmt.Errorf("%w: signing key must be a string", ErrJWTConfiguration)
	}

	privateKey, err := jwt.ParseRSAPrivateKeyFromPEM([]byte(privateKeyS))
	if err != nil {
		return JWTSecret{}, nil, fmt.Errorf("error parsing rsa private key: %w", err)
	}

	jwtSecret.SigningKey = privateKey

	publicKeyS, ok := jwtSecret.Key.(string)
	if !ok {
		return JWTSecret{}, nil, fmt.Errorf("%w: key must be a string", ErrJWTConfiguration)
	}

	publicKey, err := jwt.ParseRSAPublicKeyFromPEM([]byte(publicKeyS))
	if err != nil {
		return JWTSecret{}, nil, fmt.Errorf("error parsing rsa public key: %w", err)
	}

	jwtSecret.Key = publicKey

	keyID := jwtSecret.KeyID
	if keyID == "" {
		keyID = uuid.NewString()
	}

	jwks := []api.JWK{
		{
			Alg: jwtSecret.Type,
			E:   "AQAB",
			Kid: keyID,
			Kty: "RSA",
			N:   base64.RawURLEncoding.EncodeToString(publicKey.N.Bytes()),
			Use: "sig",
		},
	}

	return jwtSecret, jwks, nil
}

func decodeJWTSecret(jwtSecretb []byte, defaultIssuer string) (JWTSecret, []api.JWK, error) {
	var jwtSecret JWTSecret
	if err := json.Unmarshal(jwtSecretb, &jwtSecret); err != nil {
		return JWTSecret{}, nil, fmt.Errorf("error unmarshalling jwt secret: %w", err)
	}

	if jwtSecret.Issuer == "" {
		jwtSecret.Issuer = defaultIssuer
	}

	if jwtSecret.ClaimsNamespace == "" {
		jwtSecret.ClaimsNamespace = "https://hasura.io/jwt/claims"
	}

	switch jwtSecret.Type {
	case "HS256", "HS384", "HS512":
		if jwtSecret.Key == nil {
			return JWTSecret{}, nil,
				fmt.Errorf("%w: key is required for HS256, HS384, and HS512", ErrJWTConfiguration)
		}

		key, ok := jwtSecret.Key.(string)
		if !ok {
			return JWTSecret{}, nil, fmt.Errorf("%w: key must be a string", ErrJWTConfiguration)
		}

		jwtSecret.Key = []byte(key)
		jwtSecret.SigningKey = []byte(key)

		// Symmetric keys have no public JWK to publish, but the JWK Set must
		// still be a valid, empty set: JWKSet.keys is a required non-nullable
		// array and `null` is not a valid representation under RFC 7517 §5.1.
		// Return an empty (non-nil) slice so /.well-known/jwks.json serialises
		// as {"keys":[]} rather than {"keys":null}.
		return jwtSecret, []api.JWK{}, nil
	case "RS256", "RS384", "RS512":
		return decodeJWTSecretForRSA(jwtSecret)
	default:
		return JWTSecret{}, nil,
			fmt.Errorf("%w: unsupported jwt type: %s", ErrJWTConfiguration, jwtSecret.Type)
	}
}

type CustomClaimer interface {
	GetClaims(ctx context.Context, userID string) (map[string]any, error)
}

// OAuth2CustomClaimer supplies claims for an OAuth2 access token.
type OAuth2CustomClaimer interface {
	GetClaims(ctx context.Context, userID, grantID string) (map[string]any, error)
	GrantScoped() bool
}

type JWTGetter struct {
	claimsNamespace       string
	issuer                string
	audience              string
	providerStateAudience string
	kid                   string
	signingKey            any
	validatingKey         any
	method                jwt.SigningMethod
	customClaimer         CustomClaimer
	oauth2CustomClaimer   OAuth2CustomClaimer
	accessTokenExpiresIn  time.Duration
	elevatedClaimMode     string
	totpEnabled           bool
	webauthnEnabled       bool
	otpEmailEnabled       bool
	otpSmsEnabled         bool
	db                    DBClient
	jwks                  []api.JWK
}

// Values of AUTH_REQUIRE_ELEVATED_CLAIM.
const (
	elevatedClaimDisabled    = "disabled"
	elevatedClaimRecommended = "recommended"
	elevatedClaimRequired    = "required"
)

type ElevationConfig struct {
	Mode            string
	TOTPEnabled     bool
	WebauthnEnabled bool
	OTPEmailEnabled bool
	OTPSmsEnabled   bool
}

func NewJWTGetter(
	jwtSecretb []byte,
	accessTokenExpiresIn time.Duration,
	customClaimer CustomClaimer,
	oauth2CustomClaimer OAuth2CustomClaimer,
	elevation ElevationConfig,
	db DBClient,
	defaultIssuer string,
	audience string,
) (*JWTGetter, error) {
	jwtSecret, jwks, err := decodeJWTSecret(jwtSecretb, defaultIssuer)
	if err != nil {
		return nil, err
	}

	method := jwt.GetSigningMethod(jwtSecret.Type)

	providerStateAudience := ""
	if audience != "" {
		providerStateAudience = strings.TrimSuffix(audience, "/") + "/auth/provider-callback"
	}

	// NewOAuth2CustomClaims returns a nil pointer when the block is disabled.
	if claims, ok := oauth2CustomClaimer.(*OAuth2CustomClaims); ok && claims == nil {
		oauth2CustomClaimer = nil
	}

	return &JWTGetter{
		claimsNamespace:       jwtSecret.ClaimsNamespace,
		issuer:                jwtSecret.Issuer,
		audience:              audience,
		providerStateAudience: providerStateAudience,
		signingKey:            jwtSecret.SigningKey,
		kid:                   jwtSecret.KeyID,
		validatingKey:         jwtSecret.Key,
		method:                method,
		customClaimer:         customClaimer,
		oauth2CustomClaimer:   oauth2CustomClaimer,
		accessTokenExpiresIn:  accessTokenExpiresIn,
		elevatedClaimMode:     elevation.Mode,
		totpEnabled:           elevation.TOTPEnabled,
		webauthnEnabled:       elevation.WebauthnEnabled,
		otpEmailEnabled:       elevation.OTPEmailEnabled,
		otpSmsEnabled:         elevation.OTPSmsEnabled,
		db:                    db,
		jwks:                  jwks,
	}, nil
}

// Audience returns the configured project audience, or an empty string when unset.
func (j *JWTGetter) Audience() string {
	return j.audience
}

// OAuth2ClaimsConfigured reports whether an OAuth2-only claims block is configured.
func (j *JWTGetter) OAuth2ClaimsConfigured() bool {
	return j.oauth2CustomClaimer != nil
}

// OAuth2GrantScopedClaims reports whether any OAuth2 claim reads the grant root.
func (j *JWTGetter) OAuth2GrantScopedClaims() bool {
	return j.oauth2CustomClaimer != nil && j.oauth2CustomClaimer.GrantScoped()
}

func (j *JWTGetter) JWKS() []api.JWK {
	return j.jwks
}

func (j *JWTGetter) IsRSA() bool {
	return strings.HasPrefix(j.method.Alg(), "RS")
}

func (j *JWTGetter) Alg() string {
	return j.method.Alg()
}

func pgEncode(v any) (string, error) {
	if v == nil {
		return "null", nil
	}

	if reflect.TypeOf(v).Kind() == reflect.Slice {
		if reflect.ValueOf(v).IsNil() {
			return "{}", nil
		}

		b, err := json.Marshal(v)
		if err != nil {
			return "", fmt.Errorf("error marshalling: %w", err)
		}

		b[0] = '{'
		b[len(b)-1] = '}'

		return string(b), nil
	}

	switch v := v.(type) {
	case string:
		return v, nil
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return "", fmt.Errorf("error marshalling: %w", err)
		}

		return string(b), nil
	}
}

func (j *JWTGetter) addClaimsToMap(
	claims map[string]any,
	newClaims map[string]any,
	allowOverwrite bool,
) error {
	for k, v := range newClaims {
		value, err := pgEncode(v)
		if err != nil {
			return fmt.Errorf("error encoding claim: %w", err)
		}

		// Don't prefix claims if they already have the x-hasura prefix
		if !strings.HasPrefix(strings.ToLower(k), "x-hasura-") {
			k = strings.ToLower("x-hasura-" + k)
		}

		// Check if we should allow overwriting existing claims
		if !allowOverwrite {
			if _, ok := claims[k]; ok {
				// we do not allow these claims to overwrite the default claims
				continue
			}
		}

		claims[k] = value
	}

	return nil
}

// fetchCustomClaims fetches custom claims and returns them. If the custom
// claimer is nil or returns an error, an empty map is returned.
func (j *JWTGetter) fetchCustomClaims(
	ctx context.Context,
	userID uuid.UUID,
	logger *slog.Logger,
) map[string]any {
	if j.customClaimer == nil {
		return nil
	}

	customClaims, err := j.customClaimer.GetClaims(ctx, userID.String())
	if err != nil {
		logger.ErrorContext(
			ctx,
			"error getting custom claims",
			slog.String("error", err.Error()),
		)

		return map[string]any{}
	}

	return customClaims
}

func (j *JWTGetter) GraphQLClaims(
	ctx context.Context,
	userID uuid.UUID,
	isAnonymous bool,
	allowedRoles []string,
	defaultRole string,
	extraClaims map[string]any,
	logger *slog.Logger,
) (string, map[string]any, error) {
	customClaims := j.fetchCustomClaims(ctx, userID, logger)

	c := map[string]any{
		"x-hasura-allowed-roles":     allowedRoles,
		"x-hasura-default-role":      defaultRole,
		"x-hasura-user-id":           userID.String(),
		"x-hasura-user-is-anonymous": strconv.FormatBool(isAnonymous),
	}

	if err := j.addClaimsToMap(c, customClaims, false); err != nil {
		return "", nil, fmt.Errorf("error adding custom claims: %w", err)
	}

	if err := j.addClaimsToMap(c, extraClaims, true); err != nil {
		return "", nil, fmt.Errorf("error adding extra claims: %w", err)
	}

	return j.claimsNamespace, c, nil
}

// OAuth2GraphQLClaims builds base Hasura claims with only the OAuth2 custom claims.
// Query and encoding failures are returned without falling back to session claims.
func (j *JWTGetter) OAuth2GraphQLClaims(
	ctx context.Context,
	userID uuid.UUID,
	grantID uuid.UUID,
	isAnonymous bool,
	allowedRoles []string,
	defaultRole string,
	extraClaims map[string]any,
	_ *slog.Logger,
) (string, map[string]any, error) {
	if j.oauth2CustomClaimer == nil {
		return "", nil, fmt.Errorf(
			"%w: OAuth2 custom claims are not configured",
			ErrJWTConfiguration,
		)
	}

	customClaims, err := j.oauth2CustomClaimer.GetClaims(ctx, userID.String(), grantID.String())
	if err != nil {
		return "", nil, fmt.Errorf("error getting OAuth2 custom claims: %w", err)
	}

	claims := map[string]any{
		"x-hasura-allowed-roles":     allowedRoles,
		"x-hasura-default-role":      defaultRole,
		"x-hasura-user-id":           userID.String(),
		"x-hasura-user-is-anonymous": strconv.FormatBool(isAnonymous),
	}
	if err := j.addClaimsToMap(claims, customClaims, false); err != nil {
		return "", nil, fmt.Errorf("error adding OAuth2 custom claims: %w", err)
	}

	if err := j.addClaimsToMap(claims, extraClaims, true); err != nil {
		return "", nil, fmt.Errorf("error adding extra claims: %w", err)
	}

	return j.claimsNamespace, claims, nil
}

// RawGraphQLClaims returns the same claims as GraphQLClaims but without
// Postgres-encoding values. Arrays remain as []any, booleans as bool, etc.
// This is suitable for JSON responses (e.g. UserInfo) consumed by third
// parties that expect standard JSON types.
func (j *JWTGetter) RawGraphQLClaims(
	ctx context.Context,
	userID uuid.UUID,
	isAnonymous bool,
	allowedRoles []string,
	defaultRole string,
	extraClaims map[string]any,
	logger *slog.Logger,
) (string, map[string]any, error) {
	customClaims := j.fetchCustomClaims(ctx, userID, logger)

	c := map[string]any{
		"x-hasura-allowed-roles":     allowedRoles,
		"x-hasura-default-role":      defaultRole,
		"x-hasura-user-id":           userID.String(),
		"x-hasura-user-is-anonymous": isAnonymous,
	}

	addRawClaimsToMap(c, customClaims, false)
	addRawClaimsToMap(c, extraClaims, true)

	return j.claimsNamespace, c, nil
}

// RawOAuth2GraphQLClaims returns OAuth2-only claims with JSON-native values.
// Query failures are returned without falling back to session claims.
func (j *JWTGetter) RawOAuth2GraphQLClaims(
	ctx context.Context,
	userID uuid.UUID,
	grantID uuid.UUID,
	isAnonymous bool,
	allowedRoles []string,
	defaultRole string,
	extraClaims map[string]any,
	_ *slog.Logger,
) (string, map[string]any, error) {
	if j.oauth2CustomClaimer == nil {
		return "", nil, fmt.Errorf(
			"%w: OAuth2 custom claims are not configured",
			ErrJWTConfiguration,
		)
	}

	customClaims, err := j.oauth2CustomClaimer.GetClaims(ctx, userID.String(), grantID.String())
	if err != nil {
		return "", nil, fmt.Errorf("error getting OAuth2 custom claims: %w", err)
	}

	claims := map[string]any{
		"x-hasura-allowed-roles":     allowedRoles,
		"x-hasura-default-role":      defaultRole,
		"x-hasura-user-id":           userID.String(),
		"x-hasura-user-is-anonymous": isAnonymous,
	}
	addRawClaimsToMap(claims, customClaims, false)
	addRawClaimsToMap(claims, extraClaims, true)

	return j.claimsNamespace, claims, nil
}

func addRawClaimsToMap(
	claims map[string]any,
	newClaims map[string]any,
	allowOverwrite bool,
) {
	for k, v := range newClaims {
		if !strings.HasPrefix(strings.ToLower(k), "x-hasura-") {
			k = strings.ToLower("x-hasura-" + k)
		}

		if !allowOverwrite {
			if _, ok := claims[k]; ok {
				continue
			}
		}

		claims[k] = v
	}
}

func (j *JWTGetter) GetToken(
	ctx context.Context,
	userID uuid.UUID,
	sessionID uuid.UUID,
	isAnonymous bool,
	allowedRoles []string,
	defaultRole string,
	extraClaims map[string]any,
	logger *slog.Logger,
) (string, int64, error) {
	now := time.Now()
	iat := now.Unix()
	exp := now.Add(j.accessTokenExpiresIn).Unix()

	ns, c, err := j.GraphQLClaims(
		ctx, userID, isAnonymous, allowedRoles, defaultRole, extraClaims, logger,
	)
	if err != nil {
		return "", 0, fmt.Errorf("error getting claims: %w", err)
	}

	// Create the Claims
	claims := &jwt.MapClaims{
		"sub": userID.String(),
		"sid": sessionID.String(),
		"jti": uuid.NewString(),
		"iss": j.issuer,
		"iat": iat,
		"exp": exp,
		ns:    c,
	}
	if j.audience != "" {
		(*claims)["aud"] = j.audience
	}

	token := j.newToken(claims, tokenpurpose.Session)

	ss, err := token.SignedString(j.signingKey)
	if err != nil {
		return "", 0, fmt.Errorf("error signing token: %w", err)
	}

	return ss, int64(j.accessTokenExpiresIn.Seconds()), nil
}

func (j *JWTGetter) SignTokenWithClaims(
	claims jwt.MapClaims,
	exp time.Time,
	purpose tokenpurpose.Purpose,
) (string, error) {
	now := time.Now()
	iat := now.Unix()

	claims["iss"] = j.issuer
	claims["iat"] = iat

	claims["exp"] = exp.Unix()
	if purpose == tokenpurpose.ProviderState && j.providerStateAudience != "" {
		claims["aud"] = j.providerStateAudience
	}

	token := j.newToken(&claims, purpose)

	ss, err := token.SignedString(j.signingKey)
	if err != nil {
		return "", fmt.Errorf("error signing token: %w", err)
	}

	return ss, nil
}

func (j *JWTGetter) newToken(claims jwt.Claims, purpose tokenpurpose.Purpose) *jwt.Token {
	token := jwt.NewWithClaims(j.method, claims)
	token.Header["typ"] = string(purpose)

	if j.kid != "" {
		token.Header["kid"] = j.kid
	}

	return token
}

func (j *JWTGetter) Validate(
	accessToken string,
	purpose tokenpurpose.Purpose,
) (*jwt.Token, error) {
	jwtToken, err := jwt.Parse(
		accessToken,
		func(_ *jwt.Token) (any, error) {
			return j.validatingKey, nil
		},
		jwt.WithValidMethods([]string{j.method.Alg()}),
		jwt.WithIssuer(j.issuer),
		jwt.WithIssuedAt(),
		jwt.WithExpirationRequired(),
	)
	if err != nil {
		return nil, fmt.Errorf("error parsing token: %w", err)
	}

	if !j.hasPurpose(jwtToken, purpose) {
		return nil, fmt.Errorf(
			"%w: got %q, want %q", errTokenPurposeMismatch, jwtToken.Header["typ"], purpose,
		)
	}

	if err := j.verifyAudience(jwtToken, purpose); err != nil {
		return nil, fmt.Errorf("verifying token audience: %w", err)
	}

	return jwtToken, nil
}

func (j *JWTGetter) expectedAudience(purpose tokenpurpose.Purpose) string {
	switch purpose {
	case tokenpurpose.Session, tokenpurpose.OAuth2AccessToken:
		return j.audience
	case tokenpurpose.ProviderState:
		return j.providerStateAudience
	case tokenpurpose.OIDCIDToken:
		return ""
	default:
		return ""
	}
}

func (j *JWTGetter) verifyAudience(token *jwt.Token, purpose tokenpurpose.Purpose) error {
	expected := j.expectedAudience(purpose)
	if expected == "" {
		return nil
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return fmt.Errorf("%w: invalid claims", errTokenAudienceMismatch)
	}

	clientID, hasClientID := "", false
	if purpose == tokenpurpose.OAuth2AccessToken {
		if rawClientID, present := claims["client_id"]; present {
			var valid bool

			clientID, valid = rawClientID.(string)
			if !valid {
				return fmt.Errorf("%w: malformed client_id", errTokenAudienceMismatch)
			}

			hasClientID = true
		}
	}

	// Remove me in auth@0.54.0: accept tokens issued before an audience was configured.
	raw, present := claims["aud"]
	if !present {
		return nil // Tokens issued before audience configuration remain valid until expiry.
	}

	// MapClaims.GetAudience treats null and other unexpected types as absent.
	switch raw.(type) {
	case string, []string, []any:
	default:
		return fmt.Errorf("%w: malformed aud", errTokenAudienceMismatch)
	}

	audiences, err := claims.GetAudience()
	if err != nil {
		return fmt.Errorf("%w: %w", errTokenAudienceMismatch, err)
	}

	if !slices.Contains(audiences, expected) {
		if purpose == tokenpurpose.OAuth2AccessToken &&
			(!hasClientID || len(audiences) == 1 && audiences[0] == clientID) {
			return nil
		}

		return fmt.Errorf("%w: expected %q", errTokenAudienceMismatch, expected)
	}

	return nil
}

func (j *JWTGetter) hasPurpose(token *jwt.Token, purpose tokenpurpose.Purpose) bool {
	typ, _ := token.Header["typ"].(string)
	if purpose.Matches(typ) {
		return true
	}

	if purpose == tokenpurpose.Session {
		return j.isLegacySessionToken(token)
	}

	if purpose == tokenpurpose.OAuth2AccessToken {
		return isLegacyOAuth2AccessToken(token)
	}

	if purpose == tokenpurpose.ProviderState {
		return isLegacyProviderStateToken(token)
	}

	return false
}

// Remove me in auth@0.54.0.
func hasLegacyType(token *jwt.Token) bool {
	typ, _ := token.Header["typ"].(string)

	return strings.EqualFold(typ, "JWT")
}

// Remove me in auth@0.54.0.
func (j *JWTGetter) isLegacySessionToken(token *jwt.Token) bool {
	if !hasLegacyType(token) {
		return false
	}

	aud, err := token.Claims.GetAudience()
	if err != nil || len(aud) > 0 {
		return false
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return false
	}

	_, ok = claims[j.claimsNamespace].(map[string]any)

	return ok
}

// Remove me in auth@0.54.0.
func isLegacyOAuth2AccessToken(token *jwt.Token) bool {
	if !hasLegacyType(token) {
		return false
	}

	aud, err := token.Claims.GetAudience()
	if err != nil || len(aud) == 0 {
		return false
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return false
	}

	_, ok = claims["scope"].(string)

	return ok
}

// Remove me in auth@0.54.0.
func isLegacyProviderStateToken(token *jwt.Token) bool {
	if !hasLegacyType(token) {
		return false
	}

	aud, err := token.Claims.GetAudience()
	if err != nil || len(aud) > 0 {
		return false
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return false
	}

	_, hasFlow := claims["flow"].(string)
	_, hasOptions := claims["options"].(map[string]any)

	return hasFlow && hasOptions
}

func (j *JWTGetter) FromContext(ctx context.Context) (*jwt.Token, bool) {
	token, ok := ctx.Value(JWTContextKey).(*jwt.Token)
	if !ok { //nolint:nestif
		c := oapi.GetGinContext(ctx)
		if c != nil {
			a, ok := c.Get(JWTContextKey)
			if !ok {
				return nil, false
			}

			token, ok = a.(*jwt.Token)
			if !ok {
				return nil, false
			}

			return token, true
		}
	}

	return token, ok
}

func (j *JWTGetter) ToContext(ctx context.Context, jwtToken *jwt.Token) context.Context {
	return context.WithValue(ctx, JWTContextKey, jwtToken) //nolint:revive,staticcheck
}

func (j *JWTGetter) verifyElevatedClaim(
	ctx context.Context,
	token *jwt.Token,
	routePath string,
) (bool, error) {
	if j.elevatedClaimMode == elevatedClaimDisabled {
		return true, nil
	}

	u, err := token.Claims.GetSubject()
	if err != nil {
		return false, fmt.Errorf("error getting user id from subject: %w", err)
	}

	userID, err := uuid.Parse(u)
	if err != nil {
		return false, fmt.Errorf("error parsing user id: %w", err)
	}

	if j.hasElevatedClaim(token) {
		return true, nil
	}

	if !j.isElevatedClaimOptional(routePath) {
		return false, nil
	}

	methods, err := j.availableElevationMethods(ctx, userID)
	if err != nil {
		return false, err
	}

	return len(methods) == 0, nil
}

func (j *JWTGetter) hasElevatedClaim(token *jwt.Token) bool {
	subject, err := token.Claims.GetSubject()

	return err == nil && subject != "" &&
		j.GetCustomClaim(token, "x-hasura-auth-elevated") == subject
}

func (j *JWTGetter) availableElevationMethods(
	ctx context.Context,
	userID uuid.UUID,
) ([]api.ElevationMethod, error) {
	if !j.webauthnEnabled && !j.totpEnabled && !j.otpEmailEnabled && !j.otpSmsEnabled {
		return nil, nil
	}

	row, err := j.db.GetElevationMethods(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("error getting elevation methods: %w", err)
	}

	var methods []api.ElevationMethod

	if j.webauthnEnabled && row.HasSecurityKey {
		methods = append(methods, api.ElevationMethodWebauthn)
	}

	if j.totpEnabled && row.HasTotp.Bool {
		methods = append(methods, api.ElevationMethodTotp)
	}

	if j.otpEmailEnabled && row.HasVerifiedEmail.Bool {
		methods = append(methods, api.ElevationMethodOtpEmail)
	}

	if j.otpSmsEnabled && row.HasVerifiedPhoneNumber.Bool {
		methods = append(methods, api.ElevationMethodOtpSms)
	}

	return methods, nil
}

func (j *JWTGetter) isElevatedClaimOptional(routePath string) bool {
	return j.elevatedClaimMode == elevatedClaimRecommended ||
		slices.Contains(
			[]string{
				"/user/webauthn/add",
				"/user/webauthn/verify",
				"/mfa/totp/generate",
			},
			routePath,
		)
}

func (j *JWTGetter) elevationRequired(methods []api.ElevationMethod) bool {
	switch j.elevatedClaimMode {
	case elevatedClaimDisabled:
		return false
	case elevatedClaimRecommended:
		return len(methods) > 0
	case elevatedClaimRequired:
		return true
	default:
		// verifyElevatedClaim denies on any mode it does not recognise, so an
		// unset or unknown one fails closed too.
		return true
	}
}

func schemePurpose(scheme string) (tokenpurpose.Purpose, bool) {
	switch scheme {
	case "BearerAuth", "BearerAuthElevated":
		return tokenpurpose.Session, true
	case "BearerAuthOAuth2":
		return tokenpurpose.OAuth2AccessToken, true
	default:
		return "", false
	}
}

func (j *JWTGetter) bearerToken(
	ctx context.Context, input *openapi3filter.AuthenticationInput,
) (*jwt.Token, error) {
	authHeader := input.RequestValidationInput.Request.Header.Get("Authorization")

	parts := strings.Split(authHeader, " ")
	if len(parts) != 2 || parts[0] != "Bearer" {
		return nil, &oapi.AuthenticatorError{
			Scheme:  input.SecuritySchemeName,
			Code:    "unauthorized",
			Message: "missing or malformed authorization header",
		}
	}

	purpose, ok := schemePurpose(input.SecuritySchemeName)
	if !ok {
		slog.ErrorContext(
			ctx, "security scheme accepts no token purpose",
			slog.String("scheme", input.SecuritySchemeName),
		)

		return nil, &oapi.AuthenticatorError{
			Scheme:  input.SecuritySchemeName,
			Code:    "unauthorized",
			Message: "unsupported security scheme",
		}
	}

	jwtToken, err := j.Validate(parts[1], purpose)
	if err != nil {
		slog.WarnContext(ctx, "error validating JWT", slog.String("error", err.Error()))

		return nil, &oapi.AuthenticatorError{
			Scheme:  input.SecuritySchemeName,
			Code:    "unauthorized",
			Message: "invalid or expired token",
		}
	}

	if !jwtToken.Valid {
		return nil, &oapi.AuthenticatorError{
			Scheme:  input.SecuritySchemeName,
			Code:    "unauthorized",
			Message: "invalid token",
		}
	}

	return jwtToken, nil
}

func (j *JWTGetter) MiddlewareFunc(
	ctx context.Context, input *openapi3filter.AuthenticationInput,
) error {
	jwtToken, err := j.bearerToken(ctx, input)
	if err != nil {
		return err
	}

	if input.SecuritySchemeName == "BearerAuthElevated" {
		var routePath string
		if input.RequestValidationInput.Route != nil {
			routePath = input.RequestValidationInput.Route.Path
		}

		found, err := j.verifyElevatedClaim(ctx, jwtToken, routePath)
		if err != nil {
			slog.WarnContext(
				ctx, "error verifying elevated claim", slog.String("error", err.Error()),
			)

			return &oapi.AuthenticatorError{
				Scheme:  input.SecuritySchemeName,
				Code:    "unauthorized",
				Message: "error verifying elevated claim",
			}
		}

		if !found {
			return &oapi.AuthenticatorError{
				Scheme:  input.SecuritySchemeName,
				Code:    "unauthorized",
				Message: "elevated claim required",
			}
		}
	}

	c := oapi.GetGinContext(ctx)
	c.Set(JWTContextKey, jwtToken)

	return nil
}

// NewStrictHandler wraps ssi with the strict middleware every auth router registers.
func NewStrictHandler(ssi api.StrictServerInterface) api.ServerInterface { //nolint:ireturn
	return api.NewStrictHandler(ssi, []api.StrictMiddlewareFunc{verifiedTokenMiddleware()})
}

// verifiedTokenMiddleware enriches completion logs after OpenAPI has bound the request body.
func verifiedTokenMiddleware() api.StrictMiddlewareFunc {
	return func(f api.StrictHandlerFunc, _ string) api.StrictHandlerFunc {
		return func(ctx *gin.Context, args any) (any, error) {
			if raw, ok := ctx.Get(JWTContextKey); ok {
				if token, ok := raw.(*jwt.Token); ok {
					if attrs := verifiedTokenLogAttrs(token); len(attrs) > 0 {
						ctx.Request = ctx.Request.WithContext(oapimw.AddLoggerAttrs(
							ctx.Request.Context(), slog.Group("jwt", attrsToAny(attrs)...),
						))
					}
				}
			}

			return f(ctx, args)
		}
	}
}

func attrsToAny(attrs []slog.Attr) []any {
	values := make([]any, len(attrs))
	for i, attr := range attrs {
		values[i] = attr
	}

	return values
}

func verifiedTokenLogAttrs(token *jwt.Token) []slog.Attr {
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return nil
	}

	keys := []string{"sid", "jti", "client_id"}

	attrs := make([]slog.Attr, 0, len(keys))
	for _, key := range keys {
		if value, ok := claims[key].(string); ok {
			attrs = append(attrs, slog.String(key, value))
		}
	}

	return attrs
}

func (j *JWTGetter) GetCustomClaim(token *jwt.Token, customClaim string) string {
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return ""
	}

	customClaims, ok := claims[j.claimsNamespace].(map[string]any)
	if !ok {
		return ""
	}

	v, ok := customClaims[customClaim].(string)
	if !ok {
		return ""
	}

	return v
}

func (j *JWTGetter) Issuer() string {
	return j.issuer
}

func (j *JWTGetter) IsAnonymous(token *jwt.Token) bool {
	return j.GetCustomClaim(token, "x-hasura-user-is-anonymous") == "true"
}

func (j *JWTGetter) GetUserID(token *jwt.Token) (uuid.UUID, error) {
	sub, err := token.Claims.GetSubject()
	if err != nil {
		return uuid.UUID{}, fmt.Errorf("error getting subject: %w", err)
	}

	userID, err := uuid.Parse(sub)
	if err != nil {
		return uuid.UUID{}, fmt.Errorf("error parsing user id: %w", err)
	}

	return userID, nil
}
