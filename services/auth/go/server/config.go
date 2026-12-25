// Package server assembles Auth's HTTP handler and owns its service resources.
package server

import "time"

// Config holds resolved Auth settings without listener, logger, or CLI state.
type Config struct {
	// Version is reported by the /version endpoint.
	Version string
	// BasePath is the engine's service path, such as "/auth". The standalone command uses the root.
	BasePath string `json:"-"`
	// APIPrefix is the route prefix relative to the Auth service root. Build
	// validates and canonicalises it, then rewrites it to include BasePath.
	APIPrefix     string
	EncryptionKey string
	Postgres      PostgresConfig
	Hasura        HasuraConfig
	// ServerURL is the public Auth base URL, used as provided for OAuth
	// callbacks, email links and the JWT issuer.
	ServerURL         string
	ClientURL         string
	AllowRedirectURLs []string
	Users             UsersConfig
	JWT               JWTConfig
	SMTP              SMTPConfig
	SMS               SMSConfig
	OTP               OTPConfig
	WebAuthn          WebAuthnConfig
	TOTP              TOTPConfig
	IDToken           IDTokenConfig
	OAuth             OAuthConfig
	OAuth2Provider    OAuth2ProviderConfig
	RateLimit         RateLimitConfig
	TurnstileSecret   string
	EnableChangeEnv   bool
}

// PostgresConfig holds the connection URLs for the pool and migrations.
type PostgresConfig struct {
	URL           string
	MigrationsURL string
}

// HasuraConfig holds the GraphQL endpoint and credentials used by Auth.
type HasuraConfig struct {
	GraphQLURL  string
	AdminSecret string
	JWTSecret   string
}

// UsersConfig controls signup, signin, and the defaults and restrictions for user accounts.
type UsersConfig struct {
	ConcealErrors            bool
	DisableSignup            bool
	DisableNewUsers          bool
	DefaultAllowedRoles      []string
	DefaultRole              string
	DefaultLocale            string
	AllowedLocales           []string
	GravatarEnabled          bool
	GravatarDefault          string
	GravatarRating           string
	PasswordMinLength        int
	PasswordHIBPEnabled      bool
	RequireEmailVerification bool
	EmailPasswordlessEnabled bool
	AllowedEmailDomains      []string
	BlockedEmailDomains      []string
	AllowedEmails            []string
	BlockedEmails            []string
	AnonymousUsersEnabled    bool
}

// JWTConfig controls session token lifetimes, claims, and elevation.
type JWTConfig struct {
	AccessTokenExpiresIn  int
	RefreshTokenExpiresIn int
	Audience              string
	CustomClaims          string
	CustomClaimsDefaults  string
	RequireElevatedClaim  string
}

// SMTPConfig holds email delivery and template settings.
type SMTPConfig struct {
	Host          string
	Port          uint
	Secure        bool
	User          string
	Password      string
	Sender        string
	APIHeader     string
	AuthMethod    string
	TemplatesPath string
}

// SMSConfig holds the delivery backend and credentials for SMS.
type SMSConfig struct {
	Provider     string
	DevOutputDir string
	Twilio       TwilioConfig
	Modica       ModicaConfig
	Generic      GenericSMSConfig
}

// OTPConfig selects which one-time password sign-in methods are available.
type OTPConfig struct {
	EmailEnabled bool
	SMSEnabled   bool
}

// WebAuthnConfig holds the relying party settings and attestation timeout.
type WebAuthnConfig struct {
	Enabled   bool
	RPID      string
	RPName    string
	RPOrigins []string

	// AttestationTimeout bounds WebAuthn login and registration ceremonies.
	// Zero uses the library defaults: 5 minutes, or 2 minutes when user
	// verification is discouraged.
	AttestationTimeout time.Duration
}

// TOTPConfig controls time-based one-time passwords and their issuer label.
type TOTPConfig struct {
	Enabled bool
	Issuer  string
}

// IDTokenConfig holds the accepted audiences for external ID tokens.
type IDTokenConfig struct {
	AppleAudience  []string
	GoogleAudience []string
}

// OAuthConfig holds settings for sign-in through external OAuth providers.
type OAuthConfig struct {
	DisableAutoSignup bool
	Google            OAuthProvider
	GitHub            GitHubConfig
	Apple             AppleConfig
	LinkedIn          OAuthProvider
	Discord           OAuthProvider
	Spotify           OAuthProvider
	Twitch            OAuthProvider
	GitLab            OAuthProvider
	Bitbucket         OAuthProvider
	WorkOS            WorkOSConfig
	AzureAD           AzureADConfig
	EntraID           EntraIDConfig
	Facebook          OAuthProvider
	WindowsLive       OAuthProvider
	Strava            OAuthProvider
	Twitter           TwitterConfig
}

// OAuth2ProviderConfig configures Auth as an OAuth2 authorization server.
type OAuth2ProviderConfig struct {
	Enabled                    bool
	LoginURL                   string
	AccessTokenTTL             int
	RefreshTokenTTL            int
	CIMDEnabled                bool
	CIMDAllowInsecureTransport bool
}

// RateLimitConfig configures the request rate limits and optional Memcached store.
// When enabled, Auth refuses to start if any bucket interval is below 1ms.
type RateLimitConfig struct {
	Enabled        bool
	EmailIsGlobal  bool
	MemcacheServer string
	MemcachePrefix string
	Global         RateLimitBucket
	Email          RateLimitBucket
	SMS            RateLimitBucket
	BruteForce     RateLimitBucket
	Signups        RateLimitBucket
	OAuth2Server   RateLimitBucket
}

// TwilioConfig holds the credentials and sender for Twilio SMS.
type TwilioConfig struct {
	AccountSID         string
	AuthToken          string
	MessagingServiceID string
}

// ModicaConfig holds the credentials for Modica SMS.
type ModicaConfig struct {
	Username string
	Password string
}

// GenericSMSConfig configures delivery through a custom SMS HTTP endpoint.
type GenericSMSConfig struct {
	URL          string
	ContentType  string
	Headers      string
	BodyTemplate string
	Timeout      time.Duration
}

// GitHubConfig holds the GitHub provider settings, including endpoint overrides.
type GitHubConfig struct {
	OAuthProvider

	AuthorizationURL string
	TokenURL         string
	UserProfileURL   string
}

// AppleConfig holds the Apple provider settings and client-secret signing inputs.
type AppleConfig struct {
	Enabled    bool
	ClientID   string
	Scope      []string
	TeamID     string
	KeyID      string
	PrivateKey string
}

// WorkOSConfig holds the WorkOS provider settings and default routing options.
type WorkOSConfig struct {
	Enabled             bool
	ClientID            string
	ClientSecret        string
	DefaultOrganization string
	DefaultConnection   string
	DefaultDomain       string
}

// AzureADConfig holds the legacy Azure AD provider settings and tenant.
type AzureADConfig struct {
	OAuthProvider

	Tenant string
}

// EntraIDConfig holds the Entra ID provider settings and tenant.
type EntraIDConfig struct {
	OAuthProvider

	Tenant string
}

// TwitterConfig holds the Twitter OAuth 1.0a provider settings.
type TwitterConfig struct {
	Enabled        bool
	ConsumerKey    string
	ConsumerSecret string
}

// OAuthProvider holds the settings shared by standard OAuth providers.
type OAuthProvider struct {
	Enabled      bool
	ClientID     string
	ClientSecret string
	Scope        []string
}

// RateLimitBucket sets the burst and interval for one rate-limited request category.
// Interval must be at least 1ms when rate limiting is enabled.
type RateLimitBucket struct {
	Burst    int
	Interval time.Duration
}
