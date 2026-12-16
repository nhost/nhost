//go:generate mockgen -package mock -destination mock/controller.go --source=controller.go
package controller

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/nhost/nhost/services/auth/go/notifications"
	oauth2provider "github.com/nhost/nhost/services/auth/go/oauth2"
	"github.com/nhost/nhost/services/auth/go/oidc"
	"github.com/nhost/nhost/services/auth/go/providers"
	"github.com/nhost/nhost/services/auth/go/sql"
)

const (
	In30Days    = 720 * time.Hour
	InAMonth    = 30 * 24 * time.Hour
	In10Minutes = 10 * time.Minute
	In5Minutes  = 5 * time.Minute
)

func deptr[T any](x *T) T { //nolint:ireturn
	if x == nil {
		return *new(T)
	}

	return *x
}

type Emailer interface {
	SendEmail(
		ctx context.Context,
		to string,
		locale string,
		templateName notifications.TemplateName,
		data notifications.TemplateData,
	) error
}

type SMSer interface {
	SendVerificationCode(ctx context.Context, to string, locale string) (string, time.Time, error)
	CheckVerificationCode(
		ctx context.Context, to string, code string,
	) (sql.AuthUser, string, error)
}

type DBClientGetUser interface {
	GetUser(ctx context.Context, id uuid.UUID) (sql.AuthUser, error)
	GetUserByEmail(ctx context.Context, email pgtype.Text) (sql.AuthUser, error)
	GetUserByPhoneNumber(ctx context.Context, phoneNumber pgtype.Text) (sql.AuthUser, error)
	GetUserByRefreshTokenHash(
		ctx context.Context, arg sql.GetUserByRefreshTokenHashParams,
	) (sql.AuthUser, error)
	GetUserByTicket(ctx context.Context, ticket pgtype.Text) (sql.AuthUser, error)
	GetUserByActiveTicket(ctx context.Context, ticket pgtype.Text) (sql.AuthUser, error)
	GetUserByPhoneNumberOtherThanSelf(
		ctx context.Context, arg sql.GetUserByPhoneNumberOtherThanSelfParams,
	) (sql.AuthUser, error)
	VerifyEmailOTP(
		ctx context.Context, arg sql.VerifyEmailOTPParams,
	) (string, error)
}

type DBClientInsertUser interface {
	InsertUser(ctx context.Context, arg sql.InsertUserParams) (sql.InsertUserRow, error)
	InsertUserWithRefreshToken(
		ctx context.Context, arg sql.InsertUserWithRefreshTokenParams,
	) (sql.InsertUserWithRefreshTokenRow, error)
	InsertUserWithSecurityKeyAndRefreshToken(
		ctx context.Context,
		arg sql.InsertUserWithSecurityKeyAndRefreshTokenParams,
	) (sql.InsertUserWithSecurityKeyAndRefreshTokenRow, error)
}

type DBClientUpdateUser interface { //nolint:interfacebloat
	UpdateUserChangeEmail(
		ctx context.Context,
		arg sql.UpdateUserChangeEmailParams,
	) (sql.AuthUser, error)
	UpdateUserDeanonymize(ctx context.Context, arg sql.UpdateUserDeanonymizeParams) error
	UpdateUserDeanonymizeSMS(ctx context.Context, arg sql.UpdateUserDeanonymizeSMSParams) error
	UpdateUserChangePhoneNumber(
		ctx context.Context, arg sql.UpdateUserChangePhoneNumberParams,
	) error
	UpdateUserConfirmChangePhoneNumber(
		ctx context.Context, arg sql.UpdateUserConfirmChangePhoneNumberParams,
	) (string, error)
	UpdateUserLastSeen(ctx context.Context, id uuid.UUID) (pgtype.Timestamptz, error)
	UpdateUserTicket(ctx context.Context, arg sql.UpdateUserTicketParams) (uuid.UUID, error)
	UpdateUserChangePassword(
		ctx context.Context, arg sql.UpdateUserChangePasswordParams,
	) (uuid.UUID, error)
	InsertUserWithSecurityKey(
		ctx context.Context, arg sql.InsertUserWithSecurityKeyParams,
	) (uuid.UUID, error)
	UpdateUserConfirmChangeEmail(ctx context.Context, id uuid.UUID) (sql.AuthUser, error)
	UpdateUserVerifyEmail(ctx context.Context, id uuid.UUID) (sql.AuthUser, error)
	UpdateUserTotpSecret(ctx context.Context, arg sql.UpdateUserTotpSecretParams) error
	UpdateUserActiveMFAType(ctx context.Context, arg sql.UpdateUserActiveMFATypeParams) error
	InsertSecurityKey(ctx context.Context, arg sql.InsertSecurityKeyParams) (uuid.UUID, error)
	UpdateUserOTPHash(ctx context.Context, arg sql.UpdateUserOTPHashParams) (uuid.UUID, error)
	UpdateStagedSMSUser(
		ctx context.Context, arg sql.UpdateStagedSMSUserParams,
	) (uuid.UUID, error)
}

type DBClientUserProvider interface {
	GetUserByProviderID(
		ctx context.Context, arg sql.GetUserByProviderIDParams,
	) (sql.AuthUser, error)
	GetUserByOIDCIdentity(
		ctx context.Context, arg sql.GetUserByOIDCIdentityParams,
	) (sql.AuthUser, error)
	FindUserProviderByProviderId(
		ctx context.Context, arg sql.FindUserProviderByProviderIdParams,
	) (sql.AuthUserProvider, error)
	InsertUserWithUserProvider(
		ctx context.Context, arg sql.InsertUserWithUserProviderParams,
	) (uuid.UUID, error)
	InsertUserWithUserProviderChecked(
		ctx context.Context, arg sql.InsertUserWithUserProviderParams, check func() error,
	) (uuid.UUID, error)
	InsertUserWithUserProviderAndRefreshToken(
		ctx context.Context, arg sql.InsertUserWithUserProviderAndRefreshTokenParams,
	) (sql.InsertUserWithUserProviderAndRefreshTokenRow, error)
	InsertUserProvider(
		ctx context.Context, arg sql.InsertUserProviderParams,
	) (sql.AuthUserProvider, error)
	LinkUserProviderWithPKCECode(
		ctx context.Context, arg sql.LinkUserProviderWithPKCECodeParams,
	) (sql.AuthUserProvider, error)
	InsertUserProviderByEmail(
		ctx context.Context, arg sql.InsertUserProviderByEmailParams,
	) (uuid.UUID, error)
}

type DBClient interface { //nolint:interfacebloat
	DBClientGetUser
	DBClientInsertUser
	DBClientUpdateUser
	DBClientUserProvider
	oauth2provider.DBClient

	GetElevationMethods(ctx context.Context, id uuid.UUID) (sql.GetElevationMethodsRow, error)
	GetSecurityKeys(ctx context.Context, userID uuid.UUID) ([]sql.AuthUserSecurityKey, error)
	ConsumeThrottle(ctx context.Context, arg sql.ConsumeThrottleParams) (int32, error)
	ClearThrottle(ctx context.Context, arg sql.ClearThrottleParams) error
	DeleteRefreshTokens(ctx context.Context, userID uuid.UUID) error
	DeleteExpiredRefreshTokens(ctx context.Context) error
	ReleaseExpiredStagedSMSDeanonymizations(ctx context.Context) error
	DeleteRefreshToken(ctx context.Context, refreshTokenHash pgtype.Text) error
	DeleteUserRoles(ctx context.Context, userID uuid.UUID) error
	GetUserRoles(ctx context.Context, userID uuid.UUID) ([]sql.AuthUserRole, error)
	InsertRefreshtoken(ctx context.Context, arg sql.InsertRefreshtokenParams) (uuid.UUID, error)
	RefreshTokenAndGetUserRoles(
		ctx context.Context,
		arg sql.RefreshTokenAndGetUserRolesParams,
	) ([]sql.RefreshTokenAndGetUserRolesRow, error)

	GetProviderSession(ctx context.Context, arg sql.GetProviderSessionParams) (string, error)
	UpdateProviderSession(ctx context.Context, arg sql.UpdateProviderSessionParams) error

	InsertPKCEAuthorizationCode(
		ctx context.Context, arg sql.InsertPKCEAuthorizationCodeParams,
	) (sql.AuthPkceAuthorizationCode, error)
	ConsumePKCEAuthorizationCode(
		ctx context.Context, arg sql.ConsumePKCEAuthorizationCodeParams,
	) (sql.AuthPkceAuthorizationCode, error)
	DeleteExpiredPKCEAuthorizationCodes(ctx context.Context) error
}

type Encrypter interface {
	Encrypt(plainText []byte) ([]byte, error)
	Decrypt(cipherText []byte) ([]byte, error)
}

type Controller struct {
	totp             *Totp
	encrypter        Encrypter
	idTokenValidator *oidc.IDTokenValidatorProviders
	wf               *Workflows
	config           Config
	Webauthn         *Webauthn
	Providers        providers.Map
	oidcProviders    *providers.OIDCRegistry
	version          string
	jwtGetter        *JWTGetter
	oauth2           *oauth2provider.Provider
}

func New(
	db DBClient,
	config Config,
	jwtGetter *JWTGetter,
	emailer Emailer,
	sms SMSer,
	hibp HIBPClient,
	providers providers.Map,
	oidcProviders *providers.OIDCRegistry,
	idTokenValidator *oidc.IDTokenValidatorProviders,
	totp *Totp,
	encrypter Encrypter,
	version string,
) (*Controller, error) {
	validator, err := NewWorkflows(
		&config,
		jwtGetter,
		db,
		hibp,
		emailer,
		sms,
		idTokenValidator,
		GravatarURLFunc(
			config.GravatarEnabled, config.GravatarDefault, config.GravatarRating,
		),
	)
	if err != nil {
		return nil, fmt.Errorf("error creating validator: %w", err)
	}

	var wa *Webauthn
	if config.WebauthnEnabled {
		wa, err = NewWebAuthn(config)
		if err != nil {
			return nil, err
		}
	}

	ctrl := &Controller{
		config:           config,
		wf:               validator,
		Webauthn:         wa,
		idTokenValidator: idTokenValidator,
		totp:             totp,
		encrypter:        encrypter,
		version:          version,
		Providers:        providers,
		oidcProviders:    oidcProviders,
		jwtGetter:        jwtGetter,
		oauth2:           nil,
	}

	if config.OAuth2ProviderEnabled {
		ctrl.oauth2 = ctrl.newOAuth2Provider()
	}

	return ctrl, nil
}

func (ctrl *Controller) newOAuth2Provider() *oauth2provider.Provider {
	return oauth2provider.NewProvider(
		ctrl.wf.db,
		ctrl.jwtGetter,
		ctrl.jwtGetter.JWKS(),
		verifyHashPassword,
		oauth2provider.Config{
			LoginURL:                   ctrl.config.OAuth2ProviderLoginURL,
			ClientURL:                  ctrl.config.ClientURL.String(),
			ServerURL:                  ctrl.config.ServerURL.String(),
			Audience:                   ctrl.jwtGetter.Audience(),
			AccessTokenTTL:             ctrl.config.OAuth2ProviderAccessTokenTTL,
			RefreshTokenTTL:            ctrl.config.OAuth2ProviderRefreshTokenTTL,
			CIMDEnabled:                ctrl.config.OAuth2ProviderCIMDEnabled,
			CIMDAllowInsecureTransport: ctrl.config.OAuth2ProviderCIMDAllowInsecureTransport,
		},
		nil,
	)
}
