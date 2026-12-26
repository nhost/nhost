package controller_test

import (
	"net/url"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/auth/go/controller"
)

func ptr[T any](x T) *T { return new(x) }

func getConfig() *controller.Config {
	clientURL, _ := url.Parse("http://localhost:3000")
	serverURL, _ := url.Parse("https://local.auth.nhost.run")

	return &controller.Config{
		AnonymousUsersEnabled:                    false,
		HasuraGraphqlURL:                         "http://localhost:8080/v1/graphql",
		HasuraAdminSecret:                        "nhost-admin-secret",
		AllowedEmailDomains:                      []string{},
		AllowedEmails:                            []string{},
		AllowedRedirectURLs:                      []string{},
		BlockedEmailDomains:                      []string{},
		BlockedEmails:                            []string{},
		ClientURL:                                clientURL,
		CustomClaims:                             "",
		CustomClaimsDefaults:                     "",
		ConcealErrors:                            false,
		DisableSignup:                            false,
		DisableNewUsers:                          false,
		DefaultAllowedRoles:                      []string{"user", "me"},
		DefaultRole:                              "user",
		DefaultLocale:                            "en",
		AllowedLocales:                           []string{"en", "es", "ca", "se"},
		GravatarEnabled:                          false,
		GravatarDefault:                          "blank",
		GravatarRating:                           "g",
		PasswordMinLength:                        3,
		PasswordHIBPEnabled:                      false,
		RefreshTokenExpiresIn:                    2592000,
		AccessTokenExpiresIn:                     900,
		JWTSecret:                                `{"type":"HS256", "key":"5152fa850c02dc222631cca898ed1485821a70912a6e3649c49076912daa3b62182ba013315915d64f40cddfbb8b58eb5bd11ba225336a6af45bbae07ca873f3","issuer":"hasura-auth"}`,
		RequireEmailVerification:                 false,
		ServerURL:                                serverURL,
		EmailPasswordlessEnabled:                 false,
		WebauthnEnabled:                          true,
		WebauthnRPID:                             "react-apollo.example.nhost.io",
		WebauthnRPName:                           "React Apollo Example",
		WebauthnRPOrigins:                        []string{"https://react-apollo.example.nhost.io"},
		WebauhtnAttestationTimeout:               time.Minute,
		OTPEmailEnabled:                          true,
		OTPSmsEnabled:                            true,
		TOTPEnabled:                              true,
		ServerPrefix:                             "",
		SMSProvider:                              "twilio",
		SMSTwilioAccountSid:                      "smsAccountSid",
		SMSTwilioAuthToken:                       "smsAuthToken",
		SMSTwilioMessagingServiceID:              "smsMessagingServiceID",
		SMSModicaUsername:                        "modicaUsername",
		SMSModicaPassword:                        "modicaPassword",
		DisableAutoSignup:                        false,
		OAuth2ProviderEnabled:                    false,
		OAuth2ProviderLoginURL:                   "",
		OAuth2ProviderAccessTokenTTL:             900,
		OAuth2ProviderRefreshTokenTTL:            2592000,
		OAuth2ProviderCIMDEnabled:                false,
		OAuth2ProviderCIMDAllowInsecureTransport: false,
		SMSGenericURL:                            "",
		SMSGenericContentType:                    "",
		SMSGenericHeaders:                        "",
		SMSGenericTimeout:                        0,
		SMSGenericBodyTemplate:                   "",
	}
}

func TestValidateRedirectTo(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		allowedURLs []string
		redirectTos []string
		allowed     bool
	}{
		{
			name: "allowed",
			allowedURLs: []string{
				"http://localhost:3000",
				"https://acme.com/path",
				"https://*.acme.io",
				"https://*-sub.acme.io",
				"myapp://my.app",
				"https://mydomainwithslash.com/",
				"https://mydomainwithslashstar.com/*",
				"https://mydomainwithslashstarstar.com/**",
			},
			redirectTos: []string{
				"http://localhost:3000",
				"http://localhost:3000/",
				"http://localhost:3000/subpath",
				"https://acme.com/path",
				"https://acme.com:443/path", // port is optional with http/https
				"https://acme.com/path/subpath",
				"https://acme.com/path/subpath?query=param#fragment",
				"https://acme.com/path?query=param#fragment",
				"https://acme.com/path/?query=param#fragment",
				"https://acme.com/path/?query=param#fragment",
				"https://subdomain.acme.io",
				"https://123subdomain.acme.io",
				"https://123-subdomain.acme.io",
				"https://asdasdsad-sub.acme.io",
				"https://asdasdsad-sub.acme.io",
				"myapp://my.app",
				"myapp://my.app/",
				"myapp://my.app/subpath",
				"https://mydomainwithslash.com",
				"https://mydomainwithslash.com/",
				"https://mydomainwithslash.com/a",
				"https://mydomainwithslash.com/a/",
				"https://mydomainwithslash.com/a/b",
				"https://mydomainwithslashstar.com",
				"https://mydomainwithslashstar.com/",
				"https://mydomainwithslashstar.com/a",
				"https://mydomainwithslashstar.com/a/",
				"https://mydomainwithslashstar.com/a/b",
				"https://mydomainwithslashstarstar.com",
				"https://mydomainwithslashstarstar.com/",
				"https://mydomainwithslashstarstar.com/a",
				"https://mydomainwithslashstarstar.com/a/",
				"https://mydomainwithslashstarstar.com/a/b",
			},
			allowed: true,
		},
		{
			name: "not allowed",
			allowedURLs: []string{
				"http://localhost:3000",
				"https://acme.com/path",
				"https://*.acme.io",
				"http://simple.com",
			},
			redirectTos: []string{
				"https://localhost:3000", // scheme mismatch
				"http://localhost:4000",  // port mismatch
				"http://localhost",       // no port
				"http://prefixlocalhost:3000",
				"not-a-url",
				"https://",
				"https://acme.com/wrongpath",
				"https://subdomain.subdomain.acme.io", // only one wildcard in the url
				"https://acme.io",                     // bare is not allowed because we expect *.acme.io
				"https://simple.com.hijack.com",       // make sure anchors are set properly
				"https://simple.comhijack.com",        // make sure anchors are set properly
			},
			allowed: false,
		},
		{
			name:        "allow everything if empty",
			allowedURLs: []string{},
			redirectTos: []string{"https://localhost:3000"},
			allowed:     true,
		},
		{
			name:        "control characters",
			allowedURLs: []string{"http://localhost:3000"},
			redirectTos: []string{
				"http://localhost:3000/a\rb",
				"http://localhost:3000/a\nb",
				"http://localhost:3000/a\x00b",
				"http://localhost:3000/?a\r\nBcc: evil@example.com",
				"http://localhost:3000/?a\rb",
				"http://localhost:3000/?a\nb",
				"http://localhost:3000/?a\x00b",
				"http://localhost:3000/#a\r\nBcc: evil@example.com",
				"http://localhost:3000/#a\rb",
				"http://localhost:3000/#a\nb",
				"http://localhost:3000/#a\x00b",
			},
			allowed: false,
		},
		{
			name:        "control characters with empty allowlist",
			allowedURLs: []string{},
			redirectTos: []string{
				"http://localhost:3000/a\rb",
				"http://localhost:3000/a\nb",
				"http://localhost:3000/a\x00b",
				"http://localhost:3000/?a\r\nBcc: evil@example.com",
				"http://localhost:3000/?a\rb",
				"http://localhost:3000/?a\nb",
				"http://localhost:3000/?a\x00b",
				"http://localhost:3000/#a\r\nBcc: evil@example.com",
				"http://localhost:3000/#a\rb",
				"http://localhost:3000/#a\nb",
				"http://localhost:3000/#a\x00b",
			},
			allowed: false,
		},
		{
			name:        "percent-encoded control characters and non-ASCII",
			allowedURLs: []string{"http://localhost:3000"},
			redirectTos: []string{
				"http://localhost:3000/a%0D%0Ab?c=%0D%0A#%0D%0A",
				"http://localhost:3000/é?name=ñ#ü",
			},
			allowed: true,
		},
		{
			name:        "percent-encoded control characters and non-ASCII with empty allowlist",
			allowedURLs: []string{},
			redirectTos: []string{
				"http://localhost:3000/a%0D%0Ab?c=%0D%0A#%0D%0A",
				"http://localhost:3000/é?name=ñ#ü",
			},
			allowed: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			fn, err := controller.ValidateRedirectTo(tc.allowedURLs)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			for _, redirectTo := range tc.redirectTos {
				got := fn(redirectTo)
				if diff := cmp.Diff(got, tc.allowed); diff != "" {
					t.Errorf("unexpected result for %q (-want +got):\n%s", redirectTo, diff)
				}
			}
		})
	}
}

func TestValidateEmail(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name           string
		blockedDomains []string
		blockedEmails  []string
		allowedDomains []string
		allowedEmails  []string
		email          string
		expected       bool
	}{
		{
			name:           "empty",
			blockedDomains: []string{},
			blockedEmails:  []string{},
			allowedDomains: []string{},
			allowedEmails:  []string{},
			email:          "test@acme.com",
			expected:       true,
		},

		{
			name:           "blocked domain matches",
			blockedDomains: []string{"acme.com"},
			blockedEmails:  []string{},
			allowedDomains: []string{},
			allowedEmails:  []string{},
			email:          "test@acme.com",
			expected:       false,
		},

		{
			name:           "blocked domain matches case-insensitively",
			blockedDomains: []string{"Acme.com"},
			blockedEmails:  []string{},
			allowedDomains: []string{},
			allowedEmails:  []string{},
			email:          "test@aCME.COM",
			expected:       false,
		},

		{
			name:           "blocked domain doesnt match",
			blockedDomains: []string{"acme.com"},
			blockedEmails:  []string{},
			allowedDomains: []string{},
			allowedEmails:  []string{},
			email:          "test@acme.se",
			expected:       true,
		},

		{
			name:           "blocked email matches",
			blockedDomains: []string{},
			blockedEmails:  []string{"test@acme.com"},
			allowedDomains: []string{},
			allowedEmails:  []string{},
			email:          "test@acme.com",
			expected:       false,
		},

		{
			name:           "blocked email matches case-insensitively",
			blockedDomains: []string{},
			blockedEmails:  []string{"Test@Acme.com"},
			allowedDomains: []string{},
			allowedEmails:  []string{},
			email:          "tEST@aCME.COM",
			expected:       false,
		},

		{
			name:           "blocked email doesnt match",
			blockedDomains: []string{},
			blockedEmails:  []string{"test@acme.com"},
			allowedDomains: []string{},
			allowedEmails:  []string{},
			email:          "test@acme.se",
			expected:       true,
		},

		{
			name:           "allowed domain matches",
			blockedDomains: []string{},
			blockedEmails:  []string{},
			allowedDomains: []string{"acme.com"},
			allowedEmails:  []string{},
			email:          "test@acme.com",
			expected:       true,
		},

		{
			name:           "allowed domain matches case-insensitively",
			blockedDomains: []string{},
			blockedEmails:  []string{},
			allowedDomains: []string{"Acme.com"},
			allowedEmails:  []string{},
			email:          "test@aCME.COM",
			expected:       true,
		},

		{
			name:           "allowed domain doesnt match",
			blockedDomains: []string{},
			blockedEmails:  []string{},
			allowedDomains: []string{"acme.com"},
			allowedEmails:  []string{},
			email:          "test@acme.se",
			expected:       false,
		},

		{
			name:           "allowed email matches",
			blockedDomains: []string{},
			blockedEmails:  []string{},
			allowedDomains: []string{},
			allowedEmails:  []string{"test@acme.com"},
			email:          "test@acme.com",
			expected:       true,
		},

		{
			name:           "allowed email matches case-insensitively",
			blockedDomains: []string{},
			blockedEmails:  []string{},
			allowedDomains: []string{},
			allowedEmails:  []string{"Test@Acme.com"},
			email:          "tEST@aCME.COM",
			expected:       true,
		},

		{
			name:           "allowed email doesnt match",
			blockedDomains: []string{},
			blockedEmails:  []string{},
			allowedDomains: []string{},
			allowedEmails:  []string{"test@acme.com"},
			email:          "test@acme.se",
			expected:       false,
		},
		{
			name:           "precedence - unrelated",
			blockedDomains: []string{"blocked.com"},
			blockedEmails:  []string{"evil@acme.com"},
			allowedDomains: []string{"acme.com"},
			allowedEmails:  []string{"good@blocked.com"},
			email:          "random@company.com",
			expected:       false,
		},
		{
			name:           "precedence - allowed email",
			blockedDomains: []string{"blocked.com"},
			blockedEmails:  []string{"evil@acme.com"},
			allowedDomains: []string{"acme.com"},
			allowedEmails:  []string{"good@blocked.com"},
			email:          "good@blocked.com",
			expected:       true,
		},
		{
			name:           "precedence - blocked email",
			blockedDomains: []string{"blocked.com"},
			blockedEmails:  []string{"evil@acme.com"},
			allowedDomains: []string{"acme.com"},
			allowedEmails:  []string{"good@blocked.com"},
			email:          "evil@acme.com",
			expected:       false,
		},
		{
			name:           "precedence - blocked domain",
			blockedDomains: []string{"blocked.com"},
			blockedEmails:  []string{"evil@acme.com"},
			allowedDomains: []string{"acme.com"},
			allowedEmails:  []string{"good@blocked.com"},
			email:          "asd@evil.com",
			expected:       false,
		},
		{
			name:           "precedence - allowed domain",
			blockedDomains: []string{"blocked.com"},
			blockedEmails:  []string{"evil@acme.com"},
			allowedDomains: []string{"acme.com"},
			allowedEmails:  []string{"good@blocked.com"},
			email:          "asd@acme.com",
			expected:       true,
		},
		{
			name:           "blocking take precedence over allowing",
			blockedDomains: []string{"acme.com"},
			blockedEmails:  []string{"good@acme.com"},
			allowedDomains: []string{"acme.com"},
			allowedEmails:  []string{"good@acme.com"},
			email:          "asd@acme.com",
			expected:       false,
		},
		{
			name:           "blocking take precedence over allowing",
			blockedDomains: []string{"acme.com"},
			blockedEmails:  []string{"good@acme.com"},
			allowedDomains: []string{"acme.com"},
			allowedEmails:  []string{"good@acme.com"},
			email:          "good@acme.com",
			expected:       false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			fn := controller.ValidateEmail(
				tc.blockedDomains,
				tc.blockedEmails,
				tc.allowedDomains,
				tc.allowedEmails,
			)

			got := fn(tc.email)
			if tc.expected != got {
				t.Errorf(
					"unexpected result for %s: got %t, expected %t",
					tc.email,
					got,
					tc.expected,
				)
			}
		})
	}
}
