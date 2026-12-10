package server

import (
	"fmt"
	"net/url"
	"slices"

	"github.com/nhost/nhost/services/auth/go/controller"
)

func getConfig(cfg *Config) (controller.Config, error) { //nolint:funlen
	serverURL, err := url.Parse(cfg.ServerURL)
	if err != nil {
		return controller.Config{}, fmt.Errorf("problem parsing server url: %w", err)
	}

	clientURL, err := url.Parse(cfg.ClientURL)
	if err != nil {
		return controller.Config{}, fmt.Errorf("problem parsing client url: %w", err)
	}

	allowedRedirectURLs := make([]string, 0, len(cfg.AllowRedirectURLs))
	for _, u := range cfg.AllowRedirectURLs {
		if u == "" {
			continue
		}

		allowedRedirectURLs = append(allowedRedirectURLs, u)
	}

	defaultRole := cfg.Users.DefaultRole
	allowedRoles := slices.Clone(cfg.Users.DefaultAllowedRoles)

	allowedRoles = slices.DeleteFunc(allowedRoles, func(s string) bool { return s == "" })
	if !slices.Contains(allowedRoles, defaultRole) {
		allowedRoles = append(allowedRoles, defaultRole)
	}

	allowedRoles = slices.DeleteFunc(allowedRoles, func(s string) bool { return s == "" })

	defaultLocale := cfg.Users.DefaultLocale
	allowedLocales := slices.Clone(cfg.Users.AllowedLocales)

	allowedLocales = slices.DeleteFunc(allowedLocales, func(s string) bool { return s == "" })
	if !slices.Contains(allowedLocales, defaultLocale) {
		allowedLocales = append(allowedLocales, defaultLocale)
	}

	allowedLocales = slices.DeleteFunc(allowedLocales, func(s string) bool { return s == "" })

	allowedDomains := slices.Clone(cfg.Users.AllowedEmailDomains)
	allowedDomains = slices.DeleteFunc(allowedDomains, func(s string) bool { return s == "" })
	blockedDomains := slices.Clone(cfg.Users.BlockedEmailDomains)
	blockedDomains = slices.DeleteFunc(blockedDomains, func(s string) bool { return s == "" })
	allowedEmails := slices.Clone(cfg.Users.AllowedEmails)
	allowedEmails = slices.DeleteFunc(allowedEmails, func(s string) bool { return s == "" })
	blockedEmails := slices.Clone(cfg.Users.BlockedEmails)
	blockedEmails = slices.DeleteFunc(blockedEmails, func(s string) bool { return s == "" })

	webauhtnRPID := cfg.WebAuthn.RPID
	if webauhtnRPID == "" {
		webauhtnRPID = clientURL.Hostname()
	}

	webauhtnRPName := cfg.WebAuthn.RPName
	if webauhtnRPName == "" {
		webauhtnRPName = webauhtnRPID
	}

	webauhtnRPOrigins := slices.Clone(cfg.WebAuthn.RPOrigins)

	webauhtnRPOrigins = slices.DeleteFunc(webauhtnRPOrigins, func(s string) bool { return s == "" })
	if !slices.Contains(webauhtnRPOrigins, cfg.ClientURL) {
		webauhtnRPOrigins = append(webauhtnRPOrigins, cfg.ClientURL)
	}

	// Preserve the CLI behavior: reading the integer attestation timeout via cmd.Duration returned zero.
	return controller.Config{
		AnonymousUsersEnabled:                    cfg.Users.AnonymousUsersEnabled,
		HasuraGraphqlURL:                         cfg.Hasura.GraphQLURL,
		HasuraAdminSecret:                        cfg.Hasura.AdminSecret,
		AllowedEmailDomains:                      allowedDomains,
		AllowedEmails:                            allowedEmails,
		AllowedRedirectURLs:                      allowedRedirectURLs,
		BlockedEmailDomains:                      blockedDomains,
		BlockedEmails:                            blockedEmails,
		ClientURL:                                clientURL,
		CustomClaims:                             cfg.JWT.CustomClaims,
		CustomClaimsDefaults:                     cfg.JWT.CustomClaimsDefaults,
		ConcealErrors:                            cfg.Users.ConcealErrors,
		DisableSignup:                            cfg.Users.DisableSignup,
		DisableNewUsers:                          cfg.Users.DisableNewUsers,
		DefaultAllowedRoles:                      allowedRoles,
		DefaultRole:                              defaultRole,
		DefaultLocale:                            defaultLocale,
		AllowedLocales:                           allowedLocales,
		GravatarEnabled:                          cfg.Users.GravatarEnabled,
		GravatarDefault:                          cfg.Users.GravatarDefault,
		GravatarRating:                           cfg.Users.GravatarRating,
		PasswordMinLength:                        cfg.Users.PasswordMinLength,
		PasswordHIBPEnabled:                      cfg.Users.PasswordHIBPEnabled,
		RefreshTokenExpiresIn:                    cfg.JWT.RefreshTokenExpiresIn,
		AccessTokenExpiresIn:                     cfg.JWT.AccessTokenExpiresIn,
		JWTSecret:                                cfg.Hasura.JWTSecret,
		RequireEmailVerification:                 cfg.Users.RequireEmailVerification,
		ServerURL:                                serverURL,
		EmailPasswordlessEnabled:                 cfg.Users.EmailPasswordlessEnabled,
		WebauthnEnabled:                          cfg.WebAuthn.Enabled,
		WebauthnRPID:                             webauhtnRPID,
		WebauthnRPName:                           webauhtnRPName,
		WebauthnRPOrigins:                        webauhtnRPOrigins,
		WebauhtnAttestationTimeout:               cfg.WebAuthn.AttestationTimeout,
		OTPEmailEnabled:                          cfg.OTP.EmailEnabled,
		OTPSmsEnabled:                            cfg.OTP.SMSEnabled,
		SMSProvider:                              cfg.SMS.Provider,
		SMSTwilioAccountSid:                      cfg.SMS.Twilio.AccountSID,
		SMSTwilioAuthToken:                       cfg.SMS.Twilio.AuthToken,
		SMSTwilioMessagingServiceID:              cfg.SMS.Twilio.MessagingServiceID,
		SMSModicaUsername:                        cfg.SMS.Modica.Username,
		SMSModicaPassword:                        cfg.SMS.Modica.Password,
		SMSGenericURL:                            cfg.SMS.Generic.URL,
		SMSGenericContentType:                    cfg.SMS.Generic.ContentType,
		SMSGenericHeaders:                        cfg.SMS.Generic.Headers,
		SMSGenericTimeout:                        cfg.SMS.Generic.Timeout,
		SMSGenericBodyTemplate:                   cfg.SMS.Generic.BodyTemplate,
		TOTPEnabled:                              cfg.TOTP.Enabled,
		ServerPrefix:                             cfg.APIPrefix,
		DisableAutoSignup:                        cfg.OAuth.DisableAutoSignup,
		OAuth2ProviderEnabled:                    cfg.OAuth2Provider.Enabled,
		OAuth2ProviderLoginURL:                   cfg.OAuth2Provider.LoginURL,
		OAuth2ProviderAccessTokenTTL:             cfg.OAuth2Provider.AccessTokenTTL,
		OAuth2ProviderRefreshTokenTTL:            cfg.OAuth2Provider.RefreshTokenTTL,
		OAuth2ProviderCIMDEnabled:                cfg.OAuth2Provider.CIMDEnabled,
		OAuth2ProviderCIMDAllowInsecureTransport: cfg.OAuth2Provider.CIMDAllowInsecureTransport,
	}, nil
}
