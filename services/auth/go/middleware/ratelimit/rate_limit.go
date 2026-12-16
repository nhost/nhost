package ratelimit

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

type verificationEmailLimitKey struct{}

type verificationEmailLimit struct {
	window *SlidingWindow
	key    string
}

// VerificationEmailCheck returns the deferred check for the verification email
// budget on this request. Direct email endpoints check the limit in middleware.
func VerificationEmailCheck(ctx context.Context) func() bool {
	limit, ok := ctx.Value(verificationEmailLimitKey{}).(verificationEmailLimit)
	if !ok {
		return nil
	}

	return func() bool {
		return limit.window.Allow(ctx, limit.key)
	}
}

// endpints that send emails.
func sendsEmail(path string, verifyEmailEnabled bool) bool {
	base := []string{
		"/elevate/otp/email",
		"/signin/passwordless/email",
		"/signin/otp/email",
		"/signup/passwordless/email",
		"/signup/otp/email",
		"/user/email/change",
		"/user/password/reset",
	}
	if verifyEmailEnabled {
		base = append(
			base,
			"/user/email/send-verification-email",
			"/signup/email-password",
			"/user/deanonymize",
		)
	}

	return slices.Contains(base, path)
}

// endpoints that send SMS.
func sendsSMS(path string) bool {
	return slices.Contains([]string{
		"/elevate/otp/sms",
		"/signin/passwordless/sms",
		"/signup/passwordless/sms",
		"/user/deanonymize/sms",
		"/user/phone-number/change",
	}, path)
}

// endpnits that can be brute forced.
func bruteForceProtected(path string) bool {
	return strings.HasPrefix(path, "/signin") ||
		strings.HasPrefix(path, "/link/oidc/") ||
		strings.HasPrefix(path, "/oidc/") ||
		strings.HasPrefix(path, "/elevate/") ||
		strings.HasSuffix(path, "/verify") ||
		strings.HasSuffix(path, "/otp") ||
		path == "/oauth2/authorize" ||
		path == "/oauth2/login"
}

// signups.
func isSignup(path string) bool {
	return strings.HasPrefix(path, "/signup")
}

// oauth2 server-to-server endpoints (token, introspect).
func isOAuth2Server(path string) bool {
	return path == "/oauth2/token" ||
		path == "/oauth2/introspect"
}

func RateLimit( //nolint:funlen
	ignorePrefix string,
	globalLimit int,
	globalInterval time.Duration,
	emailLimit int,
	emailInterval time.Duration,
	emailIsGlobal bool,
	emailVerifyEnabled bool,
	smsLimit int,
	smsInterval time.Duration,
	bruteForceLimit int,
	bruteForceInterval time.Duration,
	signupsLimit int,
	signupsInterval time.Duration,
	oauth2ServerLimit int,
	oauth2ServerInterval time.Duration,
	store Store,
) gin.HandlerFunc {
	ignorePrefix = strings.TrimRight(ignorePrefix, "/")

	perUserRL := NewSlidingWindow("user-global", globalLimit, globalInterval, store)

	emailBucket := "user-email"
	if emailIsGlobal {
		emailBucket = "global-email"
	}

	emailRL := NewSlidingWindow(emailBucket, emailLimit, emailInterval, store)
	globalSMSRL := NewSlidingWindow("user-sms", smsLimit, smsInterval, store)
	perUserBruteForceRL := NewSlidingWindow(
		"user-bruteforce", bruteForceLimit, bruteForceInterval, store,
	)
	perUserSignupsRL := NewSlidingWindow("user-signups", signupsLimit, signupsInterval, store)
	perUserOAuth2ServerRL := NewSlidingWindow(
		"user-oauth2-server", oauth2ServerLimit, oauth2ServerInterval, store,
	)

	return func(ctx *gin.Context) {
		clientIP := ctx.ClientIP()
		if !perUserRL.Allow(ctx, clientIP) {
			ctx.AbortWithStatus(http.StatusTooManyRequests)
			return
		}

		path := strings.TrimPrefix(ctx.Request.URL.Path, ignorePrefix)

		emailKey := clientIP
		if emailIsGlobal {
			emailKey = "global"
		}

		if sendsEmail(path, emailVerifyEnabled) && !emailRL.Allow(ctx, emailKey) {
			ctx.AbortWithStatus(http.StatusTooManyRequests)
			return
		}

		if sendsSMS(path) {
			if !globalSMSRL.Allow(ctx, clientIP) {
				ctx.AbortWithStatus(http.StatusTooManyRequests)
				return
			}
		}

		if bruteForceProtected(path) {
			if !perUserBruteForceRL.Allow(ctx, clientIP) {
				ctx.AbortWithStatus(http.StatusTooManyRequests)
				return
			}
		}

		if isSignup(path) {
			if !perUserSignupsRL.Allow(ctx, clientIP) {
				ctx.AbortWithStatus(http.StatusTooManyRequests)
				return
			}
		}

		if isOAuth2Server(path) {
			if !perUserOAuth2ServerRL.Allow(ctx, clientIP) {
				ctx.AbortWithStatus(http.StatusTooManyRequests)
				return
			}
		}

		switch strings.TrimPrefix(ctx.FullPath(), ignorePrefix) {
		case "/oidc/:provider/callback", "/signin/oidc/:provider/idtoken",
			"/signup/oidc/:provider/idtoken":
			limit := verificationEmailLimit{window: emailRL, key: emailKey}
			ctx.Request = ctx.Request.WithContext(
				context.WithValue(ctx.Request.Context(), verificationEmailLimitKey{}, limit),
			)
		}

		ctx.Next()
	}
}
